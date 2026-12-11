package internal

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/language"
)

type MoviePlaybackConfig struct {
	WorkDirectory     string   `json:"workDirectory"`
	AudioLanguages    []string `json:"audioLanguages"`
	SubtitleLanguages []string `json:"subtitleLanguages"`
	Subtitles         string   `json:"subtitles"`
}

type movieProbe struct {
	Streams []movieTrack `json:"streams"`
	Format  struct {
		Duration string `json:"duration"`
	} `json:"format"`
}

type movieTrack struct {
	Index       int    `json:"index"`
	File        string `json:"-"`
	Type        string `json:"codec_type"`
	Codec       string `json:"codec_name"`
	Profile     string `json:"profile"`
	PixelFormat string `json:"pix_fmt"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Level       int    `json:"level"`
	Channels    int    `json:"channels"`
	Duration    string `json:"duration"`
	Tags        struct {
		Language string `json:"language"`
		Title    string `json:"title"`
	} `json:"tags"`
	Disposition struct {
		Default         int `json:"default"`
		Forced          int `json:"forced"`
		AttachedPicture int `json:"attached_pic"`
	} `json:"disposition"`
}

func probeMovie(parent context.Context, file *os.File) (movieProbe, error) {
	var probe movieProbe
	executable := movieExecutable("ffprobe")
	if executable == "" {
		return probe, os.ErrNotExist
	}
	if _, err := file.Seek(0, 0); err != nil {
		return probe, err
	}
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()
	cmd := movieCommand(ctx, executable, file, "-v", "error", "-show_streams", "-show_format", "-of", "json")
	output, err := cmd.Output()
	if err != nil {
		return probe, err
	}
	err = json.Unmarshal(output, &probe)
	return probe, err
}

func (p movieProbe) duration() float64 {
	if seconds, err := strconv.ParseFloat(p.Format.Duration, 64); err == nil && seconds > 0 && !math.IsInf(seconds, 0) {
		return seconds
	}
	var duration float64
	for _, track := range p.Streams {
		if track.Type == "audio" || (track.Type == "video" && track.Disposition.AttachedPicture == 0) {
			if seconds, err := strconv.ParseFloat(track.Duration, 64); err == nil && seconds > duration && !math.IsInf(seconds, 0) {
				duration = seconds
			}
		}
	}
	return duration
}

func (t movieTrack) streamIndex() string { return strconv.Itoa(t.Index) }

func (t movieTrack) textSubtitle() bool {
	switch t.Codec {
	case "subrip", "ass", "ssa", "mov_text", "webvtt", "text", "ttml", "microdvd", "sami", "subviewer", "realtext", "mpl2":
		return true
	default:
		return false
	}
}

func (t movieTrack) imageSubtitle() bool {
	switch t.Codec {
	case "hdmv_pgs_subtitle", "dvd_subtitle", "dvb_subtitle", "xsub":
		return true
	default:
		return false
	}
}

func (p movieProbe) hasSubtitles() bool {
	for _, track := range p.Streams {
		if track.Type == "subtitle" {
			return true
		}
	}
	return false
}

func (p movieProbe) firstVideo() *movieTrack {
	for _, track := range p.Streams {
		if track.Type == "video" && track.Disposition.AttachedPicture == 0 {
			return &track
		}
	}
	return nil
}

func (p movieProbe) selectTrack(value, kind string) (*movieTrack, bool) {
	if value == "" {
		return nil, true
	}
	index, err := strconv.Atoi(value)
	if err != nil {
		return nil, false
	}
	for _, track := range p.Streams {
		if track.Index == index && track.Type == kind {
			return &track, true
		}
	}
	return nil, false
}

func movieLanguage(code string) string {
	code = strings.ToLower(strings.TrimSpace(code))
	if code == "jap" {
		return "ja"
	}
	code, _, _ = strings.Cut(strings.ReplaceAll(code, "_", "-"), "-")
	if code == "" {
		return ""
	}
	tag, err := language.Parse(code)
	if err != nil {
		return code
	}
	base, _, _ := tag.Raw()
	return base.String()
}

func preferredMovieTrack(tracks []movieTrack, languages []string) *movieTrack {
	for _, language := range languages {
		var first *movieTrack
		for _, track := range tracks {
			if movieLanguage(track.Tags.Language) == movieLanguage(language) {
				if track.Disposition.Default != 0 {
					return &track
				}
				if first == nil {
					first = &track
				}
			}
		}
		if first != nil {
			return first
		}
	}
	for _, track := range tracks {
		if track.Disposition.Default != 0 {
			return &track
		}
	}
	if len(tracks) > 0 {
		return &tracks[0]
	}
	return nil
}

type movieTrackOption struct {
	File     string `json:"file,omitempty"`
	Index    int    `json:"index"`
	Language string `json:"language"`
	Title    string `json:"title"`
	Codec    string `json:"codec"`
	Image    bool   `json:"image"`
	Forced   bool   `json:"forced"`
}

func movieTrackOptions(tracks []movieTrack) []movieTrackOption {
	options := make([]movieTrackOption, 0, len(tracks))
	for _, track := range tracks {
		options = append(options, movieTrackOption{
			File: track.File, Index: track.Index, Language: movieLanguage(track.Tags.Language), Title: track.Tags.Title,
			Codec: track.Codec, Image: track.imageSubtitle(), Forced: track.Disposition.Forced != 0,
		})
	}
	return options
}

func (settings MoviePlaybackConfig) selectTracks(audio, subtitles []movieTrack) (*movieTrack, *movieTrack) {
	if settings.AudioLanguages == nil {
		settings.AudioLanguages = []string{"ja", "en"}
	}
	if settings.SubtitleLanguages == nil {
		settings.SubtitleLanguages = []string{"ja", "en"}
	}
	selectedAudio := preferredMovieTrack(audio, settings.AudioLanguages)
	var preferredSubtitles []movieTrack
	for _, track := range subtitles {
		for _, language := range settings.SubtitleLanguages {
			if movieLanguage(track.Tags.Language) == movieLanguage(language) {
				preferredSubtitles = append(preferredSubtitles, track)
				break
			}
		}
	}
	var selectedSubtitle *movieTrack
	switch settings.Subtitles {
	case "off":
	case "always":
		selectedSubtitle = preferredMovieTrack(preferredSubtitles, settings.SubtitleLanguages)
	default:
		if len(settings.AudioLanguages) > 0 && selectedAudio != nil &&
			movieLanguage(selectedAudio.Tags.Language) != movieLanguage(settings.AudioLanguages[0]) {
			selectedSubtitle = preferredMovieTrack(preferredSubtitles, settings.SubtitleLanguages)
		}
	}
	return selectedAudio, selectedSubtitle
}

func serveMovieTracks(w http.ResponseWriter, r *http.Request, file *os.File, settings MoviePlaybackConfig, sidecars movieSidecars) {
	probe, err := probeMovie(r.Context(), file)
	if err != nil {
		http.Error(w, "音声・字幕トラックを取得できませんでした。", http.StatusServiceUnavailable)
		return
	}
	var audio, subtitles []movieTrack
	for _, track := range probe.Streams {
		switch {
		case track.Type == "audio":
			audio = append(audio, track)
		case track.Type == "subtitle" && (track.textSubtitle() || track.imageSubtitle()):
			subtitles = append(subtitles, track)
		}
	}
	if !probe.hasSubtitles() {
		subtitles = sidecars.tracks()
	}
	selectedAudio, selectedSubtitle := settings.selectTracks(audio, subtitles)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	result := struct {
		Audio           []movieTrackOption `json:"audio"`
		Subtitles       []movieTrackOption `json:"subtitles"`
		Duration        float64            `json:"duration,omitempty"`
		AudioDefault    *int               `json:"audioDefault"`
		SubtitleDefault *int               `json:"subtitleDefault"`
	}{Audio: movieTrackOptions(audio), Subtitles: movieTrackOptions(subtitles), Duration: probe.duration()}
	if selectedAudio != nil {
		result.AudioDefault = &selectedAudio.Index
	}
	if selectedSubtitle != nil {
		result.SubtitleDefault = &selectedSubtitle.Index
	}
	_ = json.NewEncoder(w).Encode(result)
}

func serveMovieSubtitle(w http.ResponseWriter, r *http.Request, file *os.File, sidecars movieSidecars) {
	position, valid := parseMoviePosition(r.URL.Query().Get("start"))
	if !valid {
		http.Error(w, "再生位置が正しくありません。", http.StatusBadRequest)
		return
	}
	probe, err := probeMovie(r.Context(), file)
	if err != nil {
		http.Error(w, "字幕トラックを取得できませんでした。", http.StatusServiceUnavailable)
		return
	}
	if name := r.URL.Query().Get("srt"); name != "" {
		if probe.hasSubtitles() {
			http.NotFound(w, r)
			return
		}
		sidecars.serve(w, r, name, position)
		return
	}
	track, ok := probe.selectTrack(r.URL.Query().Get("track"), "subtitle")
	if !ok || track == nil || !track.textSubtitle() {
		http.NotFound(w, r)
		return
	}
	executable := movieExecutable("ffmpeg")
	if executable == "" {
		http.Error(w, "FFmpeg が見つかりません。", http.StatusServiceUnavailable)
		return
	}
	if _, err := file.Seek(0, 0); err != nil {
		http.Error(w, "動画を読み込めませんでした。", http.StatusBadGateway)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	cmd := movieCommand(ctx, executable, file, "-v", "error", "-map", "0:"+track.streamIndex(), "-f", "webvtt", "pipe:1")
	subtitle, err := cmd.Output()
	if err != nil {
		http.Error(w, "字幕を変換できませんでした。", http.StatusBadGateway)
		return
	}
	writeMovieSubtitle(w, subtitle, position)
}

func writeMovieSubtitle(w http.ResponseWriter, subtitle []byte, position time.Duration) {
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if position > 0 {
		subtitle = shiftMovieSubtitles(subtitle, position)
	}
	_, _ = w.Write(subtitle)
}
