package gui

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"fyne.io/systray"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"clipshrink/internal/cache"
	"clipshrink/internal/ffmpeg"
	"clipshrink/internal/ndjson"
	"clipshrink/internal/scanner"
)

// FileItem represents a single row in the desktop file table.
type FileItem struct {
	Path               string  `json:"path"`
	Name               string  `json:"name"`
	OutputPath         string  `json:"outputPath,omitempty"`
	SizeBytes          int64   `json:"sizeBytes"`
	SizeText           string  `json:"sizeText"`
	Codec              string  `json:"codec"`
	Status             string  `json:"status"` // queued, estimated, running, completed, skipped, error
	SkipReason         string  `json:"skipReason,omitempty"`
	Error              string  `json:"error,omitempty"`
	EstimatedNewBytes  int64   `json:"estimatedNewBytes,omitempty"`
	EstimatedSavePct   float64 `json:"estimatedSavePct,omitempty"`
	NewSizeBytes       int64   `json:"newSizeBytes,omitempty"`
	BytesSaved         int64   `json:"bytesSaved,omitempty"`
	SavingsPercent     float64 `json:"savingsPercent,omitempty"`
	ProgressPercent    float64 `json:"progressPercent,omitempty"`
	Speed              string  `json:"speed,omitempty"`
	CanPreview         bool    `json:"canPreview,omitempty"`
}

// EngineStatus describes the probed encoder readiness.
type EngineStatus struct {
	Ready         bool   `json:"ready"`
	HardwareAccel bool   `json:"hardwareAccel"`
	StatusLabel   string `json:"statusLabel"`
	Error         string `json:"error,omitempty"`
}

// StatsPayload holds the lifetime space-saved badge state.
type StatsPayload struct {
	BytesSaved int64  `json:"bytesSaved"`
	FilesDone  int64  `json:"filesDone"`
	BadgeText  string `json:"badgeText"`
}

// InitialState is returned to the frontend on load.
type InitialState struct {
	Engine    EngineStatus `json:"engine"`
	Stats     StatsPayload `json:"stats"`
	Files     []FileItem   `json:"files"`
	Running   bool         `json:"running"`
	Preset    string       `json:"preset"`
	Overwrite bool         `json:"overwrite"`
}

// ScanDefaultResult reports the result of "Scan my game clips".
type ScanDefaultResult struct {
	DirsChecked []string   `json:"dirsChecked"`
	AddedCount  int        `json:"addedCount"`
	Files       []FileItem `json:"files"`
}

// App is the Wails-bound controller for ClipShrink.
type App struct {
	ctx      context.Context
	mu       sync.Mutex
	quitting bool

	cliPath     string
	ffmpegPath  string
	ffprobePath string

	engine    EngineStatus
	files     []FileItem
	running   bool
	activeOp  string // "estimate" or "run"
	preset    string
	overwrite bool
	activeKill func()
	activeFile string

	preview *PreviewService
}

// NewApp creates a new App controller.
func NewApp() *App {
	return &App{
		preset:  "balanced",
		preview: NewPreviewService(),
		engine: EngineStatus{
			StatusLabel: "Preparing video engine...",
		},
	}
}

// PreviewHandler returns the HTTP handler for serving 3-second comparison previews.
func (a *App) PreviewHandler() http.Handler {
	return a.preview
}

// Startup is called by Wails when the app starts.
func (a *App) Startup(ctx context.Context) {
	a.ctx = ctx
	go a.probeEngine()
}

// BeforeClose hides the window to the system tray unless Quit was requested.
func (a *App) BeforeClose(ctx context.Context) (prevent bool) {
	a.mu.Lock()
	q := a.quitting
	a.mu.Unlock()
	if q {
		return false
	}
	wailsRuntime.WindowHide(ctx)
	return true
}

// Shutdown cleans up temporary preview files on exit.
func (a *App) Shutdown(ctx context.Context) {
	a.preview.Cleanup()
}

// ShowWindow restores and focuses the main window from the system tray.
func (a *App) ShowWindow() {
	if a.ctx == nil {
		return
	}
	wailsRuntime.WindowUnminimise(a.ctx)
	wailsRuntime.WindowShow(a.ctx)
	wailsRuntime.EventsEmit(a.ctx, "stats:updated", a.RefreshStats())
}

