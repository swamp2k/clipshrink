package ndjson

import (
	"encoding/json"
	"io"
	"sync"
	"time"

	"clipshrink/internal/ffmpeg"
)

// Writer writes newline-delimited JSON (NDJSON) events in a thread-safe manner.
type Writer struct {
	mu  sync.Mutex
	out io.Writer
}

// NewWriter creates a new NDJSON Writer.
func NewWriter(out io.Writer) *Writer {
	return &Writer{out: out}
}

// Event represents any NDJSON event emitted by clipshrink-cli.
type Event struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`

	// Probe fields
	Ready         *bool  `json:"ready,omitempty"`
	Encoder       string `json:"encoder,omitempty"`
	HardwareAccel *bool  `json:"hardware_accel,omitempty"`
	StatusLabel   string `json:"status_label,omitempty"`
	FFmpegPath    string `json:"ffmpeg_path,omitempty"`
	FFprobePath   string `json:"ffprobe_path,omitempty"`
	FFmpegVersion string `json:"ffmpeg_version,omitempty"`

	// Sweep fields
	RemovedCount *int     `json:"removed_count,omitempty"`
	RemovedFiles []string `json:"removed_files,omitempty"`

	// File identity & media info
	Path              string            `json:"path,omitempty"`
	OutputPath        string            `json:"output_path,omitempty"`
	PlannedOutputPath string            `json:"planned_output_path,omitempty"`
	Status            string            `json:"status,omitempty"`
	SkipReason        string            `json:"skip_reason,omitempty"`
	SizeBytes         int64             `json:"size_bytes,omitempty"`
	DurationSec       float64           `json:"duration_sec,omitempty"`
	VideoCodec        string            `json:"video_codec,omitempty"`
	Width             int               `json:"width,omitempty"`
	Height            int               `json:"height,omitempty"`
	FPS               float64           `json:"fps,omitempty"`
	AudioStreams      int               `json:"audio_streams,omitempty"`
	SubtitleStreams   int               `json:"subtitle_streams,omitempty"`
	Media             *ffmpeg.MediaInfo `json:"media,omitempty"`
	Before            *ffmpeg.MediaInfo `json:"before,omitempty"`
	After             *ffmpeg.MediaInfo `json:"after,omitempty"`
	EncodeDurationMs  int64             `json:"encode_duration_ms,omitempty"`
	WouldSkipOptimal  *bool             `json:"would_skip_optimal,omitempty"`
	VerificationPassed *bool            `json:"verification_passed,omitempty"`
	VerificationNotes []string          `json:"verification_notes,omitempty"`

	// Estimate fields
	Preset             string  `json:"preset,omitempty"`
	EstimatedNewBytes  int64   `json:"estimated_new_bytes,omitempty"`
	EstimatedSaveBytes int64   `json:"estimated_save_bytes,omitempty"`
	EstimatedSavePct   float64 `json:"estimated_save_pct,omitempty"`
	LikelyOptimal      *bool   `json:"likely_optimal,omitempty"`

	// Progress fields
	Percent float64 `json:"percent,omitempty"`
	Speed   string  `json:"speed,omitempty"`

	// Completion / summary fields
	OriginalSizeBytes  int64   `json:"original_size_bytes,omitempty"`
	NewSizeBytes       int64   `json:"new_size_bytes,omitempty"`
	BytesSaved         int64   `json:"bytes_saved,omitempty"`
	SavingsPercent     float64 `json:"savings_percent,omitempty"`
	TotalFiles         int     `json:"total_files,omitempty"`
	QueuedFiles        int     `json:"queued_files,omitempty"`
	CompletedFiles     int     `json:"completed_files,omitempty"`
	SkippedFiles       int     `json:"skipped_files,omitempty"`
	ErrorFiles         int     `json:"error_files,omitempty"`
	LifetimeBytesSaved int64   `json:"lifetime_bytes_saved,omitempty"`
	LifetimeFilesDone  int64   `json:"lifetime_files_done,omitempty"`

	// Error / message
	Error   string `json:"error,omitempty"`
	Message string `json:"message,omitempty"`
}

// Emit writes an Event as a single JSON line.
func (w *Writer) Emit(ev Event) error {
	if ev.Timestamp == "" {
		ev.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}
	data, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	_, err = w.out.Write(append(data, '\n'))
	return err
}
