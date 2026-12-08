package estimator

import (
	"testing"

	"clipshrink/internal/ffmpeg"
)

func TestComputeSampleWindow(t *testing.T) {
	s, d, err := ComputeSampleWindow(20.0)
	if err != nil || s != 9.0 || d != 2.0 {
		t.Fatalf("20s: got s=%v d=%v err=%v", s, d, err)
	}
	s, d, err = ComputeSampleWindow(3.0)
	if err != nil || s != 0.5 || d != 2.0 {
		t.Fatalf("3s: got s=%v d=%v err=%v", s, d, err)
	}
	s, d, err = ComputeSampleWindow(1.5)
	if err != nil || s != 0 || d != 1.5 {
		t.Fatalf("1.5s: got s=%v d=%v err=%v", s, d, err)
	}
	if _, _, err := ComputeSampleWindow(0); err == nil {
		t.Fatal("expected error for 0 duration")
	}
}

func TestComputeSampleWindows(t *testing.T) {
	short, err := ComputeSampleWindows(10.0)
	if err != nil || len(short) != 1 {
		t.Fatalf("expected 1 window for 10s clip, got %+v (err=%v)", short, err)
	}
	long, err := ComputeSampleWindows(1000.0)
	if err != nil || len(long) != 3 {
		t.Fatalf("expected 3 windows for 1000s clip, got %+v (err=%v)", long, err)
	}
	if long[0].StartSec != 199.0 || long[1].StartSec != 499.0 || long[2].StartSec != 799.0 {
		t.Fatalf("unexpected 3-point starts: %+v", long)
	}
}

func TestExtrapolate(t *testing.T) {
	info := &ffmpeg.MediaInfo{
		DurationSec:  60.0,
		AudioStreams: 1,
		AudioBitrate: 160000,
	}
	// Sample is 1,000,000 bytes for 2s -> 30,000,000 video bytes + 1,200,000 audio bytes
	res := Extrapolate("clip.mp4", 100_000_000, info, 1_000_000, 2.0)
	if res.LikelyOptimal {
		t.Fatalf("expected not likely optimal, got %+v", res)
	}
	if res.EstimatedSavePct < 60.0 || res.EstimatedSavePct > 75.0 {
		t.Fatalf("unexpected savings pct: %+v", res)
	}

	// If original is already 32MB, savings < 10% -> LikelyOptimal
	resOpt := Extrapolate("clip.mp4", 32_000_000, info, 1_000_000, 2.0)
	if !resOpt.LikelyOptimal {
		t.Fatalf("expected likely optimal, got %+v", resOpt)
	}
}
