package transcoder

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"clipshrink/internal/cache"
	"clipshrink/internal/ffmpeg"
	"clipshrink/internal/presets"
	"clipshrink/internal/priority"
	"clipshrink/internal/scanner"
)

// Options configures a transcode operation.
type Options struct {
	FFmpegPath  string
	FFprobePath string
	Encoder     string
	VAAPIDevice string
	Preset      presets.Preset
	Overwrite   bool
	LowPriority bool
	CacheStore  *cache.Store
}

// Progress reports live encoding progress for a single file.
type Progress struct {
	Percent float64
	Speed   string
}

// Result describes the outcome of transcoding a single file.
type Result struct {
	Path               string
	OutputPath         string
	Completed          bool
	Skipped            bool
	Cancelled          bool
	SkipReason         string
	Error              string
	OriginalSizeBytes  int64
	NewSizeBytes       int64
	CandidateSizeBytes int64
	BytesSaved         int64
	SavingsPercent     float64
}

// BuildArgs constructs the ffmpeg command arguments for transcoding srcPath to tmpPath.
func BuildArgs(opts Options, info *ffmpeg.MediaInfo, srcPath, tmpPath string) ([]string, error) {
	inputArgs, outputArgs, err := presets.VideoArgs(opts.Encoder, opts.VAAPIDevice, opts.Preset, info.PixFmt)
	if err != nil {
		return nil, err
	}
	muxer, extraArgs, err := presets.ContainerArgs(filepath.Ext(srcPath))
	if err != nil {
		return nil, err
	}

	args := []string{
		"-hide_banner", "-loglevel", "error", "-nostats", "-y",
		"-progress", "pipe:1",
	}
	args = append(args, inputArgs...)
	args = append(args,
		"-i", srcPath,
		"-map", "0:v:0",
		"-map", "0:a?",
		"-map", "0:s?",
		"-fps_mode", "passthrough",
	)
	args = append(args, outputArgs...)

	if v, ok := normalizeColor(info.ColorPrimaries, validColorPrimaries); ok {
		args = append(args, "-color_primaries", v)
	}
	if v, ok := normalizeColor(info.ColorTransfer, validColorTransfer); ok {
		args = append(args, "-color_trc", v)
	}
	if v, ok := normalizeColor(info.ColorSpace, validColorSpace); ok {
		args = append(args, "-colorspace", v)
	}
	if v, ok := normalizeColor(info.ColorRange, validColorRange); ok {
		args = append(args, "-color_range", v)
	}

	args = append(args,
		"-c:a", "copy",
		"-c:s", "copy",
		"-map_metadata", "0",
		"-metadata", fmt.Sprintf("copyright=clipshrink:v1:%s", string(opts.Preset)),
	)
	args = append(args, extraArgs...)
	args = append(args, "-f", muxer, tmpPath)
	return args, nil
}

var (
	validColorPrimaries = map[string]bool{
		"bt709": true, "bt470m": true, "bt470bg": true, "smpte170m": true,
		"smpte240m": true, "film": true, "bt2020": true, "smpte428": true,
		"smpte431": true, "smpte432": true,
	}
	validColorTransfer = map[string]bool{
		"bt709": true, "gamma22": true, "gamma28": true, "smpte170m": true,
		"smpte240m": true, "linear": true, "iec61966-2-4": true, "bt1361e": true,
		"iec61966-2-1": true, "bt2020-10": true, "bt2020-12": true,
		"smpte2084": true, "arib-std-b67": true,
	}
	validColorSpace = map[string]bool{
		"bt709": true, "fcc": true, "bt470bg": true, "smpte170m": true,
		"smpte240m": true, "ycgco": true, "bt2020nc": true, "bt2020c": true,
	}
	validColorRange = map[string]bool{
		"tv": true, "pc": true, "mpeg": true, "jpeg": true,
	}
)

func normalizeColor(v string, allowed map[string]bool) (string, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	if !allowed[v] {
		return "", false
	}
	return v, true
}

