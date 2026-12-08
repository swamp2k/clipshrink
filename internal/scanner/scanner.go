package scanner

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"clipshrink/internal/cache"
	"clipshrink/internal/ffmpeg"
)

// ScannedFile represents an inspected video file from a scan.
type ScannedFile struct {
	Path         string            `json:"path"`
	OutputPath   string            `json:"output_path,omitempty"`
	Status       string            `json:"status"` // "queued", "skipped", "error"
	SkipReason   string            `json:"skip_reason,omitempty"`
	Error        string            `json:"error,omitempty"`
	SizeBytes    int64             `json:"size_bytes"`
	NewSizeBytes int64             `json:"new_size_bytes,omitempty"`
	Info         *ffmpeg.MediaInfo `json:"-"`
}

// IsSupportedExt reports whether ext is a supported video container.
func IsSupportedExt(ext string) bool {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".mp4", ".mkv", ".mov", ".m4v":
		return true
	default:
		return false
	}
}

// IsTestOutputName reports whether name is a temporary ClipShrink test conversion file.
func IsTestOutputName(name string) bool {
	return strings.Contains(strings.ToLower(name), ".clipshrink-test.")
}

// TestOutputPath returns the temporary side-by-side test output path for srcPath.
func TestOutputPath(srcPath string) string {
	ext := filepath.Ext(srcPath)
	base := filepath.Base(srcPath)
	stem := strings.TrimSuffix(base, ext)
	return filepath.Join(filepath.Dir(srcPath), stem+".clipshrink-test"+ext)
}

// PlannedOutputPath returns the output path a batch run would write for srcPath.
func PlannedOutputPath(srcPath string, overwrite bool) string {
	if overwrite {
		return srcPath
	}
	return filepath.Join(filepath.Dir(srcPath), "Compressed", filepath.Base(srcPath))
}

// SweepTempFiles removes orphaned *.clipshrink.tmp files (and >24h old test files) in target directories.
func SweepTempFiles(paths []string) (removed []string, errs []error) {
	seenDirs := make(map[string]struct{})
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			continue
		}
		info, err := os.Stat(abs)
		if err != nil {
			continue
		}
		root := abs
		if !info.IsDir() {
			root = filepath.Dir(abs)
		}
		if _, ok := seenDirs[root]; ok {
			continue
		}
		seenDirs[root] = struct{}{}

		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, werr error) error {
			if werr != nil || d.IsDir() {
				return nil
			}
			lower := strings.ToLower(d.Name())
			shouldDelete := strings.HasSuffix(lower, ".clipshrink.tmp")
			if !shouldDelete && IsTestOutputName(d.Name()) {
				if fi, ierr := d.Info(); ierr == nil && time.Since(fi.ModTime()) > 24*time.Hour {
					shouldDelete = true
				}
			}
			if shouldDelete {
				if rerr := os.Remove(path); rerr != nil {
					errs = append(errs, rerr)
				} else {
					removed = append(removed, path)
				}
			}
			return nil
		})
	}
	return removed, errs
}

// Scan inspects all supported video files under paths and classifies them as queued, skipped, or error.
func Scan(ctx context.Context, paths []string, ffprobePath string, cacheStore *cache.Store, preset string, overwrite bool) ([]ScannedFile, error) {
	candidates, err := collectCandidates(paths)
	if err != nil {
		return nil, err
	}

	results := make([]ScannedFile, 0, len(candidates))
	for _, filePath := range candidates {
		if ctx.Err() != nil {
			return results, ctx.Err()
		}

		st, err := os.Stat(filePath)
		if err != nil {
			results = append(results, ScannedFile{
				Path:   filePath,
				Status: "error",
				Error:  "unable to read file",
			})
			continue
		}

		info, err := ffmpeg.ProbeFile(ctx, ffprobePath, filePath)
		if err != nil {
			results = append(results, ScannedFile{
				Path:      filePath,
				Status:    "error",
				Error:     "unreadable or invalid video file",
				SizeBytes: st.Size(),
			})
			continue
		}

		item := ScannedFile{
			Path:      filePath,
			SizeBytes: st.Size(),
			Info:      info,
		}

		if info.IsProcessed() {
			item.Status = "skipped"
			item.SkipReason = "already_processed"
			results = append(results, item)
			continue
		}

		if !overwrite {
			compPath := filepath.Join(filepath.Dir(filePath), "Compressed", filepath.Base(filePath))
			if compStat, err := os.Stat(compPath); err == nil {
				if compInfo, perr := ffmpeg.ProbeFile(ctx, ffprobePath, compPath); perr == nil && compInfo.IsProcessed() {
					item.Status = "skipped"
					item.SkipReason = "already_in_compressed"
					item.OutputPath = compPath
					item.NewSizeBytes = compStat.Size()
					results = append(results, item)
					continue
				}
			}
		}

		if cacheStore != nil {
			if optimal, _, cerr := cacheStore.IsOptimal(filePath, preset); cerr == nil && optimal {
				item.Status = "skipped"
				item.SkipReason = "already_optimal"
				results = append(results, item)
				continue
			}
		}

		item.Status = "queued"
		results = append(results, item)
	}

	return results, nil
}

func collectCandidates(paths []string) ([]string, error) {
	seen := make(map[string]struct{})
	var files []string

	for _, raw := range paths {
		abs, err := filepath.Abs(raw)
		if err != nil {
			continue
		}
		info, err := os.Stat(abs)
		if err != nil {
			continue
		}
		if !info.IsDir() {
			if !strings.HasSuffix(strings.ToLower(info.Name()), ".clipshrink.tmp") && !IsTestOutputName(info.Name()) && IsSupportedExt(filepath.Ext(abs)) {
				if _, ok := seen[abs]; !ok {
					seen[abs] = struct{}{}
					files = append(files, abs)
				}
			}
			continue
		}

		rootClean := filepath.Clean(abs)
		_ = filepath.WalkDir(rootClean, func(path string, d fs.DirEntry, werr error) error {
			if werr != nil {
				return nil
			}
			if d.IsDir() {
				if filepath.Clean(path) != rootClean && strings.EqualFold(d.Name(), "Compressed") {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(strings.ToLower(d.Name()), ".clipshrink.tmp") || IsTestOutputName(d.Name()) {
				return nil
			}
			if IsSupportedExt(filepath.Ext(d.Name())) {
				if _, ok := seen[path]; !ok {
					seen[path] = struct{}{}
					files = append(files, path)
				}
			}
			return nil
		})
	}

	sort.Strings(files)
	return files, nil
}
