package internal

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"html/template"
	"image/png"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// HandleIconRequest serves both source URLs and content-addressed icon URLs.
func HandleIconRequest(resolvedFolders map[string]string, config *ServerConfig, cache *IconCache, err404Tmpl *template.Template) http.HandlerFunc {
	return iconHandler(resolvedFolders, cache, config.Config.Server.ImageMaxAge, err404Tmpl)
}

func iconHandler(resolvedFolders map[string]string, cache *IconCache, imageMaxAge int, err404Tmpl *template.Template) http.HandlerFunc {
	hashCacheControl := fmt.Sprintf("private, max-age=%d, immutable", max(0, imageMaxAge))
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if hash := iconURLHash(r.URL.Path); hash != "" {
			icon := cache.byHash(hash)
			if icon == nil {
				if source := cache.sourceForHash(hash); source != "" {
					if info := statIconSource(source); info != nil {
						icon, _ = cache.forSource(source, info)
					}
				}
			}
			if icon == nil || icon.hash != hash {
				writeIconError(w, r, http.StatusNotFound, err404Tmpl)
				return
			}
			w.Header().Set("Cache-Control", hashCacheControl)
			w.Header().Set("ETag", `"`+hash+`"`)
			serveIcon(w, r, icon)
			return
		}

		originalPath, ok := strings.CutSuffix(r.URL.Path, ".icon")
		if !ok {
			originalPath, ok = strings.CutPrefix(r.URL.Path, "/icon/")
		}
		if !ok {
			writeIconError(w, r, http.StatusNotFound, err404Tmpl)
			return
		}
		root, relative, _ := strings.Cut(strings.TrimPrefix(path.Clean("/"+originalPath), "/"), "/")
		resolvedRoot, ok := resolvedFolders[root]
		if !ok {
			writeIconError(w, r, http.StatusNotFound, err404Tmpl)
			return
		}
		source := filepath.Join(resolvedRoot, filepath.FromSlash(relative))
		info := statIconSource(source)
		if info == nil {
			writeIconError(w, r, http.StatusNotFound, err404Tmpl)
			return
		}

		icon, err := cache.forSource(source, info)
		if err != nil {
			log.Printf("アイコンの取得に失敗しました: %v", err)
			writeIconError(w, r, http.StatusInternalServerError, err404Tmpl)
			return
		}
		if cache.limit > 0 && r.URL.Query().Get("hash") == "1" {
			http.Redirect(w, r, iconHashURL(icon.hash), http.StatusFound)
			return
		}
		serveIcon(w, r, icon)
	}
}

func iconHashURL(hash string) string {
	return "/icon/" + hash + ".png"
}

func iconURLHash(urlPath string) string {
	name, prefixed := strings.CutPrefix(urlPath, "/icon/")
	hash, suffixed := strings.CutSuffix(name, ".png")
	if !prefixed || !suffixed || len(hash) != 32 || hash != strings.ToLower(hash) {
		return ""
	}
	if _, err := hex.DecodeString(hash); err != nil {
		return ""
	}
	return hash
}

func statIconSource(source string) os.FileInfo {
	info, err := os.Stat(source)
	if err != nil || (!info.Mode().IsRegular() && !info.IsDir()) {
		return nil
	}
	return info
}

func serveIcon(w http.ResponseWriter, r *http.Request, icon *cachedIcon) {
	w.Header().Set("Content-Type", "image/png")
	http.ServeContent(w, r, icon.hash+".png", time.Time{}, bytes.NewReader(icon.png))
}

func writeIconError(w http.ResponseWriter, r *http.Request, status int, err404Tmpl *template.Template) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	err404Tmpl.Execute(w, NotFoundData{WS_Link: r.URL.Path})
}

func getIconPNG(filePath string) ([]byte, error) {
	output, err := exec.Command("./Libraries/getIcon", filePath).Output()
	if err != nil {
		return nil, fmt.Errorf("getIcon %q: %w", filePath, err)
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(output)))
	if err != nil {
		return nil, fmt.Errorf("decode icon for %q: %w", filePath, err)
	}
	if _, err := png.DecodeConfig(bytes.NewReader(data)); err != nil {
		return nil, fmt.Errorf("invalid PNG for %q: %w", filePath, err)
	}
	return data, nil
}
