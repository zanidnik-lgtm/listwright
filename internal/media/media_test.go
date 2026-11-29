package media

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) (lib, outside string, s *Server) {
	t.Helper()
	base := t.TempDir()
	lib = filepath.Join(base, "lib")
	outside = filepath.Join(base, "outside")
	write(t, filepath.Join(lib, "Artist", "Album", "01.mp3"), "0123456789")
	write(t, filepath.Join(lib, "Artist", "Album", "02.dsf"), "dsd")
	write(t, filepath.Join(lib, "Artist", "notes.txt"), "text")
	write(t, filepath.Join(outside, "secret.mp3"), "SECRET")
	write(t, filepath.Join(base, "lib-evil", "x.mp3"), "SIBLING")
	return lib, outside, New(func() []string { return []string{lib} })
}

func get(s *Server, url string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, url, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func TestServesAKnownFileWithRanges(t *testing.T) {
	lib, _, s := setup(t)
	url, err := s.URL(lib, "Artist/Album/01.mp3")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(url, Prefix) || strings.Contains(url, "01.mp3") {
		t.Fatalf("url %q should be opaque", url)
	}
	rec := get(s, url)
	if rec.Code != 200 || rec.Body.String() != "0123456789" || rec.Header().Get("Content-Type") != "audio/mpeg" {
		t.Fatalf("full: %d %q %q", rec.Code, rec.Body.String(), rec.Header().Get("Content-Type"))
	}
	if rec.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatal("no Accept-Ranges")
	}
	rec = get(s, url, "Range", "bytes=3-5")
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "345" {
		t.Fatalf("range: %d %q", rec.Code, rec.Body.String())
	}
	if get(s, url, "Range", "bytes=-4").Body.String() != "6789" {
		t.Fatal("suffix range")
	}
	if u2, _ := s.URL(lib, "Artist/Album/01.mp3"); u2 != url {
		t.Fatal("same file should keep its id")
	}
}

func TestRefusesAnythingOutsideTheLibrary(t *testing.T) {
	lib, outside, s := setup(t)
	bad := []string{
		"../outside/secret.mp3",
		"Artist/../../outside/secret.mp3",
		`..\outside\secret.mp3`,
		"Artist/Album/../../../outside/secret.mp3",
		"/etc/passwd",
		`\Windows\win.ini`,
		filepath.Join(outside, "secret.mp3"),
		"C:/Windows/win.ini",
		"Artist/Album/01.mp3:stream",
		"Artist/.. /../outside/secret.mp3",
		"../lib-evil/x.mp3", // a sibling folder that starts with the same name
		"",
		".",
		"Artist/Album/01.mp3\x00.txt",
		"Artist/Album", // a directory
		"nothere.mp3",
	}
	for _, rel := range bad {
		if _, err := s.URL(lib, rel); err == nil {
			t.Errorf("URL(%q) was accepted", rel)
		}
		if _, err := Resolve([]string{lib}, lib, rel); err == nil {
			t.Errorf("Resolve(%q) was accepted", rel)
		}
	}
	// A root that is not a known library.
	if _, err := s.URL(outside, "secret.mp3"); err == nil {
		t.Error("an unknown root was accepted")
	}
	if _, err := s.URL(filepath.Dir(lib), "outside/secret.mp3"); err == nil {
		t.Error("the parent of a library was accepted as a root")
	}
}

func TestRefusesFormatsTheWebViewCannotPlay(t *testing.T) {
	lib, _, s := setup(t)
	for _, rel := range []string{"Artist/Album/02.dsf", "Artist/notes.txt"} {
		if _, err := s.URL(lib, rel); err == nil {
			t.Errorf("%s was accepted", rel)
		}
	}
	for _, ext := range []string{"mp3", "m4a", "aac", "flac", "wav", "ogg", "opus", "MP3"} {
		if !Playable("x." + ext) {
			t.Errorf(".%s should preview", ext)
		}
	}
	for _, ext := range []string{"dsf", "dff", "ape", "wma", "alac", "aif", "txt", ""} {
		if Playable("x." + ext) {
			t.Errorf(".%s should not preview", ext)
		}
	}
}

func TestSymlinkOutOfTheLibraryIsRefused(t *testing.T) {
	lib, outside, s := setup(t)
	link := filepath.Join(lib, "Artist", "link.mp3")
	if err := os.Symlink(filepath.Join(outside, "secret.mp3"), link); err != nil {
		t.Skipf("cannot make symlinks here: %v", err)
	}
	if _, err := s.URL(lib, "Artist/link.mp3"); err == nil {
		t.Fatal("a symlink to a file outside the library was accepted")
	}
	dirLink := filepath.Join(lib, "Artist", "dirlink")
	if err := os.Symlink(outside, dirLink); err != nil {
		t.Skipf("cannot make directory symlinks here: %v", err)
	}
	if _, err := s.URL(lib, "Artist/dirlink/secret.mp3"); err == nil {
		t.Fatal("a symlinked folder leading outside the library was accepted")
	}
}

func TestSymlinkInsideTheLibraryIsFine(t *testing.T) {
	lib, _, s := setup(t)
	link := filepath.Join(lib, "Artist", "inside.mp3")
	if err := os.Symlink(filepath.Join(lib, "Artist", "Album", "01.mp3"), link); err != nil {
		t.Skipf("cannot make symlinks here: %v", err)
	}
	if _, err := s.URL(lib, "Artist/inside.mp3"); err != nil {
		t.Fatalf("a symlink inside the library was refused: %v", err)
	}
}

func TestHandlerRejectsForgedRequests(t *testing.T) {
	lib, outside, s := setup(t)
	url, _ := s.URL(lib, "Artist/Album/01.mp3")
	secret := filepath.ToSlash(filepath.Join(outside, "secret.mp3"))
	for _, p := range []string{
		"/media/",
		"/media/../../etc/passwd",
		"/media/" + strings.Repeat("0", 32),
		"/media/" + secret,
		"/media/../" + secret,
		"/media/%2e%2e/secret.mp3",
		"/media/" + url[len(Prefix):] + "/extra",
		"/media/" + strings.ToUpper(url[len(Prefix):]),
		"/other/" + url[len(Prefix):],
	} {
		rec := get(s, p)
		if rec.Code != http.StatusNotFound {
			body, _ := io.ReadAll(rec.Body)
			t.Errorf("GET %s = %d %q, want 404", p, rec.Code, body)
		}
	}
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest(m, url, nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s = %d, want 405", m, rec.Code)
		}
	}
}

func TestIdStopsWorkingWhenTheLibraryIsForgotten(t *testing.T) {
	lib, _, _ := setup(t)
	roots := []string{lib}
	s := New(func() []string { return roots })
	url, err := s.URL(lib, "Artist/Album/01.mp3")
	if err != nil {
		t.Fatal(err)
	}
	if get(s, url).Code != 200 {
		t.Fatal("should serve")
	}
	roots = nil
	if get(s, url).Code != http.StatusNotFound {
		t.Fatal("served a file after its library was no longer known")
	}
}

func TestIdStopsWorkingWhenTheFileBecomesALinkOutside(t *testing.T) {
	lib, outside, s := setup(t)
	p := filepath.Join(lib, "Artist", "Album", "01.mp3")
	url, _ := s.URL(lib, "Artist/Album/01.mp3")
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.mp3"), p); err != nil {
		t.Skipf("cannot make symlinks here: %v", err)
	}
	if rec := get(s, url); rec.Code != http.StatusNotFound {
		t.Fatalf("served %d %q after the file was swapped for a link", rec.Code, rec.Body.String())
	}
}
