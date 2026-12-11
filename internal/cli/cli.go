package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"clipshrink/internal/cache"
	"clipshrink/internal/estimator"
	"clipshrink/internal/ffmpeg"
	"clipshrink/internal/ndjson"
	"clipshrink/internal/presets"
	"clipshrink/internal/priority"
	"clipshrink/internal/scanner"
	"clipshrink/internal/transcoder"
)

// Version is the CLI version string.
const Version = "0.2.1"

// Run executes the clipshrink-cli command with the given arguments.
// Returns an exit code (0 = success, 1 = error, 130 = cancelled).
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 1
	}

	sub := args[0]
	rest := args[1:]

	switch sub {
	case "version", "--version", "-v":
		fmt.Fprintf(stdout, "clipshrink-cli %s\n", Version)
		return 0
	case "help", "--help", "-h":
		printUsage(stdout)
		return 0
	case "probe":
		return runProbe(ctx, rest, stdout, stderr)
	case "scan":
		return runScan(ctx, rest, stdout, stderr)
	case "estimate":
		return runEstimate(ctx, rest, stdout, stderr)
	case "run":
		return runEncode(ctx, rest, stdout, stderr)
	case "test-convert":
		return runTestConvert(ctx, rest, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", sub)
		printUsage(stderr)
		return 1
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: clipshrink-cli <command> [options] [paths...]")
	fmt.Fprintln(w, "Commands: probe, scan, estimate, run, test-convert, version")
}

// parseInterspersedArgs parses flags even when positional arguments appear before or between flags.
func parseInterspersedArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	var flagArgs []string
	var posArgs []string

	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			posArgs = append(posArgs, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flagArgs = append(flagArgs, a)
			name := strings.TrimLeft(a, "-")
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				continue
			}
			if f := fs.Lookup(name); f != nil {
				if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
					continue
				}
				if i+1 < len(args) {
					i++
					flagArgs = append(flagArgs, args[i])
				}
			}
		} else {
			posArgs = append(posArgs, a)
		}
	}

	if err := fs.Parse(flagArgs); err != nil {
		return nil, err
	}
	posArgs = append(posArgs, fs.Args()...)
	return posArgs, nil
}

func runProbe(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("probe", flag.ContinueOnError)
	fs.SetOutput(stderr)
	jsonOut := fs.Bool("json", false, "Emit NDJSON output")
	ffmpegFlag := fs.String("ffmpeg", "", "Path to ffmpeg binary")
	ffprobeFlag := fs.String("ffprobe", "", "Path to ffprobe binary")
	encoderFlag := fs.String("encoder", "auto", "Force encoder (auto, hevc_nvenc, hevc_qsv, hevc_amf, hevc_vaapi, libx265)")

	if _, err := parseInterspersedArgs(fs, args); err != nil {
		return 1
	}

	w := ndjson.NewWriter(stdout)
	paths, err := ffmpeg.Locate(*ffmpegFlag, *ffprobeFlag)
	if err != nil {
		ready := false
		if *jsonOut {
			_ = w.Emit(ndjson.Event{
				Type:        "probe",
				Ready:       &ready,
				StatusLabel: "Unavailable",
				Error:       err.Error(),
			})
		} else {
			fmt.Fprintf(stderr, "probe failed: %v\n", err)
		}
		return 1
	}

	res := ffmpeg.DetectHardware(ctx, paths, *encoderFlag)
	if *jsonOut {
		_ = w.Emit(ndjson.Event{
			Type:          "probe",
			Ready:         &res.Ready,
			Encoder:       res.Encoder,
			HardwareAccel: &res.HardwareAccel,
			StatusLabel:   res.StatusLabel,
			FFmpegPath:    res.FFmpegPath,
			FFprobePath:   res.FFprobePath,
			FFmpegVersion: res.FFmpegVersion,
			Error:         res.Error,
		})
	} else {
		fmt.Fprintf(stdout, "%s (encoder=%s, ready=%v)\n", res.StatusLabel, res.Encoder, res.Ready)
	}
	if !res.Ready {
		return 1
	}
	return 0
}