// TranscodeFile atomically transcodes item to HEVC, verifies streams & duration,
// enforces the >=10% size guardrail, and preserves mtime.
func TranscodeFile(ctx context.Context, opts Options, item scanner.ScannedFile, onProgress func(Progress)) Result {
	res := Result{
		Path:              item.Path,
		OriginalSizeBytes: item.SizeBytes,
	}
	if item.Info == nil {
		res.Error = "missing media metadata"
		return res
	}

	st, err := os.Stat(item.Path)
	if err != nil {
		res.Error = fmt.Sprintf("unable to access source file: %v", err)
		return res
	}
	origSize := st.Size()
	origModTime := st.ModTime()
	res.OriginalSizeBytes = origSize

	destDir := filepath.Dir(item.Path)
	if !opts.Overwrite {
		destDir = filepath.Join(destDir, "Compressed")
		if err := os.MkdirAll(destDir, 0o755); err != nil {
			res.Error = fmt.Sprintf("unable to create Compressed folder: %v", err)
			return res
		}
	}
	destPath := filepath.Join(destDir, filepath.Base(item.Path))
	tmpPath := filepath.Join(destDir, "."+filepath.Base(item.Path)+".clipshrink.tmp")

	args, err := BuildArgs(opts, item.Info, item.Path, tmpPath)
	if err != nil {
		res.Error = err.Error()
		return res
	}

	cmd := exec.CommandContext(ctx, opts.FFmpegPath, args...)
	cmd.SysProcAttr = priority.ChildSysProcAttr(opts.LowPriority)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		res.Error = fmt.Sprintf("failed to start encoder: %v", err)
		return res
	}
	var stderrBuf cappedBuffer
	stderrBuf.limit = 4096
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		res.Error = fmt.Sprintf("failed to start encoder: %v", err)
		return res
	}

	progressDone := make(chan struct{})
	go func() {
		defer close(progressDone)
		var lastEmit time.Time
		var lastPct float64 = -1
		_ = ffmpeg.ParseProgress(stdout, item.Info.DurationSec, func(u ffmpeg.ProgressUpdate) {
			if onProgress == nil {
				return
			}
			now := time.Now()
			if u.Done || lastPct < 0 || math.Abs(u.Percent-lastPct) >= 1.0 || now.Sub(lastEmit) >= 250*time.Millisecond {
				lastEmit = now
				lastPct = u.Percent
				onProgress(Progress{Percent: u.Percent, Speed: u.Speed})
			}
		})
	}()

	waitErr := cmd.Wait()
	<-progressDone

	if ctx.Err() != nil {
		removeWithRetry(tmpPath)
		res.Cancelled = true
		return res
	}
	if waitErr != nil {
		removeWithRetry(tmpPath)
		res.Error = summarizeFFmpegError(stderrBuf.String())
		return res
	}

	// Post-encode verification
	newInfo, err := ffmpeg.ProbeFile(ctx, opts.FFprobePath, tmpPath)
	if err != nil {
		removeWithRetry(tmpPath)
		res.Error = fmt.Sprintf("output verification failed: unreadable output: %v", err)
		return res
	}
	if strings.ToLower(newInfo.VideoCodec) != "hevc" {
		removeWithRetry(tmpPath)
		res.Error = "output verification failed: unexpected video codec"
		return res
	}
	if newInfo.AudioStreams != item.Info.AudioStreams || newInfo.SubtitleStreams != item.Info.SubtitleStreams {
		removeWithRetry(tmpPath)
		res.Error = "output verification failed: stream count mismatch"
		return res
	}
	if item.Info.DurationSec > 0 && math.Abs(newInfo.DurationSec-item.Info.DurationSec) > 1.0 {
		removeWithRetry(tmpPath)
		res.Error = "output verification failed: duration mismatch"
		return res
	}

	// Size guardrail (>=10% smaller)
	tmpStat, err := os.Stat(tmpPath)
	if err != nil {
		removeWithRetry(tmpPath)
		res.Error = fmt.Sprintf("output verification failed: missing temp file: %v", err)
		return res
	}
	newSize := tmpStat.Size()
	if origSize <= 0 || float64(origSize-newSize)/float64(origSize) < 0.10 {
		removeWithRetry(tmpPath)
		if opts.CacheStore != nil {
			_ = opts.CacheStore.MarkOptimal(item.Path, string(opts.Preset))
		}
		res.Skipped = true
		res.SkipReason = "already_optimal"
		res.CandidateSizeBytes = newSize
		return res
	}

	// Atomic swap & mtime preservation
	_ = os.Chtimes(tmpPath, origModTime, origModTime)
	if err := renameWithRetry(ctx, tmpPath, destPath); err != nil {
		removeWithRetry(tmpPath)
		res.Error = fmt.Sprintf("failed to save compressed file: %v", err)
		return res
	}
	_ = os.Chtimes(destPath, origModTime, origModTime)

	bytesSaved := origSize - newSize
	if opts.CacheStore != nil {
		_ = opts.CacheStore.RecordSavings(bytesSaved)
	}

	res.Completed = true
	res.OutputPath = destPath
	res.NewSizeBytes = newSize
	res.BytesSaved = bytesSaved
	res.SavingsPercent = (float64(bytesSaved) / float64(origSize)) * 100.0
	return res
}

