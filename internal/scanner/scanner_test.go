package scanner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"clipshrink/internal/cache"
)

func buildScannerMockFFprobe(t *testing.T, dir string) string {
	t.Helper()
	src := filepath.Join(dir, "mock_ffprobe.go")
	code := `package main
import (
	"fmt"
	"os"
	"strings"
)
func main() {
	target := os.Args[len(os.Args)-1]
	if strings.Contains(target, "tagged.mp4") || strings.Contains(target, "Compressed") {
		fmt.Print(` + "`" + `{"format":{"duration":"10.0","size":"1000","tags":{"copyright":"clipshrink:v1:balanced"}},"streams":[{"codec_type":"video","codec_name":"hevc","width":1920,"height":1080,"avg_frame_rate":"60/1"}]}` + "`" + `)
		return
	}
	if strings.Contains(target, "bloated_hevc.mkv") {
		fmt.Print(` + "`" + `{"format":{"duration":"10.0","size":"5000"},"streams":[{"codec_type":"video","codec_name":"hevc","width":1920,"height":1080,"avg_frame_rate":"60/1"}]}` + "`" + `)
		return
	}
	fmt.Print(` + "`" + `{"format":{"duration":"10.0","size":"2000"},"streams":[{"codec_type":"video","codec_name":"h264","width":1920,"height":1080,"avg_frame_rate":"60/1"}]}` + "`" + `)
}`
	if err := os.WriteFile(src, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	outName := "mock_ffprobe"
	if runtime.GOOS == "windows" {
		outName += ".exe"
	}
	outPath := filepath.Join(dir, outName)
	if out, err := exec.Command("go", "build", "-o", outPath, src).CombinedOutput(); err != nil {
		t.Fatalf("build mock_ffprobe: %v\n%s", err, string(out))
	}
	return outPath
}

func TestSweepAndScan(t *testing.T) {
	dir := t.TempDir()
	clipsDir := filepath.Join(dir, "clips")
	compDir := filepath.Join(clipsDir, "Compressed")
	if err := os.MkdirAll(compDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Create orphan .clipshrink.tmp, supported clips, and Compressed/ copy
	orphan := filepath.Join(clipsDir, ".game.mp4.clipshrink.tmp")
	_ = os.WriteFile(orphan, []byte("partial"), 0o644)
	_ = os.WriteFile(filepath.Join(clipsDir, "tagged.mp4"), []byte("1234"), 0o644)
	_ = os.WriteFile(filepath.Join(clipsDir, "bloated_hevc.mkv"), []byte("12345"), 0o644)
	_ = os.WriteFile(filepath.Join(clipsDir, "optimal.mp4"), []byte("123456"), 0o644)
	_ = os.WriteFile(filepath.Join(clipsDir, "notes.txt"), []byte("ignore"), 0o644)
	_ = os.WriteFile(filepath.Join(compDir, "already_in_comp.mp4"), []byte("1234"), 0o644)

	removed, _ := SweepTempFiles([]string{clipsDir})
	if len(removed) != 1 {
		t.Fatalf("expected 1 orphan tmp removed, got %v", removed)
	}

	store, err := cache.Open(filepath.Join(dir, "cache"))
	if err != nil {
		t.Fatal(err)
	}
	_ = store.MarkOptimal(filepath.Join(clipsDir, "optimal.mp4"), "balanced")

	fp := buildScannerMockFFprobe(t, dir)
	items, err := Scan(context.Background(), []string{clipsDir}, fp, store, "balanced", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 scanned clips (excluding Compressed/ and notes.txt), got %d: %+v", len(items), items)
	}

	byName := map[string]ScannedFile{}
	for _, it := range items {
		byName[filepath.Base(it.Path)] = it
	}
	if byName["tagged.mp4"].Status != "skipped" || byName["tagged.mp4"].SkipReason != "already_processed" {
		t.Fatalf("tagged.mp4 should be skipped as already_processed, got %+v", byName["tagged.mp4"])
	}
	if byName["optimal.mp4"].Status != "skipped" || byName["optimal.mp4"].SkipReason != "already_optimal" {
		t.Fatalf("optimal.mp4 should be skipped as already_optimal, got %+v", byName["optimal.mp4"])
	}
	if byName["bloated_hevc.mkv"].Status != "queued" {
		t.Fatalf("bloated_hevc.mkv should NOT be blindly skipped, got %+v", byName["bloated_hevc.mkv"])
	}

	// Untouched H.264 file with a tagged copy in Compressed/ -> already_in_compressed when overwrite=false, queued when overwrite=true
	_ = os.WriteFile(filepath.Join(clipsDir, "has_comp.mp4"), []byte("1234567"), 0o644)
	_ = os.WriteFile(filepath.Join(compDir, "tagged.mp4"), []byte("1234"), 0o644)
	_ = os.Rename(filepath.Join(compDir, "tagged.mp4"), filepath.Join(compDir, "has_comp.mp4"))

	itemsNoOW, err := Scan(context.Background(), []string{filepath.Join(clipsDir, "has_comp.mp4")}, fp, store, "balanced", false)
	if err != nil || len(itemsNoOW) != 1 || itemsNoOW[0].Status != "skipped" || itemsNoOW[0].SkipReason != "already_in_compressed" {
		t.Fatalf("expected already_in_compressed when overwrite=false, got %+v (err=%v)", itemsNoOW, err)
	}
	itemsOW, err := Scan(context.Background(), []string{filepath.Join(clipsDir, "has_comp.mp4")}, fp, store, "balanced", true)
	if err != nil || len(itemsOW) != 1 || itemsOW[0].Status != "queued" {
		t.Fatalf("expected queued when overwrite=true, got %+v (err=%v)", itemsOW, err)
	}

	// Test-output files (.clipshrink-test.) must be excluded from scan and only swept when >24h old.
	freshTest := filepath.Join(clipsDir, "clip.clipshrink-test.mp4")
	oldTest := filepath.Join(clipsDir, "stale.clipshrink-test.mp4")
	_ = os.WriteFile(freshTest, []byte("test"), 0o644)
	_ = os.WriteFile(oldTest, []byte("oldtest"), 0o644)
	oldTime := time.Now().Add(-25 * time.Hour)
	_ = os.Chtimes(oldTest, oldTime, oldTime)

	if IsTestOutputName("clip.mp4") || !IsTestOutputName("clip.clipshrink-test.mp4") {
		t.Fatalf("IsTestOutputName unexpected result")
	}
	if TestOutputPath(filepath.Join(clipsDir, "clip.mp4")) != freshTest {
		t.Fatalf("TestOutputPath mismatch")
	}
	scanWithTests, err := Scan(context.Background(), []string{clipsDir}, fp, store, "balanced", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range scanWithTests {
		if IsTestOutputName(filepath.Base(it.Path)) {
			t.Fatalf("scan should ignore test output file %s", it.Path)
		}
	}
	swept, _ := SweepTempFiles([]string{clipsDir})
	if len(swept) != 1 || filepath.Base(swept[0]) != "stale.clipshrink-test.mp4" {
		t.Fatalf("expected only >24h old test file to be swept, got %v", swept)
	}
	if _, err := os.Stat(freshTest); err != nil {
		t.Fatalf("fresh test file should survive sweep: %v", err)
	}
}
