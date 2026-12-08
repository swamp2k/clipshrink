package gui

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unicode/utf16"
)

// DefaultGameClipDirs returns existing standard gameplay recording directories
// for Medal, ShadowPlay, AMD ReLive, and OBS, deduplicating parent/child overlaps.
func DefaultGameClipDirs() []string {
	candidates := platformGameClipDirs()

	var existing []string
	for _, c := range candidates {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			if abs, err := filepath.Abs(c); err == nil {
				existing = append(existing, abs)
			}
		}
	}
	return DeduplicateDirs(existing)
}

// ParseOBSBasicINI extracts FilePath and RecFilePath values from an OBS basic.ini file.
func ParseOBSBasicINI(content string) []string {
	var dirs []string
	sc := bufio.NewScanner(strings.NewReader(content))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "[") {
			continue
		}
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.TrimSpace(line[idx+1:])
		if val == "" {
			continue
		}
		if strings.EqualFold(key, "FilePath") || strings.EqualFold(key, "RecFilePath") {
			dirs = append(dirs, val)
		}
	}
	return dirs
}

// DecodeUTF16LE decodes a null-terminated UTF-16LE byte slice (e.g., Windows REG_BINARY strings).
func DecodeUTF16LE(b []byte) string {
	if len(b) < 2 {
		return ""
	}
	n := len(b) / 2
	u16 := make([]uint16, 0, n)
	for i := 0; i+1 < len(b); i += 2 {
		v := binary.LittleEndian.Uint16(b[i : i+2])
		if v == 0 {
			break
		}
		u16 = append(u16, v)
	}
	return strings.TrimSpace(string(utf16.Decode(u16)))
}

func collectOBSProfileDirs(obsConfigRoot string) []string {
	pattern := filepath.Join(obsConfigRoot, "basic", "profiles", "*", "basic.ini")
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil
	}
	var dirs []string
	for _, m := range matches {
		if raw, err := os.ReadFile(m); err == nil {
			dirs = append(dirs, ParseOBSBasicINI(string(raw))...)
		}
	}
	return dirs
}

func readMedalClipFolder(settingsPath string) string {
	raw, err := os.ReadFile(settingsPath)
	if err != nil {
		return ""
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		return ""
	}
	for _, key := range []string{"clipFolder", "clipsFolder"} {
		if v, ok := data[key].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// DeduplicateDirs removes duplicate paths and child directories already covered by a parent directory.
func DeduplicateDirs(dirs []string) []string {
	cleaned := make([]string, 0, len(dirs))
	seen := make(map[string]struct{})
	for _, d := range dirs {
		c := filepath.Clean(d)
		key := c
		if runtime.GOOS == "windows" {
			key = strings.ToLower(c)
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		cleaned = append(cleaned, c)
	}

	sort.Slice(cleaned, func(i, j int) bool {
		if len(cleaned[i]) != len(cleaned[j]) {
			return len(cleaned[i]) < len(cleaned[j])
		}
		return cleaned[i] < cleaned[j]
	})

	var result []string
	for _, d := range cleaned {
		covered := false
		for _, parent := range result {
			if isSubPath(parent, d) {
				covered = true
				break
			}
		}
		if !covered {
			result = append(result, d)
		}
	}
	return result
}

func isSubPath(parent, child string) bool {
	p := filepath.Clean(parent)
	c := filepath.Clean(child)
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
		c = strings.ToLower(c)
	}
	if p == c {
		return true
	}
	if !strings.HasSuffix(p, string(filepath.Separator)) {
		p += string(filepath.Separator)
	}
	return strings.HasPrefix(c, p)
}
