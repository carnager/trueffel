package web

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"trueffel/internal/links"
)

// Preview shows what a site would give.
type Preview struct {
	Feed  Feed   `json:"feed"`
	Rows  []Row  `json:"rows"`
	Found int    `json:"found"` // recognised of Rows
	Chars int    `json:"chars"` // length of a review text
	Note  string `json:"note"`
}

type Row struct {
	Title  string `json:"title"`
	Artist string `json:"artist"`
	Album  string `json:"album"`
}

// forms are tried on the titles of a new site, the most specific first.
var forms = [][]string{
	{"Album Review: {artist} – {album}", "EP Review: {artist} – {album}"},
	{"Album Review: {artist}, {album}", "EP Review: {artist}, {album}"},
	{"Album Review: {artist} : {album}", "EP Review: {artist} : {album}"},
	{"Album Review: {artist} “{album}”"},
	{"Review: {artist} – {album}"},
	{"Review: {artist}, {album}"},
	{"Review: {artist} “{album}”"},
	{"{artist} – {album} Review"},
	{"{artist} – {album} (Album Review)"},
	{"{artist} – {album} [Album Review]"},
	{"{artist}: {album} [Album Review]"},
	{"{artist}: {album} review"},
	{"{artist} – {album} | Album Review"},
	{"{artist} – {album} | Review"},
	{"{artist} – ‘{album}’ review: {*}", "{artist} – ‘{album}’ EP review: {*}"},
	{"{artist} – ‘{album}’"},
	{"{artist} – “{album}”"},
	{"{artist} – {album} | {*}"},
	{"{artist} “{album}”"},
	{"{artist} – {album}"},
	{"{artist} : {album}"},
	{"{artist}: {album}"},
	{"{artist} | {album}"},
	{"{artist} // {album}"},
}

var (
	altRe  = regexp.MustCompile(`(?i)<link\b[^>]*type=["']application/rss\+xml["'][^>]*>`)
	hrefRe = regexp.MustCompile(`(?i)href=["']([^"']+)["']`)
	siteRe = regexp.MustCompile(`(?is)<meta[^>]+property=["']og:site_name["'][^>]+content=["']([^"']+)["']`)
	newsRe = regexp.MustCompile(`(?i)\b(announces?|premieres?|tour|interview|festival|video|live|best|list|news|week|month|20\d\d)\b`)
)

