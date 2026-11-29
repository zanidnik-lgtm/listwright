// Package media serves audio files to the window's preview player. It is the
// only place the app lets the page read a file, so it is strict: a file is
// served only if it lies inside a library the app knows (a scanned storage or a
// configured PC library folder), after symlinks are resolved, and only if it is
// an audio format the web view can play.
package media

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
)

// Prefix is the URL path the handler answers under.
const Prefix = "/media/"

// types are the formats WebView2 plays, with the Content-Type to serve.
var types = map[string]string{
	".mp3":  "audio/mpeg",
	".m4a":  "audio/mp4",
	".mp4":  "audio/mp4",
	".aac":  "audio/aac",
	".flac": "audio/flac",
	".wav":  "audio/wav",
	".ogg":  "audio/ogg",
	".opus": "audio/ogg",
}

// Playable reports whether the preview player can play a file with this name.
func Playable(name string) bool {
	_, ok := types[strings.ToLower(filepath.Ext(name))]
	return ok
}

// ErrNotAllowed is returned for anything the player may not serve. The reason
// is deliberately vague: the page learns nothing about files outside a library.
var ErrNotAllowed = errors.New("not a file in a known library")

// ErrFormat is returned for a file the web view cannot play.
var ErrFormat = errors.New("can't preview this format")

func fold(s string) string {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.ToLower(s)
	}
	return s
}

// within reports whether child is root or lies inside it (both already absolute
// and symlink-free).
func within(root, child string) bool {
	rel, err := filepath.Rel(fold(root), fold(child))
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// Resolve checks that rel (a path relative to root, forward slashes) names a
// playable regular file inside root, and that root is one of roots. It returns
// the real path of the file. Nothing is served on any failure.
func Resolve(roots []string, root, rel string) (string, error) {
	known := false
	for _, r := range roots {
		if r != "" && fold(filepath.Clean(r)) == fold(filepath.Clean(root)) {
			known = true
			break
		}
	}
	if !known || root == "" {
		return "", ErrNotAllowed
	}
	if rel == "" || strings.ContainsRune(rel, 0) || strings.ContainsAny(rel, ":") || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) {
		return "", ErrNotAllowed
	}
	slashed := strings.ReplaceAll(rel, `\`, "/")
	for _, seg := range strings.Split(slashed, "/") {
		// "..", ".", and on Windows "..  " or "... ", which the OS reads as "..".
		if seg != "" && strings.TrimRight(seg, " .") == "" {
			return "", ErrNotAllowed
		}
	}
	clean := path.Clean(slashed)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", ErrNotAllowed
	}
	if !Playable(clean) {
		return "", ErrFormat
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", ErrNotAllowed
	}
	if realRoot, err = filepath.Abs(realRoot); err != nil {
		return "", ErrNotAllowed
	}
	full := filepath.Join(realRoot, filepath.FromSlash(clean))
	real, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", ErrNotAllowed
	}
	if !within(realRoot, real) || fold(real) == fold(realRoot) {
		return "", ErrNotAllowed
	}
	fi, err := os.Stat(real)
	if err != nil || !fi.Mode().IsRegular() {
		return "", ErrNotAllowed
	}
	// A link inside the library can point at a file of another type.
	if !Playable(real) {
		return "", ErrFormat
	}
	return real, nil
}

type entry struct{ root, rel string }

// Server hands out opaque ids for files and serves them over HTTP.
type Server struct {
	allowed func() []string

	mu    sync.Mutex
	ids   map[string]entry
	byKey map[string]string
}

var idRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// New returns a Server. allowed lists the roots files may be served from; it is
// called on every request, so a library that is no longer known stops serving.
func New(allowed func() []string) *Server {
	return &Server{allowed: allowed, ids: map[string]entry{}, byKey: map[string]string{}}
}

// URL validates the file and returns the URL the page can load it from.
func (s *Server) URL(root, rel string) (string, error) {
	if _, err := Resolve(s.allowed(), root, rel); err != nil {
		return "", err
	}
	key := fold(filepath.Clean(root)) + "\x00" + fold(path.Clean(strings.ReplaceAll(rel, `\`, "/")))
	s.mu.Lock()
	defer s.mu.Unlock()
	if id, ok := s.byKey[key]; ok {
		return Prefix + id, nil
	}
	if len(s.ids) > 200000 { // far more than any library: start over rather than grow without bound
		s.ids, s.byKey = map[string]entry{}, map[string]string{}
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("no random ids: %w", err)
	}
	id := hex.EncodeToString(b[:])
	s.ids[id] = entry{root, rel}
	s.byKey[key] = id
	return Prefix + id, nil
}

// ServeHTTP answers GET and HEAD for /media/<id> with range support.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, Prefix)
	if !strings.HasPrefix(r.URL.Path, Prefix) || !idRe.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	e, ok := s.ids[id]
	s.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	real, err := Resolve(s.allowed(), e.root, e.rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(real)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", types[strings.ToLower(filepath.Ext(real))])
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeContent(w, r, "", fi.ModTime(), f)
}
