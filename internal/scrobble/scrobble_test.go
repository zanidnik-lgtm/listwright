package scrobble

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zanidnik-lgtm/listwright/internal/lookup"
)

const sampleLog = bom + "#AUDIOSCROBBLER/1.1\r\n#TZ/UNKNOWN\r\n#CLIENT/Sony NW-A55 scrobbler 1.0\r\n" +
	"Radiohead\tOK Computer\tParanoid Android\t2\t383\tL\t1700000000\tabc-123\r\n" +
	"\r\n" +
	"Björk\t\tHyperballad\t\t321\tL\t1700000500\r\n" +
	"Portishead\tDummy\tGlory Box\t3\t305\tS\t1700000900\r\n" +
	"Broken line with no tabs\r\n" +
	"Air\tMoon Safari\tKelly Watch the Stars\t3\t225\tL\tnotatime\r\n" +
	"Air\tMoon Safari\tSexy Boy\t1\t298\tX\t1700001000\r\n" +
	"\tx\t\t1\t10\tL\t1700001100\r\n"

func TestParseLogUnknownTZ(t *testing.T) {
	loc := time.FixedZone("EET", 2*3600)
	l, err := ParseLog(strings.NewReader(sampleLog), loc)
	if err != nil {
		t.Fatal(err)
	}
	if l.TZ != "UNKNOWN" || l.Client != "Sony NW-A55 scrobbler 1.0" {
		t.Fatalf("header: %q %q", l.TZ, l.Client)
	}
	if len(l.Plays) != 2 || l.Skipped != 1 || len(l.Bad) != 4 {
		t.Fatalf("plays=%d skipped=%d bad=%d", len(l.Plays), l.Skipped, len(l.Bad))
	}
	p := l.Plays[0]
	// The wall clock 1700000000 (as if UTC) read in UTC+2 is two hours earlier in real time.
	if p.Timestamp != 1700000000-7200 {
		t.Fatalf("timestamp %d", p.Timestamp)
	}
	if p.Artist != "Radiohead" || p.Album != "OK Computer" || p.Title != "Paranoid Android" ||
		p.TrackNumber != 2 || p.Duration != 383 || p.MBID != "abc-123" {
		t.Fatalf("play %+v", p)
	}
	b := l.Plays[1]
	if b.Artist != "Björk" || b.Album != "" || b.TrackNumber != 0 || b.MBID != "" {
		t.Fatalf("play %+v", b)
	}
	wantLines := []int{8, 9, 10, 11}
	for i, bl := range l.Bad {
		if bl.Line != wantLines[i] || bl.Reason == "" {
			t.Fatalf("bad[%d] = %+v", i, bl)
		}
	}
}

func TestParseLogUTCIgnoresLocation(t *testing.T) {
	in := "#AUDIOSCROBBLER/1.1\n#TZ/UTC\nA\tB\tC\t1\t100\tL\t1700000000\n"
	l, err := ParseLog(strings.NewReader(in), time.FixedZone("X", 5*3600))
	if err != nil || len(l.Plays) != 1 || l.Plays[0].Timestamp != 1700000000 {
		t.Fatalf("%v %+v", err, l)
	}
}

func TestReadLogFileMissing(t *testing.T) {
	if _, err := ReadLogFile(t.TempDir()+"/nope.log", time.UTC); err == nil {
		t.Fatal("want error")
	}
}

func TestArchiveName(t *testing.T) {
	got := ArchiveName(time.Date(2026, 11, 30, 23, 59, 0, 0, time.UTC))
	if got != ".scrobbler-2026-11-30.log" {
		t.Fatal(got)
	}
}

func TestSignKnownVector(t *testing.T) {
	p := url.Values{}
	p.Set("method", "auth.getSession")
	p.Set("api_key", "KEY")
	p.Set("token", "TOK") // example test value, not a real credential
	p.Set("format", "json")
	p.Set("api_sig", "ignored")
	sum := md5.Sum([]byte("api_keyKEYmethodauth.getSessiontokenTOKSECRET"))
	want := hex.EncodeToString(sum[:])
	if got := Sign(p, "SECRET"); got != want {
		t.Fatalf("%s != %s", got, want)
	}
}

