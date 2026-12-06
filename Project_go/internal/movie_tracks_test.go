package internal

import "testing"

func TestMoviePlaybackTrackPreferences(t *testing.T) {
	makeTrack := func(index int, language string, isDefault bool) movieTrack {
		track := movieTrack{Index: index}
		track.Tags.Language = language
		if isDefault {
			track.Disposition.Default = 1
		}
		return track
	}
	japanese := makeTrack(1, "jpn", false)
	english := makeTrack(2, "eng", true)
	japaneseSubtitle := makeTrack(3, "ja-JP", false)
	englishSubtitle := makeTrack(4, "eng", true)
	french := makeTrack(5, "fra", false)
	for _, tt := range []struct {
		name                    string
		settings                MoviePlaybackConfig
		audio, subtitles        []movieTrack
		wantAudio, wantSubtitle int
	}{
		{"Japanese takes priority over marked default", MoviePlaybackConfig{}, []movieTrack{english, japanese}, []movieTrack{englishSubtitle, japaneseSubtitle}, 1, -1},
		{"English with Japanese subtitles", MoviePlaybackConfig{}, []movieTrack{english}, []movieTrack{englishSubtitle, japaneseSubtitle}, 2, 3},
		{"English with English subtitles", MoviePlaybackConfig{}, []movieTrack{english}, []movieTrack{englishSubtitle}, 2, 4},
		{"No supported subtitle language", MoviePlaybackConfig{}, []movieTrack{english}, []movieTrack{makeTrack(6, "spa", true)}, 2, -1},
		{"Custom language order", MoviePlaybackConfig{AudioLanguages: []string{"fr", "en"}}, []movieTrack{english, french}, []movieTrack{japaneseSubtitle}, 5, -1},
		{"Always show preferred subtitles", MoviePlaybackConfig{Subtitles: "always", SubtitleLanguages: []string{"en"}}, []movieTrack{japanese}, []movieTrack{japaneseSubtitle, englishSubtitle}, 1, 4},
		{"Disable automatic subtitles", MoviePlaybackConfig{Subtitles: "off"}, []movieTrack{english}, []movieTrack{japaneseSubtitle}, 2, -1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			audio, subtitle := tt.settings.selectTracks(tt.audio, tt.subtitles)
			index := func(track *movieTrack) int {
				if track == nil {
					return -1
				}
				return track.Index
			}
			if index(audio) != tt.wantAudio || index(subtitle) != tt.wantSubtitle {
				t.Fatalf("selected audio %d and subtitle %d, want %d and %d", index(audio), index(subtitle), tt.wantAudio, tt.wantSubtitle)
			}
		})
	}
}
