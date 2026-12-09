package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// FormatInt formats an integer with comma thousand separators (e.g. 1204551 -> "1,204,551").
func FormatInt(n int64) string {
	neg := n < 0
	var digits string
	if neg {
		// Handle math.MinInt64 safely using uint64.
		digits = strconv.FormatUint(uint64(-(n+1))+1, 10)
	} else {
		digits = strconv.FormatInt(n, 10)
	}

	if len(digits) <= 3 {
		if neg {
			return "-" + digits
		}
		return digits
	}

	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	rem := len(digits) % 3
	if rem > 0 {
		b.WriteString(digits[:rem])
	}
	for i := rem; i < len(digits); i += 3 {
		if b.Len() > 0 && !(neg && b.Len() == 1) {
			b.WriteByte(',')
		}
		b.WriteString(digits[i : i+3])
	}
	return b.String()
}

// FormatBytes formats a byte count into a concise human-readable string
// such as "512 B", "2 MB", "48 MB", "612 MB", or "9.1 GB".
func FormatBytes(b int64) string {
	if b <= 0 {
		return "0 B"
	}

	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}

	units := []string{"KB", "MB", "GB", "TB", "PB"}
	val := float64(b)
	idx := -1
	for val >= unit && idx < len(units)-1 {
		val /= unit
		idx++
	}

	if val >= 10 {
		return fmt.Sprintf("%.0f %s", val, units[idx])
	}
	s := fmt.Sprintf("%.1f", val)
	s = strings.TrimSuffix(s, ".0")
	return fmt.Sprintf("%s %s", s, units[idx])
}

// Truncate shortens s to at most max runes, appending an ellipsis when truncated.
func Truncate(s string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	if max == 1 {
		return "…"
	}
	return string(runes[:max-1]) + "…"
}

// FormatDuration formats a duration concisely for progress display.
func FormatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	mins := int(d / time.Minute)
	secs := int((d % time.Minute) / time.Second)
	if mins < 60 {
		return fmt.Sprintf("%dm %02ds", mins, secs)
	}
	hours := mins / 60
	mins = mins % 60
	return fmt.Sprintf("%dh %02dm %02ds", hours, mins, secs)
}
