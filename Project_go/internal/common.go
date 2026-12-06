// common.go
//
// 共通関数と共通構造体はここでまとめてする
//

package internal

import (
	"html/template"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"mime"
)

//==================== 共通構造体 ====================//

// ServerConfigはsettings.jsonの構造を定義します。
type ServerConfig struct {
	Config struct {
		Server struct {
			Port int `json:"port"`
			DLNAEnabled bool `json:"dlnaEnabled"`
			MoviePlayback MoviePlaybackConfig `json:"moviePlayback"`
			ImageMaxAge int `json:"imageMaxAge"` // 画像のキャッシュ時間（秒）
			IconCacheMaxEntries int `json:"iconCacheMaxEntries"`
		} `json:"server"`
		Templates map[string]string `json:"templates"`
		Temporary string
	} `json:"config"`
	Folders []string `json:"folders"`
	Ignores []string `json:"ignores"`
}

// NotFoundDataは404テンプレートに渡されるデータを定義します。
type NotFoundData struct {
	WS_Link string
}

// WS_Object はフォルダリスト内の1つの項目を表す
type WS_FileEntry struct {
	WS_Name			string
	WS_Link			string
	WS_Size			string
	WS_LastMod		string
	WS_IsDirectory	bool
	WS_IsMovie		bool
	WS_IsImage		bool
	WS_IconPath		template.URL
	WS_IconURL		template.URL
}

// FolderDataはフォルダテンプレートに渡されるデータを定義します。
type FolderData struct {
	WS_Title		string
	WS_Link			string
	WS_ParentPath	string
	WS_Objects		[]WS_FileEntry
	WS_OptionType	string
	WS_OptionName	string
}

// ImageDataは画像表示テンプレートに渡されるデータを定義します。
type ImageData struct {
	WS_Title		template.URL
	WS_Link			template.URL
	WS_BaseURL		template.URL
	WS_CurrentIndex	int
	WS_ImagePaths	[]string
	WS_ImageFile	string
}

// ImageDataは画像表示テンプレートに渡されるデータを定義します。
type MarkdownData struct {
	WS_Title		template.URL
	WS_Link			template.URL
	WS_BaseURL		template.URL
	WS_Content		template.HTML
}

// VideoTemplateDataは動画表示テンプレートに渡されるデータを定義します。
type VideoTemplateData struct {
	WS_Title	string
	WS_Link		string
	WS_BaseURL	template.URL
	WS_DirectType string
	WS_HLSPlayerURL string
}


//==================== 共通関数 ====================//

// getRequestedPathはセキュリティ上の問題を防止するために、リクエストされたパスを正規化します。
func getRequestedPath(r *http.Request) string {
	path := strings.TrimPrefix(r.URL.Path, "/")
	path, _ = url.PathUnescape(path) // URLデコード
	path = filepath.Clean(path)
	if path == "." {
		return ""
	}
	return path
}

var movieMIMETypes = map[string]string{
	".avi":  "video/x-msvideo",
	".flv":  "video/x-flv",
	".m4v":  "video/mp4",
	".m2ts": "video/mp2t",
	".mkv":  "video/x-matroska",
	".mov":  "video/quicktime",
	".mpeg": "video/mpeg",
	".mpg":  "video/mpeg",
	".mp4":  "video/mp4",
	".ogg":  "video/ogg",
	".ogv":  "video/ogg",
	".swf":  "application/x-shockwave-flash",
	".ts":   "video/mp2t",
	".webm": "video/webm",
	".wmv":  "video/x-ms-wmv",
}

// IsMovieFileはファイルが動画ファイルであるかどうかをチェックします。
func IsMovieFile(path string) bool {
	return movieMIME(path) != ""
}

func movieMIME(path string) string {
	return movieMIMETypes[strings.ToLower(filepath.Ext(path))]
}

// isImageFileはファイルが画像ファイルであるかどうかをチェックします。
func isImageFile(path string) bool {
	mimeType := mime.TypeByExtension(filepath.Ext(path))
	return strings.HasPrefix(mimeType, "image/")
}
