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

// VideoTrackInfo holds metadata for an individual video stream.
type VideoTrackInfo struct {
	Index          int     `json:"index"`
	Codec          string  `json:"codec"`
	CodecLongName  string  `json:"codec_long_name,omitempty"`
	Profile        string  `json:"profile,omitempty"`
	Level          int     `json:"level,omitempty"`
	Width          int     `json:"width"`
	Height         int     `json:"height"`
	PixFmt         string  `json:"pix_fmt,omitempty"`
	FPS            float64 `json:"fps,omitempty"`
	AvgFrameRate   string  `json:"avg_frame_rate,omitempty"`
	RFrameRate     string  `json:"r_frame_rate,omitempty"`
	FieldOrder     string  `json:"field_order,omitempty"`
	ColorSpace     string  `json:"color_space,omitempty"`
	ColorPrimaries string  `json:"color_primaries,omitempty"`
	ColorTransfer  string  `json:"color_transfer,omitempty"`
	ColorRange     string  `json:"color_range,omitempty"`
	Bitrate        int64   `json:"bitrate,omitempty"`
	Language       string  `json:"language,omitempty"`
	Title          string  `json:"title,omitempty"`
}

// AudioTrackInfo holds metadata for an individual audio stream.
type AudioTrackInfo struct {
	Index         int    `json:"index"`
	Codec         string `json:"codec"`
	CodecLongName string `json:"codec_long_name,omitempty"`
	Profile       string `json:"profile,omitempty"`
	Channels      int    `json:"channels"`
	ChannelLayout string `json:"channel_layout,omitempty"`
	SampleRate    string `json:"sample_rate,omitempty"`
	Bitrate       int64  `json:"bitrate,omitempty"`
	Language      string `json:"language,omitempty"`
	Title         string `json:"title,omitempty"`
}

// SubtitleTrackInfo holds metadata for an individual subtitle stream.
type SubtitleTrackInfo struct {
	Index         int    `json:"index"`
	Codec         string `json:"codec"`
	CodecLongName string `json:"codec_long_name,omitempty"`
	Language      string `json:"language,omitempty"`
	Title         string `json:"title,omitempty"`
}

// MediaInfo holds normalized metadata extracted from ffprobe.
type MediaInfo struct {
	Path            string              `json:"path,omitempty"`
	SizeBytes       int64               `json:"size_bytes,omitempty"`
	DurationSec     float64             `json:"duration_sec,omitempty"`
	Bitrate         int64               `json:"bitrate,omitempty"`
	FormatName      string              `json:"format_name,omitempty"`
	FormatLongName  string              `json:"format_long_name,omitempty"`
	StreamCount     int                 `json:"stream_count"`
	VideoStreams    int                 `json:"video_streams"`
	VideoCodec      string              `json:"video_codec,omitempty"`
	Width           int                 `json:"width,omitempty"`
	Height          int                 `json:"height,omitempty"`
	FPS             float64             `json:"fps,omitempty"`
	PixFmt          string              `json:"pix_fmt,omitempty"`
	ColorSpace      string              `json:"color_space,omitempty"`
	ColorPrimaries  string              `json:"color_primaries,omitempty"`
	ColorTransfer   string              `json:"color_transfer,omitempty"`
	ColorRange      string              `json:"color_range,omitempty"`
	VideoBitrate    int64               `json:"video_bitrate,omitempty"`
	AudioStreams    int                 `json:"audio_streams"`
	AudioBitrate    int64               `json:"audio_bitrate,omitempty"`
	SubtitleStreams int                 `json:"subtitle_streams"`
	VideoTracks     []VideoTrackInfo    `json:"video_tracks,omitempty"`
	AudioTracks     []AudioTrackInfo    `json:"audio_tracks,omitempty"`
	SubtitleTracks  []SubtitleTrackInfo `json:"subtitle_tracks,omitempty"`
	ClipShrinkTag   string              `json:"clipshrink_tag,omitempty"`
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
	Filename       string            `json:"filename"`
	FormatName     string            `json:"format_name"`
	FormatLongName string            `json:"format_long_name"`
	Duration       string            `json:"duration"`
	Size           string            `json:"size"`
	BitRate        string            `json:"bit_rate"`
	Tags           map[string]string `json:"tags"`
}

