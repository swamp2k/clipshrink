package transcoder

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"clipshrink/internal/cache"
	"clipshrink/internal/ffmpeg"
	"clipshrink/internal/presets"
	"clipshrink/internal/scanner"
)

func buildMockTranscodeTools(t *testing.T, dir string) (string, string) {
	t.Helper()
	ffSrc := filepath.Join(dir, "mock_ffmpeg.go")
	ffCode := `package main
import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"time"
)
func main() {
	args := os.Args[1:]
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "slow_cancel") {
		time.Sleep(10 * time.Second)
		return
	}
	outPath := args[len(args)-1]
	size := 4000
	if strings.Contains(joined, "optimal_clip.mp4") {
		size = 9500 // <10% smaller than 10000
	}
	fmt.Println("out_time_us=5000000")
	fmt.Println("speed=4.0x")
	fmt.Println("progress=end")
	_ = os.WriteFile(outPath, bytes.Repeat([]byte("V"), size), 0o644)
}`
	if err := os.WriteFile(ffSrc, []byte(ffCode), 0o644); err != nil {
		t.Fatal(err)
	}

	fpSrc := filepath.Join(dir, "mock_ffprobe.go")
	fpCode := `package main
import (
	"fmt"
	"os"
	"strings"
)
func main() {
	target := os.Args[len(os.Args)-1]
	if strings.Contains(target, "bad_dur") {
		fmt.Print(` + "`" + `{"format":{"duration":"2.0","size":"4000"},"streams":[{"codec_type":"video","codec_name":"hevc","width":1920,"height":1080,"avg_frame_rate":"60/1"},{"codec_type":"audio","codec_name":"aac"}]}` + "`" + `)
		return
	}
	fmt.Print(` + "`" + `{"format":{"duration":"10.0","size":"4000"},"streams":[{"codec_type":"video","codec_name":"hevc","width":1920,"height":1080,"avg_frame_rate":"60/1"},{"codec_type":"audio","codec_name":"aac"}]}` + "`" + `)
}`
	if err := os.WriteFile(fpSrc, []byte(fpCode), 0o644); err != nil {
		t.Fatal(err)
	}

	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	ffBin := filepath.Join(dir, "mock_ffmpeg"+ext)
	fpBin := filepath.Join(dir, "mock_ffprobe"+ext)
	if out, err := exec.Command("go", "build", "-o", ffBin, ffSrc).CombinedOutput(); err != nil {
		t.Fatalf("build mock_ffmpeg: %v\n%s", err, string(out))
	}
	if out, err := exec.Command("go", "build", "-o", fpBin, fpSrc).CombinedOutput(); err != nil {
		t.Fatalf("build mock_ffprobe: %v\n%s", err, string(out))
	}
	return ffBin, fpBin
}

func TestBuildArgs(t *testing.T) {
	info := &ffmpeg.MediaInfo{PixFmt: "yuv420p", ColorSpace: "bt709", ColorRange: "TV"}
	args, err := BuildArgs(Options{Encoder: "libx265", Preset: presets.Balanced}, info, "clip.mp4", ".clip.mp4.clipshrink.tmp")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"-map 0:v:0", "-map 0:a?", "-map 0:s?", "-c:a copy", "-c:s copy", "-fps_mode passthrough", "-colorspace bt709", "-color_range tv", "copyright=clipshrink:v1:balanced", "-f mp4"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("BuildArgs missing %q in: %s", want, joined)
		}
	}

	// Unsupported/reserved color metadata (e.g. gbr on yuv420p) must be omitted
	badColor := &ffmpeg.MediaInfo{PixFmt: "yuv420p", ColorSpace: "gbr", ColorPrimaries: "reserved", ColorTransfer: "reserved", ColorRange: "tv"}
	args2, err := BuildArgs(Options{Encoder: "hevc_nvenc", Preset: presets.Balanced}, badColor, "clip.mp4", ".clip.mp4.clipshrink.tmp")
	if err != nil {
		t.Fatal(err)
	}
	joined2 := strings.Join(args2, " ")
	for _, unwanted := range []string{"-colorspace", "-color_primaries", "-color_trc"} {
		if strings.Contains(joined2, unwanted) {
			t.Fatalf("BuildArgs should omit %q in: %s", unwanted, joined2)
		}
	}
	if !strings.Contains(joined2, "-color_range tv") {
		t.Fatalf("BuildArgs should keep valid -color_range tv in: %s", joined2)
	}
}