// HideToTray hides the window to the system tray.
func (a *App) HideToTray() {
	if a.ctx == nil {
		return
	}
	wailsRuntime.WindowHide(a.ctx)
}

// RequestQuit aborts any active run, cleans up, and exits the application.
func (a *App) RequestQuit() {
	_ = a.Stop()
	a.mu.Lock()
	a.quitting = true
	a.mu.Unlock()
	systray.Quit()
	if a.ctx != nil {
		wailsRuntime.Quit(a.ctx)
	}
}

// GetInitialState returns the current engine, stats, and queue state to the frontend.
func (a *App) GetInitialState() InitialState {
	a.mu.Lock()
	filesCopy := make([]FileItem, len(a.files))
	copy(filesCopy, a.files)
	eng := a.engine
	running := a.running
	preset := a.preset
	overwrite := a.overwrite
	a.mu.Unlock()

	return InitialState{
		Engine:    eng,
		Stats:     a.RefreshStats(),
		Files:     filesCopy,
		Running:   running,
		Preset:    preset,
		Overwrite: overwrite,
	}
}

// RefreshStats reloads lifetime savings from the shared cache.Store.
func (a *App) RefreshStats() StatsPayload {
	store, err := cache.Open("")
	if err != nil {
		return StatsPayload{BadgeText: FormatSpaceSavedBadge(0)}
	}
	saved, done := store.LifetimeStats()
	return StatsPayload{
		BytesSaved: saved,
		FilesDone:  done,
		BadgeText:  FormatSpaceSavedBadge(saved),
	}
}

func (a *App) probeEngine() {
	cliPath, err := locateCLI()
	if err != nil {
		a.setEngineStatus(EngineStatus{
			Ready:       false,
			StatusLabel: "Engine not found",
			Error:       err.Error(),
		})
		return
	}

	a.mu.Lock()
	a.cliPath = cliPath
	a.mu.Unlock()

	cmd := exec.Command(cliPath, "probe", "--json")
	if runtime.GOOS == "windows" {
		setHideWindow(cmd)
	}
	out, err := cmd.Output()
	if len(out) == 0 && err != nil {
		a.setEngineStatus(EngineStatus{
			Ready:       false,
			StatusLabel: "Engine unavailable",
			Error:       "Unable to start video engine",
		})
		return
	}

	var ev ndjson.Event
	if jerr := json.Unmarshal([]byte(strings.TrimSpace(string(out))), &ev); jerr != nil {
		a.setEngineStatus(EngineStatus{
			Ready:       false,
			StatusLabel: "Engine unavailable",
			Error:       "Invalid engine response",
		})
		return
	}

	ready := ev.Ready != nil && *ev.Ready
	hw := ev.HardwareAccel != nil && *ev.HardwareAccel
	label := "Ready — Software Mode"
	if !ready {
		label = "Video engine unavailable"
	} else if hw {
		label = "Ready — Hardware Acceleration Enabled"
	}

	a.mu.Lock()
	a.ffmpegPath = ev.FFmpegPath
	a.ffprobePath = ev.FFprobePath
	a.mu.Unlock()

	a.setEngineStatus(EngineStatus{
		Ready:         ready,
		HardwareAccel: hw,
		StatusLabel:   label,
		Error:         ev.Error,
	})
}

func (a *App) setEngineStatus(st EngineStatus) {
	a.mu.Lock()
	a.engine = st
	a.mu.Unlock()
	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "engine:status", st)
	}
}

// PickFiles opens a native multi-file picker and adds selected clips.
func (a *App) PickFiles() ([]FileItem, error) {
	paths, err := wailsRuntime.OpenMultipleFilesDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Select Video Clips",
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "Video Files (*.mp4, *.mkv, *.mov, *.m4v)", Pattern: "*.mp4;*.mkv;*.mov;*.m4v"},
		},
	})
	if err != nil || len(paths) == 0 {
		return a.currentFiles(), err
	}
	return a.AddPaths(paths)
}

// PickFolder opens a native folder picker and scans it for clips.
func (a *App) PickFolder() ([]FileItem, error) {
	dir, err := wailsRuntime.OpenDirectoryDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Select Folder of Game Clips",
	})
	if err != nil || dir == "" {
		return a.currentFiles(), err
	}
	return a.AddPaths([]string{dir})
}

