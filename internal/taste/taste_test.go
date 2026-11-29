package taste

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/zanidnik-lgtm/listwright/internal/lastfm"
	"github.com/zanidnik-lgtm/listwright/internal/library"
)

func TestCleanTitle(t *testing.T) {
	same := [][2]string{
		{"Teardrop", "Teardrop - 2019 Remaster"},
		{"Teardrop", "Teardrop (Remastered 2011)"},
		{"Teardrop", "TEARDROP - Remastered 2011"},
		{"Hoppípolla", "Hoppipolla [Live]"},
		{"Hyperballad", "Hyperballad (feat. Someone)"},
		{"Hyperballad", "Hyperballad feat. Someone Else"},
		{"Hyperballad", "Hyperballad - Radio Edit"},
		{"Karma Police", "Karma Police (Live at Wembley)"},
		{"Roads", "Roads (2009)"},
		{"Angel", "Angel - Mono Version"},
		{"Song", "Song (Live) (Remastered)"},
		{"Ágætis byrjun", "Agaetis Byrjun"},
		{"Jóga", "Joga"},
	}
	for _, p := range same {
		if CleanTitle(p[0]) != CleanTitle(p[1]) {
			t.Errorf("%q -> %q but %q -> %q", p[0], CleanTitle(p[0]), p[1], CleanTitle(p[1]))
		}
	}
	different := [][2]string{
		{"Sour Times", "Sour Times - Nobody Loves Me"},
		{"Live and Let Die", "Let Die"},
		{"Angel", "Angel (Remix)"},
	}
	for _, p := range different {
		if CleanTitle(p[0]) == CleanTitle(p[1]) {
			t.Errorf("%q and %q were treated as the same", p[0], p[1])
		}
	}
	if CleanTitle("Live and Let Die") == "" || CleanTitle("(Live)") == "" || CleanTitle("[Remastered]") == "" {
		t.Error("a title was cleaned down to nothing")
	}
}

func TestArtistKeys(t *testing.T) {
	if !shares(ArtistKeys("Björk"), ArtistKeys("BJORK")) || !shares(ArtistKeys("The Beatles"), ArtistKeys("Beatles")) {
		t.Error("accent/case/the")
	}
	if !shares(ArtistKeys("Massive Attack feat. Horace Andy"), ArtistKeys("Massive Attack")) {
		t.Error("feat credit")
	}
	if !shares(ArtistKeys("Simon & Garfunkel"), ArtistKeys("Simon and Garfunkel")) {
		t.Error("& vs and")
	}
	if shares(ArtistKeys("Portishead"), ArtistKeys("Tricky")) {
		t.Error("unrelated artists share a key")
	}
}

var lib = []library.Track{
	{Path: "MUSIC/m/Mezzanine/02.mp3", Title: "Teardrop", Artist: "Massive Attack", Album: "Mezzanine", TrackNo: 2},
	{Path: "MUSIC/m/Mezzanine/03.mp3", Title: "Angel", Artist: "Massive Attack", Album: "Mezzanine", TrackNo: 3},
	{Path: "MUSIC/m/Protection/01.mp3", Title: "Protection", Artist: "Massive Attack", Album: "Protection", TrackNo: 1},
	{Path: "MUSIC/p/Dummy/02.mp3", Title: "Glory Box", Artist: "Portishead", Album: "Dummy", TrackNo: 2},
	{Path: "MUSIC/p/Dummy/03.mp3", Title: "Roads", Artist: "Portishead", Album: "Dummy", TrackNo: 3},
	{Path: "MUSIC/b/Post/02.mp3", Title: "Hyperballad", Artist: "Björk", Album: "Post", TrackNo: 2},
	{Path: "MUSIC/s/Agaetis/01.mp3", Title: "Svefn-g-englar", Artist: "Sigur Rós", Album: "Ágætis byrjun", TrackNo: 1},
	{Path: "MUSIC/m/Other/01.mp3", Title: "Teardrop", Artist: "Some Cover Band", Album: "Covers", TrackNo: 1},
}

