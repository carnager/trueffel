package web

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Feed is a review site with an RSS feed. Each is described by a JSON file; the
// file name is the ID.
type Feed struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
	URL  string `json:"feed"`
	// Titles are the forms of the title of a review, such as
	// "Album Review: {artist} – {album}". {*} is any text.
	Titles []string `json:"titles"`
	Page   bool     `json:"page,omitempty"`  // the feed has excerpts, the public page the text
	Delay  int      `json:"delay,omitempty"` // seconds between requests
	// NoAI: the site asks not to use its texts as AI input. Only title, rating
	// and tags are kept, and nothing is sent to a scoring tool.
	NoAI bool `json:"noAI,omitempty"`
	Own  bool `json:"own,omitempty"` // added by the user

	titles []*regexp.Regexp
}

//go:embed sites
var builtin embed.FS

var (
	idRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,40}$`)
	markRe  = regexp.MustCompile(`\{(?:artist|album|\*)\}|\s*[–—-]\s+|["“”„]|\s+`)
	dashRe  = regexp.MustCompile(`^\s+[–—-]\s+$`)
	markers = map[string]string{"{artist}": `(?P<a>.+?)`, "{album}": `(?P<b>.+)`, "{*}": `.*?`}
)

func compileTitle(t string) (*regexp.Regexp, error) {
	if strings.Count(t, "{artist}") != 1 || strings.Count(t, "{album}") != 1 || len(t) > 200 {
		return nil, errors.New("a title needs {artist} and {album} once")
	}
	var b strings.Builder
	last := 0
	for _, m := range markRe.FindAllStringIndex(t, -1) {
		b.WriteString(regexp.QuoteMeta(t[last:m[0]]))
		x := t[m[0]:m[1]]
		switch {
		case markers[x] != "":
			b.WriteString(markers[x])
		case dashRe.MatchString(x):
			b.WriteString(`\s+[–—-]\s+`)
		case strings.ContainsAny(x, `"“”„`):
			b.WriteString(`["“”„]`)
		case strings.TrimSpace(x) == "":
			b.WriteString(`\s+`)
		default:
			b.WriteString(regexp.QuoteMeta(x))
		}
		last = m[1]
	}
	b.WriteString(regexp.QuoteMeta(t[last:]))
	return regexp.Compile(`(?i)^` + b.String() + `$`)
}

// Check prepares the feed and reports what is wrong with it.
func (f *Feed) Check() error {
	u, err := url.Parse(f.URL)
	switch {
	case !idRe.MatchString(f.ID):
		return fmt.Errorf("%q is not a usable file name", f.ID)
	case err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil:
		return errors.New("the feed must be an https address")
	case strings.TrimSpace(f.Name) == "" || len(f.Name) > 60:
		return errors.New("the name is missing or too long")
	case reservedRe.MatchString(f.Name):
		return fmt.Errorf("%q is used otherwise, choose another name", f.Name)
	case len(f.Titles) == 0 || len(f.Titles) > 20:
		return errors.New("no title form")
	case f.Delay < 0 || f.Delay > 300:
		return errors.New("the delay must be 0 to 300 seconds")
	}
	f.titles = nil
	for _, t := range f.Titles {
		re, err := compileTitle(t)
		if err != nil {
			return err
		}
		f.titles = append(f.titles, re)
	}
	return nil
}

// names of other sources
var reservedRe = regexp.MustCompile(`(?i)^(ox|visions|picks)( |$)`)

// Feeds returns the built-in sites and those in dir, which go first if the
// file name is the same. Broken files are reported but do not stop the others.
func Feeds(dir string) (out []Feed, broken []error) {
	at := map[string]int{}
	load := func(fsys fs.FS, own bool) {
		names, _ := fs.Glob(fsys, "*.json")
		for _, n := range names {
			raw, err := fs.ReadFile(fsys, n)
			var f Feed
			if err == nil {
				err = json.Unmarshal(raw, &f)
			}
			f.ID, f.Own = strings.TrimSuffix(n, ".json"), own
			if err == nil {
				err = f.Check()
			}
			if err != nil {
				broken = append(broken, fmt.Errorf("%s: %w", n, err))
				continue
			}
			if i, ok := at[f.ID]; ok {
				out[i] = f
				continue
			}
			at[f.ID] = len(out)
			out = append(out, f)
		}
	}
	sub, _ := fs.Sub(builtin, "sites")
	load(sub, false)
	load(os.DirFS(dir), true)
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return
}

type item struct {
	Title      string   `xml:"title"`
	Link       string   `xml:"link"`
	Date       string   `xml:"pubDate"`
	Author     string   `xml:"creator"`
	Categories []string `xml:"category"`
	Content    string   `xml:"http://purl.org/rss/1.0/modules/content/ encoded"`
}

func parseFeed(raw []byte) ([]item, error) {
	d := xml.NewDecoder(bytes.NewReader(bytes.TrimSpace(raw)))
	d.Strict = false
	d.Entity = xml.HTMLEntity
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	var f struct {
		Items []item `xml:"channel>item"`
	}
	err := d.Decode(&f)
	return f.Items, err
}

const maxText = 4000

var (
	bodyRe    = regexp.MustCompile(`(?s)class="[^"]*\bentry-content\b[^"]*"[^>]*>(.*?)</article>`)
	articleRe = regexp.MustCompile(`(?s)<article\b[^>]*>(.*?)</article>`)
	paraRe    = regexp.MustCompile(`(?s)<p\b[^>]*>(.*?)</p>`)
	dullRe    = regexp.MustCompile(`^(Reviews?|Album Reviews?|album review|EP Reviews?|Featured|Music|Recommended|Uncategorized|Echoes (and|And|&) Dust|audiObelisk|Mind the Gap|20\d\d|\d\.\d|[A-Z][a-z]{2}\d\d)$`)
	starRe    = regexp.MustCompile(`^[0-5]\.[05]$`)
	various   = regexp.MustCompile(`(?i)^(v\.?a\.?|various( artists)?)$`)
)