// Probe finds the feed of a site and the form of its titles. Given titles are
// used as they are. known tells whether a name is an artist.
func Probe(ctx context.Context, raw string, titles []string, known func(string) bool) (p Preview, err error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(strings.Replace(raw, "http://", "https://", 1))
	if err != nil || u.Scheme != "https" || !strings.Contains(u.Hostname(), ".") || u.User != nil {
		return p, errors.New("this is not a web address")
	}
	u.Fragment = ""
	rules, err := readRobots(ctx, u.String())
	if err != nil {
		return p, err
	}
	tried := map[string]bool{}
	var best []item
	score := 0
	bestDelay := time.Duration(0)
	look := func(x string) {
		if tried[x] || len(tried) > 9 || !sameSite(u.String(), x) || !rules.allows(x) || ctx.Err() != nil {
			return
		}
		tried[x] = true
		time.Sleep(bestDelay)
		bestDelay = Pause
		b, err := get(ctx, x)
		if err != nil {
			return
		}
		its, err := parseFeed(b)
		if err != nil || len(its) == 0 {
			return
		}
		f := Feed{URL: x, Titles: titles}
		if len(titles) == 0 {
			f.Titles = guess(its, known)
		}
		n := 0
		for i, t := range f.Titles {
			if re, err := compileTitle(t); err == nil {
				f.titles = append(f.titles, re)
			} else if i == 0 {
				return
			}
		}
		for _, it := range its {
			if _, ok := f.review(it); ok {
				n++
			}
		}
		// the share of reviews counts, a feed of news has few
		if s := 1 + 1000*n/len(its); s > score || best == nil {
			score, best, p.Feed = s, its, f
		}
	}
	look(u.String())
	if best == nil {
		if !rules.allows(u.String()) {
			return p, errors.New("robots.txt does not allow reading this page")
		}
		page, err := get(ctx, u.String())
		if err != nil {
			return p, err
		}
		p.Feed.Name = text(first(siteRe, string(page)))
		name := p.Feed.Name
		for _, l := range altRe.FindAllString(string(page), 8) {
			if h, err := u.Parse(text(first(hrefRe, l))); err == nil && !strings.Contains(h.Path, "/comments/") {
				h.Scheme = "https"
				look(h.String())
			}
		}
		root := "https://" + u.Host
		here := strings.TrimSuffix(root+u.Path, "/")
		for _, x := range []string{here + "/feed/", root + "/category/album-reviews/feed/", root + "/category/reviews/feed/",
			root + "/category/reviews/album-reviews/feed/", root + "/category/review/feed/", root + "/feed/", root + "/rss"} {
			if score < 900 {
				look(x)
			}
		}
		p.Feed.Name = name
	}
	if err := ctx.Err(); err != nil {
		return p, err
	}
	if best == nil {
		return p, errors.New("no feed found. Try the address of the reviews page, or of the feed itself")
	}
	f := &p.Feed
	host := strings.TrimPrefix(u.Hostname(), "www.")
	if f.Name == "" {
		f.Name = strings.SplitN(host, ".", 2)[0]
	}
	if r := []rune(f.Name); len(r) > 50 {
		f.Name = string(r[:50])
	}
	f.ID = strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.SplitN(host, ".", 2)[0], "-"), "-")
	f.NoAI, f.Delay = rules.noAI, rules.delay
	if len(best) > 12 {
		best = best[:12]
	}
	var sample *Review
	longest := 0
	for _, it := range best {
		row := Row{Title: text(it.Title)}
		if r, ok := f.review(it); ok {
			row.Artist, row.Album = r.Artist, r.Album
			p.Found++
			if sample == nil {
				sample = &r
			}
			longest = max(longest, len(paragraphs(it.Content)))
		}
		p.Rows = append(p.Rows, row)
	}
	p.Chars = longest
	switch {
	case p.Found == 0:
		p.Note = "No reviews recognised. Write the form of a title, for example {artist} – {album}."
	case p.Found*2 < len(p.Rows):
		p.Note = "Most entries are not recognised as reviews. The address of the reviews page may work better, or correct the form of the titles."
	case f.NoAI:
		p.Note = "The site asks not to be read by AI. Its texts are not used; releases are matched by tags and rating."
	case longest < 700:
		f.Page = true
		if sameSite(f.URL, sample.URL) && rules.allows(sample.URL) {
			time.Sleep(Pause)
			if b, err := get(ctx, sample.URL); err == nil {
				p.Chars = len(pageText(string(b)))
			}
		}
		if p.Chars < 300 {
			p.Note = "No review text could be read on this site."
		}
	}
	return p, nil
}

// guess finds the form that fits the titles best. Where artist and album may
// be the other way round, known artists decide.
func guess(its []item, known func(string) bool) []string {
	type cand struct {
		forms []string
		n     int
	}
	var cs []cand
	for _, fs := range forms {
		n := 0
		for _, it := range its {
			t := text(it.Title)
			for _, x := range fs {
				re, err := compileTitle(x)
				if err != nil {
					continue
				}
				if m := re.FindStringSubmatch(t); m != nil {
					if !(strings.HasPrefix(x, "{artist}") && strings.HasSuffix(x, "{album}") && newsRe.MatchString(t)) {
						n++
					}
					break
				}
			}
		}
		if n > 0 {
			cs = append(cs, cand{fs, n})
		}
	}
	if len(cs) == 0 {
		return nil
	}
	// a looser form must fit clearly more titles
	best := cs[0]
	for _, c := range cs[1:] {
		if c.n*2 > best.n*3 {
			best = c
		}
	}
	swap := func(t string) string {
		return strings.NewReplacer("{artist}", "{album}", "{album}", "{artist}").Replace(t)
	}
	a, b := 0, 0
	for _, it := range its {
		for _, x := range best.forms {
			re, _ := compileTitle(x)
			if m := re.FindStringSubmatch(text(it.Title)); m != nil {
				if known(m[re.SubexpIndex("a")]) {
					a++
				}
				if known(m[re.SubexpIndex("b")]) {
					b++
				}
				break
			}
		}
	}
	out := append([]string{}, best.forms...)
	if b > a+1 {
		for i := range out {
			out[i] = swap(out[i])
		}
	}
	return out
}

// Names makes a known function of a list of artists.
func Names(list []string) func(string) bool {
	m := map[string]bool{}
	for _, n := range list {
		if k := links.Norm(n); len(k) > 2 {
			m[k] = true
		}
	}
	return func(s string) bool { return m[links.Norm(s)] }
}
