// Package covers finds album covers on Bandcamp and Deezer and keeps them on
// disk. A cover is only used if artist and album match.
package covers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"trueffel/internal/links"
)

// ErrNone says that there is no cover. It is remembered for some time.
var ErrNone = errors.New("no cover")

const retry = 14 * 24 * time.Hour

type Cache struct {
	Dir  string
	slot chan struct{}
	mu   sync.Mutex
	busy map[string]chan struct{}
}

func New(dir string) *Cache {
	return &Cache{Dir: dir, slot: make(chan struct{}, 3), busy: map[string]chan struct{}{}}
}

// Get returns the file of the cover, looking it up on first use. page is the
// Bandcamp page, if known.
func (c *Cache) Get(ctx context.Context, artist, album, page string) (string, error) {
	h := sha256.Sum256([]byte(links.Norm(artist) + "|" + links.Norm(album)))
	name := filepath.Join(c.Dir, hex.EncodeToString(h[:12]))
	for {
		if f, err := stored(name); f != "" || err != nil {
			return f, err
		}
		c.mu.Lock()
		w := c.busy[name]
		if w == nil {
			w = make(chan struct{})
			c.busy[name] = w
			c.mu.Unlock()
			break
		}
		c.mu.Unlock()
		select {
		case <-w:
			// the other request may have been given up
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	defer func() {
		c.mu.Lock()
		close(c.busy[name])
		delete(c.busy, name)
		c.mu.Unlock()
	}()
	select {
	case c.slot <- struct{}{}:
		defer func() { <-c.slot }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	// goes on if the page is scrolled away, so the work is not lost
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
	defer cancel()
	img, err := find(ctx, artist, album, page)
	if err != nil && !errors.Is(err, ErrNone) {
		return "", err
	}
	if e := os.MkdirAll(c.Dir, 0o700); e != nil {
		return "", e
	}
	if err != nil {
		os.WriteFile(name+".none", nil, 0o600)
		return "", err
	}
	tmp := name + ".tmp"
	if err := os.WriteFile(tmp, img, 0o600); err != nil {
		return "", err
	}
	return name + ".img", os.Rename(tmp, name+".img")
}

func stored(name string) (string, error) {
	if _, err := os.Stat(name + ".img"); err == nil {
		return name + ".img", nil
	}
	if i, err := os.Stat(name + ".none"); err == nil && time.Since(i.ModTime()) < retry {
		return "", ErrNone
	}
	return "", nil
}

// allowed keeps requests, redirects included, on the hosts meant.
func allowed(u *url.URL) bool {
	h := u.Hostname()
	return u.Scheme == "https" && u.Port() == "" && (strings.HasSuffix(h, ".bandcamp.com") || strings.HasSuffix(h, ".bcbits.com") ||
		h == "api.deezer.com" || strings.HasSuffix(h, ".dzcdn.net"))
}

var client = &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
	if !allowed(r.URL) || len(via) > 4 {
		return errors.New("redirect to another host")
	}
	return nil
}}

func get(ctx context.Context, raw string, limit int64) ([]byte, error) {
	u, err := url.Parse(raw)
	if err != nil || !allowed(u) {
		return nil, ErrNone
	}
	req, err := http.NewRequestWithContext(ctx, "GET", raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; trueffel)")
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == 404 || res.StatusCode == 410 {
		return nil, ErrNone
	}
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("%s: %s", u.Hostname(), res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = ErrNone
	}
	return b, err
}

func find(ctx context.Context, artist, album, page string) ([]byte, error) {
	var last error = ErrNone
	for _, f := range []func() (string, error){
		func() (string, error) { return bandcamp(ctx, page) },
		func() (string, error) { return deezer(ctx, artist, album) },
	} {
		u, err := f()
		if err == nil {
			var b []byte
			if b, err = get(ctx, u, 2<<20); err == nil {
				if image(b) {
					return b, nil
				}
				err = ErrNone
			}
		}
		if !errors.Is(err, ErrNone) {
			last = err
		}
	}
	return nil, last
}

func image(b []byte) bool {
	t := http.DetectContentType(b)
	return t == "image/jpeg" || t == "image/png" || t == "image/webp"
}

var (
	ogRe   = regexp.MustCompile(`<meta property="og:image" content="(https://f4\.bcbits\.com/img/a\d+)_\d+\.jpg"`)
	dropRe = regexp.MustCompile(`\s*[(\[][^)\]]*[)\]]\s*$`)
)

func bandcamp(ctx context.Context, page string) (string, error) {
	if page == "" {
		return "", ErrNone
	}
	b, err := get(ctx, page, 4<<20)
	if err != nil {
		return "", err
	}
	if m := ogRe.FindSubmatch(b); m != nil {
		return string(m[1]) + "_2.jpg", nil // 350 px
	}
	return "", ErrNone
}

func deezer(ctx context.Context, artist, album string) (string, error) {
	if a := strings.ToLower(strings.TrimSpace(album)); a == "s/t" {
		album = artist
	}
	if a, _, ok := strings.Cut(album, " / "); ok {
		album = a
	}
	b, err := get(ctx, "https://api.deezer.com/search/album?"+url.Values{"q": {artist + " " + album}, "limit": {"8"}}.Encode(), 1<<20)
	if err != nil {
		return "", err
	}
	var v struct {
		Data []struct {
			Title  string
			Cover  string `json:"cover_big"`
			Artist struct{ Name string }
		}
		Error json.RawMessage
	}
	if err := json.NewDecoder(bytes.NewReader(b)).Decode(&v); err != nil {
		return "", err
	}
	if len(v.Error) > 0 {
		return "", errors.New("deezer refused the search") // too many requests
	}
	for _, d := range v.Data {
		if same(d.Artist.Name, artist) && same(dropRe.ReplaceAllString(d.Title, ""), dropRe.ReplaceAllString(album, "")) && d.Cover != "" {
			return d.Cover, nil
		}
	}
	return "", ErrNone
}

func same(a, b string) bool {
	k := func(s string) string {
		if f := strings.Fields(s); len(f) > 1 && strings.EqualFold(f[0], "the") {
			s = strings.Join(f[1:], " ")
		}
		return links.Norm(s)
	}
	return k(a) != "" && k(a) == k(b)
}
