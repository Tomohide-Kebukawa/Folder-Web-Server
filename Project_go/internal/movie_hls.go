package internal

import (
	"context"
	_ "embed"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

//go:embed movieassets/hls.light.min.js
var hlsPlayerScript []byte

//go:embed movieassets/LICENSE.hls.js
var hlsPlayerLicense []byte

const (
	movieStreamPrefix = "/__movie_hls/"
	movieStreamIdle   = 3 * time.Minute
	movieStartupLimit = 40 * time.Second
	maxMovieStreams   = 4
)

var movieSegmentName = regexp.MustCompile(`^segment[0-9]+\.ts$`)

type MovieStreams struct {
	mu       sync.Mutex
	sessions map[string]*movieStream
}

type movieStream struct {
	dir      string
	cancel   context.CancelFunc
	done     chan struct{}
	err      error
	lastUsed time.Time
}

func NewMovieStreams(mux *http.ServeMux) *MovieStreams {
	streams := &MovieStreams{sessions: make(map[string]*movieStream)}
	mux.HandleFunc("GET "+movieStreamPrefix+"hls.light.min.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		if r.Method != http.MethodHead {
			_, _ = w.Write(hlsPlayerScript)
		}
	})
	mux.HandleFunc("GET "+movieStreamPrefix+"LICENSE.hls.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if r.Method != http.MethodHead {
			_, _ = w.Write(hlsPlayerLicense)
		}
	})
	mux.HandleFunc("GET "+movieStreamPrefix+"{id}/{asset}", streams.serve)
	mux.HandleFunc("DELETE "+movieStreamPrefix+"{id}", func(w http.ResponseWriter, r *http.Request) {
		streams.end(r.PathValue("id"))
		w.WriteHeader(http.StatusNoContent)
	})
	return streams
}

func (s *MovieStreams) start(w http.ResponseWriter, r *http.Request, file *os.File, workDirectory string) {
	executable := movieExecutable("ffmpeg")
	if executable == "" {
		file.Close()
		http.Error(w, "FFmpeg が見つかりません。", http.StatusServiceUnavailable)
		return
	}
	probe, _ := probeMovie(r.Context(), file)
	query := r.URL.Query()
	position, valid := parseMoviePosition(query.Get("start"))
	duration := probe.duration()
	if !valid || (duration > 0 && position.Seconds() >= duration) {
		file.Close()
		http.Error(w, "再生位置が正しくありません。", http.StatusBadRequest)
		return
	}
	audio, ok := probe.selectTrack(query.Get("audio"), "audio")
	subtitle, subtitleOK := probe.selectTrack(query.Get("burn"), "subtitle")
	if !ok || !subtitleOK || (subtitle != nil && !subtitle.imageSubtitle()) {
		file.Close()
		http.Error(w, "指定した音声または字幕トラックを利用できません。", http.StatusBadRequest)
		return
	}
	if workDirectory != "" {
		if err := os.MkdirAll(workDirectory, 0700); err != nil {
			file.Close()
			log.Printf("Movie: create work directory: %v", err)
			http.Error(w, "設定された動画用の作業フォルダーを作成できません。", http.StatusInternalServerError)
			return
		}
	}
	dir, err := os.MkdirTemp(workDirectory, "folder-web-movie-")
	if err != nil {
		file.Close()
		log.Printf("Movie: create stream directory: %v", err)
		http.Error(w, "動画変換用の一時フォルダーを作成できません。", http.StatusInternalServerError)
		return
	}
	id := uuid.NewString()
	ctx, cancel := context.WithCancel(context.Background())
	stream := &movieStream{dir: dir, cancel: cancel, done: make(chan struct{}), lastUsed: time.Now()}

	s.mu.Lock()
	if len(s.sessions) >= maxMovieStreams {
		s.mu.Unlock()
		cancel()
		file.Close()
		_ = os.RemoveAll(dir)
		http.Error(w, "同時に変換できる動画数の上限に達しました。", http.StatusServiceUnavailable)
		return
	}
	s.sessions[id] = stream
	s.mu.Unlock()

	go func() {
		defer close(stream.done)
		defer file.Close()
		stream.err = stream.encode(ctx, executable, probe, file, audio, subtitle, position)
		if stream.err != nil && ctx.Err() == nil {
			log.Printf("Movie: HLS conversion: %v", stream.err)
		}
	}()
	time.AfterFunc(movieStreamIdle, func() { s.expire(id) })

	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(movieStartupLimit)
	defer timeout.Stop()
	playlist := filepath.Join(dir, "index.m3u8")
	for {
		if _, err := os.Stat(playlist); err == nil {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			streamURL := movieRootURL(r.URL.Path) + strings.TrimPrefix(movieStreamPrefix, "/") + id
			_ = json.NewEncoder(w).Encode(struct {
				Stream   string  `json:"stream"`
				Playlist string  `json:"playlist"`
				Start    float64 `json:"start"`
			}{streamURL, streamURL + "/index.m3u8", position.Seconds()})
			return
		}
		select {
		case <-ticker.C:
		case <-stream.done:
			if stream.err == nil {
				// A short input can finish between the playlist check and this select.
				if _, err := os.Stat(playlist); err == nil {
					continue
				}
			}
			s.end(id)
			http.Error(w, "この動画を変換できませんでした。", http.StatusBadGateway)
			return
		case <-timeout.C:
			s.end(id)
			http.Error(w, "動画の変換開始に時間がかかりすぎています。", http.StatusGatewayTimeout)
			return
		case <-r.Context().Done():
			s.end(id)
			return
		}
	}
}

