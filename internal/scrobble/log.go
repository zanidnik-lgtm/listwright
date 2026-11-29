// Package scrobble reads the player's Audioscrobbler portable-player log
// (.scrobbler.log, format 1.1) and submits the listened plays to Last.fm.
//
// Format, as documented by the Audioscrobbler portable player spec and
// Rockbox's scrobbler plugin: header lines start with "#" (#AUDIOSCROBBLER/1.1,
// #TZ/UNKNOWN or #TZ/UTC, #CLIENT/...); every play is one tab-separated line:
// artist, album, title, track number, duration in seconds, rating (L listened,
// S skipped), unix timestamp, optional MusicBrainz track id.
package scrobble

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

const bom = "\xef\xbb\xbf"

// Play is one listened track. Timestamp is real UTC unix time.
type Play struct {
	Artist, Album, Title string
	TrackNumber          int
	Duration             int
	Timestamp            int64
	MBID                 string
}

// BadLine is a line that could not be read as a play.
type BadLine struct {
	Line   int // 1-based
	Text   string
	Reason string
}

// Log is a parsed log. Plays holds the listened (L) lines only.
type Log struct {
	Plays   []Play
	Skipped int // S lines, never scrobbled
	Bad     []BadLine
	TZ      string // "UNKNOWN" or "UTC" (as the header says), "" if absent
	Client  string
}

// ParseLog reads a log. loc converts the player's local clock time to UTC when
// the header says #TZ/UNKNOWN (nil means the computer's local zone); it is
// not used for #TZ/UTC. A bad line never fails the file.
func ParseLog(r io.Reader, loc *time.Location) (*Log, error) {
	if loc == nil {
		loc = time.Local
	}
	out := &Log{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	n := 0
	for sc.Scan() {
		n++
		line := sc.Text()
		if n == 1 {
			line = strings.TrimPrefix(line, bom)
		}
		line = strings.TrimRight(line, "\r\n")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			switch {
			case strings.HasPrefix(line, "#TZ/"):
				out.TZ = strings.ToUpper(strings.TrimSpace(line[len("#TZ/"):]))
			case strings.HasPrefix(line, "#CLIENT/"):
				out.Client = strings.TrimSpace(line[len("#CLIENT/"):])
			}
			continue
		}
		f := strings.Split(line, "\t")
		bad := func(reason string) {
			out.Bad = append(out.Bad, BadLine{Line: n, Text: line, Reason: reason})
		}
		if len(f) < 7 {
			bad(fmt.Sprintf("expected at least 7 tab-separated fields, found %d", len(f)))
			continue
		}
		rating := strings.TrimSpace(f[5])
		if rating == "S" {
			out.Skipped++
			continue
		}
		if rating != "L" {
			bad("rating is neither L nor S")
			continue
		}
		artist, title := strings.TrimSpace(f[0]), strings.TrimSpace(f[2])
		if artist == "" || title == "" {
			bad("artist or title is empty")
			continue
		}
		ts, err := strconv.ParseInt(strings.TrimSpace(f[6]), 10, 64)
		if err != nil || ts <= 0 {
			bad("timestamp is missing or not a unix time")
			continue
		}
		if out.TZ != "UTC" {
			ts = localToUTC(ts, loc)
		}
		p := Play{
			Artist:      artist,
			Album:       strings.TrimSpace(f[1]),
			Title:       title,
			TrackNumber: atoiOr0(f[3]),
			Duration:    atoiOr0(f[4]),
			Timestamp:   ts,
		}
		if len(f) > 7 {
			p.MBID = strings.TrimSpace(f[7])
		}
		out.Plays = append(out.Plays, p)
	}
	if err := sc.Err(); err != nil {
		return out, fmt.Errorf("reading the scrobbler log: %w", err)
	}
	return out, nil
}

// ReadLogFile parses the log at path.
func ReadLogFile(path string, loc *time.Location) (*Log, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseLog(f, loc)
}

// ArchiveName is the name a finished log is renamed to; the caller renames.
func ArchiveName(now time.Time) string {
	return now.Format(".scrobbler-2006-01-02.log")
}

// localToUTC reads ts as a wall-clock time written as if it were UTC, and
// returns the real instant it names in loc.
func localToUTC(ts int64, loc *time.Location) int64 {
	w := time.Unix(ts, 0).UTC()
	return time.Date(w.Year(), w.Month(), w.Day(), w.Hour(), w.Minute(), w.Second(), 0, loc).Unix()
}

func atoiOr0(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 0 {
		return 0
	}
	return n
}
