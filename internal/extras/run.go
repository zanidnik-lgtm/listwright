package extras

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/zanidnik-lgtm/listwright/internal/coverart"
	"github.com/zanidnik-lgtm/listwright/internal/drive"
	"github.com/zanidnik-lgtm/listwright/internal/lookup"
	"github.com/zanidnik-lgtm/listwright/internal/lyrics"
)

// Clients are the online services a run may ask. A nil one is not used.
type Clients struct {
	Lyrics *lyrics.Client
	Cover  *coverart.Client
}

// Progress is reported while Run works.
type Progress struct {
	Phase   string `json:"phase"` // "lyrics" or "art"
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Current string `json:"current"`
}

// Entry is the outcome for one track.
type Entry struct {
	Kind   string `json:"kind"`
	Path   string `json:"path"`   // the track (lyrics) or the album folder (cover), relative to the root
	Label  string `json:"label"`  // "Artist - Title"
	Status string `json:"status"` // found, notfound, skipped
	Detail string `json:"detail,omitempty"`
}

// Result is what Run did. Nothing is hidden: everything that was not found or
// was skipped is listed (up to a cap) with the reason.
type Result struct {
	LyricsFound    int  `json:"lyricsFound"`
	LyricsNotFound int  `json:"lyricsNotFound"`
	LyricsSkipped  int  `json:"lyricsSkipped"`
	ArtFound       int  `json:"artFound"`
	ArtNotFound    int  `json:"artNotFound"`
	ArtSkipped     int  `json:"artSkipped"`
	Cancelled      bool `json:"cancelled"`

	Found         []Entry `json:"found"`
	Unmatched     []Entry `json:"unmatched"`
	UnmatchedMore int     `json:"unmatchedMore"`
	Error         string  `json:"error,omitempty"`
}

const (
	foundCap     = 300
	unmatchedCap = 1500
	flushEvery   = 25
)

func (r *Result) add(e Entry) {
	switch e.Status {
	case "found":
		if len(r.Found) < foundCap {
			r.Found = append(r.Found, e)
		}
	default:
		if len(r.Unmatched) < unmatchedCap {
			r.Unmatched = append(r.Unmatched, e)
		} else {
			r.UnmatchedMore++
		}
	}
}

// lrcBytes makes the file's content: UTF-8 without a byte-order mark, ending in a newline.
func lrcBytes(text string) []byte {
	text = strings.ToValidUTF8(text, "\uFFFD")
	text = strings.TrimPrefix(text, "\uFEFF")
	text = strings.TrimRight(text, "\r\n\t ")
	return []byte(text + "\n")
}

