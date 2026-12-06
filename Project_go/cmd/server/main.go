package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"Project_go/internal"
)

func main() {
	// settings.jsonを読み込みます。
	filePath := "./settings.json"
	configFile, err := os.ReadFile(filePath)
	if err != nil {
		log.Fatalf("設定ファイルの読み込みに失敗しました: %v", err)
	}

	var config internal.ServerConfig
	config.Config.Server.ImageMaxAge = 604800 // 未指定時は7日間（秒）
	config.Config.Server.IconCacheMaxEntries = 100
	if err := json.Unmarshal(configFile, &config); err != nil {
		log.Fatalf("JSONのパースに失敗しました: %v", err)
	}
	if config.Config.Server.IconCacheMaxEntries < 0 {
		log.Fatal("config.server.iconCacheMaxEntries は0以上で指定してください")
	}

	// テンプレートファイルをパースします。
	indexTmpl, err := template.ParseFiles(config.Config.Templates["index"])
	if err != nil {
		log.Fatalf("indexテンプレートファイルのパースに失敗しました: %v", err)
	}
	folderTmpl, err := template.ParseFiles(config.Config.Templates["folder"])
	if err != nil {
		log.Fatalf("folderテンプレートファイルのパースに失敗しました: %v", err)
	}
	imageTmpl, err := template.ParseFiles(config.Config.Templates["image"])
	if err != nil {
		log.Fatalf("imageテンプレートファイルのパースに失敗しました: %v", err)
	}
	imageR2LTmpl, err := template.ParseFiles(config.Config.Templates["imageR2L"])
	if err != nil {
		log.Fatalf("imageR2Lテンプレートファイルのパースに失敗しました: %v", err)
	}
	imageU2DTmpl, err := template.ParseFiles(config.Config.Templates["imageU2D"])
	if err != nil {
		log.Fatalf("imageU2Dテンプレートファイルのパースに失敗しました: %v", err)
	}
	image360vrTmpl, err := template.ParseFiles(config.Config.Templates["image360VR"])
	if err != nil {
		log.Fatalf("image360VRテンプレートファイルのパースに失敗しました: %v", err)
	}
	// movieテンプレートを追加
	movieTmpl, err := template.ParseFiles(config.Config.Templates["movie"])
	if err != nil {
		log.Fatalf("movieテンプレートファイルのパースに失敗しました: %v", err)
	}
	// markdownテンプレートを追加
	markdownTmpl, err := template.ParseFiles(config.Config.Templates["markdown"])
	if err != nil {
		log.Fatalf("mdテンプレートファイルのパースに失敗しました: %v", err)
	}
	err404Tmpl, err := template.ParseFiles(config.Config.Templates["404"])
	if err != nil {
		log.Fatalf("404テンプレートファイルのパースに失敗しました: %v", err)
	}

	// サーバー起動時にフォルダパスを解決し、マップにキャッシュ
	resolvedFolders := internal.ResolveFolders(config.Folders)

	// HTTPハンドラを設定します。
	icons := internal.NewIconCache(config.Config.Server.IconCacheMaxEntries)
	iconHandler := internal.HandleIconRequest(resolvedFolders, &config, icons, err404Tmpl)
	objectHandler := internal.HandleObjectRequest(resolvedFolders, &config, icons, indexTmpl, folderTmpl, err404Tmpl)
	http.HandleFunc("/icon/", iconHandler)
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		requestedPath := getRequestedPath(r)

		// .iconで終わるリクエストはicon.goのハンドラにリダイレクト
		if strings.HasSuffix(requestedPath, ".icon") {
			iconHandler(w, r)
			return
		}

		// .image.htmlで終わるリクエストはimage.goのハンドラにリダイレクト
		if strings.HasSuffix(requestedPath, ".image.html") {
			internal.HandleImageRequest(resolvedFolders, &config, imageTmpl, imageR2LTmpl, imageU2DTmpl, image360vrTmpl, err404Tmpl)(w, r)
			return
		}

		// .movie.htmlで終わるリクエストはmovie.goのハンドラにリダイレクト
		if strings.HasSuffix(requestedPath, ".movie.html") {
			internal.HandleMoviePage(resolvedFolders, &config, movieTmpl, err404Tmpl)(w, r)
			return
		}
		
		// .htmlで終わらない動画ファイルへのリクエストはmovie.goのハンドラにリダイレクト
		if !strings.HasSuffix(requestedPath, ".html") && internal.IsMovieFile(requestedPath) {
			internal.HandleMovieStreaming(resolvedFolders, &config, err404Tmpl)(w, r)
			return
		}

		// hls/で始まるリクエストはmovie.goのハンドラにリダイレクト（これは現在無い仕様のはず）
		if strings.HasPrefix(requestedPath, "hls/") {
			internal.HandleMovieStreaming(resolvedFolders, &config, err404Tmpl)(w, r)
			return
		}

		// .sfwで終わるリクエストはmovie.goのハンドラにリダイレクト
		if strings.HasSuffix(strings.ToLower(requestedPath), ".swf") {
			internal.HandleMovieStreaming(resolvedFolders, &config, err404Tmpl)(w, r)
			return
		}

		// .mdで終わるリクエストはmovie.goのハンドラにリダイレクト
		if strings.HasSuffix(strings.ToLower(requestedPath), ".md") {
			internal.HandleMarkdownRequest(resolvedFolders, &config, markdownTmpl, err404Tmpl)(w, r)
			return
		}


		// それ以外のすべてのリクエストはobject.goのハンドラに渡す
		objectHandler(w, r)
	})

	// Webサーバーを起動します。
	port := fmt.Sprintf(":%d", config.Config.Server.Port)
	fmt.Printf("Web Server Start (port:%s)...\n", port)
	listener, err := net.Listen("tcp", port)
	if err != nil {
		log.Fatal(err)
	}
	if config.Config.Server.DLNAEnabled {
		internal.StartDLNA(http.DefaultServeMux, listener.Addr().(*net.TCPAddr).Port, resolvedFolders, config.Ignores)
	}
	log.Fatal(http.Serve(listener, nil))
}

// getRequestedPathはリクエストされたパスを正規化し、セキュリティ上の問題を回避します。
func getRequestedPath(r *http.Request) string {
	path := strings.TrimPrefix(r.URL.Path, "/")
	path, _ = url.PathUnescape(path) // URLデコードを行う
	path = filepath.Clean(path)
	if path == "." {
		return ""
	}
	return path
}