// pageText finds the text of a review page.
func pageText(page string) string {
	for _, re := range []*regexp.Regexp{bodyRe, articleRe} {
		if t := paragraphs(first(re, page)); len(t) >= 300 {
			return t
		}
	}
	return ""
}

// SameSite tells whether two addresses, the second as typed, are of one site.
func SameSite(a, b string) bool {
	b = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(b), "https://"), "http://")
	return sameSite(a, "https://"+b)
}

func sameSite(a, b string) bool {
	host := func(s string) string {
		u, err := url.Parse(s)
		if err != nil || u.Scheme != "https" {
			return ""
		}
		return strings.TrimPrefix(u.Hostname(), "www.")
	}
	return host(a) != "" && host(a) == host(b)
}

// paragraphs returns the text of the paragraphs of s.
func paragraphs(s string) string {
	var out []string
	n := 0
	for _, m := range paraRe.FindAllStringSubmatch(dropRe.ReplaceAllString(s, " "), -1) {
		if t := text(m[1]); t != "" && n < maxText {
			out = append(out, t)
			n += len(t)
		}
	}
	return cut(strings.Join(out, " "))
}

func cut(s string) string {
	if len(s) <= maxText {
		return s
	}
	s = s[:maxText]
	if i := strings.LastIndexByte(s, ' '); i > 0 {
		s = s[:i]
	}
	return s
}

// review makes a review of a feed entry. ok is false for other posts.
func (f Feed) review(it item) (r Review, ok bool) {
	var m []string
	var re *regexp.Regexp
	for _, re = range f.titles {
		if m = re.FindStringSubmatch(text(it.Title)); m != nil {
			break
		}
	}
	if m == nil || !strings.HasPrefix(it.Link, "https://") {
		return r, false
	}
	r.Artist = strings.TrimSpace(m[re.SubexpIndex("a")])
	r.Album = strings.Trim(strings.TrimSpace(m[re.SubexpIndex("b")]), `"“”`)
	if r.Artist == "" || r.Album == "" || various.MatchString(r.Artist) {
		return r, false
	}
	r.Source, r.URL, r.Reviewer = f.Name, it.Link, text(it.Author)
	for _, c := range it.Categories {
		c = text(c)
		if starRe.MatchString(c) {
			r.Rating = c
		}
		if !dullRe.MatchString(c) && !strings.EqualFold(c, r.Artist) && !strings.EqualFold(c, r.Album) && !strings.EqualFold(c, r.Reviewer) {
			r.Tags = append(r.Tags, c)
		}
	}
	if len(r.Tags) > 14 {
		r.Tags = r.Tags[:14]
	}
	if !f.NoAI {
		r.Text = paragraphs(it.Content)
	}
	return r, true
}

// Read reads the reviews published since.
func (f Feed) Read(ctx context.Context, since time.Time, s Sink) error {
	rules, err := readRobots(ctx, f.URL)
	if err != nil {
		return err
	}
	if !rules.allows(f.URL) {
		return errors.New("robots.txt does not allow reading the feed")
	}
	f.NoAI = f.NoAI || rules.noAI
	f.Page = f.Page && !f.NoAI
	delay := max(time.Duration(max(f.Delay, rules.delay))*time.Second, Pause)
	pause := func() error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
			return nil
		}
	}
	found, n, firstLink := 0, 0, ""
	for p := 1; p <= 12; p++ {
		u := f.URL
		if p > 1 {
			if err := pause(); err != nil {
				return err
			}
			sep := "?"
			if strings.Contains(u, "?") {
				sep = "&"
			}
			u += fmt.Sprintf("%spaged=%d", sep, p)
		}
		raw, err := get(ctx, u)
		if err != nil {
			if p > 1 && strings.Contains(err.Error(), "404") {
				break // past the last page
			}
			return err
		}
		its, err := parseFeed(raw)
		if err != nil {
			return fmt.Errorf("%s: not a readable feed: %w", u, err)
		}
		if p == 1 && len(its) == 0 {
			return fmt.Errorf("%s: the feed is empty", u)
		}
		// a feed that ignores the page number repeats its first page
		if p > 1 && len(its) > 0 && its[0].Link == firstLink {
			break
		}
		if p == 1 {
			firstLink = its[0].Link
		}
		old := false
		for _, it := range its {
			if t, err := time.Parse(time.RFC1123Z, strings.TrimSpace(it.Date)); err == nil && t.Before(since) {
				old = true
				continue
			}
			r, ok := f.review(it)
			if !ok {
				continue
			}
			found++
			if s.Known(r.URL) {
				continue
			}
			if f.Page {
				if !sameSite(f.URL, r.URL) || !rules.allows(r.URL) {
					continue
				}
				if err := pause(); err != nil {
					return err
				}
				raw, err := get(ctx, r.URL)
				if err != nil {
					return err
				}
				r.Text = pageText(string(raw))
			}
			if !f.NoAI {
				if len(r.Text) < 300 {
					continue // no review text
				}
				if len(r.Tags) > 0 {
					r.Text = "Tags: " + strings.Join(r.Tags, ", ") + ". " + r.Text
				}
			}
			if err := s.Add(r); err != nil {
				return err
			}
			n++
			s.Progress(n, 0, "")
		}
		if old || len(its) == 0 {
			break
		}
	}
	if found == 0 && since.Before(time.Now().AddDate(0, 0, -20)) {
		return fmt.Errorf("%s: no reviews recognised", f.Name)
	}
	return nil
}
