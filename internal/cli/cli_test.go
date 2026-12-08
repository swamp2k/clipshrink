package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"strings"
	"testing"
)

func TestParseInterspersedArgs(t *testing.T) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	preset := fs.String("preset", "balanced", "")
	overwrite := fs.Bool("overwrite", false, "")
	jsonOut := fs.Bool("json", false, "")
	maxFiles := fs.Int("max-files", 0, "")

	pos, err := parseInterspersedArgs(fs, []string{`C:\Clips`, "--preset", "high", "--overwrite", "--max-files", "1", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	if len(pos) != 1 || pos[0] != `C:\Clips` {
		t.Fatalf("unexpected pos args: %v", pos)
	}
	if *preset != "high" || !*overwrite || !*jsonOut || *maxFiles != 1 {
		t.Fatalf("unexpected parsed flags: preset=%s overwrite=%v json=%v maxFiles=%d", *preset, *overwrite, *jsonOut, *maxFiles)
	}
}

func TestProbeMissingFFmpegJSON(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{"probe", "--json", "--ffmpeg", `Z:\nonexistent\ffmpeg.exe`, "--ffprobe", `Z:\nonexistent\ffprobe.exe`}, &stdout, &stderr)
	if code == 0 {
		t.Fatalf("expected non-zero exit code when ffmpeg is missing")
	}
	line := strings.TrimSpace(stdout.String())
	var ev map[string]any
	if err := json.Unmarshal([]byte(line), &ev); err != nil {
		t.Fatalf("expected valid JSON output, got %q: %v", line, err)
	}
	if ev["type"] != "probe" || ev["ready"] != false {
		t.Fatalf("unexpected probe event: %v", ev)
	}
}

func TestTestConvertRejectsTestFile(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{"test-convert", "--json", `C:\Clips\demo.clipshrink-test.mp4`}, &stdout, &stderr)
	if code == 0 {
		t.Fatalf("expected non-zero exit code for .clipshrink-test. input")
	}
	if !strings.Contains(stderr.String(), "temporary clipshrink test file") {
		t.Fatalf("unexpected stderr: %s", stderr.String())
	}
}