// fake is a Last.fm that records POSTed forms.
type fake struct {
	mu    sync.Mutex
	forms []url.Values
	reply func(n int, f url.Values) (int, string)
}

func (f *fake) server(t *testing.T) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method %s", r.Method)
		}
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		f.mu.Lock()
		f.forms = append(f.forms, r.PostForm)
		n := len(f.forms)
		f.mu.Unlock()
		code, body := f.reply(n, r.PostForm)
		w.WriteHeader(code)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(s.Close)
	return s
}

func okReply(n int, f url.Values) (int, string) {
	cnt := 0
	for k := range f {
		if strings.HasPrefix(k, "artist[") {
			cnt++
		}
	}
	if cnt == 1 {
		return 200, `{"scrobbles":{"@attr":{"accepted":1,"ignored":0},"scrobble":{"ignoredMessage":{"code":"0","#text":""}}}}`
	}
	return 200, fmt.Sprintf(`{"scrobbles":{"@attr":{"accepted":"%d","ignored":0},"scrobble":[]}}`, cnt)
}

func mkPlays(n int) []Play {
	var ps []Play
	for i := 0; i < n; i++ {
		ps = append(ps, Play{Artist: fmt.Sprintf("A%d", i), Title: fmt.Sprintf("T%d", i),
			Timestamp: int64(1700000000 + i), Album: "Alb", TrackNumber: i%9 + 1, Duration: 200})
	}
	return ps
}

func client(url string) *Client {
	return &Client{APIKey: "KEY", Secret: "SECRET", SessionKey: "SK123", BaseURL: url, Pause: time.Nanosecond} // example test value, not a real credential
}

func checkSig(t *testing.T, f url.Values) {
	t.Helper()
	got := f.Get("api_sig")
	f2 := url.Values{}
	for k, v := range f {
		f2[k] = v
	}
	f2.Del("api_sig")
	f2.Del("format")
	var names []string
	for k := range f2 {
		names = append(names, k)
	}
	sort.Strings(names)
	s := ""
	for _, k := range names {
		s += k + f2.Get(k)
	}
	sum := md5.Sum([]byte(s + "SECRET"))
	if got != hex.EncodeToString(sum[:]) {
		t.Fatalf("bad signature for %s", f.Get("method"))
	}
}

func TestBatching120(t *testing.T) {
	fk := &fake{reply: okReply}
	srv := fk.server(t)
	res, err := client(srv.URL).Scrobble(context.Background(), mkPlays(120))
	if err != nil {
		t.Fatal(err)
	}
	if res.Accepted != 120 || res.Batches != 3 || res.Ignored != 0 {
		t.Fatalf("%+v", res)
	}
	sizes := []int{50, 50, 20}
	for i, f := range fk.forms {
		n := 0
		for k := range f {
			if strings.HasPrefix(k, "artist[") {
				n++
			}
		}
		if n != sizes[i] {
			t.Fatalf("batch %d has %d", i, n)
		}
		if f.Get("method") != "track.scrobble" || f.Get("api_key") != "KEY" || f.Get("sk") != "SK123" || f.Get("format") != "json" {
			t.Fatalf("form %v", f)
		}
		checkSig(t, f)
	}
	first := fk.forms[0]
	if first.Get("artist[0]") != "A0" || first.Get("track[0]") != "T0" || first.Get("timestamp[0]") != "1700000000" ||
		first.Get("album[0]") != "Alb" || first.Get("trackNumber[0]") != "1" || first.Get("duration[0]") != "200" {
		t.Fatalf("fields %v", first)
	}
	if fk.forms[1].Get("artist[0]") != "A50" || fk.forms[2].Get("artist[19]") != "A119" {
		t.Fatal("batch contents shifted")
	}
	if _, ok := first["mbid[0]"]; ok {
		t.Fatal("mbid sent though empty")
	}
}

