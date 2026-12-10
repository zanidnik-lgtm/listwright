package library

import (
	"os"
	"path/filepath"

	"github.com/dhowden/tag"
)

// MaxArtBytes is the biggest picture ReadArt returns: a larger one is left out
// of the side panel rather than sent to the window.
const MaxArtBytes = 6 << 20

// coverNames are the cover files looked for beside a track, best first.
var coverNames = []string{"cover.jpg", "cover.jpeg", "cover.png", "folder.jpg", "folder.jpeg", "folder.png"}

// ReadFile reads the tags of one audio file at a full path. Tags that cannot be
// read leave the title taken from the file name and return the error.
func ReadFile(path string) (Track, error) { return readTrack(path) }

// ReadArt returns the picture to show for the audio file at path: the one
// embedded in its tags, else a cover file in the same folder. It only reads. A
// track without a picture returns an empty mime. source is "embedded" or the
// cover file's name.
func ReadArt(path string) (mime string, data []byte, source string) {
	if f, err := os.Open(path); err == nil {
		m, terr := tag.ReadFrom(f)
		f.Close()
		if terr == nil {
			if p := m.Picture(); p != nil && len(p.Data) > 0 && len(p.Data) <= MaxArtBytes {
				if mt := imageMime(p.Data); mt != "" {
					return mt, p.Data, "embedded"
				}
			}
		}
	}
	dir := filepath.Dir(path)
	for _, name := range coverNames {
		fi, err := os.Stat(filepath.Join(dir, name))
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > MaxArtBytes {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		if mt := imageMime(b); mt != "" {
			return mt, b, name
		}
	}
	return "", nil, ""
}

// imageMime says "image/jpeg" or "image/png" from the bytes themselves;
// anything else is not shown.
func imageMime(b []byte) string {
	switch {
	case len(b) > 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return "image/jpeg"
	case len(b) > 8 && string(b[1:4]) == "PNG":
		return "image/png"
	}
	return ""
}