// TestResult describes the outcome of a non-destructive single-file test transcode.
type TestResult struct {
	SourcePath         string
	OutputPath         string
	Completed          bool
	Cancelled          bool
	Error              string
	Before             *ffmpeg.MediaInfo
	After              *ffmpeg.MediaInfo
	OriginalSizeBytes  int64
	NewSizeBytes       int64
	BytesSaved         int64
	SavingsPercent     float64
	EncodeDurationMs   int64
	WouldSkipOptimal   bool
	VerificationPassed bool
	VerificationNotes  []string
}

// TestTranscodeFile transcodes srcPath to a temporary test output path without touching
// the original file or updating CacheStore, returning full before/after MediaInfo.
func TestTranscodeFile(ctx context.Context, opts Options, srcPath, destPath string, onProgress func(Progress)) TestResult {
	res := TestResult{
		SourcePath: srcPath,
	}

	st, err := os.Stat(srcPath)
	if err != nil {
		res.Error = fmt.Sprintf("unable to access source file: %v", err)
		return res
	}
	if st.IsDir() {
		res.Error = "source path must be a file, not a directory"
		return res
	}
	origSize := st.Size()
	origModTime := st.ModTime()
	res.OriginalSizeBytes = origSize

	beforeInfo, err := ffmpeg.ProbeFile(ctx, opts.FFprobePath, srcPath)
	if err != nil {
		res.Error = fmt.Sprintf("unable to probe source file: %v", err)
		return res
	}
	beforeInfo.SizeBytes = origSize
	res.Before = beforeInfo

	if destPath == "" {
		destPath = scanner.TestOutputPath(srcPath)
	}
	destDir := filepath.Dir(destPath)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		res.Error = fmt.Sprintf("unable to create test output directory: %v", err)
		return res
	}
	tmpPath := filepath.Join(destDir, "."+filepath.Base(destPath)+".clipshrink.tmp")

	args, err := BuildArgs(opts, beforeInfo, srcPath, tmpPath)
	if err != nil {
		res.Error = err.Error()
		return res
	}

	startedAt := time.Now()
	cmd := exec.CommandContext(ctx, opts.FFmpegPath, args...)
	cmd.SysProcAttr = priority.ChildSysProcAttr(opts.LowPriority)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		res.Error = fmt.Sprintf("failed to start encoder: %v", err)
		return res
	}
	var stderrBuf cappedBuffer
	stderrBuf.limit = 4096
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		res.Error = fmt.Sprintf("failed to start encoder: %v", err)
		return res
	}

	progressDone := make(chan struct{})
	go func() {
		defer close(progressDone)
		var lastEmit time.Time
		var lastPct float64 = -1
		_ = ffmpeg.ParseProgress(stdout, beforeInfo.DurationSec, func(u ffmpeg.ProgressUpdate) {
			if onProgress == nil {
				return
			}
			now := time.Now()
			if u.Done || lastPct < 0 || math.Abs(u.Percent-lastPct) >= 1.0 || now.Sub(lastEmit) >= 250*time.Millisecond {
				lastEmit = now
				lastPct = u.Percent
				onProgress(Progress{Percent: u.Percent, Speed: u.Speed})
			}
		})
	}()

	waitErr := cmd.Wait()
	<-progressDone
	res.EncodeDurationMs = time.Since(startedAt).Milliseconds()

	if ctx.Err() != nil {
		removeWithRetry(tmpPath)
		res.Cancelled = true
		return res
	}
	if waitErr != nil {
		removeWithRetry(tmpPath)
		res.Error = summarizeFFmpegError(stderrBuf.String())
		return res
	}

	afterInfo, err := ffmpeg.ProbeFile(ctx, opts.FFprobePath, tmpPath)
	if err != nil {
		removeWithRetry(tmpPath)
		res.Error = fmt.Sprintf("output verification failed: unreadable output: %v", err)
		return res
	}

	tmpStat, err := os.Stat(tmpPath)
	if err != nil {
		removeWithRetry(tmpPath)
		res.Error = fmt.Sprintf("output verification failed: missing temp file: %v", err)
		return res
	}
	newSize := tmpStat.Size()

	var notes []string
	if strings.ToLower(afterInfo.VideoCodec) != "hevc" {
		notes = append(notes, fmt.Sprintf("unexpected video codec %q (expected hevc)", afterInfo.VideoCodec))
	}
	if afterInfo.AudioStreams != beforeInfo.AudioStreams {
		notes = append(notes, fmt.Sprintf("audio stream count changed (%d -> %d)", beforeInfo.AudioStreams, afterInfo.AudioStreams))
	}
	if afterInfo.SubtitleStreams != beforeInfo.SubtitleStreams {
		notes = append(notes, fmt.Sprintf("subtitle stream count changed (%d -> %d)", beforeInfo.SubtitleStreams, afterInfo.SubtitleStreams))
	}
	if beforeInfo.DurationSec > 0 && math.Abs(afterInfo.DurationSec-beforeInfo.DurationSec) > 1.0 {
		notes = append(notes, fmt.Sprintf("duration mismatch (%.2fs -> %.2fs)", beforeInfo.DurationSec, afterInfo.DurationSec))
	}

	removeWithRetry(destPath)
	_ = os.Chtimes(tmpPath, origModTime, origModTime)
	if err := renameWithRetry(ctx, tmpPath, destPath); err != nil {
		removeWithRetry(tmpPath)
		res.Error = fmt.Sprintf("failed to save test-converted file: %v", err)
		return res
	}
	_ = os.Chtimes(destPath, origModTime, origModTime)

	afterInfo.Path = destPath
	afterInfo.SizeBytes = newSize

	bytesSaved := origSize - newSize
	savingsPct := 0.0
	if origSize > 0 {
		savingsPct = (float64(bytesSaved) / float64(origSize)) * 100.0
	}

	res.Completed = true
	res.OutputPath = destPath
	res.After = afterInfo
	res.NewSizeBytes = newSize
	res.BytesSaved = bytesSaved
	res.SavingsPercent = savingsPct
	res.WouldSkipOptimal = origSize <= 0 || float64(bytesSaved)/float64(origSize) < 0.10
	res.VerificationPassed = len(notes) == 0
	res.VerificationNotes = notes
	return res
}