func TestOptionalFieldsOmitted(t *testing.T) {
	fk := &fake{reply: okReply}
	srv := fk.server(t)
	_, err := client(srv.URL).Scrobble(context.Background(), []Play{{Artist: "A", Title: "T", Timestamp: 5, MBID: "m-1"}})
	if err != nil {
		t.Fatal(err)
	}
	f := fk.forms[0]
	for _, k := range []string{"album[0]", "trackNumber[0]", "duration[0]"} {
		if _, ok := f[k]; ok {
			t.Fatalf("%s should be omitted", k)
		}
	}
	if f.Get("mbid[0]") != "m-1" {
		t.Fatal("mbid missing")
	}
}

func TestSingleScrobbleObjectAndIgnored(t *testing.T) {
	fk := &fake{reply: func(n int, f url.Values) (int, string) {
		return 200, `{"scrobbles":{"@attr":{"accepted":0,"ignored":1},"scrobble":{"ignoredMessage":{"code":"3","#text":"Timestamp too old"}}}}`
	}}
	srv := fk.server(t)
	res, err := client(srv.URL).Scrobble(context.Background(), mkPlays(1))
	if err != nil {
		t.Fatal(err)
	}
	if res.Accepted != 0 || res.Ignored != 1 || len(res.IgnoredPlays) != 1 ||
		res.IgnoredPlays[0].Code != 3 || res.IgnoredPlays[0].Reason != "Timestamp too old" || res.IgnoredPlays[0].Play.Artist != "A0" {
		t.Fatalf("%+v", res)
	}
}

