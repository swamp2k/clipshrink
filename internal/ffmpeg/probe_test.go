package ffmpeg

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func buildMockBinary(t *testing.T, dir, name, code string) string {
	t.Helper()
	src := filepath.Join(dir, name+".go")
	if err := os.WriteFile(src, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	outName := name
	if runtime.GOOS == "windows" {
		outName += ".exe"
	}
	outPath := filepath.Join(dir, outName)
	cmd := exec.Command("go", "build", "-o", outPath, src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build mock %s: %v\n%s", name, err, string(out))
	}
	return outPath
}

func TestParseProgress(t *testing.T) {
	input := "frame=10\nout_time_us=5000000\nspeed=2.5x\nprogress=continue\nout_time_us=10000000\nspeed=3.0x\nprogress=end\n"
	var updates []ProgressUpdate
	err := ParseProgress(strings.NewReader(input), 10.0, func(u ProgressUpdate) {
		updates = append(updates, u)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(updates) != 2 {
		t.Fatalf("expected 2 updates, got %d", len(updates))
	}
	if updates[0].Percent != 50.0 || updates[0].Done {
		t.Fatalf("unexpected first update: %+v", updates[0])
	}
	if updates[1].Percent != 100.0 || !updates[1].Done {
		t.Fatalf("unexpected second update: %+v", updates[1])
	}
}

func TestProbeFileAndDetectHardware(t *testing.T) {
	dir := t.TempDir()

	mockFFprobe := buildMockBinary(t, dir, "mock_ffprobe", `package main
import "fmt"
func main() {
	fmt.Print(`+"`"+`{
		"format": {
			"filename": "clip.mp4",
			"format_name": "mov,mp4,m4a,3gp,3g2,mj2",
			"duration": "12.500",
			"size": "10485760",
			"bit_rate": "6710886",
			"tags": {"COPYRIGHT": "clipshrink:v1:balanced"}
		},
		"streams": [
			{"codec_type": "video", "codec_name": "h264", "width": 1920, "height": 1080, "pix_fmt": "yuv420p", "avg_frame_rate": "60/1", "bit_rate": "6000000"},
			{"codec_type": "audio", "codec_name": "aac", "bit_rate": "192000"},
			{"codec_type": "audio", "codec_name": "aac", "bit_rate": "128000"},
			{"codec_type": "subtitle", "codec_name": "mov_text"}
		]
	}`+"`"+`)
}`)

	info, err := ProbeFile(context.Background(), mockFFprobe, "clip.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if info.VideoCodec != "h264" || info.Width != 1920 || info.FPS != 60 || info.AudioStreams != 2 || info.AudioBitrate != 320000 || info.SubtitleStreams != 1 || !info.IsProcessed() {
		t.Fatalf("unexpected MediaInfo: %+v", info)
	}
	if info.VideoStreams != 1 || info.StreamCount != 4 || len(info.VideoTracks) != 1 || len(info.AudioTracks) != 2 || len(info.SubtitleTracks) != 1 {
		t.Fatalf("unexpected track slices: %+v", info)
	}

	// Test MKV BPS fallback and handler_name filtering
	mockMKV := buildMockBinary(t, dir, "mock_ffprobe_mkv", `package main
import "fmt"
func main() {
	fmt.Print(`+"`"+`{
		"format": {"format_name": "matroska,webm", "format_long_name": "Matroska / WebM", "duration": "30.0", "size": "2048", "bit_rate": "546"},
		"streams": [
			{"index": 0, "codec_type": "video", "codec_name": "h264", "codec_long_name": "H.264 / AVC", "profile": "High", "level": 41, "width": 2560, "height": 1440, "pix_fmt": "yuv420p", "avg_frame_rate": "60/1", "tags": {"BPS": "12000000", "handler_name": "VideoHandler"}},
			{"index": 1, "codec_type": "audio", "codec_name": "aac", "channels": 2, "channel_layout": "stereo", "sample_rate": "48000", "tags": {"BPS-eng": "192000", "title": "Game Audio", "language": "eng"}},
			{"index": 2, "codec_type": "audio", "codec_name": "opus", "channels": 1, "sample_rate": "48000", "tags": {"handler_name": "Discord Mic"}}
		]
	}`+"`"+`)
}`)
	mkvInfo, err := ProbeFile(context.Background(), mockMKV, "clip.mkv")
	if err != nil {
		t.Fatal(err)
	}
	if mkvInfo.VideoBitrate != 12000000 || mkvInfo.VideoTracks[0].Title != "" || mkvInfo.VideoTracks[0].Profile != "High" {
		t.Fatalf("unexpected MKV video track: %+v", mkvInfo.VideoTracks[0])
	}
	if mkvInfo.AudioTracks[0].Title != "Game Audio" || mkvInfo.AudioTracks[0].Bitrate != 192000 || mkvInfo.AudioTracks[1].Title != "Discord Mic" {
		t.Fatalf("unexpected MKV audio tracks: %+v", mkvInfo.AudioTracks)
	}

	// Mock ffmpeg where hevc_nvenc fails and hevc_qsv succeeds
	mockFFmpeg := buildMockBinary(t, dir, "mock_ffmpeg", `package main
import (
	"fmt"
	"os"
	"strings"
)
func main() {
	args := strings.Join(os.Args[1:], " ")
	if strings.Contains(args, "-version") {
		fmt.Println("ffmpeg version 7.0-mock")
		return
	}
	if strings.Contains(args, "hevc_nvenc") {
		os.Exit(1)
	}
	if strings.Contains(args, "hevc_qsv") {
		os.Exit(0)
	}
	os.Exit(1)
}`)

	res := DetectHardware(context.Background(), Paths{FFmpeg: mockFFmpeg, FFprobe: mockFFprobe}, "auto")
	if !res.Ready || res.Encoder != "hevc_qsv" || !res.HardwareAccel || res.StatusLabel != "HW Acceleration: Active" {
		t.Fatalf("unexpected ProbeResult: %+v", res)
	}
}