type ffprobeStream struct {
	Index          int               `json:"index"`
	CodecType      string            `json:"codec_type"`
	CodecName      string            `json:"codec_name"`
	CodecLongName  string            `json:"codec_long_name"`
	Profile        string            `json:"profile"`
	Level          int               `json:"level"`
	Width          int               `json:"width"`
	Height         int               `json:"height"`
	PixFmt         string            `json:"pix_fmt"`
	FieldOrder     string            `json:"field_order"`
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
		Path:           filePath,
		FormatName:     parsed.Format.FormatName,
		FormatLongName: parsed.Format.FormatLongName,
		StreamCount:    len(parsed.Streams),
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
			info.VideoStreams++
			fps := parseFPS(s.AvgFrameRate)
			if fps <= 0 {
				fps = parseFPS(s.RFrameRate)
			}
			vbps := parseStreamBitrate(s)
			info.VideoTracks = append(info.VideoTracks, VideoTrackInfo{
				Index:          s.Index,
				Codec:          s.CodecName,
				CodecLongName:  s.CodecLongName,
				Profile:        s.Profile,
				Level:          s.Level,
				Width:          s.Width,
				Height:         s.Height,
				PixFmt:         s.PixFmt,
				FPS:            fps,
				AvgFrameRate:   s.AvgFrameRate,
				RFrameRate:     s.RFrameRate,
				FieldOrder:     s.FieldOrder,
				ColorSpace:     s.ColorSpace,
				ColorPrimaries: s.ColorPrimaries,
				ColorTransfer:  s.ColorTransfer,
				ColorRange:     s.ColorRange,
				Bitrate:        vbps,
				Language:       streamTag(s.Tags, "language"),
				Title:          streamTitle(s.Tags),
			})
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
				info.FPS = fps
				info.VideoBitrate = vbps
			}
		case "audio":
			info.AudioStreams++
			abps := parseStreamBitrate(s)
			info.AudioBitrate += abps
			info.AudioTracks = append(info.AudioTracks, AudioTrackInfo{
				Index:         s.Index,
				Codec:         s.CodecName,
				CodecLongName: s.CodecLongName,
				Profile:       s.Profile,
				Channels:      s.Channels,
				ChannelLayout: s.ChannelLayout,
				SampleRate:    s.SampleRate,
				Bitrate:       abps,
				Language:      streamTag(s.Tags, "language"),
				Title:         streamTitle(s.Tags),
			})
		case "subtitle":
			info.SubtitleStreams++
			info.SubtitleTracks = append(info.SubtitleTracks, SubtitleTrackInfo{
				Index:         s.Index,
				Codec:         s.CodecName,
				CodecLongName: s.CodecLongName,
				Language:      streamTag(s.Tags, "language"),
				Title:         streamTitle(s.Tags),
			})
		}
	}

	if !hasVideo {
		return nil, fmt.Errorf("no video stream found")
	}

	return info, nil
}

func parseStreamBitrate(s ffprobeStream) int64 {
	if v, err := strconv.ParseInt(strings.TrimSpace(s.BitRate), 10, 64); err == nil && v > 0 {
		return v
	}
	for _, key := range []string{"BPS", "BPS-eng"} {
		if raw := streamTag(s.Tags, key); raw != "" {
			if v, err := strconv.ParseInt(raw, 10, 64); err == nil && v > 0 {
				return v
			}
		}
	}
	return 0
}

func streamTag(tags map[string]string, key string) string {
	for k, v := range tags {
		if strings.EqualFold(k, key) {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func streamTitle(tags map[string]string) string {
	if t := streamTag(tags, "title"); t != "" {
		return t
	}
	h := streamTag(tags, "handler_name")
	if h == "" {
		return ""
	}
	switch h {
	case "VideoHandler", "SoundHandler", "SubtitleHandler", "Core Media Video", "Core Media Audio":
		return ""
	}
	if strings.HasPrefix(h, "ISO Media") {
		return ""
	}
	return h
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
