package cache

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const partialChunkSize = 64 * 1024

// CacheEntry records a file that was already checked and found optimal.
type CacheEntry struct {
	PartialHash string `json:"partial_hash"`
	FileSize    int64  `json:"file_size"`
	MtimeUnix   int64  `json:"mtime_unix"`
	Status      string `json:"status"`
	Preset      string `json:"preset"`
	UpdatedAt   string `json:"updated_at"`
}

// StoreData is the serialized JSON structure for cache.json.
type StoreData struct {
	Version            int                   `json:"version"`
	LifetimeBytesSaved int64                 `json:"lifetime_bytes_saved"`
	LifetimeFilesDone  int64                 `json:"lifetime_files_done"`
	LastRunAt          string                `json:"last_run_at,omitempty"`
	Entries            map[string]CacheEntry `json:"entries"`
}

// Store manages the local skip-cache and lifetime savings counters.
type Store struct {
	mu       sync.Mutex
	filePath string
	data     StoreData
}

// DefaultDir returns the default app data directory for ClipShrink.
// On Windows it prefers %ProgramData%\ClipShrink so both the user GUI and
// the SYSTEM pcwatch-agent share lifetime stats and skip-cache.
func DefaultDir() (string, error) {
	if env := strings.TrimSpace(os.Getenv("CLIPSHRINK_DATA_DIR")); env != "" {
		return env, nil
	}
	if runtime.GOOS == "windows" {
		if pd := strings.TrimSpace(os.Getenv("ProgramData")); pd != "" {
			dir := filepath.Join(pd, "ClipShrink")
			if ensureWritableDir(dir) == nil {
				return dir, nil
			}
		}
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfgDir, "clipshrink"), nil
}

func ensureWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	probe := filepath.Join(dir, fmt.Sprintf(".probe-%d", time.Now().UnixNano()))
	if err := os.WriteFile(probe, []byte("ok"), 0o644); err != nil {
		return err
	}
	_ = os.Remove(probe)
	return nil
}

// Open loads or initializes the skip-cache store in dir (or DefaultDir if empty).
func Open(dir string) (*Store, error) {
	explicit := dir != ""
	if !explicit {
		var err error
		dir, err = DefaultDir()
		if err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	fp := filepath.Join(dir, "cache.json")
	if !explicit && runtime.GOOS == "windows" {
		migrateLegacyUserCache(fp)
	}
	s := &Store{
		filePath: fp,
		data: StoreData{
			Version: 1,
			Entries: make(map[string]CacheEntry),
		},
	}

	raw, err := os.ReadFile(fp)
	if err == nil {
		var loaded StoreData
		if jerr := json.Unmarshal(raw, &loaded); jerr == nil {
			if loaded.Entries == nil {
				loaded.Entries = make(map[string]CacheEntry)
			}
			if loaded.Version == 0 {
				loaded.Version = 1
			}
			s.data = loaded
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return s, nil
}

// PartialHash computes a fast SHA-256 over file size + first 64 KiB + last 64 KiB.
func PartialHash(filePath string) (hash string, size int64, modTimeUnix int64, err error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", 0, 0, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return "", 0, 0, err
	}
	size = info.Size()
	modTimeUnix = info.ModTime().Unix()

	h := sha256.New()
	var sizeBuf [8]byte
	binary.LittleEndian.PutUint64(sizeBuf[:], uint64(size))
	h.Write(sizeBuf[:])

	if size <= int64(2*partialChunkSize) {
		if _, err := io.Copy(h, f); err != nil {
			return "", 0, 0, err
		}
	} else {
		buf := make([]byte, partialChunkSize)
		if _, err := io.ReadFull(f, buf); err != nil {
			return "", 0, 0, err
		}
		h.Write(buf)
		if _, err := f.Seek(-int64(partialChunkSize), io.SeekEnd); err != nil {
			return "", 0, 0, err
		}
		if _, err := io.ReadFull(f, buf); err != nil {
			return "", 0, 0, err
		}
		h.Write(buf)
	}

	return hex.EncodeToString(h.Sum(nil)), size, modTimeUnix, nil
}

func entryKey(hash, preset string) string {
	return hash + ":" + strings.ToLower(strings.TrimSpace(preset))
}

// IsOptimal checks whether filePath is recorded as optimal for the given preset.
func (s *Store) IsOptimal(filePath, preset string) (bool, *CacheEntry, error) {
	hash, size, mtime, err := PartialHash(filePath)
	if err != nil {
		return false, nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, p := range []string{preset, "high"} {
		if e, ok := s.data.Entries[entryKey(hash, p)]; ok {
			if e.FileSize == size && e.MtimeUnix == mtime && e.Status == "optimal" {
				cp := e
				return true, &cp, nil
			}
		}
	}
	return false, nil, nil
}

// MarkOptimal records filePath as optimal for preset and persists the cache.
func (s *Store) MarkOptimal(filePath, preset string) error {
	hash, size, mtime, err := PartialHash(filePath)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.data.Entries[entryKey(hash, preset)] = CacheEntry{
		PartialHash: hash,
		FileSize:    size,
		MtimeUnix:   mtime,
		Status:      "optimal",
		Preset:      strings.ToLower(strings.TrimSpace(preset)),
		UpdatedAt:   time.Now().UTC().Format(time.RFC3339),
	}
	return s.saveLocked()
}

// RecordSavings increments lifetime bytes saved and completed file count.
func (s *Store) RecordSavings(bytesSaved int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if bytesSaved > 0 {
		s.data.LifetimeBytesSaved += bytesSaved
	}
	s.data.LifetimeFilesDone++
	s.data.LastRunAt = time.Now().UTC().Format(time.RFC3339)
	return s.saveLocked()
}

func migrateLegacyUserCache(destPath string) {
	if _, err := os.Stat(destPath); err == nil {
		return
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil || cfgDir == "" {
		return
	}
	legacy := filepath.Join(cfgDir, "clipshrink", "cache.json")
	if filepath.Clean(legacy) == filepath.Clean(destPath) {
		return
	}
	raw, err := os.ReadFile(legacy)
	if err != nil || len(raw) == 0 {
		return
	}
	_ = os.WriteFile(destPath, raw, 0o644)
}

// LifetimeStats returns cumulative bytes saved and completed files.
func (s *Store) LifetimeStats() (bytesSaved int64, filesDone int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.LifetimeBytesSaved, s.data.LifetimeFilesDone
}

func (s *Store) saveLocked() error {
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp.%d", s.filePath, time.Now().UnixNano())
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.filePath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