func TestMatchAccentsNoiseAndArtistCheck(t *testing.T) {
	ix := NewIndex(lib[:8])
	seed := Seed{Name: "s", Tracks: []SeedTrack{
		{Artist: "Massive Attack", Title: "Teardrop - 2019 Remaster"}, // must pick Massive Attack, not the cover band
		{Artist: "BJORK", Title: "Hyperballad (Live)"},
		{Artist: "Sigur Ros", Title: "Svefn-g-englar - Remastered 2011"},
		{Artist: "Portishead", Title: "Sour Times"},               // not owned
		{Artist: "Nick Drake", Title: "Pink Moon"},                // not owned
		{Artist: "Massive Attack", Title: "Teardrop"},             // duplicate: the library has only one real copy by them
		{Artist: "Portishead", Title: "Glory Box (feat. Anyone)"}, // feat. stripped
	}}
	r := ix.Match(seed)
	if r.Matched != 4 || r.Total != 7 || len(r.Missing) != 3 {
		t.Fatalf("matched %d of %d, missing %v", r.Matched, r.Total, r.Missing)
	}
	if r.Present[0].Path != "MUSIC/m/Mezzanine/02.mp3" {
		t.Errorf("picked %s", r.Present[0].Path)
	}
	for _, m := range r.Missing {
		if m.Title == "Teardrop" && m.Artist == "Massive Attack" {
			return
		}
	}
	t.Errorf("duplicate seed track should be reported missing, got %v", r.Missing)
}

func TestMatchWithoutArtistAndByAlbum(t *testing.T) {
	ix := NewIndex(lib[:8])
	r := ix.Match(Seed{Tracks: []SeedTrack{{Title: "Teardrop", Album: "Covers"}}})
	if r.Matched != 1 || r.Present[0].Artist != "Some Cover Band" {
		t.Fatalf("album preference: %+v", r.Present)
	}
}

func TestParseText(t *testing.T) {
	p := ParseText("My list", "1. Massive Attack - Teardrop\n02) Björk – Hyperballad\r\nPortishead - Glory Box - Remastered\nno separator here\n\n")
	if p.Seed == nil || len(p.Seed.Tracks) != 3 || p.Skipped != 1 {
		t.Fatalf("%+v", p)
	}
	if p.Seed.Tracks[0] != (SeedTrack{Artist: "Massive Attack", Title: "Teardrop"}) || p.Seed.Tracks[1].Artist != "Björk" || p.Seed.Tracks[2].Title != "Glory Box - Remastered" {
		t.Errorf("tracks: %+v", p.Seed.Tracks)
	}
}

func TestSpotifyLinkIsExplainedNotFetched(t *testing.T) {
	p := ParseText("x", "https://open.spotify.com/playlist/37i9dQZF1DXcBWIGoYBM5M?si=abc")
	if !p.SpotifyLink || p.Seed != nil || !strings.Contains(p.Message, "Exportify") || !strings.Contains(p.Message, "Artist - Title") {
		t.Fatalf("%+v", p)
	}
	q := ParseText("x", "spotify:playlist:abc\nBjörk - Jóga")
	if !q.SpotifyLink || q.Seed == nil || len(q.Seed.Tracks) != 1 {
		t.Fatalf("mixed: %+v", q)
	}
}

func TestParseCSVExportify(t *testing.T) {
	csv := "\ufeff\"Track URI\",\"Track Name\",\"Album Name\",\"Artist Name(s)\",\"Release Date\"\n" +
		"spotify:track:1,\"Hyperballad\",\"Post\",\"Björk\",1995\n" +
		"spotify:track:2,\"Roads\",\"Dummy\",\"Portishead;Someone\",1994\n" +
		"spotify:track:3,,\"x\",\"y\",1\n"
	p, err := ParseCSV("Sunday", []byte(csv))
	if err != nil || p.Seed.Kind != "exportify" || len(p.Seed.Tracks) != 2 || p.Skipped != 1 {
		t.Fatalf("%+v %v", p, err)
	}
	if p.Seed.Tracks[1] != (SeedTrack{Artist: "Portishead", Title: "Roads", Album: "Dummy"}) {
		t.Errorf("%+v", p.Seed.Tracks[1])
	}
}