// Run looks up the tracks the plan lists and writes what it finds. Cancelling
// ctx stops it; what was written is recorded. report may be nil.
func (p *Plan) Run(ctx context.Context, c Clients, report func(Progress)) (res Result) {
	res.Found, res.Unmatched = []Entry{}, []Entry{}
	d, err := drive.Open(p.Root)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	dirty := 0
	flush := func() {
		if dirty == 0 {
			return
		}
		if ferr := d.Flush(); ferr != nil {
			if res.Error == "" {
				res.Error = "could not save the record of what was added: " + ferr.Error()
			}
			return
		}
		dirty = 0
	}
	defer flush()

	if p.Options.Lyrics && c.Lyrics != nil {
		var todo []trackInfo
		for _, t := range p.tracks {
			if !t.hasLRC && t.artist != "" && t.title != "" {
				todo = append(todo, t)
			}
		}
		for i, t := range todo {
			if ctx.Err() != nil {
				res.Cancelled = true
				break
			}
			label := t.artist + " - " + t.title
			if report != nil {
				report(Progress{Phase: "lyrics", Done: i, Total: len(todo), Current: label})
			}
			e := Entry{Kind: KindLyrics, Path: t.rel, Label: label}
			r, ferr := c.Lyrics.Find(ctx, lyrics.Track{Artist: t.artist, Title: t.title, Album: t.album, Duration: t.duration})
			switch {
			case ferr == nil:
			case errors.Is(ferr, context.Canceled) || errors.Is(ferr, context.DeadlineExceeded):
				res.Cancelled = true
			case errors.Is(ferr, lookup.ErrOffline) || errors.Is(ferr, lookup.ErrBusy):
				res.Error = ferr.Error() + " Nothing more was looked up."
			default:
				e.Status, e.Detail = "skipped", ferr.Error()
				res.LyricsSkipped++
				res.add(e)
				continue
			}
			if res.Cancelled || res.Error != "" {
				break
			}
			switch {
			case r.Instrumental:
				e.Status, e.Detail = "skipped", "listed as instrumental: no lyrics to write"
				res.LyricsSkipped++
			case r.Ambiguous:
				e.Status, e.Detail = "skipped", "several versions match and the track's length could not be read, so none was taken"
				res.LyricsSkipped++
			case !r.Found():
				e.Status = "notfound"
				res.LyricsNotFound++
			default:
				rel := filepath.ToSlash(lrcPath(t.rel))
				werr := d.WriteFetched(rel, lrcBytes(r.Text), KindLyrics, lyrics.Source)
				switch {
				case errors.Is(werr, drive.ErrNotOurs):
					e.Status, e.Detail = "skipped", "a .lrc file is already there (not Listwright's): left alone"
					res.LyricsSkipped++
				case werr != nil:
					e.Status, e.Detail = "skipped", "could not write: "+werr.Error()
					res.LyricsSkipped++
				default:
					e.Status = "found"
					if r.Synced {
						e.Detail = "synced"
					} else {
						e.Detail = "plain text"
					}
					res.LyricsFound++
					dirty++
					if dirty >= flushEvery {
						flush()
					}
				}
			}
			res.add(e)
		}
		if report != nil && !res.Cancelled && res.Error == "" {
			report(Progress{Phase: "lyrics", Done: len(todo), Total: len(todo)})
		}
	}
	if p.Options.Cover && c.Cover != nil && !res.Cancelled && res.Error == "" {
		p.runCover(ctx, c, d, &res, report, &dirty, flush)
	}
	return res
}

// runCover fetches the front cover of each album that has none and writes it as cover.jpg.
func (p *Plan) runCover(ctx context.Context, c Clients, d *drive.Drive, res *Result, report func(Progress), dirty *int, flush func()) {
	for i, al := range p.albums {
		if ctx.Err() != nil {
			res.Cancelled = true
			return
		}
		label := al.artist + " - " + al.album
		if report != nil {
			report(Progress{Phase: "art", Done: i, Total: len(p.albums), Current: label})
		}
		e := Entry{Kind: KindCover, Path: al.dir, Label: label}
		r, ferr := c.Cover.Find(ctx, al.artist, al.album)
		switch {
		case ferr == nil:
		case errors.Is(ferr, context.Canceled) || errors.Is(ferr, context.DeadlineExceeded):
			res.Cancelled = true
			return
		case errors.Is(ferr, lookup.ErrOffline) || errors.Is(ferr, lookup.ErrBusy):
			res.Error = ferr.Error() + " Nothing more was looked up."
			return
		default:
			e.Status, e.Detail = "skipped", ferr.Error()
			res.ArtSkipped++
			res.add(e)
			continue
		}
		switch {
		case !r.Found():
			e.Status = "notfound"
			if r.NoCover {
				e.Detail = "MusicBrainz knows the album, but the Cover Art Archive has no front cover for it"
			} else {
				e.Detail = "no confident match in MusicBrainz"
			}
			res.ArtNotFound++
		default:
			rel := "cover.jpg"
			if al.dir != "" {
				rel = al.dir + "/cover.jpg"
			}
			switch werr := d.WriteFetched(rel, r.JPEG, KindCover, coverart.Source); {
			case errors.Is(werr, drive.ErrNotOurs):
				e.Status, e.Detail = "skipped", "a cover.jpg is already there (not Listwright's): left alone"
				res.ArtSkipped++
			case werr != nil:
				e.Status, e.Detail = "skipped", "could not write: "+werr.Error()
				res.ArtSkipped++
			default:
				e.Status, e.Detail = "found", "cover.jpg, 500 px, from the Cover Art Archive"
				res.ArtFound++
				if *dirty++; *dirty >= flushEvery {
					flush()
				}
			}
		}
		res.add(e)
	}
	if report != nil {
		report(Progress{Phase: "art", Done: len(p.albums), Total: len(p.albums)})
	}
}