func runScan(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	jsonOut := fs.Bool("json", false, "Emit NDJSON output")
	presetFlag := fs.String("preset", "balanced", "Compression preset (low, balanced, high)")
	overwrite := fs.Bool("overwrite", false, "Overwrite mode")
	noSweep := fs.Bool("no-sweep", false, "Skip sweeping orphaned temporary files")
	ffprobeFlag := fs.String("ffprobe", "", "Path to ffprobe binary")
	cacheDir := fs.String("cache-dir", "", "Override cache directory")

	posArgs, err := parseInterspersedArgs(fs, args)
	if err != nil {
		return 1
	}
	if len(posArgs) == 0 {
		fmt.Fprintln(stderr, "scan requires at least one path")
		return 1
	}
	preset, err := presets.Parse(*presetFlag)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	fpPath, err := ffmpeg.LocateFFprobe(*ffprobeFlag)
	if err != nil {
		fmt.Fprintf(stderr, "ffprobe error: %v\n", err)
		return 1
	}

	store, _ := cache.Open(*cacheDir)
	w := ndjson.NewWriter(stdout)

	if !*noSweep {
		removed, _ := scanner.SweepTempFiles(posArgs)
		if *jsonOut && len(removed) > 0 {
			cnt := len(removed)
			_ = w.Emit(ndjson.Event{Type: "sweep", RemovedCount: &cnt, RemovedFiles: removed})
		}
	}

	items, err := scanner.Scan(ctx, posArgs, fpPath, store, string(preset), *overwrite)
	if err != nil && errors.Is(err, context.Canceled) {
		if *jsonOut {
			_ = w.Emit(ndjson.Event{Type: "cancelled", Message: "scan cancelled"})
		}
		return 130
	}

	var queued, skipped, errCount int
	for _, it := range items {
		switch it.Status {
		case "queued":
			queued++
		case "skipped":
			skipped++
		case "error":
			errCount++
		}
		if *jsonOut {
			ev := ndjson.Event{
				Type:              "scan_file",
				Path:              it.Path,
				OutputPath:        it.OutputPath,
				PlannedOutputPath: scanner.PlannedOutputPath(it.Path, *overwrite),
				Status:            it.Status,
				SkipReason:        it.SkipReason,
				Error:             it.Error,
				SizeBytes:         it.SizeBytes,
				NewSizeBytes:      it.NewSizeBytes,
				Media:             it.Info,
			}
			if it.Info != nil {
				ev.DurationSec = it.Info.DurationSec
				ev.VideoCodec = it.Info.VideoCodec
				ev.Width = it.Info.Width
				ev.Height = it.Info.Height
				ev.FPS = it.Info.FPS
				ev.AudioStreams = it.Info.AudioStreams
				ev.SubtitleStreams = it.Info.SubtitleStreams
			}
			_ = w.Emit(ev)
		} else {
			fmt.Fprintf(stdout, "[%s] %s (%d bytes)\n", it.Status, it.Path, it.SizeBytes)
		}
	}

	if *jsonOut {
		_ = w.Emit(ndjson.Event{
			Type:         "scan_complete",
			TotalFiles:   len(items),
			QueuedFiles:  queued,
			SkippedFiles: skipped,
			ErrorFiles:   errCount,
		})
	}
	return 0
}