var (
	renameFn   = os.Rename
	retrySleep = func(ctx context.Context, d time.Duration) error {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			return nil
		}
	}
)

var renameRetryDelays = []time.Duration{
	50 * time.Millisecond,
	100 * time.Millisecond,
	150 * time.Millisecond,
	250 * time.Millisecond,
	250 * time.Millisecond,
	250 * time.Millisecond,
	500 * time.Millisecond,
	500 * time.Millisecond,
	500 * time.Millisecond,
	500 * time.Millisecond,
	500 * time.Millisecond,
	500 * time.Millisecond,
}

func renameWithRetry(ctx context.Context, src, dst string) error {
	var err error
	for attempt := 0; attempt <= len(renameRetryDelays); attempt++ {
		if err = renameFn(src, dst); err == nil {
			return nil
		}
		if attempt == len(renameRetryDelays) {
			break
		}
		if sleepErr := retrySleep(ctx, renameRetryDelays[attempt]); sleepErr != nil {
			return err
		}
	}
	return err
}

func removeWithRetry(path string) {
	for i := 0; i < 10; i++ {
		if err := os.Remove(path); err == nil || os.IsNotExist(err) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func summarizeFFmpegError(stderr string) string {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	var fallback string
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if fallback == "" {
			fallback = line
		}
		if strings.HasPrefix(line, "Error opening output file") || strings.HasPrefix(line, "Conversion failed") {
			continue
		}
		if len(line) > 140 {
			return "encoding failed: " + line[:140]
		}
		return "encoding failed: " + line
	}
	if fallback != "" {
		if len(fallback) > 140 {
			return "encoding failed: " + fallback[:140]
		}
		return "encoding failed: " + fallback
	}
	return "encoding failed"
}

type cappedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if c.limit <= 0 {
		return n, nil
	}
	if len(p) >= c.limit {
		c.buf.Reset()
		c.buf.Write(p[len(p)-c.limit:])
		return n, nil
	}
	if c.buf.Len()+len(p) > c.limit {
		excess := c.buf.Len() + len(p) - c.limit
		data := c.buf.Bytes()
		c.buf.Reset()
		c.buf.Write(data[excess:])
	}
	c.buf.Write(p)
	return n, nil
}

func (c *cappedBuffer) String() string {
	return c.buf.String()
}
