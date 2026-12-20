package guide

import (
	"math"
	"strings"
	"unicode"
)

const RowsPerPage = 6
const MaxRows = 48

type Layout struct {
	Rows    []string
	Clipped bool
}

// Wrap uses the renderer's real font measurement. Explicit paragraph breaks
// are preserved, without inventing empty rows for optional absent topics.
func Wrap(topics []string, width float64, measure func(string) float64) (v Layout) {
	if !(width > 0) || math.IsNaN(width) || math.IsInf(width, 0) || measure == nil {
		v.Clipped = len(topics) > 0
		return
	}
	emit := func(s string) bool {
		if len(v.Rows) >= MaxRows {
			v.Clipped = true
			return false
		}
		v.Rows = append(v.Rows, s)
		return true
	}
	// Keep a base character and its combining accent marks together on a row.
	clusters := func(s string) (out []string) {
		start := -1
		for i, r := range s {
			if start < 0 {
				start = i
				continue
			}
			if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Me, r) {
				continue
			}
			out = append(out, s[start:i])
			start = i
		}
		if start >= 0 {
			out = append(out, s[start:])
		}
		return
	}
	for _, topic := range topics {
		if topic == "" {
			continue
		}
		for _, para := range strings.Split(topic, "\n") {
			words := strings.Fields(para)
			if len(words) == 0 {
				if !emit("") {
					return
				}
				continue
			}
			line := ""
			for _, word := range words {
				trial := word
				if line != "" {
					trial = line + " " + word
				}
				if measure(trial) <= width {
					line = trial
					continue
				}
				if line != "" {
					if !emit(line) {
						return
					}
					line = ""
				}
				if measure(word) <= width {
					line = word
					continue
				}
				for _, cluster := range clusters(word) {
					if measure(cluster) > width {
						v.Clipped = true
						continue
					}
					if measure(line+cluster) > width {
						if !emit(line) {
							return
						}
						line = ""
					}
					line += cluster
				}
			}
			if line != "" && !emit(line) {
				return
			}
		}
	}
	return
}
func Pages(n, limit int) int {
	if limit < 1 {
		return 1
	}
	n = max(0, n)
	return max(1, n/limit+btoi(n%limit > 0))
}
func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
func Span(n, limit, index int) (start, end, pages int) {
	if n < 0 || limit < 1 {
		return 0, 0, 1
	}
	pages = Pages(n, limit)
	index = max(0, min(pages-1, index))
	start = index * limit
	end = start + min(limit, n-start)
	return
}
func Delta(up, down bool, wheel int, inside bool) int {
	if up || down {
		return btoi(down) - btoi(up)
	}
	if !inside {
		return 0
	}
	return min(1, max(-1, wheel))
}