// ScanDefaultGameClips discovers standard Medal/ShadowPlay/ReLive/OBS folders and scans them.
func (a *App) ScanDefaultGameClips() (ScanDefaultResult, error) {
	dirs := DefaultGameClipDirs()
	if len(dirs) == 0 {
		return ScanDefaultResult{DirsChecked: dirs, Files: a.currentFiles()}, nil
	}
	before := len(a.currentFiles())
	files, err := a.AddPaths(dirs)
	return ScanDefaultResult{
		DirsChecked: dirs,
		AddedCount:  len(files) - before,
		Files:       files,
	}, err
}

// AddPaths scans the given files/folders via clipshrink-cli scan and appends new items.
func (a *App) AddPaths(paths []string) ([]FileItem, error) {
	if len(paths) == 0 {
		return a.currentFiles(), nil
	}
	a.mu.Lock()
	cliPath := a.cliPath
	preset := a.preset
	overwrite := a.overwrite
	a.mu.Unlock()

	if cliPath == "" {
		var err error
		cliPath, err = locateCLI()
		if err != nil {
			return a.currentFiles(), err
		}
	}

	args := append([]string{"scan"}, paths...)
	args = append(args, "--preset", preset, "--json")
	if overwrite {
		args = append(args, "--overwrite")
	}
	if a.ffprobePath != "" {
		args = append(args, "--ffprobe", a.ffprobePath)
	}

	cmd := exec.Command(cliPath, args...)
	if runtime.GOOS == "windows" {
		setHideWindow(cmd)
	}
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return a.currentFiles(), fmt.Errorf("scan failed: %w", err)
	}

	var scanned []FileItem
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	sc.Buffer(make([]byte, 64*1024), 2*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev ndjson.Event
		if json.Unmarshal([]byte(line), &ev) != nil || ev.Type != "scan_file" {
			continue
		}
		codec := strings.ToUpper(ev.VideoCodec)
		if codec == "" {
			codec = "—"
		}
		scanned = append(scanned, FileItem{
			Path:         ev.Path,
			Name:         filepath.Base(ev.Path),
			OutputPath:   ev.OutputPath,
			SizeBytes:    ev.SizeBytes,
			SizeText:     FormatBytes(ev.SizeBytes),
			NewSizeBytes: ev.NewSizeBytes,
			Codec:        codec,
			Status:       ev.Status,
			SkipReason:   ev.SkipReason,
			Error:        ev.Error,
			CanPreview:   ev.SkipReason == "already_in_compressed" && ev.OutputPath != "" && ev.OutputPath != ev.Path,
		})
	}

	a.mu.Lock()
	existing := make(map[string]struct{}, len(a.files))
	for _, f := range a.files {
		existing[strings.ToLower(f.Path)] = struct{}{}
	}
	for _, s := range scanned {
		key := strings.ToLower(s.Path)
		if _, ok := existing[key]; !ok {
			existing[key] = struct{}{}
			a.files = append(a.files, s)
		}
	}
	filesCopy := make([]FileItem, len(a.files))
	copy(filesCopy, a.files)
	a.mu.Unlock()

	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "files:updated", filesCopy)
	}
	return filesCopy, nil
}

// SetOverwrite updates the overwrite setting and re-evaluates files skipped
// solely because a compressed copy already exists in Compressed/.
func (a *App) SetOverwrite(overwrite bool) []FileItem {
	a.mu.Lock()
	a.overwrite = overwrite
	for i := range a.files {
		if overwrite {
			if a.files[i].Status == "skipped" && a.files[i].SkipReason == "already_in_compressed" {
				a.files[i].Status = "queued"
				a.files[i].SkipReason = ""
			}
		} else {
			if (a.files[i].Status == "queued" || a.files[i].Status == "estimated") && a.files[i].OutputPath != "" && a.files[i].OutputPath != a.files[i].Path {
				a.files[i].Status = "skipped"
				a.files[i].SkipReason = "already_in_compressed"
			}
		}
	}
	filesCopy := make([]FileItem, len(a.files))
	copy(filesCopy, a.files)
	a.mu.Unlock()

	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "files:updated", filesCopy)
	}
	return filesCopy
}

// ClearFiles clears the file table when no operation is active.
func (a *App) ClearFiles() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.running {
		return fmt.Errorf("cannot clear while an operation is running")
	}
	a.files = nil
	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "files:updated", []FileItem{})
	}
	return nil
}