func TestIgnoredInArrayMapsToPlay(t *testing.T) {
	fk := &fake{reply: func(n int, f url.Values) (int, string) {
		return 200, `{"scrobbles":{"@attr":{"accepted":"2","ignored":"1"},"scrobble":[` +
			`{"ignoredMessage":{"code":"0","#text":""}},{"ignoredMessage":{"code":1,"#text":"Artist ignored"}},{"ignoredMessage":{"code":"0","#text":""}}]}}`
	}}
	srv := fk.server(t)
	res, err := client(srv.URL).Scrobble(context.Background(), mkPlays(3))
	if err != nil || res.Accepted != 2 || res.Ignored != 1 || res.IgnoredPlays[0].Play.Title != "T1" || res.IgnoredPlays[0].Code != 1 {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestAPIErrorMapping(t *testing.T) {
	for _, tc := range []struct {
		code           int
		retry, badSess bool
	}{{9, false, true}, {11, true, false}, {16, true, false}, {4, false, true}, {14, false, true}, {15, false, true}, {6, false, false}} {
		fk := &fake{reply: func(int, url.Values) (int, string) {
			return 403, fmt.Sprintf(`{"error":%d,"message":"nope SK123 SECRET"}`, tc.code)
		}}
		srv := fk.server(t)
		_, err := client(srv.URL).Scrobble(context.Background(), mkPlays(1))
		var ae *APIError
		if !errors.As(err, &ae) || ae.Code != tc.code {
			t.Fatalf("code %d: %v", tc.code, err)
		}
		if ae.Retryable() != tc.retry || ae.BadSession() != tc.badSess {
			t.Fatalf("code %d: retry=%v bad=%v", tc.code, ae.Retryable(), ae.BadSession())
		}
		if strings.Contains(err.Error(), "SK123") || strings.Contains(err.Error(), "SECRET") {
			t.Fatalf("secret leaked: %v", err)
		}
	}
}

func TestStopsAtFirstFailure(t *testing.T) {
	fk := &fake{reply: func(n int, f url.Values) (int, string) {
		if n == 2 {
			return 200, `{"error":11,"message":"Service offline"}`
		}
		return okReply(n, f)
	}}
	srv := fk.server(t)
	res, err := client(srv.URL).Scrobble(context.Background(), mkPlays(120))
	var ae *APIError
	if !errors.As(err, &ae) || !ae.Retryable() {
		t.Fatalf("err %v", err)
	}
	if res.Accepted != 50 || res.Batches != 1 || len(fk.forms) != 2 {
		t.Fatalf("%+v after %d requests", res, len(fk.forms))
	}
}

func TestTokenSessionFlow(t *testing.T) {
	fk := &fake{reply: func(n int, f url.Values) (int, string) {
		switch f.Get("method") {
		case "auth.getToken":
			return 200, `{"token":"TOK9"}` // example test value, not a real credential
		case "auth.getSession":
			if f.Get("token") != "TOK9" { // example test value, not a real credential
				return 200, `{"error":4,"message":"bad token"}` // example test value, not a real credential
			}
			return 200, `{"session":{"name":"nikos","key":"SESSKEY","subscriber":0}}` // example test value, not a real credential
		}
		return 200, `{"error":3,"message":"Invalid Method"}`
	}}
	srv := fk.server(t)
	c := &Client{APIKey: "KEY", Secret: "SECRET", BaseURL: srv.URL} // example test value, not a real credential
	ctx := context.Background()
	tok, err := c.GetToken(ctx)
	if err != nil || tok != "TOK9" {
		t.Fatalf("%q %v", tok, err)
	}
	t.Setenv("LISTWRIGHT_LASTFM_AUTH_URL", "http://auth.test/api/auth/")
	if got := c.AuthURL(tok); got != "http://auth.test/api/auth/?api_key=KEY&token=TOK9" {
		t.Fatal(got)
	}
	sk, user, err := c.GetSession(ctx, tok)
	if err != nil || sk != "SESSKEY" || user != "nikos" {
		t.Fatalf("%q %q %v", sk, user, err)
	}
	for _, f := range fk.forms {
		checkSig(t, f)
	}
	if _, _, err := c.GetSession(ctx, "other"); err == nil {
		t.Fatal("want error")
	}
	t.Setenv("LISTWRIGHT_LASTFM_AUTH_URL", "")
	if !strings.HasPrefix(c.AuthURL("x"), "https://www.last.fm/api/auth/?") {
		t.Fatal(c.AuthURL("x"))
	}
}

func TestBaseURLFromEnv(t *testing.T) {
	fk := &fake{reply: func(int, url.Values) (int, string) { return 200, `{"token":"T"}` }} // example test value, not a real credential
	srv := fk.server(t)
	t.Setenv("LISTWRIGHT_LASTFM_URL", srv.URL)
	if tok, err := (&Client{APIKey: "K", Secret: "S"}).GetToken(context.Background()); err != nil || tok != "T" { // example test value, not a real credential
		t.Fatalf("%q %v", tok, err)
	}
}

func TestOffline(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	u := srv.URL
	srv.Close()
	_, err := client(u).Scrobble(context.Background(), mkPlays(1))
	if !errors.Is(err, lookup.ErrOffline) {
		t.Fatalf("err %v", err)
	}
	if strings.Contains(err.Error(), "SK123") || strings.Contains(err.Error(), u) {
		t.Fatalf("leak: %v", err)
	}
}

func TestNoSessionAndEmpty(t *testing.T) {
	c := &Client{APIKey: "K", Secret: "S", BaseURL: "http://127.0.0.1:1"} // example test value, not a real credential
	if _, err := c.Scrobble(context.Background(), mkPlays(1)); !errors.Is(err, ErrNoSession) {
		t.Fatal(err)
	}
	if res, err := c.Scrobble(context.Background(), nil); err != nil || res.Batches != 0 {
		t.Fatal(err)
	}
}

func TestContextCancelBetweenBatches(t *testing.T) {
	fk := &fake{reply: okReply}
	srv := fk.server(t)
	c := client(srv.URL)
	c.Pause = time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	res, err := c.Scrobble(ctx, mkPlays(60))
	if !errors.Is(err, context.Canceled) || res.Accepted != 50 {
		t.Fatalf("%v %+v", err, res)
	}
}
