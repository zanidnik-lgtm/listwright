// Package taste turns what a person already likes (a pasted tracklist, an
// Exportify or YouTube Music CSV) into playlists built from the music on their
// player. Matching is offline and accent-insensitive; the optional Last.fm
// engine only widens the list of artists to look for. There is no AI model
// here, and no Spotify API.
package taste

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// SeedTrack is one track a person likes. Artist may be empty.
type SeedTrack struct {
	Artist string `json:"artist"`
	Title  string `json:"title"`
	Album  string `json:"album,omitempty"`
}

// Seed is one source of taste: a pasted list or an imported file.
type Seed struct {
	ID     string      `json:"id"`
	Name   string      `json:"name"`
	Kind   string      `json:"kind"` // "list", "exportify", "ytmusic" or "csv"
	Tracks []SeedTrack `json:"tracks"`
}

// Parsed is the result of reading pasted text or a file.
type Parsed struct {
	Seed        *Seed  `json:"seed"`        // nil when nothing usable was found
	Skipped     int    `json:"skipped"`     // lines that were not "Artist - Title"
	SpotifyLink bool   `json:"spotifyLink"` // the text held a Spotify link
	Message     string `json:"message"`     // what to tell the person, "" when all is well
}

// SpotifyMessage explains why a Spotify link is not read: Listwright does not
// call the Spotify API.
const SpotifyMessage = "Listwright does not connect to Spotify, so it cannot read a playlist link. " +
	"Export the playlist with Exportify (exportify.app) and import the CSV file here, " +
	"or paste the track list itself: one \"Artist - Title\" per line."

var (
	spotifyRe = regexp.MustCompile(`(?i)(open\.spotify\.com/|spotify:(playlist|album|track):|spotify\.link/)`)
	numberRe  = regexp.MustCompile(`^\s*\d{1,4}\s*[.)\]:-]\s+`)
	dashRe    = regexp.MustCompile(`\s+[-–—‒]\s+`)
)

// ParseText reads a plain tracklist, one "Artist - Title" per line. A leading
// "12." or "12)" is ignored. A Spotify link is not read; it sets SpotifyLink
// and Message instead.
func ParseText(name, text string) Parsed {
	var p Parsed
	seed := &Seed{Name: name, Kind: "list"}
	if strings.TrimSpace(seed.Name) == "" {
		seed.Name = "Pasted list"
	}
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if spotifyRe.MatchString(line) {
			p.SpotifyLink = true
			continue
		}
		line = numberRe.ReplaceAllString(line, "")
		loc := dashRe.FindStringIndex(line)
		if loc == nil {
			p.Skipped++
			continue
		}
		artist, title := strings.TrimSpace(line[:loc[0]]), strings.TrimSpace(line[loc[1]:])
		if artist == "" || title == "" {
			p.Skipped++
			continue
		}
		seed.Tracks = append(seed.Tracks, SeedTrack{Artist: artist, Title: title})
	}
	if len(seed.Tracks) > 0 {
		p.Seed = seed
	}
	switch {
	case p.SpotifyLink && p.Seed == nil:
		p.Message = SpotifyMessage
	case p.SpotifyLink:
		p.Message = SpotifyMessage + " The lines that were not links were read."
	case p.Seed == nil && p.Skipped > 0:
		p.Message = fmt.Sprintf("None of the %d lines looked like \"Artist - Title\".", p.Skipped)
	case p.Seed == nil:
		p.Message = "Nothing to read: paste one \"Artist - Title\" per line."
	case p.Skipped > 0:
		p.Message = fmt.Sprintf("%d line(s) were not \"Artist - Title\" and were skipped.", p.Skipped)
	}
	return p
}

// Column names seen in the files people export, lower-case.
var (
	titleCols  = []string{"track name", "song title", "song name", "title", "track title", "track", "song", "name"}
	artistCols = []string{"artist name(s)", "artist name", "artist names", "artist name 1", "artist(s)", "artists", "artist"}
	albumCols  = []string{"album name", "album title", "album"}
)

func pick(idx map[string]int, names []string) int {
	for _, n := range names {
		if i, ok := idx[n]; ok {
			return i
		}
	}
	return -1
}

// ParseCSV reads an Exportify export (Track Name, Artist Name(s) ...) or a
// Google Takeout "music library songs" file from YouTube Music (Song Title,
// Artist Name 1 ...). It looks at the header to see which columns are there
// and says which columns it found when none fit. A Takeout playlist file that
// only holds video IDs has no titles and is explained, not guessed at.
func ParseCSV(name string, data []byte) (Parsed, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	head, err := r.Read()
	if err != nil {
		return Parsed{}, errors.New("that file is empty or is not a CSV")
	}
	idx := map[string]int{}
	var cols []string
	for i, c := range head {
		c = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(c, "\ufeff")))
		cols = append(cols, c)
		if _, dup := idx[c]; !dup {
			idx[c] = i
		}
	}
	ti, ai, bi := pick(idx, titleCols), pick(idx, artistCols), pick(idx, albumCols)
	if ti < 0 {
		if _, ok := idx["video id"]; ok {
			return Parsed{}, errors.New("this looks like a YouTube Music playlist file from Google Takeout: it only lists video IDs, with no song titles. " +
				"Use the \"music library songs\" file from the same export instead, or paste the tracklist")
		}
		return Parsed{}, fmt.Errorf("no song-title column found. The columns in this file are: %s. Listwright looks for a column such as Track Name or Song Title", strings.Join(cols, ", "))
	}
	kind := "csv"
	if _, ok := idx["track uri"]; ok {
		kind = "exportify"
	} else if _, ok := idx["artist name(s)"]; ok {
		kind = "exportify"
	}
	if _, ok := idx["song title"]; ok {
		kind = "ytmusic"
	} else if _, ok := idx["artist name 1"]; ok {
		kind = "ytmusic"
	}
	seed := &Seed{Name: strings.TrimSpace(name), Kind: kind}
	if seed.Name == "" {
		seed.Name = "Imported file"
	}
	var p Parsed
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			p.Skipped++
			continue
		}
		get := func(i int) string {
			if i < 0 || i >= len(rec) {
				return ""
			}
			return strings.TrimSpace(rec[i])
		}
		title := get(ti)
		if title == "" {
			p.Skipped++
			continue
		}
		artist := get(ai)
		if k := strings.IndexAny(artist, ";"); k >= 0 { // Exportify joins credits with ";"
			artist = strings.TrimSpace(artist[:k])
		}
		seed.Tracks = append(seed.Tracks, SeedTrack{Artist: artist, Title: title, Album: get(bi)})
	}
	if len(seed.Tracks) == 0 {
		return Parsed{}, errors.New("the file has a header but no songs in it")
	}
	p.Seed = seed
	if ai < 0 {
		p.Message = "No artist column was found, so tracks are matched by title alone."
	}
	if p.Skipped > 0 {
		p.Message = strings.TrimSpace(fmt.Sprintf("%s %d row(s) without a title were skipped.", p.Message, p.Skipped))
	}
	return p, nil
}
