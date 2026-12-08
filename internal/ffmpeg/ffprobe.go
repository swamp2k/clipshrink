package ffmpeg

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// AudioTrackInfo holds metadata for an individual audio stream.
type AudioTrackInfo struct {
	Codec         string
	Channels      int
	ChannelLayout string
	SampleRate    string
	Bitrate       int64
	Language      string
}

// SubtitleTrackInfo holds metadata for an individual subtitle stream.
type SubtitleTrackInfo struct {
	Codec    string
	Language string
}

// MediaInfo holds normalized metadata extracted from ffprobe.
type MediaInfo struct {
	Path            string
	SizeBytes       int64
	DurationSec     float64
	Bitrate         int64
	FormatName      string
	VideoCodec      string
	Width           int
	Height          int
	FPS             float64
	PixFmt          string
	ColorSpace      string
	ColorPrimaries  string
	ColorTransfer   string
	ColorRange      string
	VideoBitrate    int64
	AudioStreams    int
	AudioBitrate    int64
	SubtitleStreams int
	AudioTracks     []AudioTrackInfo
	SubtitleTracks  []SubtitleTrackInfo
	ClipShrinkTag   string
}

// IsProcessed reports whether the file carries a ClipShrink copyright tag.
func (m *MediaInfo) IsProcessed() bool {
	return m != nil && m.ClipShrinkTag != ""
}

type ffprobeOutput struct {
	Format  ffprobeFormat   `json:"format"`
	Streams []ffprobeStream `json:"streams"`
}

type ffprobeFormat struct {
	Filename   string            `json:"filename"`
	FormatName string            `json:"format_name"`
	Duration   string            `json:"duration"`
	Size       string            `json:"size"`
	BitRate    string            `json:"bit_rate"`
	Tags       map[string]string `json:"tags"`
}

type ffprobeStream struct {
	CodecType      string            `json:"codec_type"`
	CodecName      string            `json:"codec_name"`
	Width          int               `json:"width"`
	Height         int               `json:"height"`
	PixFmt         string            `json:"pix_fmt"`
	ColorSpace     string            `json:"color_space"`
	ColorPrimaries string            `json:"color_primaries"`
	ColorTransfer  string            `json:"color_transfer"`
	ColorRange     string            `json:"color_range"`
	AvgFrameRate   string            `json:"avg_frame_rate"`
	RFrameRate     string            `json:"r_frame_rate"`
	BitRate        string            `json:"bit_rate"`
	Channels       int               `json:"channels"`
	ChannelLayout  string            `json:"channel_layout"`
	SampleRate     string            `json:"sample_rate"`
	Tags           map[string]string `json:"tags"`
}

// ProbeFile runs ffprobe on filePath and returns normalized MediaInfo.
func ProbeFile(ctx context.Context, ffprobePath, filePath string) (*MediaInfo, error) {
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(
		cctx,
		ffprobePath,
		"-v", "error",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		filePath,
	)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ffprobe failed: %w", err)
	}

	var parsed ffprobeOutput
	if err := json.Unmarshal(out, &parsed); err != nil {
		return nil, fmt.Errorf("invalid ffprobe json: %w", err)
	}

	info := &MediaInfo{
		Path:       filePath,
		FormatName: parsed.Format.FormatName,
	}
	if v, err := strconv.ParseInt(parsed.Format.Size, 10, 64); err == nil {
		info.SizeBytes = v
	}
	if v, err := strconv.ParseFloat(parsed.Format.Duration, 64); err == nil {
		info.DurationSec = v
	}
	if v, err := strconv.ParseInt(parsed.Format.BitRate, 10, 64); err == nil {
		info.Bitrate = v
	}

	for k, v := range parsed.Format.Tags {
		if strings.EqualFold(k, "copyright") && strings.HasPrefix(strings.ToLower(strings.TrimSpace(v)), "clipshrink:") {
			info.ClipShrinkTag = strings.TrimSpace(v)
			break
		}
	}

	hasVideo := false
	for _, s := range parsed.Streams {
		switch s.CodecType {
		case "video":
			if !hasVideo {
				hasVideo = true
				info.VideoCodec = s.CodecName
				info.Width = s.Width
				info.Height = s.Height
				info.PixFmt = s.PixFmt
				info.ColorSpace = s.ColorSpace
				info.ColorPrimaries = s.ColorPrimaries
				info.ColorTransfer = s.ColorTransfer
				info.ColorRange = s.ColorRange
				info.FPS = parseFPS(s.AvgFrameRate)
				if info.FPS <= 0 {
					info.FPS = parseFPS(s.RFrameRate)
				}
				if v, err := strconv.ParseInt(s.BitRate, 10, 64); err == nil {
					info.VideoBitrate = v
				}
			}
		case "audio":
			info.AudioStreams++
			var abps int64
			if v, err := strconv.ParseInt(s.BitRate, 10, 64); err == nil {
				abps = v
				info.AudioBitrate += v
			}
			info.AudioTracks = append(info.AudioTracks, AudioTrackInfo{
				Codec:         s.CodecName,
				Channels:      s.Channels,
				ChannelLayout: s.ChannelLayout,
				SampleRate:    s.SampleRate,
				Bitrate:       abps,
				Language:      s.Tags["language"],
			})
		case "subtitle":
			info.SubtitleStreams++
			info.SubtitleTracks = append(info.SubtitleTracks, SubtitleTrackInfo{
				Codec:    s.CodecName,
				Language: s.Tags["language"],
			})
		}
	}

	if !hasVideo {
		return nil, fmt.Errorf("no video stream found")
	}

	return info, nil
}

func parseFPS(rate string) float64 {
	rate = strings.TrimSpace(rate)
	if rate == "" || rate == "0/0" {
		return 0
	}
	if parts := strings.Split(rate, "/"); len(parts) == 2 {
		num, err1 := strconv.ParseFloat(parts[0], 64)
		den, err2 := strconv.ParseFloat(parts[1], 64)
		if err1 == nil && err2 == nil && den > 0 {
			return num / den
		}
		return 0
	}
	v, err := strconv.ParseFloat(rate, 64)
	if err != nil {
		return 0
	}
	return v
}
