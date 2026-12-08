package presets

import (
	"reflect"
	"strings"
	"testing"
)

func TestParsePreset(t *testing.T) {
	cases := []struct {
		in      string
		want    Preset
		wantErr bool
	}{
		{"", Balanced, false},
		{"balanced", Balanced, false},
		{"LOW", Low, false},
		{"High", High, false},
		{"ultra", "", true},
	}
	for _, tc := range cases {
		got, err := Parse(tc.in)
		if (err != nil) != tc.wantErr {
			t.Fatalf("Parse(%q) err=%v, wantErr=%v", tc.in, err, tc.wantErr)
		}
		if got != tc.want {
			t.Fatalf("Parse(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestVideoArgsAllEncodersAndPresets(t *testing.T) {
	encoders := []string{"hevc_nvenc", "hevc_qsv", "hevc_amf", "hevc_vaapi", "libx265"}
	presetList := []Preset{Low, Balanced, High}

	for _, enc := range encoders {
		for _, p := range presetList {
			inArgs, outArgs, err := VideoArgs(enc, "/dev/dri/renderD128", p, "yuv420p")
			if err != nil {
				t.Fatalf("VideoArgs(%s, %s) unexpected err: %v", enc, p, err)
			}
			if enc == "hevc_vaapi" {
				if !reflect.DeepEqual(inArgs, []string{"-vaapi_device", "/dev/dri/renderD128"}) {
					t.Fatalf("vaapi inputArgs = %v", inArgs)
				}
			} else if len(inArgs) != 0 {
				t.Fatalf("%s should have no inputArgs, got %v", enc, inArgs)
			}
			joined := strings.Join(outArgs, " ")
			if !strings.Contains(joined, enc) {
				t.Fatalf("outputArgs for %s missing encoder name: %v", enc, outArgs)
			}
		}
	}

	// Verify 10-bit pixel format handling
	_, nvenc10, _ := VideoArgs("hevc_nvenc", "", Balanced, "yuv420p10le")
	if !strings.Contains(strings.Join(nvenc10, " "), "p010le") {
		t.Fatalf("expected p010le for 10-bit nvenc, got %v", nvenc10)
	}
	_, x26510, _ := VideoArgs("libx265", "", Balanced, "yuv420p10le")
	if !strings.Contains(strings.Join(x26510, " "), "yuv420p10le") {
		t.Fatalf("expected yuv420p10le for 10-bit libx265, got %v", x26510)
	}

	// Verify calibrated NVENC CQ values
	for preset, wantCQ := range map[Preset]string{Low: "-cq 25", Balanced: "-cq 30", High: "-cq 35"} {
		_, args, _ := VideoArgs("hevc_nvenc", "", preset, "yuv420p")
		if !strings.Contains(strings.Join(args, " "), wantCQ) {
			t.Fatalf("expected %s for nvenc %s, got %v", wantCQ, preset, args)
		}
	}
}

func TestContainerArgs(t *testing.T) {
	muxer, extra, err := ContainerArgs(".mp4")
	if err != nil || muxer != "mp4" || !strings.Contains(strings.Join(extra, " "), "hvc1") || !strings.Contains(strings.Join(extra, " "), "+faststart") {
		t.Fatalf("unexpected mp4 container args: muxer=%s extra=%v err=%v", muxer, extra, err)
	}
	muxer, extra, err = ContainerArgs(".mkv")
	if err != nil || muxer != "matroska" || len(extra) != 0 {
		t.Fatalf("unexpected mkv container args: muxer=%s extra=%v err=%v", muxer, extra, err)
	}
}
