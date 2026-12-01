// Package web reads reviews from web sites and feeds.
//
// Only what the sites show without a login is read. Visions cuts paid reviews
// after the opening paragraphs; the rest is not requested.
package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"
)

type Review struct {
	Source, Artist, Album, Label, Text, URL, Reviewer string
	Cut                                               bool // only the opening is public
	Tags                                              []string
	Rating                                            string // 0.0 to 5.0
}

// Pause between requests to the same site.
const Pause = 800 * time.Millisecond

// client does not connect to this machine or the local network, wherever the
// address in a feed leads.
var client = &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{
	Proxy: http.ProxyFromEnvironment, TLSHandshakeTimeout: 10 * time.Second, ForceAttemptHTTP2: true,
	DialContext: (&net.Dialer{Timeout: 15 * time.Second, Control: func(_, addr string, _ syscall.RawConn) error {
		h, _, err := net.SplitHostPort(addr)
		if err != nil {
			return err
		}
		ip, err := netip.ParseAddr(h)
		if err != nil || !ip.Unmap().IsGlobalUnicast() || ip.Unmap().IsPrivate() {
			return errors.New("not a public address")
		}
		return nil
	}}).DialContext,
}}

func get(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; trueffel)")
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("%s: %s", u, res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 8<<20))
}

func wait(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(Pause):
		return nil
	}
}

var (
	tagRe   = regexp.MustCompile(`(?s)<[^>]*>`)
	spaceRe = regexp.MustCompile(`\s+`)
	dropRe  = regexp.MustCompile(`(?s)<(script|style)\b.*?</(script|style)>`)
)

func text(s string) string {
	s = tagRe.ReplaceAllString(dropRe.ReplaceAllString(s, " "), "")
	return strings.TrimSpace(spaceRe.ReplaceAllString(html.UnescapeString(s), " "))
}

