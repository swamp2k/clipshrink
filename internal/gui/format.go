package gui

import (
	"fmt"
	"math"
)

const (
	kb = 1024.0
	mb = 1024.0 * kb
	gb = 1024.0 * mb
)

// FormatBytes formats a byte count into a human-readable string (e.g., "1.42 GB", "460 MB").
func FormatBytes(b int64) string {
	if b <= 0 {
		return "0 MB"
	}
	fb := float64(b)
	switch {
	case fb >= gb:
		return fmt.Sprintf("%.2f GB", fb/gb)
	case fb >= mb:
		return fmt.Sprintf("%.0f MB", math.Round(fb/mb))
	case fb >= kb:
		return fmt.Sprintf("%.0f KB", math.Round(fb/kb))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

// FormatSpaceSavedBadge returns the footer dopamine badge text with dynamic scaling.
func FormatSpaceSavedBadge(bytesSaved int64) string {
	if bytesSaved <= 0 {
		return "Space saved: 0 MB"
	}
	fb := float64(bytesSaved)
	g := fb / gb
	switch {
	case g < 1.0:
		m := math.Round(fb / mb)
		if m < 1 {
			m = 1
		}
		return fmt.Sprintf("Space saved: %.0f MB (room for more clips)", m)
	case g < 16.0:
		return fmt.Sprintf("Space saved: %.1f GB (like a fresh USB stick)", g)
	case g < 40.0:
		return fmt.Sprintf("Space saved: %.1f GB (that's a whole Indie game)", g)
	case g < 250.0:
		return fmt.Sprintf("Space saved: %.0f GB (that's a whole AAA game)", math.Round(g))
	default:
		return fmt.Sprintf("Space saved: %.0f GB (like a whole new SSD)", math.Round(g))
	}
}
