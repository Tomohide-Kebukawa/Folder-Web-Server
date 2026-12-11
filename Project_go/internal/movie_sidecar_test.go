package internal

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestMovieSidecarTracks(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "movies")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"映画.mp4", "映画.srt", "映画.eng.SRT", "映画.ja-JP.srt", "別の映画.ja.srt", "映画.notes.srt", "映画.fr.srt"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("映画.srt", filepath.Join(dir, "映画.de.srt")); err != nil {
		t.Fatal(err)
	}
	sidecars := movieSidecars{folders: map[string]string{"share": root}, ignores: []string{`\.fr\.srt$`}, moviePath: "/share/movies/映画.mp4"}
	got := make(map[string]string)
	for _, track := range sidecars.tracks() {
		got[track.File] = track.Tags.Language
	}
	want := map[string]string{"映画.srt": "", "映画.eng.SRT": "en", "映画.ja-JP.srt": "ja"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("found sidecars %v, want %v", got, want)
	}
	for _, name := range []string{"../映画.srt", "nested/映画.srt", "別の映画.ja.srt", "映画.fr.srt"} {
		if _, ok := sidecars.match(name); ok {
			t.Errorf("unrelated subtitle %q matched the movie", name)
		}
	}
}
