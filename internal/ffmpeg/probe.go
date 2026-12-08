package ffmpeg

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// ProbeResult describes the detected hardware/software HEVC encoder.
type ProbeResult struct {
	Ready         bool   `json:"ready"`
	Encoder       string `json:"encoder"`
	VAAPIDevice   string `json:"vaapi_device,omitempty"`
	HardwareAccel bool   `json:"hardware_accel"`
	StatusLabel   string `json:"status_label"`
	FFmpegPath    string `json:"ffmpeg_path"`
	FFprobePath   string `json:"ffprobe_path"`
	FFmpegVersion string `json:"ffmpeg_version,omitempty"`
	Error         string `json:"error,omitempty"`
}

// DetectHardware tests candidate HEVC encoders using a 1-second synthetic test encode.
func DetectHardware(ctx context.Context, paths Paths, forcedEncoder string) ProbeResult {
	res := ProbeResult{
		FFmpegPath:    paths.FFmpeg,
		FFprobePath:   paths.FFprobe,
		FFmpegVersion: Version(ctx, paths.FFmpeg),
	}

	candidates := candidateEncoders()
	if forcedEncoder != "" && forcedEncoder != "auto" {
		candidates = []string{forcedEncoder}
	}

	vaapiDev := findVAAPIDevice()
	var lastErr error

	for _, enc := range candidates {
		if enc == "hevc_vaapi" && vaapiDev == "" {
			continue
		}
		if err := testEncoder(ctx, paths.FFmpeg, enc, vaapiDev); err == nil {
			res.Ready = true
			res.Encoder = enc
			if enc == "hevc_vaapi" {
				res.VAAPIDevice = vaapiDev
			}
			res.HardwareAccel = enc != "libx265"
			if res.HardwareAccel {
				res.StatusLabel = "HW Acceleration: Active"
			} else {
				res.StatusLabel = "Software Mode"
			}
			return res
		} else {
			lastErr = err
		}
	}

	res.Ready = false
	res.StatusLabel = "Unavailable"
	if lastErr != nil {
		res.Error = fmt.Sprintf("no working HEVC encoder found (%v)", lastErr)
	} else {
		res.Error = "no working HEVC encoder found"
	}
	return res
}

func candidateEncoders() []string {
	if runtime.GOOS == "linux" {
		return []string{"hevc_nvenc", "hevc_qsv", "hevc_vaapi", "libx265"}
	}
	return []string{"hevc_nvenc", "hevc_qsv", "hevc_amf", "libx265"}
}

func findVAAPIDevice() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	matches, err := filepath.Glob("/dev/dri/renderD*")
	if err != nil || len(matches) == 0 {
		return ""
	}
	for _, m := range matches {
		if filepath.Base(m) == "renderD128" {
			return m
		}
	}
	return matches[0]
}

func testEncoder(ctx context.Context, ffmpegPath, encoder, vaapiDev string) error {
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var args []string
	switch encoder {
	case "hevc_nvenc":
		args = []string{
			"-hide_banner", "-loglevel", "error",
			"-f", "lavfi", "-i", "color=c=black:s=640x360:r=30:d=1",
			"-an", "-sn", "-dn",
			"-c:v", "hevc_nvenc", "-pix_fmt", "yuv420p",
			"-f", "null", "-",
		}
	case "hevc_qsv":
		args = []string{
			"-hide_banner", "-loglevel", "error",
			"-f", "lavfi", "-i", "color=c=black:s=640x360:r=30:d=1",
			"-an", "-sn", "-dn",
			"-c:v", "hevc_qsv", "-pix_fmt", "nv12",
			"-f", "null", "-",
		}
	case "hevc_amf":
		args = []string{
			"-hide_banner", "-loglevel", "error",
			"-f", "lavfi", "-i", "color=c=black:s=640x360:r=30:d=1",
			"-an", "-sn", "-dn",
			"-c:v", "hevc_amf", "-pix_fmt", "nv12",
			"-f", "null", "-",
		}
	case "hevc_vaapi":
		args = []string{
			"-hide_banner", "-loglevel", "error",
			"-vaapi_device", vaapiDev,
			"-f", "lavfi", "-i", "color=c=black:s=640x360:r=30:d=1",
			"-an", "-sn", "-dn",
			"-vf", "format=nv12,hwupload",
			"-c:v", "hevc_vaapi",
			"-f", "null", "-",
		}
	case "libx265":
		args = []string{
			"-hide_banner", "-loglevel", "error",
			"-f", "lavfi", "-i", "color=c=black:s=640x360:r=30:d=1",
			"-an", "-sn", "-dn",
			"-c:v", "libx265", "-pix_fmt", "yuv420p", "-preset", "ultrafast",
			"-f", "null", "-",
		}
	default:
		return fmt.Errorf("unsupported encoder %q", encoder)
	}

	cmd := exec.CommandContext(cctx, ffmpegPath, args...)
	if err := cmd.Run(); err != nil {
		return err
	}
	return nil
}