func runEstimate(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("estimate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	jsonOut := fs.Bool("json", false, "Emit NDJSON output")
	presetFlag := fs.String("preset", "balanced", "Compression preset (low, balanced, high)")
	overwrite := fs.Bool("overwrite", false, "Overwrite mode")
	ffmpegFlag := fs.String("ffmpeg", "", "Path to ffmpeg binary")
	ffprobeFlag := fs.String("ffprobe", "", "Path to ffprobe binary")
	encoderFlag := fs.String("encoder", "auto", "Force encoder")
	cacheDir := fs.String("cache-dir", "", "Override cache directory")

	posArgs, err := parseInterspersedArgs(fs, args)
	if err != nil {
		return 1
	}
	if len(posArgs) == 0 {
		fmt.Fprintln(stderr, "estimate requires at least one path")
		return 1
	}
	preset, err := presets.Parse(*presetFlag)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	paths, err := ffmpeg.Locate(*ffmpegFlag, *ffprobeFlag)
	if err != nil {
		fmt.Fprintf(stderr, "ffmpeg/ffprobe error: %v\n", err)
		return 1
	}

	w := ndjson.NewWriter(stdout)
	probeRes := ffmpeg.DetectHardware(ctx, paths, *encoderFlag)
	if !probeRes.Ready {
		fmt.Fprintf(stderr, "encoder probe failed: %s\n", probeRes.Error)
		return 1
	}

	store, _ := cache.Open(*cacheDir)
	_, _ = scanner.SweepTempFiles(posArgs)
	items, err := scanner.Scan(ctx, posArgs, paths.FFprobe, store, string(preset), *overwrite)
	if err != nil && errors.Is(err, context.Canceled) {
		if *jsonOut {
			_ = w.Emit(ndjson.Event{Type: "cancelled", Message: "estimate cancelled"})
		}
		return 130
	}

	opts := estimator.Options{
		FFmpegPath:  paths.FFmpeg,
		FFprobePath: paths.FFprobe,
		Encoder:     probeRes.Encoder,
		VAAPIDevice: probeRes.VAAPIDevice,
		Preset:      preset,
	}

	var estCount, skippedCount, errCount int
	var totalOrig, totalEst int64
	for _, it := range items {
		if ctx.Err() != nil {
			if *jsonOut {
				_ = w.Emit(ndjson.Event{Type: "cancelled", Message: "estimate cancelled"})
			}
			return 130
		}
		if it.Status != "queued" {
			skippedCount++
			continue
		}
		res, eerr := estimator.EstimateFile(ctx, opts, it)
		if eerr != nil {
			errCount++
			if *jsonOut {
				_ = w.Emit(ndjson.Event{Type: "file_error", Path: it.Path, Error: eerr.Error()})
			}
			continue
		}
		estCount++
		totalOrig += res.OriginalSizeBytes
		totalEst += res.EstimatedNewBytes
		if *jsonOut {
			lo := res.LikelyOptimal
			_ = w.Emit(ndjson.Event{
				Type:               "estimate_result",
				Path:               res.Path,
				Preset:             string(preset),
				OriginalSizeBytes:  res.OriginalSizeBytes,
				EstimatedNewBytes:  res.EstimatedNewBytes,
				EstimatedSaveBytes: res.EstimatedSaveBytes,
				EstimatedSavePct:   res.EstimatedSavePct,
				LikelyOptimal:      &lo,
			})
		} else {
			fmt.Fprintf(stdout, "%s: %d -> ~%d bytes (%.1f%% saved)\n", res.Path, res.OriginalSizeBytes, res.EstimatedNewBytes, res.EstimatedSavePct)
		}
	}

	if *jsonOut {
		_ = w.Emit(ndjson.Event{
			Type:               "estimate_complete",
			TotalFiles:         estCount,
			SkippedFiles:       skippedCount,
			ErrorFiles:         errCount,
			OriginalSizeBytes:  totalOrig,
			EstimatedNewBytes:  totalEst,
			EstimatedSaveBytes: totalOrig - totalEst,
		})
	}
	return 0
}

func runEncode(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	jsonOut := fs.Bool("json", false, "Emit NDJSON output")
	presetFlag := fs.String("preset", "balanced", "Compression preset (low, balanced, high)")
	overwrite := fs.Bool("overwrite", false, "Overwrite original files")
	lowPrio := fs.Bool("low-priority", false, "Run at low CPU and I/O priority")
	maxFiles := fs.Int("max-files", 0, "Maximum number of queued files to process (0 = unlimited)")
	ffmpegFlag := fs.String("ffmpeg", "", "Path to ffmpeg binary")
	ffprobeFlag := fs.String("ffprobe", "", "Path to ffprobe binary")
	encoderFlag := fs.String("encoder", "auto", "Force encoder")
	cacheDir := fs.String("cache-dir", "", "Override cache directory")

	posArgs, err := parseInterspersedArgs(fs, args)
	if err != nil {
		return 1
	}
	if len(posArgs) == 0 {
		fmt.Fprintln(stderr, "run requires at least one path")
		return 1
	}
	preset, err := presets.Parse(*presetFlag)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	if *lowPrio {
		_ = priority.ApplyLowPriority()
	}

	paths, err := ffmpeg.Locate(*ffmpegFlag, *ffprobeFlag)
	if err != nil {
		fmt.Fprintf(stderr, "ffmpeg/ffprobe error: %v\n", err)
		return 1
	}

	w := ndjson.NewWriter(stdout)
	probeRes := ffmpeg.DetectHardware(ctx, paths, *encoderFlag)
	if !probeRes.Ready {
		fmt.Fprintf(stderr, "encoder probe failed: %s\n", probeRes.Error)
		return 1
	}
	if *jsonOut {
		_ = w.Emit(ndjson.Event{
			Type:          "probe",
			Ready:         &probeRes.Ready,
			Encoder:       probeRes.Encoder,
			HardwareAccel: &probeRes.HardwareAccel,
			StatusLabel:   probeRes.StatusLabel,
		})
	}

	removed, _ := scanner.SweepTempFiles(posArgs)
	if *jsonOut && len(removed) > 0 {
		cnt := len(removed)
		_ = w.Emit(ndjson.Event{Type: "sweep", RemovedCount: &cnt, RemovedFiles: removed})
	}

	store, _ := cache.Open(*cacheDir)
	items, err := scanner.Scan(ctx, posArgs, paths.FFprobe, store, string(preset), *overwrite)
	if err != nil && errors.Is(err, context.Canceled) {
		if *jsonOut {
			_ = w.Emit(ndjson.Event{Type: "cancelled", Message: "run cancelled"})
		}
		return 130
	}

	tOpts := transcoder.Options{
		FFmpegPath:  paths.FFmpeg,
		FFprobePath: paths.FFprobe,
		Encoder:     probeRes.Encoder,
		VAAPIDevice: probeRes.VAAPIDevice,
		Preset:      preset,
		Overwrite:   *overwrite,
		LowPriority: *lowPrio,
		CacheStore:  store,
	}

	var completed, skipped, errCount int
	var totalSaved int64
	processedQueued := 0

	for _, it := range items {
		if ctx.Err() != nil {
			if *jsonOut {
				_ = w.Emit(ndjson.Event{Type: "cancelled", Message: "run cancelled"})
			}
			return 130
		}

		if it.Status == "skipped" {
			skipped++
			if *jsonOut {
				_ = w.Emit(ndjson.Event{
					Type:       "file_skipped",
					Path:       it.Path,
					SkipReason: it.SkipReason,
					SizeBytes:  it.SizeBytes,
				})
			}
			continue
		}
		if it.Status == "error" {
			errCount++
			if *jsonOut {
				_ = w.Emit(ndjson.Event{
					Type:  "file_error",
					Path:  it.Path,
					Error: it.Error,
				})
			}
			continue
		}

		if *maxFiles > 0 && processedQueued >= *maxFiles {
			break
		}
		processedQueued++

		if *jsonOut {
			_ = w.Emit(ndjson.Event{
				Type:      "file_start",
				Path:      it.Path,
				SizeBytes: it.SizeBytes,
				Preset:    string(preset),
			})
		}

		res := transcoder.TranscodeFile(ctx, tOpts, it, func(p transcoder.Progress) {
			if *jsonOut {
				_ = w.Emit(ndjson.Event{
					Type:    "file_progress",
					Path:    it.Path,
					Percent: p.Percent,
					Speed:   p.Speed,
				})
			}
		})

		if res.Cancelled {
			if *jsonOut {
				_ = w.Emit(ndjson.Event{Type: "cancelled", Path: it.Path, Message: "run cancelled"})
			}
			return 130
		}
		if res.Skipped {
			skipped++
			if *jsonOut {
				_ = w.Emit(ndjson.Event{
					Type:       "file_skipped",
					Path:       res.Path,
					SkipReason: res.SkipReason,
					SizeBytes:  res.OriginalSizeBytes,
				})
			}
			continue
		}
		if res.Error != "" {
			errCount++
			if *jsonOut {
				_ = w.Emit(ndjson.Event{
					Type:  "file_error",
					Path:  res.Path,
					Error: res.Error,
				})
			} else {
				fmt.Fprintf(stderr, "error %s: %s\n", res.Path, res.Error)
			}
			continue
		}

		completed++
		totalSaved += res.BytesSaved
		if *jsonOut {
			_ = w.Emit(ndjson.Event{
				Type:              "file_complete",
				Path:              res.Path,
				OutputPath:        res.OutputPath,
				OriginalSizeBytes: res.OriginalSizeBytes,
				NewSizeBytes:      res.NewSizeBytes,
				BytesSaved:        res.BytesSaved,
				SavingsPercent:    res.SavingsPercent,
			})
		} else {
			fmt.Fprintf(stdout, "completed %s -> %s (saved %d bytes, %.1f%%)\n", res.Path, res.OutputPath, res.BytesSaved, res.SavingsPercent)
		}
	}

	var lifeSaved, lifeFiles int64
	if store != nil {
		lifeSaved, lifeFiles = store.LifetimeStats()
	}

	if *jsonOut {
		_ = w.Emit(ndjson.Event{
			Type:               "run_complete",
			CompletedFiles:     completed,
			SkippedFiles:       skipped,
			ErrorFiles:         errCount,
			BytesSaved:         totalSaved,
			LifetimeBytesSaved: lifeSaved,
			LifetimeFilesDone:  lifeFiles,
		})
	}
	return 0
}

func runTestConvert(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("test-convert", flag.ContinueOnError)
	fs.SetOutput(stderr)
	jsonOut := fs.Bool("json", false, "Emit NDJSON output")
	presetFlag := fs.String("preset", "balanced", "Compression preset (low, balanced, high)")
	outputFlag := fs.String("output", "", "Optional explicit output path for the test-converted file")
	lowPrio := fs.Bool("low-priority", false, "Run at low CPU and I/O priority")
	ffmpegFlag := fs.String("ffmpeg", "", "Path to ffmpeg binary")
	ffprobeFlag := fs.String("ffprobe", "", "Path to ffprobe binary")
	encoderFlag := fs.String("encoder", "auto", "Force encoder")

	posArgs, err := parseInterspersedArgs(fs, args)
	if err != nil {
		return 1
	}
	if len(posArgs) != 1 {
		fmt.Fprintln(stderr, "test-convert requires exactly one file path")
		return 1
	}
	srcPath := posArgs[0]
	if scanner.IsTestOutputName(srcPath) {
		fmt.Fprintln(stderr, "cannot test-convert a temporary clipshrink test file")
		return 1
	}
	preset, err := presets.Parse(*presetFlag)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if *lowPrio {
		_ = priority.ApplyLowPriority()
	}

	paths, err := ffmpeg.Locate(*ffmpegFlag, *ffprobeFlag)
	if err != nil {
		fmt.Fprintf(stderr, "ffmpeg/ffprobe error: %v\n", err)
		return 1
	}

	w := ndjson.NewWriter(stdout)
	probeRes := ffmpeg.DetectHardware(ctx, paths, *encoderFlag)
	if !probeRes.Ready {
		fmt.Fprintf(stderr, "encoder probe failed: %s\n", probeRes.Error)
		return 1
	}
	if *jsonOut {
		_ = w.Emit(ndjson.Event{
			Type:          "probe",
			Ready:         &probeRes.Ready,
			Encoder:       probeRes.Encoder,
			HardwareAccel: &probeRes.HardwareAccel,
			StatusLabel:   probeRes.StatusLabel,
		})
		_ = w.Emit(ndjson.Event{
			Type:   "file_start",
			Path:   srcPath,
			Preset: string(preset),
		})
	}

	tOpts := transcoder.Options{
		FFmpegPath:  paths.FFmpeg,
		FFprobePath: paths.FFprobe,
		Encoder:     probeRes.Encoder,
		VAAPIDevice: probeRes.VAAPIDevice,
		Preset:      preset,
		LowPriority: *lowPrio,
	}

	res := transcoder.TestTranscodeFile(ctx, tOpts, srcPath, *outputFlag, func(p transcoder.Progress) {
		if *jsonOut {
			_ = w.Emit(ndjson.Event{
				Type:    "file_progress",
				Path:    srcPath,
				Percent: p.Percent,
				Speed:   p.Speed,
			})
		}
	})

	if res.Cancelled {
		if *jsonOut {
			_ = w.Emit(ndjson.Event{Type: "cancelled", Path: srcPath, Message: "test-convert cancelled"})
		}
		return 130
	}
	if res.Error != "" {
		if *jsonOut {
			_ = w.Emit(ndjson.Event{Type: "file_error", Path: srcPath, Error: res.Error})
		} else {
			fmt.Fprintf(stderr, "error %s: %s\n", srcPath, res.Error)
		}
		return 1
	}

	if *jsonOut {
		wouldSkip := res.WouldSkipOptimal
		verPassed := res.VerificationPassed
		hw := probeRes.HardwareAccel
		_ = w.Emit(ndjson.Event{
			Type:               "test_convert_complete",
			Path:               res.SourcePath,
			OutputPath:         res.OutputPath,
			Preset:             string(preset),
			Encoder:            probeRes.Encoder,
			HardwareAccel:      &hw,
			OriginalSizeBytes:  res.OriginalSizeBytes,
			NewSizeBytes:       res.NewSizeBytes,
			BytesSaved:         res.BytesSaved,
			SavingsPercent:     res.SavingsPercent,
			EncodeDurationMs:   res.EncodeDurationMs,
			WouldSkipOptimal:   &wouldSkip,
			VerificationPassed: &verPassed,
			VerificationNotes:  res.VerificationNotes,
			Before:             res.Before,
			After:              res.After,
		})
	} else {
		fmt.Fprintf(stdout, "test-converted %s -> %s (%d -> %d bytes, %.1f%% saved)\n",
			res.SourcePath, res.OutputPath, res.OriginalSizeBytes, res.NewSizeBytes, res.SavingsPercent)
	}
	return 0
}
