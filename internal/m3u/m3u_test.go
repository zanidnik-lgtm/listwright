package m3u

import (
	"strings"
	"testing"

	"github.com/zanidnik-lgtm/listwright/internal/library"
)

func TestTrackPath(t *testing.T) {
	cases := []struct {
		dir, track string
		s          Style
		want       string
	}{
		{"MUSIC", "MUSIC/Björk/Homogenic/01 Hunter.flac", Style{}, "Björk/Homogenic/01 Hunter.flac"},
		{"MUSIC", "MUSIC/A/b.mp3", Style{Backslash: true}, `A\b.mp3`},
		{"MUSIC", "MUSIC/A/b.mp3", Style{FromRoot: true}, "/MUSIC/A/b.mp3"},
		{"MUSIC", "MUSIC/A/b.mp3", Style{FromRoot: true, Backslash: true}, `\MUSIC\A\b.mp3`},
		{"", "MUSIC/A/b.mp3", Style{}, "MUSIC/A/b.mp3"},
		{"MUSIC/Playlists", "MUSIC/A/b.mp3", Style{}, "../A/b.mp3"},
	}
	for _, c := range cases {
		got, err := TrackPath(c.dir, c.track, c.s)
		if err != nil || got != c.want {
			t.Errorf("TrackPath(%q, %q, %+v) = %q, %v; want %q", c.dir, c.track, c.s, got, err, c.want)
		}
	}
}

func TestRender(t *testing.T) {
	tracks := []library.Track{{Path: "MUSIC/A/b.mp3", Title: "Song", Artist: "Band"}}

	got, _ := Render("MUSIC", tracks, Style{Ext: ".m3u8", Extended: true, CRLF: true})
	if want := "#EXTM3U\r\n#EXTINF:-1,Band - Song\r\nA/b.mp3\r\n"; string(got) != want {
		t.Errorf("extended CRLF:\n%q\nwant\n%q", got, want)
	}

	got, _ = Render("MUSIC", tracks, Style{BOM: true})
	if want := string([]byte{0xEF, 0xBB, 0xBF}) + "A/b.mp3\n"; string(got) != want {
		t.Errorf("plain BOM LF: %q, want %q", got, want)
	}
}

func TestParseRoundTrip(t *testing.T) {
	tracks := []library.Track{{Path: "MUSIC/x/1.flac", Title: "a"}, {Path: "MUSIC/y/2.flac", Title: "b"}}
	data, _ := Render("MUSIC", tracks, Style{BOM: true, Extended: true, CRLF: true})
	got := Parse(data)
	if strings.Join(got, "|") != "x/1.flac|y/2.flac" {
		t.Errorf("Parse = %v", got)
	}
}

func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{
		`AC/DC: Live?`: "AC_DC_ Live_",
		"  Chill.  ":   "Chill",
		"":             "playlist",
		"Sigur Rós":    "Sigur Rós",
	} {
		if got := SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
}
