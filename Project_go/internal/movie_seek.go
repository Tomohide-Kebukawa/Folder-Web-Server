package internal

import (
	"bytes"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func parseMoviePosition(value string) (time.Duration, bool) {
	if value == "" {
		return 0, true
	}
	seconds, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(seconds) || seconds < 0 || seconds >= float64(math.MaxInt64/int64(time.Second)) {
		return 0, false
	}
	return time.Duration(math.Round(seconds*1000)) * time.Millisecond, true
}

const vttTimestamp = `(?:[0-9]{2,}:)?[0-9]{2}:[0-9]{2}\.[0-9]{3}`

var vttTiming = regexp.MustCompile(`(?m)^(` + vttTimestamp + `) --> (` + vttTimestamp + `)`)

func parseVTTTime(value []byte) int64 {
	var ms int64
	for _, field := range bytes.Split(value, []byte{':'}) {
		whole, fraction, _ := strings.Cut(string(field), ".")
		units, _ := strconv.ParseInt(whole, 10, 64)
		ms = ms*60 + units*1000
		if fraction != "" {
			millis, _ := strconv.ParseInt(fraction, 10, 64)
			ms += millis
		}
	}
	return ms
}

func formatVTTTime(ms int64) string {
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

// A new HLS session starts at zero in the browser. Place text cues on
// that same timeline, keeping the remaining portion of an active cue.
func shiftMovieSubtitles(subtitle []byte, position time.Duration) []byte {
	offset := position.Milliseconds()
	var shifted [][]byte
	for _, block := range bytes.Split(subtitle, []byte("\n\n")) {
		match := vttTiming.FindSubmatchIndex(block)
		if match == nil {
			shifted = append(shifted, block)
			continue
		}
		end := parseVTTTime(block[match[4]:match[5]]) - offset
		if end <= 0 {
			continue
		}
		start := max(int64(0), parseVTTTime(block[match[2]:match[3]])-offset)
		timing := formatVTTTime(start) + " --> " + formatVTTTime(end)
		updated := append(bytes.Clone(block[:match[0]]), timing...)
		shifted = append(shifted, append(updated, block[match[1]:]...))
	}
	return append(bytes.TrimRight(bytes.Join(shifted, []byte("\n\n")), "\n"), '\n')
}
