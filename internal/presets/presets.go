package presets

import (
	"fmt"
	"strings"
)

// Preset represents one of the three user-facing compression presets.
type Preset string

const (
	Low      Preset = "low"
	Balanced Preset = "balanced"
	High     Preset = "high"
)

// Parse validates and normalizes a preset string.
func Parse(s string) (Preset, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "balanced":
		return Balanced, nil
	case "low":
		return Low, nil
	case "high":
		return High, nil
	default:
		return "", fmt.Errorf("invalid preset %q (must be low, balanced, or high)", s)
	}
}

// VideoArgs returns input-level args (before -i) and output-level video args for the given encoder and preset.
func VideoArgs(encoder, vaapiDevice string, preset Preset, srcPixFmt string) (inputArgs []string, outputArgs []string, err error) {
	is10Bit := strings.Contains(srcPixFmt, "10") || strings.Contains(strings.ToLower(srcPixFmt), "p010")

	switch encoder {
	case "hevc_nvenc":
		pixFmt := "yuv420p"
		if is10Bit {
			pixFmt = "p010le"
		}
		switch preset {
		case Low:
			outputArgs = []string{"-c:v", "hevc_nvenc", "-preset", "p6", "-rc", "vbr", "-cq", "25", "-b:v", "0", "-pix_fmt", pixFmt}
		case Balanced:
			outputArgs = []string{"-c:v", "hevc_nvenc", "-preset", "p5", "-rc", "vbr", "-cq", "30", "-b:v", "0", "-pix_fmt", pixFmt}
		case High:
			outputArgs = []string{"-c:v", "hevc_nvenc", "-preset", "p4", "-rc", "vbr", "-cq", "35", "-b:v", "0", "-pix_fmt", pixFmt}
		}
		return nil, outputArgs, nil

	case "hevc_qsv":
		pixFmt := "nv12"
		if is10Bit {
			pixFmt = "p010le"
		}
		switch preset {
		case Low:
			outputArgs = []string{"-c:v", "hevc_qsv", "-preset", "slow", "-global_quality", "24", "-pix_fmt", pixFmt}
		case Balanced:
			outputArgs = []string{"-c:v", "hevc_qsv", "-preset", "medium", "-global_quality", "29", "-pix_fmt", pixFmt}
		case High:
			outputArgs = []string{"-c:v", "hevc_qsv", "-preset", "medium", "-global_quality", "34", "-pix_fmt", pixFmt}
		}
		return nil, outputArgs, nil

	case "hevc_amf":
		switch preset {
		case Low:
			outputArgs = []string{"-c:v", "hevc_amf", "-quality", "quality", "-rc", "cqp", "-qp_i", "24", "-qp_p", "26", "-pix_fmt", "nv12"}
		case Balanced:
			outputArgs = []string{"-c:v", "hevc_amf", "-quality", "balanced", "-rc", "cqp", "-qp_i", "29", "-qp_p", "31", "-pix_fmt", "nv12"}
		case High:
			outputArgs = []string{"-c:v", "hevc_amf", "-quality", "balanced", "-rc", "cqp", "-qp_i", "34", "-qp_p", "36", "-pix_fmt", "nv12"}
		}
		return nil, outputArgs, nil

	case "hevc_vaapi":
		if vaapiDevice == "" {
			vaapiDevice = "/dev/dri/renderD128"
		}
		inputArgs = []string{"-vaapi_device", vaapiDevice}
		vf := "format=nv12,hwupload"
		if is10Bit {
			vf = "format=p010,hwupload"
		}
		switch preset {
		case Low:
			outputArgs = []string{"-vf", vf, "-c:v", "hevc_vaapi", "-rc_mode", "CQP", "-qp", "24"}
		case Balanced:
			outputArgs = []string{"-vf", vf, "-c:v", "hevc_vaapi", "-rc_mode", "CQP", "-qp", "29"}
		case High:
			outputArgs = []string{"-vf", vf, "-c:v", "hevc_vaapi", "-rc_mode", "CQP", "-qp", "34"}
		}
		return inputArgs, outputArgs, nil

	case "libx265":
		pixFmt := "yuv420p"
		if is10Bit {
			pixFmt = "yuv420p10le"
		}
		switch preset {
		case Low:
			outputArgs = []string{"-c:v", "libx265", "-preset", "slow", "-crf", "22", "-pix_fmt", pixFmt, "-x265-params", "log-level=error"}
		case Balanced:
			outputArgs = []string{"-c:v", "libx265", "-preset", "medium", "-crf", "27", "-pix_fmt", pixFmt, "-x265-params", "log-level=error"}
		case High:
			outputArgs = []string{"-c:v", "libx265", "-preset", "medium", "-crf", "32", "-pix_fmt", pixFmt, "-x265-params", "log-level=error"}
		}
		return nil, outputArgs, nil

	default:
		return nil, nil, fmt.Errorf("unsupported encoder %q", encoder)
	}
}

// ContainerArgs returns the explicit FFmpeg muxer name and container-specific flags.
func ContainerArgs(ext string) (muxer string, extraArgs []string, err error) {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".mp4", ".m4v":
		return "mp4", []string{"-tag:v", "hvc1", "-movflags", "+faststart"}, nil
	case ".mov":
		return "mov", []string{"-tag:v", "hvc1", "-movflags", "+faststart"}, nil
	case ".mkv":
		return "matroska", nil, nil
	default:
		return "", nil, fmt.Errorf("unsupported container extension %q", ext)
	}
}
