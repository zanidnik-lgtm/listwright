package scrobble

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/zanidnik-lgtm/listwright/internal/lastfm"
	"github.com/zanidnik-lgtm/listwright/internal/lookup"
)

// MaxBatch is Last.fm's limit of scrobbles per track.scrobble call.
const MaxBatch = 50

// DefaultAuthURL is where the person approves Listwright (desktop auth flow).
const DefaultAuthURL = "https://www.last.fm/api/auth/"

// ErrNoSession means Scrobble was called without a session key.
var ErrNoSession = errors.New("not signed in to Last.fm: connect your account in Settings")

// APIError is an error Last.fm reported in the body of its answer.
type APIError struct {
	Code    int
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("Last.fm error %d: %s", e.Code, e.Message) }

// Retryable reports a temporary failure on Last.fm's side (11, 16).
func (e *APIError) Retryable() bool { return e.Code == 11 || e.Code == 16 }

// BadSession reports that the session or authorisation is no longer good:
// 9 invalid session key, 4 invalid auth token, 14 token not authorised,
// 15 token expired.
func (e *APIError) BadSession() bool {
	return e.Code == 9 || e.Code == 4 || e.Code == 14 || e.Code == 15
}

// Ignored is a play Last.fm took but did not count.
type Ignored struct {
	Play   Play
	Code   int
	Reason string
}

// BatchResult sums up what Last.fm said. Batches counts batches it answered.
type BatchResult struct {
	Accepted, Ignored int
	IgnoredPlays      []Ignored
	Batches           int
}

// Client is a Last.fm write client (desktop auth flow). Zero BaseURL means
// LISTWRIGHT_LASTFM_URL, then the real API; Pause is the wait between batches
// (default 250 ms).
type Client struct {
	APIKey, Secret, SessionKey string
	HTTP                       *http.Client
	BaseURL                    string
	Pause                      time.Duration
}

func (c *Client) base() string {
	if c.BaseURL != "" {
		return c.BaseURL
	}
	if u := os.Getenv("LISTWRIGHT_LASTFM_URL"); u != "" {
		return u
	}
	return lastfm.DefaultBaseURL
}

func (c *Client) pause() time.Duration {
	if c.Pause > 0 {
		return c.Pause
	}
	return 250 * time.Millisecond
}

// AuthURL is the page where the person approves access for token.
func (c *Client) AuthURL(token string) string {
	b := os.Getenv("LISTWRIGHT_LASTFM_AUTH_URL")
	if b == "" {
		b = DefaultAuthURL
	}
	q := url.Values{}
	q.Set("api_key", c.APIKey)
	q.Set("token", token)
	sep := "?"
	if strings.Contains(b, "?") {
		sep = "&"
	}
	return b + sep + q.Encode()
}

// Sign returns Last.fm's api_sig for params: md5 of name+value pairs sorted
// by name (format and api_sig left out) followed by secret, lowercase hex.
func Sign(params url.Values, secret string) string {
	names := make([]string, 0, len(params))
	for k := range params {
		if k == "format" || k == "api_sig" {
			continue
		}
		names = append(names, k)
	}
	sort.Strings(names)
	var sb strings.Builder
	for _, k := range names {
		sb.WriteString(k)
		sb.WriteString(params.Get(k))
	}
	sb.WriteString(secret)
	sum := md5.Sum([]byte(sb.String()))
	return hex.EncodeToString(sum[:])
}

// GetToken starts the desktop flow (auth.getToken).
func (c *Client) GetToken(ctx context.Context) (string, error) {
	body, err := c.call(ctx, "auth.getToken", url.Values{})
	if err != nil {
		return "", err
	}
	var r struct {
		Token string `json:"token"`
	}
	if json.Unmarshal(body, &r) != nil || r.Token == "" {
		return "", errors.New("Last.fm sent an answer Listwright could not read")
	}
	return r.Token, nil
}

// GetSession trades an approved token for a session key and the user name.
func (c *Client) GetSession(ctx context.Context, token string) (sessionKey, username string, err error) {
	p := url.Values{}
	p.Set("token", token)
	body, err := c.call(ctx, "auth.getSession", p)
	if err != nil {
		return "", "", err
	}
	var r struct {
		Session struct {
			Name string `json:"name"`
			Key  string `json:"key"`
		} `json:"session"`
	}
	if json.Unmarshal(body, &r) != nil || r.Session.Key == "" {
		return "", "", errors.New("Last.fm sent an answer Listwright could not read")
	}
	return r.Session.Key, r.Session.Name, nil
}