func TestParseCSVYouTubeMusicTakeout(t *testing.T) {
	csv := "Video ID,Song Title,Album Title,Artist Name 1,Artist Name 2\nabc,Teardrop,Mezzanine,Massive Attack,\ndef,Jóga,Homogenic,Björk,\n"
	p, err := ParseCSV("music library songs", []byte(csv))
	if err != nil || p.Seed.Kind != "ytmusic" || len(p.Seed.Tracks) != 2 || p.Seed.Tracks[0].Artist != "Massive Attack" {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestParseCSVDetectsColumnsAndFailsLoudly(t *testing.T) {
	p, err := ParseCSV("x", []byte("TITLE,ARTIST\nRoads,Portishead\n"))
	if err != nil || p.Seed.Kind != "csv" || p.Seed.Tracks[0].Artist != "Portishead" {
		t.Fatalf("plain csv: %+v %v", p, err)
	}
	p, err = ParseCSV("x", []byte("Song Title\nRoads\n"))
	if err != nil || p.Message == "" {
		t.Fatalf("no artist column should be said: %+v %v", p, err)
	}
	_, err = ParseCSV("x", []byte("Video ID,Playlist video creation timestamp\nabc,2020\n"))
	if err == nil || !strings.Contains(err.Error(), "video IDs") {
		t.Fatalf("takeout playlist file: %v", err)
	}
	_, err = ParseCSV("x", []byte("foo,bar\n1,2\n"))
	if err == nil || !strings.Contains(err.Error(), "foo, bar") {
		t.Fatalf("unknown columns should be listed: %v", err)
	}
	if _, err := ParseCSV("x", []byte("")); err == nil {
		t.Error("empty file accepted")
	}
}

func TestOfflineBuildsOwnedAndMorePlaylists(t *testing.T) {
	ix := NewIndex(lib[:8])
	seeds := []Seed{{ID: "a", Name: "Late nights", Tracks: []SeedTrack{
		{Artist: "Massive Attack", Title: "Teardrop"}, {Artist: "Portishead", Title: "Roads"}, {Artist: "Nick Drake", Title: "Pink Moon"},
	}}, {ID: "b", Name: "Nothing owned", Tracks: []SeedTrack{{Artist: "Nobody", Title: "Nothing"}}}}
	ps := Offline(ix, seeds)
	if len(ps) != 2 {
		t.Fatalf("proposals: %+v", ps)
	}
	own, more := ps[0], ps[1]
	if own.Kind != "owned" || own.Total != 2 || len(own.Missing) != 1 || own.Missing[0].Artist != "Nick Drake" || !strings.Contains(own.Because, "2 of the 3") {
		t.Errorf("owned: %+v", own)
	}
	if own.Tracks[0].Title != "Teardrop" || own.Tracks[1].Title != "Roads" {
		t.Errorf("seed order not kept: %+v", own.Tracks)
	}
	if more.Kind != "more" {
		t.Fatalf("more: %+v", more)
	}
	for _, tr := range more.Tracks {
		if tr.Title == "Teardrop" && tr.Artist == "Massive Attack" || tr.Title == "Roads" {
			t.Errorf("a track already in the first playlist was repeated: %+v", tr)
		}
	}
}

// fakeSim answers from a table and counts questions; no network.
type fakeSim struct {
	similar map[string][]lastfm.Similar
	tags    map[string][]string
	asked   []string
	err     error
}

func (f *fakeSim) Similar(_ context.Context, a string, _ int) ([]lastfm.Similar, error) {
	f.asked = append(f.asked, a)
	if f.err != nil {
		return nil, f.err
	}
	return f.similar[a], nil
}
func (f *fakeSim) TopTags(_ context.Context, a string, _ int) ([]string, error) {
	return f.tags[a], f.err
}

func TestLastFMKeepsOnlySimilarArtistsInTheLibrary(t *testing.T) {
	ix := NewIndex(lib[:8])
	sim := &fakeSim{similar: map[string][]lastfm.Similar{
		"Massive Attack": {{Name: "Portishead", Match: 1}, {Name: "Tricky", Match: 0.9}, {Name: "Björk", Match: 0.3}, {Name: "Massive Attack", Match: 1}},
		"Nick Drake":     {{Name: "Sigur Rós", Match: 0.2}},
	}, tags: map[string][]string{"Massive Attack": {"trip-hop", "electronic"}, "Nick Drake": {"folk"}}}
	seed := Seed{ID: "a", Name: "Late nights", Tracks: []SeedTrack{{Artist: "Massive Attack", Title: "Teardrop"}, {Artist: "Massive Attack", Title: "Angel"}, {Artist: "Nick Drake", Title: "Pink Moon"}}}
	ps, err := LastFM(context.Background(), sim, ix, []Seed{seed}, LastFMOptions{UseTags: true})
	if err != nil || len(ps) != 1 {
		t.Fatalf("%+v %v", ps, err)
	}
	p := ps[0]
	if p.Kind != "lastfm" || !strings.Contains(p.Because, "Portishead") || strings.Contains(p.Because, "Tricky") {
		t.Errorf("because = %q (Tricky is not in the library; it must not be named)", p.Because)
	}
	if !strings.Contains(p.Because, "trip-hop") || !strings.Contains(p.Because, "Late nights") {
		t.Errorf("tags/seed missing from %q", p.Because)
	}
	for _, tr := range p.Tracks {
		if tr.Artist == "Massive Attack" {
			t.Errorf("a seed artist was suggested back: %+v", tr)
		}
	}
	if len(p.Tracks) == 0 || p.Tracks[0].Artist != "Portishead" {
		t.Errorf("best match should come first: %+v", p.Tracks)
	}
}

func TestLastFMStopsOnTheFirstBadKeyAndCapsQueries(t *testing.T) {
	ix := NewIndex(lib[:8])
	seed := Seed{ID: "a", Name: "s", Tracks: []SeedTrack{{Artist: "A", Title: "1"}, {Artist: "B", Title: "2"}, {Artist: "C", Title: "3"}}}
	sim := &fakeSim{err: lastfm.ErrBadKey}
	_, err := LastFM(context.Background(), sim, ix, []Seed{seed}, LastFMOptions{})
	if !errors.Is(err, lastfm.ErrBadKey) || len(sim.asked) != 1 {
		t.Fatalf("err = %v, asked %v", err, sim.asked)
	}
	var tracks []SeedTrack
	for i := 0; i < 100; i++ {
		tracks = append(tracks, SeedTrack{Artist: fmt.Sprintf("Artist %d", i), Title: "t"})
	}
	sim2 := &fakeSim{similar: map[string][]lastfm.Similar{}}
	seeds := []Seed{{ID: "x", Name: "x", Tracks: tracks}, {ID: "y", Name: "y", Tracks: tracks}}
	LastFM(context.Background(), sim2, ix, seeds, LastFMOptions{SeedArtists: 50, MaxArtists: 10})
	if len(sim2.asked) != 10 {
		t.Errorf("asked %d artists, cap is 10", len(sim2.asked))
	}
}

func TestLastFMNothingSimilarInLibrary(t *testing.T) {
	ix := NewIndex(lib[:8])
	sim := &fakeSim{similar: map[string][]lastfm.Similar{"Nick Drake": {{Name: "Unknown Band", Match: 1}}}}
	_, err := LastFM(context.Background(), sim, ix, []Seed{{ID: "a", Name: "s", Tracks: []SeedTrack{{Artist: "Nick Drake", Title: "x"}}}}, LastFMOptions{})
	if !errors.Is(err, ErrNothingSimilar) {
		t.Fatalf("err = %v", err)
	}
}

func TestInterleaveSpreadsArtistsAndAlbums(t *testing.T) {
	a := []library.Track{{Path: "a1", Album: "X"}, {Path: "a2", Album: "X"}, {Path: "a3", Album: "Y"}}
	b := []library.Track{{Path: "b1", Album: "Z"}, {Path: "b2", Album: "Z"}}
	got := interleave([][]library.Track{a, b}, 2, 10)
	var ps []string
	for _, t := range got {
		ps = append(ps, t.Path)
	}
	if strings.Join(ps, ",") != "a1,b1,a3,b2" { // two per artist; A's second comes from another album
		t.Errorf("order = %v", ps)
	}
	if len(interleave([][]library.Track{a, b}, 6, 3)) != 3 {
		t.Error("limit")
	}
}
