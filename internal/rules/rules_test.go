package rules

import (
	"testing"
	"time"

	"github.com/zanidnik-lgtm/listwright/internal/library"
)

var now = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

var lib = []library.Track{
	{Path: "MUSIC/m/kind of blue/2.flac", Artist: "Miles Davis", Album: "Kind of Blue", Genre: "Jazz", Year: 1959, TrackNo: 2, Added: now.AddDate(0, 0, -100)},
	{Path: "MUSIC/m/kind of blue/1.flac", Artist: "Miles Davis", Album: "Kind of Blue", Genre: "Jazz", Year: 1959, TrackNo: 1, Added: now.AddDate(0, 0, -100)},
	{Path: "MUSIC/r/ok computer/1.mp3", Artist: "Radiohead", Album: "OK Computer", Genre: "Alternative", Year: 1997, TrackNo: 1, Added: now.AddDate(0, 0, -3), Format: "mp3"},
	{Path: "MUSIC/b/blue train/1.dsf", Artist: "John Coltrane", Album: "Blue Train", Genre: "jazz", Year: 1957, TrackNo: 1, Added: now.AddDate(0, 0, -10), Format: "dsf"},
	{Path: "MUSIC/untagged.mp3", Title: "untagged"},
}

func paths(ts []library.Track) []string {
	var out []string
	for _, t := range ts {
		out = append(out, t.Path)
	}
	return out
}

func TestApply(t *testing.T) {
	cases := []struct {
		name string
		r    Rule
		want []string
	}{
		{"genre is, case-insensitive, sorted by album artist/album/track",
			Rule{Conds: []Cond{{"genre", "is", "JAZZ"}}},
			[]string{"MUSIC/b/blue train/1.dsf", "MUSIC/m/kind of blue/1.flac", "MUSIC/m/kind of blue/2.flac"}},
		{"decade with gte+lte; untagged year never matches",
			Rule{Conds: []Cond{{"year", "gte", "1950"}, {"year", "lte", "1959"}}, Sort: "year"},
			[]string{"MUSIC/b/blue train/1.dsf", "MUSIC/m/kind of blue/1.flac", "MUSIC/m/kind of blue/2.flac"}},
		{"recently added, newest first",
			Rule{Conds: []Cond{{"added", "within_days", "30"}}, Sort: "added"},
			[]string{"MUSIC/r/ok computer/1.mp3", "MUSIC/b/blue train/1.dsf"}},
		{"any",
			Rule{Match: "any", Conds: []Cond{{"format", "is", "dsf"}, {"artist", "contains", "radio"}}},
			[]string{"MUSIC/b/blue train/1.dsf", "MUSIC/r/ok computer/1.mp3"}},
		{"limit", Rule{Conds: []Cond{{"genre", "is", "jazz"}}, Limit: 1},
			[]string{"MUSIC/b/blue train/1.dsf"}},
	}
	for _, c := range cases {
		got := paths(c.r.Apply(lib, now))
		if len(got) != len(c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: got %v, want %v", c.name, got, c.want)
				break
			}
		}
	}
}

func TestValidate(t *testing.T) {
	bad := []Rule{
		{},
		{Name: "x", Conds: []Cond{{"mood", "is", "happy"}}},
		{Name: "x", Conds: []Cond{{"genre", "gte", "a"}}},
		{Name: "x", Conds: []Cond{{"year", "is", "nineties"}}},
		{Name: "x", Sort: "rating"},
		{Name: "x", Match: "some"},
	}
	for _, r := range bad {
		if r.Validate() == nil {
			t.Errorf("%+v should not validate", r)
		}
	}
	if err := (Rule{Name: "ok", Conds: []Cond{{"added", "within_days", "7"}}}).Validate(); err != nil {
		t.Error(err)
	}
}

func TestFieldsAreAllValid(t *testing.T) {
	for _, f := range Fields() {
		for _, op := range f.Ops {
			v := "x"
			if f.Numeric {
				v = "5"
			}
			r := Rule{Name: "t", Conds: []Cond{{Field: f.Name, Op: op, Value: v}}}
			if err := r.Validate(); err != nil {
				t.Errorf("%s %s: %v", f.Name, op, err)
			}
		}
	}
}

func TestAccentInsensitiveStringOps(t *testing.T) {
	tracks := []library.Track{
		{Path: "MUSIC/b/1.flac", Artist: "Björk", Album: "Homogenic", Title: "Jóga"},
		{Path: "MUSIC/s/1.flac", Artist: "Sigur Rós", Album: "Ágætis Byrjun", Title: "Svefn-g-englar"},
		{Path: "MUSIC/m/1.flac", Artist: "Mötley Crüe", Album: "Dr. Feelgood", Title: "Kickstart My Heart"},
		{Path: "MUSIC/x/1.flac", Artist: "Bjork Tribute Band", Album: "Cover"},
	}
	cases := []struct {
		c    Cond
		want []string
	}{
		{Cond{"artist", "is", "bjork"}, []string{"MUSIC/b/1.flac"}},
		{Cond{"artist", "is", "BJÖRK"}, []string{"MUSIC/b/1.flac"}},
		{Cond{"album", "contains", "agaetis"}, []string{"MUSIC/s/1.flac"}},
		{Cond{"album", "is", "Agaetis Byrjun"}, []string{"MUSIC/s/1.flac"}},
		{Cond{"artist", "contains", "motley crue"}, []string{"MUSIC/m/1.flac"}},
		{Cond{"title", "contains", "joga"}, []string{"MUSIC/b/1.flac"}},
		{Cond{"artist", "contains", "björk"}, []string{"MUSIC/b/1.flac", "MUSIC/x/1.flac"}},
		{Cond{"artist", "not_contains", "bjork"}, []string{"MUSIC/m/1.flac", "MUSIC/s/1.flac"}},
		{Cond{"artist", "is_not", "Björk"}, []string{"MUSIC/m/1.flac", "MUSIC/s/1.flac", "MUSIC/x/1.flac"}},
	}
	for _, c := range cases {
		got := paths(Rule{Name: "t", Sort: "path", Conds: []Cond{c.c}}.Apply(tracks, now))
		if len(got) != len(c.want) {
			t.Errorf("%+v: got %v, want %v", c.c, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%+v: got %v, want %v", c.c, got, c.want)
				break
			}
		}
	}
}

func TestIsAndIsNotNeverBothTrue(t *testing.T) {
	tr := library.Track{Artist: "Björk"}
	is := cond(Cond{"artist", "is", "bjork"}, tr, now)
	not := cond(Cond{"artist", "is_not", "bjork"}, tr, now)
	if is == not {
		t.Fatalf("is=%v is_not=%v: they must be opposites", is, not)
	}
}