// RemoveFiles removes the specified paths from the file table when no operation is active.
func (a *App) RemoveFiles(paths []string) ([]FileItem, error) {
	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		return a.currentFiles(), fmt.Errorf("cannot remove files while an operation is running")
	}
	toRemove := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		key := p
		if runtime.GOOS == "windows" {
			key = strings.ToLower(p)
		}
		toRemove[key] = struct{}{}
	}
	filtered := make([]FileItem, 0, len(a.files))
	for _, f := range a.files {
		key := f.Path
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if _, rm := toRemove[key]; !rm {
			filtered = append(filtered, f)
		}
	}
	a.files = filtered
	filesCopy := make([]FileItem, len(a.files))
	copy(filesCopy, a.files)
	a.mu.Unlock()

	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "files:updated", filesCopy)
	}
	return filesCopy, nil
}

// PlayFile opens the video in the user's default media player.
func (a *App) PlayFile(filePath string) error {
	if _, err := os.Stat(filePath); err != nil {
		return fmt.Errorf("file not found")
	}
	return openPathInDefaultApp(filePath)
}

// OpenFileLocation reveals the file in the OS file manager.
func (a *App) OpenFileLocation(filePath string) error {
	if _, err := os.Stat(filePath); err != nil {
		return fmt.Errorf("file not found")
	}
	return revealInFileManager(filePath)
}

// CopyText copies text to the system clipboard.
func (a *App) CopyText(text string) error {
	if a.ctx == nil {
		return fmt.Errorf("clipboard unavailable")
	}
	return wailsRuntime.ClipboardSetText(a.ctx, text)
}

// MediaDetails holds formatted metadata for the Media Info overlay.
type MediaDetails struct {
	FileName         string   `json:"fileName"`
	FullPath         string   `json:"fullPath"`
	SizeText         string   `json:"sizeText"`
	FormatName       string   `json:"formatName"`
	DurationText     string   `json:"durationText"`
	TotalBitrateText string   `json:"totalBitrateText"`
	VideoCodec       string   `json:"videoCodec"`
	Resolution       string   `json:"resolution"`
	FPS              string   `json:"fps"`
	VideoBitrateText string   `json:"videoBitrateText"`
	PixFmt           string   `json:"pixFmt"`
	ColorSpace       string   `json:"colorSpace"`
	ColorRange       string   `json:"colorRange"`
	AudioTracks      []string `json:"audioTracks"`
	SubtitleTracks   []string `json:"subtitleTracks"`
	ClipShrinkTag    string   `json:"clipShrinkTag,omitempty"`
}

// GetMediaInfo inspects filePath with ffprobe and returns formatted MediaDetails.
func (a *App) GetMediaInfo(filePath string) (MediaDetails, error) {
	a.mu.Lock()
	fp := a.ffprobePath
	a.mu.Unlock()

	if fp == "" {
		var err error
		fp, err = ffmpeg.LocateFFprobe("")
		if err != nil {
			return MediaDetails{}, err
		}
	}

	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	info, err := ffmpeg.ProbeFile(ctx, fp, filePath)
	if err != nil {
		return MediaDetails{}, err
	}

	sizeBytes := info.SizeBytes
	if st, serr := os.Stat(filePath); serr == nil {
		sizeBytes = st.Size()
	}

	res := "—"
	if info.Width > 0 && info.Height > 0 {
		res = fmt.Sprintf("%dx%d", info.Width, info.Height)
	}
	fps := "—"
	if info.FPS > 0 {
		fps = fmt.Sprintf("%.2f fps", info.FPS)
	}

	audioList := make([]string, 0, len(info.AudioTracks))
	for i, t := range info.AudioTracks {
		parts := []string{fmt.Sprintf("Track %d: %s", i+1, strings.ToUpper(t.Codec))}
		if t.ChannelLayout != "" {
			parts = append(parts, t.ChannelLayout)
		} else if t.Channels > 0 {
			parts = append(parts, fmt.Sprintf("%dch", t.Channels))
		}
		if t.SampleRate != "" {
			parts = append(parts, t.SampleRate+" Hz")
		}
		if t.Bitrate > 0 {
			parts = append(parts, formatBitrate(t.Bitrate))
		}
		if t.Language != "" && t.Language != "und" {
			parts = append(parts, t.Language)
		}
		audioList = append(audioList, strings.Join(parts, " • "))
	}

	subList := make([]string, 0, len(info.SubtitleTracks))
	for i, s := range info.SubtitleTracks {
		lbl := fmt.Sprintf("Track %d: %s", i+1, strings.ToUpper(s.Codec))
		if s.Language != "" && s.Language != "und" {
			lbl += " • " + s.Language
		}
		subList = append(subList, lbl)
	}

	return MediaDetails{
		FileName:         filepath.Base(filePath),
		FullPath:         filePath,
		SizeText:         FormatBytes(sizeBytes),
		FormatName:       info.FormatName,
		DurationText:     formatDuration(info.DurationSec),
		TotalBitrateText: formatBitrate(info.Bitrate),
		VideoCodec:       strings.ToUpper(info.VideoCodec),
		Resolution:       res,
		FPS:              fps,
		VideoBitrateText: formatBitrate(info.VideoBitrate),
		PixFmt:           nonEmptyOrDash(info.PixFmt),
		ColorSpace:       nonEmptyOrDash(info.ColorSpace),
		ColorRange:       nonEmptyOrDash(info.ColorRange),
		AudioTracks:      audioList,
		SubtitleTracks:   subList,
		ClipShrinkTag:    info.ClipShrinkTag,
	}, nil
}

