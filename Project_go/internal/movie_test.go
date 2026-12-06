package internal

import (
	"html"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMoviePageURLsKeepReverseProxyPrefix(t *testing.T) {
	root := t.TempDir()
	name := "動画 100%+#.mp4"
	if err := os.Mkdir(filepath.Join(root, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "nested", name), nil, 0600); err != nil {
		t.Fatal(err)
	}

	page := template.Must(template.New("movie").Parse("{{.WS_Link}}\n{{.WS_BaseURL}}\n{{.WS_HLSPlayerURL}}"))
	handler := HandleMoviePage(map[string]string{"share": root}, &ServerConfig{}, page, page)
	backendPath := (&url.URL{Path: "/share/nested/" + name + moviePageSuffix}).EscapedPath()
	response := httptest.NewRecorder()
	handler(response, httptest.NewRequest(http.MethodGet, backendPath, nil))
	if response.Code != http.StatusOK {
		t.Fatalf("movie page returned %d", response.Code)
	}

	publicPage, err := url.Parse("https://example.test/xvirus/Download2" + backendPath)
	if err != nil {
		t.Fatal(err)
	}
	links := strings.Split(response.Body.String(), "\n")
	for i, expected := range []url.URL{
		{Path: "/xvirus/Download2/share/nested/" + name},
		{Path: "/xvirus/Download2/share/nested/", Fragment: name},
		{Path: "/xvirus/Download2/__movie_hls/hls.light.min.js"},
	} {
		resolved, err := publicPage.Parse(html.UnescapeString(links[i]))
		if err != nil {
			t.Fatal(err)
		}
		if resolved.Path != expected.Path || resolved.Fragment != expected.Fragment {
			t.Errorf("link %d resolved to %s, want %s", i, resolved, expected.String())
		}
	}
}
