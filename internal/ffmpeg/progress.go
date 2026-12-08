package ffmpeg

import (
	"bufio"
	"io"
	"strconv"
	"strings"
)

// ProgressUpdate represents a parsed progress block from `ffmpeg -progress pipe:1`.
type ProgressUpdate struct {
	Percent    float64
	OutTimeSec float64
	Speed      string
	Done       bool
}

// ParseProgress reads ffmpeg `-progress` key=value blocks from r and calls onUpdate.
func ParseProgress(r io.Reader, totalDurationSec float64, onUpdate func(ProgressUpdate)) error {
	sc := bufio.NewScanner(r)
	var outTimeUs int64
	var speed string

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.TrimSpace(line[idx+1:])

		switch key {
		case "out_time_us":
			if v, err := strconv.ParseInt(val, 10, 64); err == nil && v >= 0 {
				outTimeUs = v
			}
		case "out_time_ms":
			// On modern FFmpeg, out_time_ms is also in microseconds; use as fallback.
			if outTimeUs == 0 {
				if v, err := strconv.ParseInt(val, 10, 64); err == nil && v >= 0 {
					outTimeUs = v
				}
			}
		case "speed":
			speed = val
		case "progress":
			outSec := float64(outTimeUs) / 1_000_000.0
			pct := 0.0
			if totalDurationSec > 0 {
				pct = (outSec / totalDurationSec) * 100.0
				if pct < 0 {
					pct = 0
				} else if pct > 100 {
					pct = 100
				}
			}
			done := val == "end"
			if done {
				pct = 100
			}
			if onUpdate != nil {
				onUpdate(ProgressUpdate{
					Percent:    pct,
					OutTimeSec: outSec,
					Speed:      speed,
					Done:       done,
				})
			}
		}
	}
	return sc.Err()
}