func formatDuration(sec float64) string {
	if sec <= 0 {
		return "—"
	}
	total := int(sec + 0.5)
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

func formatBitrate(bps int64) string {
	if bps <= 0 {
		return "—"
	}
	if bps >= 1_000_000 {
		return fmt.Sprintf("%.2f Mbps", float64(bps)/1_000_000.0)
	}
	return fmt.Sprintf("%.0f kbps", float64(bps)/1_000.0)
}

func nonEmptyOrDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

// Estimate runs clipshrink-cli estimate on queued/estimated files.
func (a *App) Estimate(preset string, overwrite bool) error {
	return a.startOperation("estimate", preset, overwrite)
}

// Run runs clipshrink-cli run on queued/estimated files.
func (a *App) Run(preset string, overwrite bool) error {
	return a.startOperation("run", preset, overwrite)
}

func (a *App) startOperation(op, preset string, overwrite bool) error {
	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		return fmt.Errorf("an operation is already running")
	}
	if preset != "" {
		a.preset = preset
	}
	a.overwrite = overwrite

	var targetPaths []string
	for _, f := range a.files {
		if f.Status == "queued" || f.Status == "estimated" {
			targetPaths = append(targetPaths, f.Path)
		}
	}
	if len(targetPaths) == 0 {
		a.mu.Unlock()
		return fmt.Errorf("no queued files to process")
	}
	cliPath := a.cliPath
	a.running = true
	a.activeOp = op
	a.mu.Unlock()

	if cliPath == "" {
		var err error
		cliPath, err = locateCLI()
		if err != nil {
			a.finishOperation()
			return err
		}
	}

	args := append([]string{op}, targetPaths...)
	args = append(args, "--preset", preset, "--json")
	if overwrite && op == "run" {
		args = append(args, "--overwrite")
	}
	if a.ffmpegPath != "" {
		args = append(args, "--ffmpeg", a.ffmpegPath)
	}
	if a.ffprobePath != "" {
		args = append(args, "--ffprobe", a.ffprobePath)
	}

	cmd := exec.Command(cliPath, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		a.finishOperation()
		return err
	}
	killFn, err := StartProcess(cmd)
	if err != nil {
		a.finishOperation()
		return err
	}

	a.mu.Lock()
	a.activeKill = killFn
	a.mu.Unlock()

	go func() {
		defer a.finishOperation()
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64*1024), 2*1024*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			var ev ndjson.Event
			if json.Unmarshal([]byte(line), &ev) != nil {
				continue
			}
			a.applyEvent(ev)
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, "cli:event", ev)
			}
		}
		_ = cmd.Wait()
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "stats:updated", a.RefreshStats())
		}
	}()

	return nil
}

