package estimator

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"clipshrink/internal/ffmpeg"
	"clipshrink/internal/presets"
	"clipshrink/internal/priority"
	"clipshrink/internal/scanner"
)

// Options configures snippet-based size estimation.
type Options struct {
	FFmpegPath  string
	FFprobePath string
	Encoder     string
	VAAPIDevice string
	Preset      presets.Preset
	LowPriority bool
}

// Result holds the extrapolated size estimate for a single clip.
type Result struct {
	Path               string  `json:"path"`
	OriginalSizeBytes  int64   `json:"original_size_bytes"`
	EstimatedNewBytes  int64   `json:"estimated_new_bytes"`
	EstimatedSaveBytes int64   `json:"estimated_save_bytes"`
	EstimatedSavePct   float64 `json:"estimated_save_pct"`
	LikelyOptimal      bool    `json:"likely_optimal"`
}

// SampleWindow defines a start offset and duration for a single estimation snippet.
type SampleWindow struct {
	StartSec float64
	DurSec   float64
}

// ComputeSampleWindow returns the mid-clip start offset and duration for a 2-second sample.
func ComputeSampleWindow(durationSec float64) (startSec, sampleDur float64, err error) {
	if durationSec <= 0 {
		return 0, 0, fmt.Errorf("invalid media duration")
	}
	if durationSec >= 4.0 {
		return (durationSec / 2.0) - 1.0, 2.0, nil
	}
	if durationSec > 2.0 {
		return (durationSec - 2.0) / 2.0, 2.0, nil
	}
	return 0, durationSec, nil
}

// ComputeSampleWindows returns 3 windows (20%, 50%, 80%) for clips >= 20s, or 1 window for shorter clips.
func ComputeSampleWindows(durationSec float64) ([]SampleWindow, error) {
	if durationSec <= 0 {
		return nil, fmt.Errorf("invalid media duration")
	}
	if durationSec < 20.0 {
		s, d, err := ComputeSampleWindow(durationSec)
		if err != nil {
			return nil, err
		}
		return []SampleWindow{{StartSec: s, DurSec: d}}, nil
	}
	windows := make([]SampleWindow, 0, 3)
	for _, pct := range []float64{0.20, 0.50, 0.80} {
		start := pct*durationSec - 1.0
		if start < 0 {
			start = 0
		}
		if start > durationSec-2.0 {
			start = durationSec - 2.0
		}
		windows = append(windows, SampleWindow{StartSec: start, DurSec: 2.0})
	}
	return windows, nil
}

// EstimateFile encodes 2-second sample(s) and extrapolates the final compressed size.
func EstimateFile(ctx context.Context, opts Options, item scanner.ScannedFile) (Result, error) {
	if item.Info == nil {
		return Result{}, fmt.Errorf("missing media info")
	}
	windows, err := ComputeSampleWindows(item.Info.DurationSec)
	if err != nil {
		return Result{}, err
	}

	inputArgs, outputArgs, err := presets.VideoArgs(opts.Encoder, opts.VAAPIDevice, opts.Preset, item.Info.PixFmt)
	if err != nil {
		return Result{}, err
	}

	muxer, extraArgs, err := presets.ContainerArgs(filepath.Ext(item.Path))
	if err != nil {
		muxer = "matroska"
		extraArgs = nil
	}

	var totalSampleBytes int64
	var totalSampleDur float64

	for i, w := range windows {
		tmpSample := filepath.Join(os.TempDir(), fmt.Sprintf("clipshrink-est-%d-%d.tmp", time.Now().UnixNano(), i))
		args := []string{"-hide_banner", "-loglevel", "error", "-y"}
		args = append(args, inputArgs...)
		args = append(args,
			"-ss", strconv.FormatFloat(w.StartSec, 'f', 3, 64),
			"-t", strconv.FormatFloat(w.DurSec, 'f', 3, 64),
			"-i", item.Path,
			"-map", "0:v:0",
			"-an", "-sn", "-dn",
			"-fps_mode", "passthrough",
		)
		args = append(args, outputArgs...)
		args = append(args, extraArgs...)
		args = append(args, "-f", muxer, tmpSample)

		cmd := exec.CommandContext(ctx, opts.FFmpegPath, args...)
		cmd.SysProcAttr = priority.ChildSysProcAttr(opts.LowPriority)
		runErr := cmd.Run()
		if runErr != nil {
			_ = os.Remove(tmpSample)
			return Result{}, fmt.Errorf("sample encode failed: %w", runErr)
		}

		st, statErr := os.Stat(tmpSample)
		if statErr != nil || st.Size() <= 0 {
			_ = os.Remove(tmpSample)
			return Result{}, fmt.Errorf("sample output missing or empty")
		}

		actualDur := w.DurSec
		if opts.FFprobePath != "" {
			if sampleInfo, perr := ffmpeg.ProbeFile(ctx, opts.FFprobePath, tmpSample); perr == nil && sampleInfo.DurationSec > 0.1 {
				actualDur = sampleInfo.DurationSec
			}
		}
		_ = os.Remove(tmpSample)

		totalSampleBytes += st.Size()
		totalSampleDur += actualDur
	}

	return Extrapolate(item.Path, item.SizeBytes, item.Info, totalSampleBytes, totalSampleDur), nil
}

// Extrapolate computes the estimated final size from a measured video sample.
func Extrapolate(path string, origSizeBytes int64, info *ffmpeg.MediaInfo, sampleBytes int64, actualSampleDur float64) Result {
	estVideoBytes := (float64(sampleBytes) / actualSampleDur) * info.DurationSec

	var audioBps int64
	heuristicAudio := false
	if info.AudioBitrate > 0 {
		audioBps = info.AudioBitrate
	} else if info.AudioStreams > 0 && info.Bitrate > info.VideoBitrate && info.VideoBitrate > 0 {
		audioBps = info.Bitrate - info.VideoBitrate
	} else if info.AudioStreams > 0 {
		audioBps = int64(info.AudioStreams) * 160000
		heuristicAudio = true
	}

	estAudioBytes := (float64(audioBps) / 8.0) * info.DurationSec
	if heuristicAudio && origSizeBytes > 0 && estAudioBytes > 0.5*float64(origSizeBytes) {
		estAudioBytes = 0.5 * float64(origSizeBytes)
	}

	estTotalBytes := int64((estVideoBytes + estAudioBytes) * 1.005)
	estSaveBytes := origSizeBytes - estTotalBytes
	var estSavePct float64
	if origSizeBytes > 0 {
		estSavePct = (float64(estSaveBytes) / float64(origSizeBytes)) * 100.0
	}

	return Result{
		Path:               path,
		OriginalSizeBytes:  origSizeBytes,
		EstimatedNewBytes:  estTotalBytes,
		EstimatedSaveBytes: estSaveBytes,
		EstimatedSavePct:   estSavePct,
		LikelyOptimal:      estSavePct < 10.0,
	}
}
