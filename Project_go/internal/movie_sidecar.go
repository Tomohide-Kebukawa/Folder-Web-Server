package internal

import (
	"context"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/text/language"
)

var subtitleLanguageSuffix = regexp.MustCompile(`^[a-zA-Z]{2,3}(?:[-_][a-zA-Z0-9]{2,8})*$`)

type movieSidecars struct {
	folders   map[string]string
	ignores   []string
	moviePath string
}

func (sidecars movieSidecars) directory() (*os.Root, error) {
	root, relative, err := openMovieRoot(sidecars.folders, sidecars.ignores, sidecars.moviePath)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.OpenRoot(filepath.Dir(relative))
}

func (sidecars movieSidecars) match(name string) (string, bool) {
	if ignored, _ := isIgnored(name, sidecars.ignores); ignored || name != filepath.Base(name) {
		return "", false
	}
	ext := filepath.Ext(name)
	if !strings.EqualFold(ext, ".srt") {
		return "", false
	}
	movieName := filepath.Base(sidecars.moviePath)
	movieStem := strings.TrimSuffix(movieName, filepath.Ext(movieName))
	stem := strings.TrimSuffix(name, ext)
	if stem == movieStem {
		return "", true
	}

	suffix, ok := strings.CutPrefix(stem, movieStem+".")
	if !ok || !subtitleLanguageSuffix.MatchString(suffix) {
		return "", false
	}
	if _, err := language.Parse(strings.ReplaceAll(suffix, "_", "-")); err != nil {
		return "", false
	}
	return movieLanguage(suffix), true
}

func (sidecars movieSidecars) tracks() []movieTrack {
	dir, err := sidecars.directory()
	if err != nil {
		return nil
	}
	defer dir.Close()
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return nil
	}
	var tracks []movieTrack
	for _, entry := range entries {
		name := entry.Name()
		lang, ok := sidecars.match(name)
		if !ok || !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		track := movieTrack{Index: -len(tracks) - 1, File: name, Type: "subtitle", Codec: "subrip"}
		track.Tags.Language = lang
		track.Tags.Title = name
		tracks = append(tracks, track)
	}
	return tracks
}

func (sidecars movieSidecars) serve(w http.ResponseWriter, r *http.Request, name string, position time.Duration) {
	if _, ok := sidecars.match(name); !ok {
		http.NotFound(w, r)
		return
	}
	dir, err := sidecars.directory()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer dir.Close()
	info, err := dir.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	file, err := dir.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	executable := movieExecutable("ffmpeg")
	if executable == "" {
		http.Error(w, "FFmpeg が見つかりません。", http.StatusServiceUnavailable)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	convert := func(charset string) ([]byte, error) {
		if _, err := file.Seek(0, 0); err != nil {
			return nil, err
		}
		args := []string{"-v", "error", "-protocol_whitelist", "file", "-f", "srt"}
		if charset != "" {
			args = append(args, "-sub_charenc", charset)
		}
		cmd := exec.CommandContext(ctx, executable, append(args, "-i", "/dev/fd/3", "-map", "0:s:0", "-xerror", "-f", "webvtt", "pipe:1")...)
		cmd.ExtraFiles = []*os.File{file}
		return cmd.Output()
	}
	subtitle, err := convert("")
	if err != nil && ctx.Err() == nil {
		// Older Japanese subtitle files often use Windows Shift JIS.
		subtitle, err = convert("CP932")
	}
	if err != nil {
		http.Error(w, "外部字幕を変換できませんでした。", http.StatusBadGateway)
		return
	}
	writeMovieSubtitle(w, subtitle, position)
}
