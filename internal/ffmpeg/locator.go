package ffmpeg

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Paths holds resolved paths to ffmpeg and ffprobe binaries.
type Paths struct {
	FFmpeg  string
	FFprobe string
}

// Locate resolves ffmpeg and ffprobe binaries in priority order:
// 1. Explicit CLI flags
// 2. Environment variables (CLIPSHRINK_FFMPEG, CLIPSHRINK_FFPROBE)
// 3. Executable-adjacent directory and ./bin/
// 4. UserConfigDir/clipshrink/bin/
// 5. System PATH via exec.LookPath
func Locate(ffmpegFlag, ffprobeFlag string) (Paths, error) {
	ff, err := locateBinary("ffmpeg", ffmpegFlag, "CLIPSHRINK_FFMPEG")
	if err != nil {
		return Paths{}, fmt.Errorf("ffmpeg not found: %w", err)
	}
	fp, err := locateBinary("ffprobe", ffprobeFlag, "CLIPSHRINK_FFPROBE")
	if err != nil {
		return Paths{}, fmt.Errorf("ffprobe not found: %w", err)
	}
	return Paths{FFmpeg: ff, FFprobe: fp}, nil
}

// LocateFFprobe resolves only ffprobe (used by scan).
func LocateFFprobe(ffprobeFlag string) (string, error) {
	fp, err := locateBinary("ffprobe", ffprobeFlag, "CLIPSHRINK_FFPROBE")
	if err != nil {
		return "", fmt.Errorf("ffprobe not found: %w", err)
	}
	return fp, nil
}

func locateBinary(baseName, flagVal, envVar string) (string, error) {
	if flagVal != "" {
		if isExecutableFile(flagVal) {
			return flagVal, nil
		}
		return "", fmt.Errorf("specified path %q does not exist or is a directory", flagVal)
	}

	if envVal := strings.TrimSpace(os.Getenv(envVar)); envVal != "" {
		if isExecutableFile(envVal) {
			return envVal, nil
		}
	}

	binName := baseName
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}

	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		candidates := []string{
			filepath.Join(exeDir, binName),
			filepath.Join(exeDir, "bin", binName),
		}
		for _, c := range candidates {
			if isExecutableFile(c) {
				return c, nil
			}
		}
	}

	if cfgDir, err := os.UserConfigDir(); err == nil {
		c := filepath.Join(cfgDir, "clipshrink", "bin", binName)
		if isExecutableFile(c) {
			return c, nil
		}
	}

	if p, err := exec.LookPath(binName); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("%s not found in PATH or bundled directories", binName)
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	return true
}

// Version returns the first line of `ffmpeg -version`.
func Version(ctx context.Context, ffmpegPath string) string {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, ffmpegPath, "-version").Output()
	if err != nil {
		return ""
	}
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	if sc.Scan() {
		return strings.TrimSpace(sc.Text())
	}
	return ""
}