func (stream *movieStream) encode(ctx context.Context, executable string, probe movieProbe, file *os.File, audio, subtitle *movieTrack, position time.Duration) error {
	encoders := []string{"h264_videotoolbox", "libx264"}
	if video := probe.firstVideo(); position == 0 && subtitle == nil && video != nil && video.Codec == "h264" &&
		video.PixelFormat == "yuv420p" && video.Width <= 1920 && video.Height <= 1080 && video.Level > 0 && video.Level <= 42 {
		encoders = append([]string{"copy"}, encoders...)
	}
	var lastError error
	for _, encoder := range encoders {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if _, err := file.Seek(0, 0); err != nil {
			return err
		}
		// Decode a little before the target when burning bitmap subtitles so
		// an already-visible subtitle can be carried into the new segment.
		preroll := time.Duration(0)
		if subtitle != nil {
			preroll = min(position, 10*time.Second)
		}
		formatTime := func(value time.Duration) string {
			return strconv.FormatFloat(value.Seconds(), 'f', 3, 64)
		}
		input := []string{"-nostdin", "-v", "error", "-readrate", "2"}
		if preroll > 0 {
			input = append(input, "-readrate_initial_burst", formatTime(preroll+2*time.Second))
		}
		if seek := position - preroll; seek > 0 {
			input = append(input, "-ss", formatTime(seek))
		}
		options := movieHLSOptions(stream.dir, encoder, audio, subtitle, position > 0)
		if preroll > 0 {
			options = append([]string{"-ss", formatTime(preroll)}, options...)
		}
		cmd := movieCommand(ctx, executable, file, options...)
		cmd.Args = append(append([]string{cmd.Args[0]}, input...), cmd.Args[1:]...)
		cmd.Stderr = os.Stderr
		lastError = cmd.Run()
		if lastError == nil {
			return nil
		}
		if _, err := os.Stat(filepath.Join(stream.dir, "index.m3u8")); err == nil {
			// Once a client can fetch the playlist, do not replace its segments.
			return lastError
		}
	}
	return lastError
}

func movieHLSOptions(dir, encoder string, audio, subtitle *movieTrack, seeking bool) []string {
	const scale = "scale=w='min(1920,iw)':h='min(1080,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2"
	var options []string
	if subtitle != nil {
		filter := "[0:V:0][0:" + subtitle.streamIndex() + "]overlay," + scale + "[video]"
		options = []string{"-filter_complex", filter, "-map", "[video]"}
	} else {
		options = []string{"-map", "0:V:0"}
		if encoder != "copy" {
			options = append(options, "-vf", scale)
		}
	}
	if audio != nil {
		options = append(options, "-map", "0:"+audio.streamIndex())
	} else {
		options = append(options, "-map", "0:a:0?")
	}
	options = append(options, "-c:v", encoder)
	switch encoder {
	case "h264_videotoolbox":
		options = append(options, "-allow_sw", "0")
	case "libx264":
		options = append(options, "-preset", "veryfast")
	}
	if encoder != "copy" {
		options = append(options, "-pix_fmt", "yuv420p", "-b:v", "5M", "-maxrate", "8M", "-bufsize", "16M",
			"-force_key_frames", "expr:gte(t,n_forced*2)")
	}
	if !seeking && audio != nil && audio.Codec == "aac" && audio.Profile == "LC" && audio.Channels <= 2 {
		options = append(options, "-c:a", "copy")
	} else {
		options = append(options, "-c:a", "aac", "-ac", "2", "-b:a", "160k")
	}
	return append(options, "-f", "hls", "-hls_time", "2",
		"-hls_playlist_type", "event", "-hls_flags", "temp_file",
		"-hls_segment_filename", filepath.Join(dir, "segment%06d.ts"), filepath.Join(dir, "index.m3u8"))
}

func (s *MovieStreams) serve(w http.ResponseWriter, r *http.Request) {
	id, asset := r.PathValue("id"), r.PathValue("asset")
	if asset != "index.m3u8" && !movieSegmentName.MatchString(asset) {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	stream := s.sessions[id]
	if stream != nil {
		stream.lastUsed = time.Now()
	}
	s.mu.Unlock()
	if stream == nil {
		http.NotFound(w, r)
		return
	}
	if asset == "index.m3u8" {
		select {
		case <-stream.done:
			if stream.err != nil {
				http.Error(w, "動画の変換が中断されました。", http.StatusBadGateway)
				return
			}
		default:
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	} else {
		w.Header().Set("Content-Type", "video/mp2t")
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, filepath.Join(stream.dir, asset))
}

func (s *MovieStreams) end(id string) {
	s.mu.Lock()
	stream := s.sessions[id]
	delete(s.sessions, id)
	s.mu.Unlock()
	if stream != nil {
		stream.cleanup()
	}
}

func (s *MovieStreams) expire(id string) {
	s.mu.Lock()
	stream := s.sessions[id]
	if stream == nil {
		s.mu.Unlock()
		return
	}
	if remaining := movieStreamIdle - time.Since(stream.lastUsed); remaining > 0 {
		s.mu.Unlock()
		time.AfterFunc(remaining, func() { s.expire(id) })
		return
	}
	delete(s.sessions, id)
	s.mu.Unlock()
	stream.cleanup()
}

func (stream *movieStream) cleanup() {
	stream.cancel()
	<-stream.done
	if err := os.RemoveAll(stream.dir); err != nil {
		log.Printf("Movie: remove stream files: %v", err)
	}
}