func first(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

// Sink is told about every review. Known skips a page already stored.
type Sink struct {
	Known    func(url string) bool
	Add      func(Review) error
	Progress func(done, total int, status string)
}

const visions = "https://www.visions.de"

var (
	vTitle    = regexp.MustCompile(`(?s)<h1[^>]*>\s*<a[^>]*href="https://www\.visions\.de/artist/[^"]*"[^>]*>(.*?)</a>\s*<br\s*/?>(.*?)</h1>`)
	vTeaser   = regexp.MustCompile(`(?s)<div class="vis-teaser">(.*?)</div>`)
	vCopy     = regexp.MustCompile(`(?s)<div class="vis-copy-text">(.*?)(?:<div class='code-block|<div class="plen|</div>)`)
	vLabel    = regexp.MustCompile(`(?s)<strong>Label:</strong>(.*?)<br`)
	vDate     = regexp.MustCompile(`<strong>VÖ:</strong>\s*([0-9.]+)`)
	countryRe = regexp.MustCompile(`\s*\((?:[A-Z]{2}|USA)\)$`)
	vRate     = regexp.MustCompile(`v-rating-rating">\s*(\d+)`)
	vAuthor   = regexp.MustCompile(`(?s)rel="author">(.*?)</a>`)
)

func parseVisions(page string) (r Review, ok bool) {
	m := vTitle.FindStringSubmatch(page)
	if m == nil {
		return r, false
	}
	// "Felt (DE)" tells bands of the same name apart
	r.Artist, r.Album = countryRe.ReplaceAllString(text(m[1]), ""), text(m[2])
	r.Label = text(first(vLabel, page))
	r.Reviewer = text(first(vAuthor, page))
	body := strings.TrimSpace(text(first(vTeaser, page)) + " " + text(first(vCopy, page)))
	r.Cut = strings.Contains(page, "plenigo-teaser")
	if body == "" {
		return r, false // announcement without a review
	}
	if d := first(vDate, page); d != "" {
		body = "Release " + d + ". " + body
	}
	if n := first(vRate, page); n != "" {
		body = "Visions rating " + n + "/12. " + body
	}
	r.Text = body
	return r, r.Artist != "" && r.Album != ""
}

// Visions reads the reviews published since.
func Visions(ctx context.Context, since time.Time, s Sink) error {
	type post struct {
		Date, Link string
		ACF        struct {
			Teaser string          `json:"teaser"`
			Rate   json.RawMessage `json:"rate"`
		} `json:"acf"`
	}
	var todo []post
	for p := 1; p <= 20; p++ {
		q := url.Values{"per_page": {"100"}, "page": {fmt.Sprint(p)}, "after": {since.Format("2006-01-02T15:04:05")},
			"_fields": {"date,link,acf.teaser,acf.rate"}}
		raw, err := get(ctx, visions+"/wp-json/wp/v2/review?"+q.Encode())
		if err != nil {
			return err
		}
		var ps []post
		if err := json.Unmarshal(raw, &ps); err != nil {
			return err
		}
		for _, x := range ps {
			rate := strings.Trim(string(x.ACF.Rate), `"`)
			reviewed := x.ACF.Teaser != "" || rate != "" && rate != "null" && rate != "false"
			if reviewed && strings.HasPrefix(x.Link, visions+"/review/") && len(x.Date) >= 7 && !s.Known(x.Link) {
				todo = append(todo, x)
			}
		}
		if len(ps) < 100 {
			break
		}
		if err := wait(ctx); err != nil {
			return err
		}
	}
	n := 0
	for i, x := range todo {
		if err := wait(ctx); err != nil {
			return err
		}
		raw, err := get(ctx, x.Link)
		if err != nil {
			return err
		}
		if r, ok := parseVisions(string(raw)); ok {
			r.Source, r.URL = "Visions "+x.Date[:7], x.Link
			if err := s.Add(r); err != nil {
				return err
			}
			n++
		}
		s.Progress(i+1, len(todo), fmt.Sprintf("%d reviews", n))
	}
	if len(todo) == 0 {
		s.Progress(0, 0, "nothing new")
	}
	return nil
}

const oxSite = "https://www.ox-fanzine.de"

var (
	oIssue  = regexp.MustCompile(`href="/reviews\?Issue=(\d+)"`)
	oPages  = regexp.MustCompile(`Page=(\d+)`)
	oLinks  = regexp.MustCompile(`href="(/review/[a-z0-9-]+)"`)
	oArtist = regexp.MustCompile(`(?s)<h1 class="hl hl--medium">(.*?)</h1>`)
	oAlbum  = regexp.MustCompile(`(?s)<h1 class="hl hl--medium">.*?</h1>\s*<h2[^>]*>(.*?)</h2>`)
	oBody   = regexp.MustCompile(`(?s)<div class="more-links">.*?</div>\s*((?:<p>.*?</p>\s*)+)`)
	oLabel  = regexp.MustCompile(`(?s)fa-ticket"></i><span>(.*?)</span>`)
	oFooter = regexp.MustCompile(`Ausgabe #(\d+)[^<]*? und ([^<]+)</span>`)
)

func parseOx(page string) (r Review, ok bool) {
	r.Artist, r.Album = text(first(oArtist, page)), text(first(oAlbum, page))
	r.Label = text(first(oLabel, page))
	r.Text = text(first(oBody, page))
	if m := oFooter.FindStringSubmatch(page); m != nil {
		r.Source, r.Reviewer = "Ox "+m[1], text(m[2])
	}
	return r, r.Artist != "" && r.Text != "" && r.Source != ""
}

// OxOnline reads the issue the site currently lists, unless it is done.
func OxOnline(ctx context.Context, done string, s Sink) (issue string, err error) {
	raw, err := get(ctx, oxSite+"/reviews")
	if err != nil {
		return "", err
	}
	issue = first(oIssue, string(raw))
	if issue == "" {
		return "", fmt.Errorf("no issue found on %s/reviews", oxSite)
	}
	if issue == done {
		return issue, nil
	}
	last := 1
	for _, m := range oPages.FindAllStringSubmatch(string(raw), -1) {
		n := 0
		fmt.Sscan(m[1], &n)
		last = max(last, min(n, 40))
	}
	seen := map[string]bool{}
	var todo []string
	for p := 1; p <= last; p++ {
		if err := wait(ctx); err != nil {
			return "", err
		}
		s.Progress(p, last, "reading the index of Ox "+issue)
		raw, err := get(ctx, fmt.Sprintf("%s/reviews?Page=%d&Issue=%s", oxSite, p, issue))
		if err != nil {
			return "", err
		}
		for _, m := range oLinks.FindAllStringSubmatch(string(raw), -1) {
			u := oxSite + m[1]
			if !seen[u] && !s.Known(u) {
				todo = append(todo, u)
			}
			seen[u] = true
		}
	}
	n := 0
	for i, u := range todo {
		if err := wait(ctx); err != nil {
			return "", err
		}
		raw, err := get(ctx, u)
		if err != nil {
			return "", err
		}
		if r, ok := parseOx(string(raw)); ok && r.Source == "Ox "+issue {
			r.URL = u
			if err := s.Add(r); err != nil {
				return "", err
			}
			n++
		}
		s.Progress(i+1, len(todo), fmt.Sprintf("Ox %s, %d reviews", issue, n))
	}
	if len(todo) == 0 {
		s.Progress(0, 0, "nothing new")
	}
	return issue, nil
}
