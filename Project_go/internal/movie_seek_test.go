package internal

import (
	"testing"
	"time"
)

func TestMoviePosition(t *testing.T) {
	for _, text := range []string{"-1", "NaN", "+Inf", "-Inf", "1:20", "1e15"} {
		if _, valid := parseMoviePosition(text); valid {
			t.Errorf("invalid start position %q was accepted", text)
		}
	}
	got, valid := parseMoviePosition("240.125")
	if !valid || got != 4*time.Minute+125*time.Millisecond {
		t.Fatalf("start position = %v (valid: %v)", got, valid)
	}
}

func TestShiftMovieSubtitles(t *testing.T) {
	source := []byte("WEBVTT\n\n00:01.000 --> 00:02.000\nEarlier\n\nCUE2\n00:03.000 --> 00:07.125 line:90%\nCurrent\n\n01:01:02.010 --> 01:01:03.000\nLater\n")
	want := "WEBVTT\n\nCUE2\n00:00:00.000 --> 00:00:03.125 line:90%\nCurrent\n\n01:00:58.010 --> 01:00:59.000\nLater\n"
	if got := string(shiftMovieSubtitles(source, 4*time.Second)); got != want {
		t.Fatalf("shifted WebVTT = %q, want %q", got, want)
	}
	if got := string(shiftMovieSubtitles(source, 2*time.Hour)); got != "WEBVTT\n" {
		t.Fatalf("WebVTT with no remaining cues = %q", got)
	}
}

func TestMovieDuration(t *testing.T) {
	probe := movieProbe{Streams: []movieTrack{
		{Type: "video", Duration: "28.0"},
		{Type: "audio", Duration: "28.2"},
		{Type: "subtitle", Duration: "50"},
	}}
	probe.Format.Duration = "28.5"
	if duration := probe.duration(); duration != 28.5 {
		t.Fatalf("container duration = %v", duration)
	}
	probe.Format.Duration = "N/A"
	if duration := probe.duration(); duration != 28.2 {
		t.Fatalf("fallback duration = %v", duration)
	}
}
