// Command listwright makes and manages playlists for Sony NW-A50-series players
// connected over USB as a drive.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"time"

	"github.com/zanidnik-lgtm/listwright/internal/drive"
	"github.com/zanidnik-lgtm/listwright/internal/library"
	"github.com/zanidnik-lgtm/listwright/internal/m3u"
	"github.com/zanidnik-lgtm/listwright/internal/probe"
	"github.com/zanidnik-lgtm/listwright/internal/rules"
)

// maxTracks is the player's limit per playlist (Sony NW-A50 help guide).
const maxTracks = 999

const usage = `listwright - playlists for Sony NW-A50-series players

usage:
  listwright scan  <drive> [--json out.json]     list what is on the player
  listwright probe <drive> [--dry-run]           write test playlists to find the format the player accepts
  listwright build <drive> <rules.json> [--dry-run] [--force]
                                              write smart playlists from a rules file
  listwright clean <drive> [--dry-run]           remove every file listwright wrote

<drive> is the player's internal memory or its microSD card as mounted on the
computer, e.g. E:\ on Windows or /Volumes/WALKMAN on macOS. Run once per
storage: the player cannot mix tracks from both in one playlist.
`

func main() {
	if len(os.Args) < 3 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	cmd, root := os.Args[1], os.Args[2]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	dry := fs.Bool("dry-run", false, "show what would be written, write nothing")
	force := fs.Bool("force", false, "replace playlists listwright did not write")
	jsonOut := fs.String("json", "", "write the scanned library to this file")

	// Allow flags before and after positional arguments.
	var args []string
	rest := os.Args[3:]
	for {
		fs.Parse(rest)
		rest = fs.Args()
		if len(rest) == 0 {
			break
		}
		args = append(args, rest[0])
		rest = rest[1:]
	}

	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		fail(fmt.Errorf("%s is not a folder - is the player connected?", root))
	}

	var err error
	switch cmd {
	case "scan":
		err = scan(root, *jsonOut)
	case "probe":
		err = runProbe(root, *dry)
	case "build":
		if len(args) < 1 {
			fail(fmt.Errorf("build needs a rules file"))
		}
		err = build(root, args[0], *dry, *force)
	case "clean":
		err = clean(root, *dry)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "listwright:", err)
	os.Exit(1)
}

func load(root string) ([]library.Track, error) {
	tracks, problems, err := library.Scan(root)
	if err != nil {
		return nil, err
	}
	if len(problems) > 0 {
		fmt.Fprintf(os.Stderr, "%d file(s) had unreadable tags and are listed by file name\n", len(problems))
	}
	return tracks, nil
}

// musicDir is the folder playlists go in: MUSIC if the drive has one.
func musicDir(root string) string {
	if fi, err := os.Stat(filepath.Join(root, "MUSIC")); err == nil && fi.IsDir() {
		return "MUSIC"
	}
	return ""
}

func scan(root, jsonOut string) error {
	tracks, err := load(root)
	if err != nil {
		return err
	}
	formats, genres := map[string]int{}, map[string]int{}
	untagged := 0
	for _, t := range tracks {
		formats[t.Format]++
		g := t.Genre
		if g == "" {
			g = "(no genre)"
		}
		genres[g]++
		if !t.Tagged {
			untagged++
		}
	}
	fmt.Printf("%d tracks, %d without readable tags\n\nformats:\n", len(tracks), untagged)
	printCounts(formats, 0)
	fmt.Println("\ngenres:")
	printCounts(genres, 15)
	if jsonOut != "" {
		data, err := json.MarshalIndent(tracks, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(jsonOut, data, 0o644); err != nil {
			return err
		}
		fmt.Println("\nlibrary written to", jsonOut)
	}
	return nil
}

func printCounts(m map[string]int, top int) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]] != m[keys[j]] {
			return m[keys[i]] > m[keys[j]]
		}
		return keys[i] < keys[j]
	})
	for i, k := range keys {
		if top > 0 && i == top {
			fmt.Printf("  ... and %d more\n", len(keys)-top)
			break
		}
		fmt.Printf("  %6d  %s\n", m[k], k)
	}
}

func runProbe(root string, dry bool) error {
	tracks, err := load(root)
	if err != nil {
		return err
	}
	if len(tracks) == 0 {
		return fmt.Errorf("no music found on %s - copy a few tracks over first", root)
	}
	picked := probe.Pick(tracks, 3)
	vs := probe.Variants(musicDir(root))
	d, err := drive.Open(root)
	if err != nil {
		return err
	}
	for _, v := range vs {
		data, err := m3u.Render(v.Dir, picked, v.Style)
		if err != nil {
			return err
		}
		if err := put(d, path.Join(v.Dir, probe.FileName(v)), data, dry, false); err != nil {
			return err
		}
	}
	return put(d, "LISTWRIGHT PROBE KEY.txt", []byte(probe.Key(vs, picked)), dry, false)
}

func build(root, rulesPath string, dry, force bool) error {
	f, err := rules.Load(rulesPath)
	if err != nil {
		return err
	}
	tracks, err := load(root)
	if err != nil {
		return err
	}
	style := m3u.Default
	if f.Style != nil {
		style = *f.Style
	}
	dir := f.Dir
	if dir == "" {
		dir = musicDir(root)
	}
	d, err := drive.Open(root)
	if err != nil {
		return err
	}
	now := time.Now()
	for _, r := range f.Playlists {
		list := r.Apply(tracks, now)
		if len(list) == 0 {
			fmt.Printf("skipped  %s: no tracks match\n", r.Name)
			continue
		}
		if len(list) > maxTracks {
			fmt.Printf("note     %s: %d tracks match, the player takes %d - keeping the first %d\n",
				r.Name, len(list), maxTracks, maxTracks)
			list = list[:maxTracks]
		}
		data, err := m3u.Render(dir, list, style)
		if err != nil {
			return err
		}
		rel := path.Join(dir, m3u.SafeName(r.Name)+style.Ext)
		if err := put(d, rel, data, dry, force); err != nil {
			return err
		}
		fmt.Printf("         %d tracks\n", len(list))
	}
	return nil
}

func clean(root string, dry bool) error {
	d, err := drive.Open(root)
	if err != nil {
		return err
	}
	if dry {
		fmt.Println("would remove every file listed in", drive.ManifestName)
		return nil
	}
	removed, err := d.Clean()
	for _, r := range removed {
		fmt.Println("removed ", r)
	}
	return err
}

func put(d *drive.Drive, rel string, data []byte, dry, force bool) error {
	if dry {
		fmt.Println("would write", rel)
		return nil
	}
	if err := d.Write(rel, data, force); err != nil {
		return err
	}
	fmt.Println("wrote   ", rel)
	return nil
}
