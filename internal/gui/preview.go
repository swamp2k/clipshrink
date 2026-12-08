package gui

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"clipshrink/internal/ffmpeg"
)

// PreviewResponse is returned to the frontend when a 3-second comparison preview is ready.
type PreviewResponse struct {
	Token            string  `json:"token"`
	BeforeURL        string  `json:"beforeUrl"`
	AfterURL         string  `json:"afterUrl"`
	OriginalSizeText string  `json:"originalSizeText"`
	NewSizeText      string  `json:"newSizeText"`
	SavingsPercent   float64 `json:"savingsPercent"`
}

type previewPair struct {
	beforePath string
	afterPath  string
}

// PreviewService generates and serves 3-second H.264 comparison clips for WebView playback.
type PreviewService struct {
	mu      sync.Mutex
	tempDir string
	pairs   map[string]previewPair
}

// NewPreviewService creates a PreviewService backed by a temporary directory.
func NewPreviewService() *PreviewService {
	dir, _ := os.MkdirTemp("", "clipshrink-preview-*")
	return &PreviewService{
		tempDir: dir,
		pairs:   make(map[string]previewPair),
	}
}

// Cleanup removes all generated preview files.
func (p *PreviewService) Cleanup() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tempDir != "" {
		_ = os.RemoveAll(p.tempDir)
	}
	p.pairs = make(map[string]previewPair)
}

// Generate creates two synchronized 3-second mid-clip H.264 proxy MP4s for originalPath and compressedPath.
func (p *PreviewService) Generate(ctx context.Context, ffmpegPath, ffprobePath, originalPath, compressedPath string) (PreviewResponse, error) {
	if originalPath == "" || compressedPath == "" || originalPath == compressedPath {
		return PreviewResponse{}, fmt.Errorf("before/after preview requires both original and compressed files")
	}
	origStat, err := os.Stat(originalPath)
	if err != nil {
		return PreviewResponse{}, fmt.Errorf("original file not found")
	}
	compStat, err := os.Stat(compressedPath)
	if err != nil {
		return PreviewResponse{}, fmt.Errorf("compressed file not found")
	}

	info, err := ffmpeg.ProbeFile(ctx, ffprobePath, originalPath)
	if err != nil {
		return PreviewResponse{}, fmt.Errorf("unable to inspect video")
	}

	startSec := 0.0
	durSec := 3.0
	if info.DurationSec > 0 && info.DurationSec < 3.0 {
		durSec = info.DurationSec
	} else if info.DurationSec >= 3.0 {
		startSec = (info.DurationSec / 2.0) - 1.5
		if startSec < 0 {
			startSec = 0
		}
	}

	token := randomToken()
	pairDir := filepath.Join(p.tempDir, token)
	if err := os.MkdirAll(pairDir, 0o755); err != nil {
		return PreviewResponse{}, err
	}

	beforeOut := filepath.Join(pairDir, "before.mp4")
	afterOut := filepath.Join(pairDir, "after.mp4")

	errCh := make(chan error, 2)
	go func() {
		errCh <- encodePreviewClip(ctx, ffmpegPath, originalPath, beforeOut, startSec, durSec)
	}()
	go func() {
		errCh <- encodePreviewClip(ctx, ffmpegPath, compressedPath, afterOut, startSec, durSec)
	}()

	for i := 0; i < 2; i++ {
		if e := <-errCh; e != nil {
			_ = os.RemoveAll(pairDir)
			return PreviewResponse{}, e
		}
	}

	p.mu.Lock()
	p.pairs[token] = previewPair{beforePath: beforeOut, afterPath: afterOut}
	p.mu.Unlock()

	var savingsPct float64
	if origStat.Size() > 0 {
		savingsPct = (float64(origStat.Size()-compStat.Size()) / float64(origStat.Size())) * 100.0
	}

	return PreviewResponse{
		Token:            token,
		BeforeURL:        fmt.Sprintf("/preview/%s/before.mp4", token),
		AfterURL:         fmt.Sprintf("/preview/%s/after.mp4", token),
		OriginalSizeText: FormatBytes(origStat.Size()),
		NewSizeText:      FormatBytes(compStat.Size()),
		SavingsPercent:   savingsPct,
	}, nil
}

// ServeHTTP serves `/preview/<token>/before.mp4` and `/preview/<token>/after.mp4`.
func (p *PreviewService) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.URL.Path, "/preview/") {
		http.NotFound(w, r)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/preview/")
	parts := strings.Split(rest, "/")
	if len(parts) != 2 {
		http.NotFound(w, r)
		return
	}
	token, file := parts[0], parts[1]

	p.mu.Lock()
	pair, ok := p.pairs[token]
	p.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}

	var target string
	switch file {
	case "before.mp4":
		target = pair.beforePath
	case "after.mp4":
		target = pair.afterPath
	default:
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "video/mp4")
	http.ServeFile(w, r, target)
}

func encodePreviewClip(ctx context.Context, ffmpegPath, srcPath, outPath string, startSec, durSec float64) error {
	args := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-ss", strconv.FormatFloat(startSec, 'f', 3, 64),
		"-t", strconv.FormatFloat(durSec, 'f', 3, 64),
		"-i", srcPath,
		"-map", "0:v:0",
		"-an", "-sn", "-dn",
		"-c:v", "libx264",
		"-preset", "ultrafast",
		"-crf", "15",
		"-pix_fmt", "yuv420p",
		"-movflags", "+faststart",
		outPath,
	}
	cmd := exec.CommandContext(ctx, ffmpegPath, args...)
	kill, err := StartProcess(cmd)
	if err != nil {
		return fmt.Errorf("preview encode failed: %w", err)
	}
	waitErr := cmd.Wait()
	if waitErr != nil {
		kill()
		return fmt.Errorf("preview encode failed: %w", waitErr)
	}
	return nil
}

func randomToken() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
