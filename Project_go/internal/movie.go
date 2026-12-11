package internal

import (
	"context"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

const moviePageSuffix = ".movie.html"

func openMovieRoot(folders map[string]string, ignores []string, moviePath string) (*os.Root, string, error) {
	folder, relative, ok := strings.Cut(strings.TrimPrefix(moviePath, "/"), "/")
	rootPath, shared := folders[folder]
	if !ok || !shared || !IsMovieFile(relative) {
		return nil, "", os.ErrNotExist
	}
	for _, component := range strings.Split(relative, "/") {
		if ignored, _ := isIgnored(component, ignores); ignored || component == "" {
			return nil, "", os.ErrNotExist
		}
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, "", err
	}
	return root, relative, nil
}

func openMovie(folders map[string]string, ignores []string, moviePath string) (*os.File, os.FileInfo, error) {
	root, relative, err := openMovieRoot(folders, ignores, moviePath)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()

	// Reject non-regular files before opening them, including a FIFO.
	info, err := root.Stat(relative)
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil, os.ErrNotExist
	}
	file, err := root.Open(relative)
	if err != nil {
		return nil, nil, err
	}
	return file, info, nil
}

// Address app-wide playback assets from a movie's directory so a reverse
// proxy can mount the server below an arbitrary public path.
func movieRootURL(moviePath string) string {
	return strings.Repeat("../", strings.Count(strings.TrimPrefix(moviePath, "/"), "/"))
}

func HandleMoviePage(folders map[string]string, config *ServerConfig, movieTmpl, notFoundTmpl *template.Template) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		moviePath := strings.TrimSuffix(r.URL.Path, moviePageSuffix)
		file, _, err := openMovie(folders, config.Ignores, moviePath)
		if err != nil {
			movieNotFound(w, r, notFoundTmpl)
			return
		}
		file.Close()

		filename := path.Base(moviePath)
		data := VideoTemplateData{
			WS_Title:        filename,
			WS_Link:         (&url.URL{Path: "./" + filename}).EscapedPath(),
			WS_BaseURL:      template.URL((&url.URL{Path: "./", Fragment: filename}).String()),
			WS_HLSPlayerURL: movieRootURL(moviePath) + strings.TrimPrefix(movieStreamPrefix, "/") + "hls.light.min.js",
		}
		if mime := movieMIME(moviePath); mime == "video/mp4" || mime == "video/webm" {
			data.WS_DirectType = mime
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := movieTmpl.Execute(w, data); err != nil {
			log.Printf("Movie: render player: %v", err)
		}
	}
}

func movieNotFound(w http.ResponseWriter, r *http.Request, tmpl *template.Template) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	if err := tmpl.Execute(w, NotFoundData{WS_Link: r.URL.Path}); err != nil {
		log.Printf("Movie: render 404: %v", err)
	}
}

func HandleMovieStreaming(folders map[string]string, config *ServerConfig, streams *MovieStreams, notFoundTmpl *template.Template) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
			w.Header().Set("Allow", "GET, HEAD, POST")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		file, info, err := openMovie(folders, config.Ignores, r.URL.Path)
		if err != nil {
			movieNotFound(w, r, notFoundTmpl)
			return
		}
		if r.Method == http.MethodPost {
			// Require a JSON request so a cross-origin HTML form cannot start a conversion.
			if r.URL.Query().Get("movie") != "hls" || r.Header.Get("Content-Type") != "application/json" {
				file.Close()
				http.Error(w, "Invalid stream request", http.StatusBadRequest)
				return
			}
			streams.start(w, r, file, config.Config.Server.MoviePlayback.WorkDirectory)
			return
		}
		defer file.Close()
		if r.Method == http.MethodGet {
			sidecars := movieSidecars{folders: folders, ignores: config.Ignores, moviePath: r.URL.Path}
			switch r.URL.Query().Get("movie") {
			case "tracks":
				serveMovieTracks(w, r, file, config.Config.Server.MoviePlayback, sidecars)
				return
			case "subtitle":
				serveMovieSubtitle(w, r, file, sidecars)
				return
			}
		}

		mime := movieMIME(r.URL.Path)
		if mime == "video/mp4" || mime == "video/webm" {
			w.Header().Set("Content-Type", mime)
			http.ServeContent(w, r, info.Name(), info.ModTime(), file)
			return
		}

		// Keep the fragmented MP4 response used by existing links and templates.
		serveMovieMP4(w, r, file)
	}
}

func movieExecutable(name string) string {
	if executable, err := exec.LookPath(name); err == nil {
		return executable
	}
	if runtime.GOOS == "darwin" {
		for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin", "/opt/local/bin"} {
			executable := filepath.Join(dir, name)
			if _, err := exec.LookPath(executable); err == nil {
				return executable
			}
		}
	}
	return ""
}

// Pass the already-open local file to FFmpeg as a seekable descriptor.
func movieCommand(ctx context.Context, executable string, file *os.File, options ...string) *exec.Cmd {
	input := []string{
		"-protocol_whitelist", "file",
		"-format_whitelist", "avi,asf,flv,matroska,webm,mov,mp4,m4a,3gp,3g2,mj2,mpeg,mpegts,ogg,swf",
		"-i", "/dev/fd/3",
	}
	cmd := exec.CommandContext(ctx, executable, append(input, options...)...)
	cmd.ExtraFiles = []*os.File{file}
	return cmd
}

func serveMovieMP4(w http.ResponseWriter, r *http.Request, file *os.File) {
	executable := movieExecutable("ffmpeg")
	if executable == "" {
		http.Error(w, "FFmpeg is not available", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "video/mp4")
		return
	}

	cmd := movieCommand(r.Context(), executable, file,
		"-map", "0:V:0", "-map", "0:a:0?",
		"-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-ac", "2",
		"-f", "mp4", "-movflags", "frag_keyframe+empty_moov+default_base_moof",
		"-frag_duration", "2000000", "pipe:1")
	output, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		log.Printf("Movie: start FFmpeg: %v", err)
		http.Error(w, "Could not start FFmpeg", http.StatusBadGateway)
		return
	}

	buf := make([]byte, 32*1024)
	n, err := output.Read(buf)
	if n == 0 {
		_ = cmd.Wait()
		http.Error(w, "Could not convert this video", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	controller := http.NewResponseController(w)
	for n > 0 {
		if _, writeErr := w.Write(buf[:n]); writeErr != nil || controller.Flush() != nil {
			_ = cmd.Process.Kill()
			break
		}
		if err != nil {
			break
		}
		n, err = output.Read(buf)
	}
	if err := cmd.Wait(); err != nil && r.Context().Err() == nil {
		log.Printf("Movie: FFmpeg: %v", err)
	}
}