func TestSummarizeFFmpegError(t *testing.T) {
	stderr := "[hevc_nvenc @ 0x1] Unable to parse option value \"gbr\"\nError opening output file -.\nError opening output files: Invalid argument\n"
	got := summarizeFFmpegError(stderr)
	if !strings.Contains(got, "Unable to parse option value") {
		t.Fatalf("expected specific error line, got %q", got)
	}
}

func TestTranscodeOutcomes(t *testing.T) {
	dir := t.TempDir()
	ffBin, fpBin := buildMockTranscodeTools(t, dir)
	store, _ := cache.Open(filepath.Join(dir, "cache"))

	origTime := time.Date(2025, 6, 15, 12, 0, 0, 0, time.UTC)

	// 1. Non-overwrite -> Compressed/<name> + mtime preserved
	clip1 := filepath.Join(dir, "game1.mp4")
	_ = os.WriteFile(clip1, bytes.Repeat([]byte("A"), 10000), 0o644)
	_ = os.Chtimes(clip1, origTime, origTime)

	item1 := scanner.ScannedFile{
		Path:      clip1,
		SizeBytes: 10000,
		Info:      &ffmpeg.MediaInfo{DurationSec: 10.0, AudioStreams: 1, PixFmt: "yuv420p"},
	}
	res1 := TranscodeFile(context.Background(), Options{
		FFmpegPath: ffBin, FFprobePath: fpBin, Encoder: "libx265", Preset: presets.Balanced, CacheStore: store,
	}, item1, nil)
	if !res1.Completed || res1.BytesSaved != 6000 {
		t.Fatalf("expected completed with 6000 saved, got %+v", res1)
	}
	outSt, err := os.Stat(filepath.Join(dir, "Compressed", "game1.mp4"))
	if err != nil || outSt.ModTime().Unix() != origTime.Unix() {
		t.Fatalf("expected Compressed/game1.mp4 with preserved mtime, err=%v", err)
	}

	// 2. <10% savings -> skipped as optimal + cached
	clip2 := filepath.Join(dir, "optimal_clip.mp4")
	_ = os.WriteFile(clip2, bytes.Repeat([]byte("B"), 10000), 0o644)
	item2 := scanner.ScannedFile{
		Path:      clip2,
		SizeBytes: 10000,
		Info:      &ffmpeg.MediaInfo{DurationSec: 10.0, AudioStreams: 1, PixFmt: "yuv420p"},
	}
	res2 := TranscodeFile(context.Background(), Options{
		FFmpegPath: ffBin, FFprobePath: fpBin, Encoder: "libx265", Preset: presets.Balanced, Overwrite: true, CacheStore: store,
	}, item2, nil)
	if !res2.Skipped || res2.SkipReason != "already_optimal" {
		t.Fatalf("expected skipped optimal, got %+v", res2)
	}

	// 3. Duration mismatch -> verification failure, original intact
	clip3 := filepath.Join(dir, "bad_dur.mp4")
	_ = os.WriteFile(clip3, bytes.Repeat([]byte("C"), 10000), 0o644)
	item3 := scanner.ScannedFile{
		Path:      clip3,
		SizeBytes: 10000,
		Info:      &ffmpeg.MediaInfo{DurationSec: 10.0, AudioStreams: 1, PixFmt: "yuv420p"},
	}
	res3 := TranscodeFile(context.Background(), Options{
		FFmpegPath: ffBin, FFprobePath: fpBin, Encoder: "libx265", Preset: presets.Balanced, Overwrite: true,
	}, item3, nil)
	if res3.Error == "" || res3.Completed {
		t.Fatalf("expected verification error, got %+v", res3)
	}

	// 4. Cancellation -> .tmp removed, Cancelled=true
	clip4 := filepath.Join(dir, "slow_cancel.mp4")
	_ = os.WriteFile(clip4, bytes.Repeat([]byte("D"), 10000), 0o644)
	item4 := scanner.ScannedFile{
		Path:      clip4,
		SizeBytes: 10000,
		Info:      &ffmpeg.MediaInfo{DurationSec: 10.0, AudioStreams: 1, PixFmt: "yuv420p"},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	res4 := TranscodeFile(ctx, Options{
		FFmpegPath: ffBin, FFprobePath: fpBin, Encoder: "libx265", Preset: presets.Balanced, Overwrite: true,
	}, item4, nil)
	if !res4.Cancelled {
		t.Fatalf("expected Cancelled=true, got %+v", res4)
	}
	if _, err := os.Stat(filepath.Join(dir, ".slow_cancel.mp4.clipshrink.tmp")); !os.IsNotExist(err) {
		t.Fatalf("expected .tmp to be removed after cancellation")
	}

	// 5. Non-destructive TestTranscodeFile: keeps source intact, keeps output even if <10% smaller, does not touch cache
	beforeBytes, beforeFiles := store.LifetimeStats()
	testRes := TestTranscodeFile(context.Background(), Options{
		FFmpegPath: ffBin, FFprobePath: fpBin, Encoder: "libx265", Preset: presets.Balanced, CacheStore: store,
	}, clip2, "", nil)
	if !testRes.Completed || testRes.Error != "" {
		t.Fatalf("TestTranscodeFile failed: %+v", testRes)
	}
	if !testRes.WouldSkipOptimal || !testRes.VerificationPassed {
		t.Fatalf("expected WouldSkipOptimal=true and VerificationPassed=true, got %+v", testRes)
	}
	if testRes.Before == nil || testRes.After == nil || testRes.OutputPath == clip2 {
		t.Fatalf("unexpected before/after or output path: %+v", testRes)
	}
	if _, err := os.Stat(testRes.OutputPath); err != nil {
		t.Fatalf("expected test output file to remain on disk: %v", err)
	}
	if origInfo, err := os.Stat(clip2); err != nil || origInfo.Size() != 10000 {
		t.Fatalf("expected original file untouched, err=%v", err)
	}
	afterBytes, afterFiles := store.LifetimeStats()
	if afterBytes != beforeBytes || afterFiles != beforeFiles {
		t.Fatalf("TestTranscodeFile must not mutate CacheStore lifetime stats")
	}
}

func TestRenameWithRetry(t *testing.T) {
	origRename := renameFn
	origSleep := retrySleep
	t.Cleanup(func() {
		renameFn = origRename
		retrySleep = origSleep
	})
	retrySleep = func(context.Context, time.Duration) error { return nil }

	t.Run("succeeds after transient sharing violations", func(t *testing.T) {
		attempts := 0
		renameFn = func(src, dst string) error {
			attempts++
			if attempts < 4 {
				return errors.New("The process cannot access the file because it is being used by another process.")
			}
			return nil
		}
		if err := renameWithRetry(context.Background(), "a.tmp", "a.mp4"); err != nil {
			t.Fatalf("expected nil error after retries, got %v", err)
		}
		if attempts != 4 {
			t.Fatalf("expected 4 attempts, got %d", attempts)
		}
	})

	t.Run("returns underlying OS error after exhausting retries", func(t *testing.T) {
		attempts := 0
		wantErr := errors.New("Access is denied.")
		renameFn = func(src, dst string) error {
			attempts++
			return wantErr
		}
		err := renameWithRetry(context.Background(), "a.tmp", "a.mp4")
		if !errors.Is(err, wantErr) {
			t.Fatalf("expected %v, got %v", wantErr, err)
		}
		if attempts != len(renameRetryDelays)+1 {
			t.Fatalf("expected %d attempts, got %d", len(renameRetryDelays)+1, attempts)
		}
	})
}

func TestTestTranscodeFileIncludesRenameError(t *testing.T) {
	dir := t.TempDir()
	ffBin, fpBin := buildMockTranscodeTools(t, dir)
	clip := filepath.Join(dir, "locked.mp4")
	if err := os.WriteFile(clip, bytes.Repeat([]byte("A"), 10000), 0o644); err != nil {
		t.Fatal(err)
	}

	origRename := renameFn
	origSleep := retrySleep
	t.Cleanup(func() {
		renameFn = origRename
		retrySleep = origSleep
	})
	retrySleep = func(context.Context, time.Duration) error { return nil }
	renameFn = func(src, dst string) error {
		return errors.New("The process cannot access the file because it is being used by another process.")
	}

	res := TestTranscodeFile(context.Background(), Options{
		FFmpegPath: ffBin, FFprobePath: fpBin, Encoder: "libx265", Preset: presets.Balanced,
	}, clip, "", nil)
	if res.Completed {
		t.Fatalf("expected failure when rename fails, got %+v", res)
	}
	if !strings.Contains(res.Error, "failed to save test-converted file:") || !strings.Contains(res.Error, "being used by another process") {
		t.Fatalf("expected underlying OS error in res.Error, got %q", res.Error)
	}
}
