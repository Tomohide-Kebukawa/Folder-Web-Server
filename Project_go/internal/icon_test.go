package internal

import (
	"bytes"
	"crypto/md5"
	"fmt"
	"html/template"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestFolderHTMLUsesSharedHashURLsOnFirstRequest(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "nested")
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"first.txt", "copy.txt", "other.txt", "broken.txt"} {
		if err := os.WriteFile(filepath.Join(directory, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	sharedPNG, otherPNG := testIconPNG(t, 1), testIconPNG(t, 2)
	var loads atomic.Int32
	cached := newIconCache(1, func(source string) ([]byte, error) {
		loads.Add(1)
		switch filepath.Base(source) {
		case "other.txt":
			return otherPNG, nil
		case "broken.txt":
			return nil, os.ErrInvalid
		default:
			return sharedPNG, nil
		}
	})
	folder, err := template.ParseFiles("../../ServerSample/Templates/folder.html")
	if err != nil {
		t.Fatal(err)
	}
	folders := map[string]string{"root": root}
	errorPage := template.Must(template.New("404").Parse("not found"))
	listing := HandleObjectRequest(folders, &ServerConfig{}, cached, folder, folder, errorPage)
	response := httptest.NewRecorder()
	listing(response, httptest.NewRequest(http.MethodGet, "/root/nested/", nil))
	html := response.Body.String()
	sharedURL, otherURL := testIconURL(sharedPNG), testIconURL(otherPNG)
	sharedSrc, otherSrc := "../.."+sharedURL, "../.."+otherURL
	if response.Code != http.StatusOK || strings.Count(html, `src="`+sharedSrc+`"`) != 2 ||
		!strings.Contains(html, `src="`+otherSrc+`"`) || !strings.Contains(html, `src="./broken.txt.icon"`) ||
		!strings.Contains(html, `data-icon-fallback="./copy.txt.icon"`) || strings.Contains(html, "?hash=1") {
		t.Fatalf("unexpected first folder listing: %s", html)
	}
	for _, mount := range []string{"", "/xvirus/Download2"} {
		page := &url.URL{Scheme: "https", Host: "example.test", Path: mount + "/root/nested/"}
		for _, src := range []string{sharedSrc, otherSrc} {
			resolved := page.ResolveReference(&url.URL{Path: src})
			if expected := mount + strings.TrimPrefix(src, "../.."); resolved.Path != expected {
				t.Fatalf("icon URL resolves to %q, want %q", resolved.Path, expected)
			}
		}
	}
	for _, png := range []struct {
		url  string
		data []byte
	}{{sharedURL, sharedPNG}, {otherURL, otherPNG}} {
		icon := testIconRequests(root, cached)(png.url)
		if icon.Code != http.StatusOK || !bytes.Equal(icon.Body.Bytes(), png.data) {
			t.Fatalf("listing URL %s did not serve its image", png.url)
		}
	}
	if len(cached.icons) != 1 {
		t.Fatalf("expected cache to retain one image, got %d", len(cached.icons))
	}
	before := loads.Load()
	listing(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/root/nested/", nil))
	if loads.Load() != before+1 {
		t.Fatal("known hashes for evicted images should be reused when rendering the listing")
	}
}

func TestIconCacheDeduplicatesAndRestoresEvictedIcons(t *testing.T) {
	root := t.TempDir()
	first, second, third := testIconPNG(t, 1), testIconPNG(t, 2), testIconPNG(t, 3)
	pngs := map[string][]byte{"one": first, "copy": first, "two": second, "three": third}
	for name := range pngs {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	loads := make(map[string]int)
	cache := newIconCache(2, func(source string) ([]byte, error) {
		name := filepath.Base(source)
		loads[name]++
		return pngs[name], nil
	})
	request := testIconRequests(root, cache)
	for _, name := range []string{"one", "copy", "two"} {
		response := request("/root/" + name + ".icon?hash=1")
		if response.Code != http.StatusFound || response.Header().Get("Location") != testIconURL(pngs[name]) {
			t.Fatalf("unexpected redirect for %s: %d %q", name, response.Code, response.Header().Get("Location"))
		}
	}
	if len(cache.icons) != 2 {
		t.Fatalf("expected two distinct cached icons, got %d", len(cache.icons))
	}
	firstIcon := cache.icons[fmt.Sprintf("%x", md5.Sum(first))]
	lastRequested := firstIcon.lastRequested
	response := request(testIconURL(first))
	if response.Code != http.StatusOK || !bytes.Equal(response.Body.Bytes(), first) || !firstIcon.lastRequested.After(lastRequested) {
		t.Fatal("hash lookup did not serve the first icon and refresh its access time")
	}
	request("/root/three.icon?hash=1")
	if len(cache.icons) != 2 || cache.icons[fmt.Sprintf("%x", md5.Sum(second))] != nil {
		t.Fatal("the least recently requested image should have been evicted")
	}
	response = request(testIconURL(second))
	if response.Code != http.StatusOK || !bytes.Equal(response.Body.Bytes(), second) || loads["two"] != 2 || len(cache.icons) != 2 {
		t.Fatal("a hash lookup should regenerate its evicted image within the cache limit")
	}
	response = request("/icon/root/two")
	if response.Code != http.StatusOK || !bytes.Equal(response.Body.Bytes(), second) || loads["two"] != 2 {
		t.Fatal("the legacy /icon/ source URL should serve the shared cached image")
	}
}

func TestIconSourceFallbackAfterChange(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "icon %2F")
	if err := os.WriteFile(source, nil, 0600); err != nil {
		t.Fatal(err)
	}
	oldPNG, changedPNG := testIconPNG(t, 1), testIconPNG(t, 2)
	currentPNG := oldPNG
	load := func(string) ([]byte, error) { return currentPNG, nil }
	cache := newIconCache(1, load)
	request := testIconRequests(root, cache)
	sourceURL := "/root/icon%20%252F.icon"
	if response := request(sourceURL + "?hash=1"); response.Header().Get("Location") != testIconURL(oldPNG) {
		t.Fatalf("initial hash URL: %q", response.Header().Get("Location"))
	}
	currentPNG = changedPNG
	if err := os.WriteFile(source, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if response := request(sourceURL + "?hash=1"); response.Header().Get("Location") != testIconURL(changedPNG) {
		t.Fatalf("updated hash URL: %q", response.Header().Get("Location"))
	}
	if response := request(testIconURL(oldPNG)); response.Code != http.StatusNotFound || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("the evicted hash must not serve the new PNG: %d", response.Code)
	}
	for _, response := range []*httptest.ResponseRecorder{
		request(sourceURL),
		testIconRequests(root, newIconCache(0, load))(sourceURL + "?hash=1"),
	} {
		if response.Code != http.StatusOK || !bytes.Equal(response.Body.Bytes(), changedPNG) {
			t.Fatalf("the direct source request should serve the new PNG: %d", response.Code)
		}
	}
}

func TestIconCacheSharesConcurrentLoads(t *testing.T) {
	source := t.TempDir()
	info, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	data := testIconPNG(t, 1)
	var loads atomic.Int32
	cache := newIconCache(1, func(string) ([]byte, error) {
		loads.Add(1)
		return data, nil
	})
	var callers sync.WaitGroup
	for range 16 {
		callers.Add(1)
		go func() {
			defer callers.Done()
			icon, err := cache.forSource(source, info)
			if err != nil || icon == nil || !bytes.Equal(icon.png, data) {
				t.Errorf("could not retrieve the shared icon: %v", err)
			}
		}()
	}
	callers.Wait()
	if loads.Load() != 1 {
		t.Fatalf("expected one generation, got %d", loads.Load())
	}
}

func testIconRequests(root string, cache *IconCache) func(string) *httptest.ResponseRecorder {
	handler := iconHandler(map[string]string{"root": root}, cache, 60, template.Must(template.New("404").Parse("not found")))
	return func(url string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		handler(response, httptest.NewRequest(http.MethodGet, url, nil))
		return response
	}
}

func testIconPNG(t *testing.T, red uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.SetRGBA(0, 0, color.RGBA{R: red, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func testIconURL(data []byte) string {
	return fmt.Sprintf("/icon/%x.png", md5.Sum(data))
}