// Stop aborts the active estimate/run, cleans up .clipshrink.tmp, and leaves the interrupted file queued.
func (a *App) Stop() error {
	a.mu.Lock()
	kill := a.activeKill
	activeFile := a.activeFile
	running := a.running
	a.mu.Unlock()

	if !running {
		return nil
	}
	if kill != nil {
		kill()
	}

	if activeFile != "" {
		_, _ = scanner.SweepTempFiles([]string{activeFile})
	}

	a.mu.Lock()
	for i := range a.files {
		if a.files[i].Status == "running" {
			a.files[i].Status = "queued"
			a.files[i].ProgressPercent = 0
			a.files[i].Speed = ""
		}
	}
	filesCopy := make([]FileItem, len(a.files))
	copy(filesCopy, a.files)
	a.running = false
	a.activeOp = ""
	a.activeKill = nil
	a.activeFile = ""
	a.mu.Unlock()

	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "run:stopped", filesCopy)
	}
	return nil
}

// GeneratePreview creates a 3-second before/after comparison for a completed non-overwritten file.
func (a *App) GeneratePreview(filePath string) (PreviewResponse, error) {
	a.mu.Lock()
	var item *FileItem
	for i := range a.files {
		if a.files[i].Path == filePath {
			cp := a.files[i]
			item = &cp
			break
		}
	}
	ff := a.ffmpegPath
	fp := a.ffprobePath
	a.mu.Unlock()

	if item == nil {
		return PreviewResponse{}, fmt.Errorf("file not found in list")
	}
	if !item.CanPreview || item.OutputPath == "" {
		return PreviewResponse{}, fmt.Errorf("preview is only available when original and compressed files both exist")
	}
	if ff == "" || fp == "" {
		paths, err := ffmpeg.Locate("", "")
		if err != nil {
			return PreviewResponse{}, err
		}
		ff, fp = paths.FFmpeg, paths.FFprobe
	}
	return a.preview.Generate(a.ctx, ff, fp, item.Path, item.OutputPath)
}

func (a *App) applyEvent(ev ndjson.Event) {
	a.mu.Lock()
	defer a.mu.Unlock()

	idx := -1
	if ev.Path != "" {
		for i := range a.files {
			if a.files[i].Path == ev.Path {
				idx = i
				break
			}
		}
	}

	switch ev.Type {
	case "estimate_result":
		if idx >= 0 {
			a.files[idx].Status = "estimated"
			a.files[idx].EstimatedNewBytes = ev.EstimatedNewBytes
			a.files[idx].EstimatedSavePct = ev.EstimatedSavePct
		}
	case "file_start":
		a.activeFile = ev.Path
		if idx >= 0 {
			a.files[idx].Status = "running"
			a.files[idx].ProgressPercent = 0
			a.files[idx].Speed = ""
		}
	case "file_progress":
		if idx >= 0 {
			a.files[idx].Status = "running"
			a.files[idx].ProgressPercent = ev.Percent
			a.files[idx].Speed = ev.Speed
		}
	case "file_complete":
		a.activeFile = ""
		if idx >= 0 {
			a.files[idx].Status = "completed"
			a.files[idx].OutputPath = ev.OutputPath
			a.files[idx].NewSizeBytes = ev.NewSizeBytes
			a.files[idx].BytesSaved = ev.BytesSaved
			a.files[idx].SavingsPercent = ev.SavingsPercent
			a.files[idx].ProgressPercent = 100
			a.files[idx].CanPreview = ev.OutputPath != "" && ev.OutputPath != ev.Path
		}
	case "file_skipped":
		a.activeFile = ""
		if idx >= 0 {
			a.files[idx].Status = "skipped"
			a.files[idx].SkipReason = ev.SkipReason
		}
	case "file_error":
		a.activeFile = ""
		if idx >= 0 {
			a.files[idx].Status = "error"
			a.files[idx].Error = ev.Error
		}
	}
}

func (a *App) finishOperation() {
	a.mu.Lock()
	a.running = false
	a.activeOp = ""
	a.activeKill = nil
	a.activeFile = ""
	a.mu.Unlock()
}

func (a *App) currentFiles() []FileItem {
	a.mu.Lock()
	defer a.mu.Unlock()
	cp := make([]FileItem, len(a.files))
	copy(cp, a.files)
	return cp
}

func locateCLI() (string, error) {
	binName := "clipshrink-cli"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	if exe, err := os.Executable(); err == nil {
		cand := filepath.Join(filepath.Dir(exe), binName)
		if st, serr := os.Stat(cand); serr == nil && !st.IsDir() {
			return cand, nil
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		cand := filepath.Join(cwd, binName)
		if st, serr := os.Stat(cand); serr == nil && !st.IsDir() {
			return cand, nil
		}
	}
	if p, err := exec.LookPath(binName); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("%s not found", binName)
}