// Scrobble submits plays in batches of at most 50. It stops at the first
// batch that fails and returns what was counted so far with the error, so a
// caller must archive the log only when err is nil.
func (c *Client) Scrobble(ctx context.Context, plays []Play) (BatchResult, error) {
	var res BatchResult
	if len(plays) == 0 {
		return res, nil
	}
	if c.SessionKey == "" {
		return res, ErrNoSession
	}
	for start := 0; start < len(plays); start += MaxBatch {
		if start > 0 {
			t := time.NewTimer(c.pause())
			select {
			case <-t.C:
			case <-ctx.Done():
				t.Stop()
				return res, ctx.Err()
			}
		}
		end := start + MaxBatch
		if end > len(plays) {
			end = len(plays)
		}
		batch := plays[start:end]
		p := url.Values{}
		p.Set("sk", c.SessionKey)
		for i, pl := range batch {
			k := strconv.Itoa(i)
			p.Set("artist["+k+"]", pl.Artist)
			p.Set("track["+k+"]", pl.Title)
			p.Set("timestamp["+k+"]", strconv.FormatInt(pl.Timestamp, 10))
			if pl.Album != "" {
				p.Set("album["+k+"]", pl.Album)
			}
			if pl.TrackNumber > 0 {
				p.Set("trackNumber["+k+"]", strconv.Itoa(pl.TrackNumber))
			}
			if pl.Duration > 0 {
				p.Set("duration["+k+"]", strconv.Itoa(pl.Duration))
			}
			if pl.MBID != "" {
				p.Set("mbid["+k+"]", pl.MBID)
			}
		}
		body, err := c.call(ctx, "track.scrobble", p)
		if err != nil {
			return res, err
		}
		acc, ign, err := parseScrobbles(body, batch)
		if err != nil {
			return res, err
		}
		res.Batches++
		res.Accepted += acc.accepted
		res.Ignored += acc.ignored
		res.IgnoredPlays = append(res.IgnoredPlays, ign...)
	}
	return res, nil
}

type counts struct{ accepted, ignored int }

func parseScrobbles(body []byte, batch []Play) (counts, []Ignored, error) {
	bad := errors.New("Last.fm sent an answer Listwright could not read")
	var r struct {
		Scrobbles struct {
			Attr struct {
				Accepted json.RawMessage `json:"accepted"`
				Ignored  json.RawMessage `json:"ignored"`
			} `json:"@attr"`
			Scrobble json.RawMessage `json:"scrobble"`
		} `json:"scrobbles"`
	}
	if json.Unmarshal(body, &r) != nil {
		return counts{}, nil, bad
	}
	type item struct {
		Ignored struct {
			Code json.RawMessage `json:"code"`
			Text string          `json:"#text"`
		} `json:"ignoredMessage"`
	}
	var items []item
	if raw := r.Scrobbles.Scrobble; len(raw) > 0 {
		if json.Unmarshal(raw, &items) != nil { // exactly one scrobble arrives as an object
			var one item
			if json.Unmarshal(raw, &one) != nil {
				return counts{}, nil, bad
			}
			items = []item{one}
		}
	}
	var ign []Ignored
	for i, it := range items {
		code := jsonInt(it.Ignored.Code)
		if code == 0 || i >= len(batch) {
			continue
		}
		ign = append(ign, Ignored{Play: batch[i], Code: code, Reason: it.Ignored.Text})
	}
	c := counts{accepted: jsonInt(r.Scrobbles.Attr.Accepted), ignored: jsonInt(r.Scrobbles.Attr.Ignored)}
	if len(r.Scrobbles.Attr.Accepted) == 0 { // no summary: derive it
		c.ignored = len(ign)
		c.accepted = len(batch) - len(ign)
	}
	return c, ign, nil
}

// jsonInt reads a number that may be a JSON number or a string.
func jsonInt(raw json.RawMessage) int {
	s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

// call signs and POSTs one method. Errors never contain the secret, the
// session key or the API key.
func (c *Client) call(ctx context.Context, method string, p url.Values) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p.Set("method", method)
	p.Set("api_key", c.APIKey)
	p.Set("api_sig", Sign(p, c.Secret))
	p.Set("format", "json")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base(), strings.NewReader(p.Encode()))
	if err != nil {
		return nil, lookup.ErrOffline
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Listwright (playlist tool)")
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w", lookup.ErrOffline) // never err itself: a *url.Error carries the URL
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, lookup.ErrOffline
	}
	var e struct {
		Error   int    `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &e) == nil && e.Error != 0 {
		return nil, &APIError{Code: e.Error, Message: c.redact(e.Message)}
	}
	if resp.StatusCode >= 500 {
		return nil, lookup.ErrOffline
	}
	if resp.StatusCode != http.StatusOK || !json.Valid(body) {
		return nil, fmt.Errorf("Last.fm answered with HTTP %d and something that is not JSON", resp.StatusCode)
	}
	return body, nil
}

func (c *Client) redact(s string) string {
	for _, v := range []string{c.Secret, c.SessionKey, c.APIKey} {
		if v != "" {
			s = strings.ReplaceAll(s, v, "…")
		}
	}
	return s
}
