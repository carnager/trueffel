// Package ox splits the review section of an Ox-Fanzine PDF into reviews.
//
// Ox sets artist, album, label/reviewer and body text in different fonts on a
// four-column grid, so the split relies on fonts and positions, not wording.
package ox

import (
	"encoding/xml"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

type Review struct {
	Issue    string `json:"issue"`
	Page     int    `json:"page"`
	Artist   string `json:"artist"`
	Album    string `json:"album"`
	Label    string `json:"label"`
	Text     string `json:"text"`
	Reviewer string `json:"reviewer"`
	Top      bool   `json:"top,omitempty"`    // "Top of the Ox"
	Joined   bool   `json:"joined,omitempty"` // continued from another column
	Open     bool   `json:"open,omitempty"`   // no signature: text may be cut off
}

type kind int

const (
	other kind = iota
	artist
	album
	meta
	body
)

type frag struct {
	page, top, left, w int
	k                  kind
	s                  string
}

type xmlText struct {
	Top   int    `xml:"top,attr"`
	Left  int    `xml:"left,attr"`
	Width int    `xml:"width,attr"`
	Font  string `xml:"font,attr"`
	Inner string `xml:",innerxml"`
}
type xmlPage struct {
	Number int `xml:"number,attr"`
	Fonts  []struct {
		ID     string `xml:"id,attr"`
		Size   int    `xml:"size,attr"`
		Family string `xml:"family,attr"`
	} `xml:"fontspec"`
	Texts []xmlText `xml:"text"`
}

var tagRe = regexp.MustCompile(`<[^>]*>`)
var unesc = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#34;", `"`, "&#39;", "'", "&apos;", "'", " ", " ")

// Key identifies a review across runs.
func (r Review) Key() string {
	return r.Issue + "\x00" + r.Artist + "\x00" + r.Album
}

func fontKind(fam string, size int) kind {
	if i := strings.IndexByte(fam, '+'); i >= 0 {
		fam = fam[i+1:]
	}
	switch {
	case strings.HasPrefix(fam, "JoannaMT") && size >= 8 && size <= 10:
		return body
	case fam == "HamburgTS-DemiBold" && size >= 13 && size <= 16:
		return artist
	case fam == "HamburgTS-Light" && size >= 10 && size <= 13:
		return album
	case fam == "HamburgTS-DemiBold" && size >= 9 && size <= 10:
		return meta
	}
	return other
}

// Parse runs pdftohtml on file and returns the reviews in reading order.
func Parse(file, issue string) ([]Review, error) {
	out, err := exec.Command("pdftohtml", "-xml", "-i", "-stdout", file).Output()
	if err != nil {
		return nil, fmt.Errorf("pdftohtml: %w", err)
	}
	pages, err := decode(strings.NewReader(string(out)))
	if err != nil {
		return nil, err
	}
	return split(pages, issue), nil
}

func decode(r io.Reader) ([]xmlPage, error) {
	d := xml.NewDecoder(r)
	d.Strict = false
	var pages []xmlPage
	for {
		t, err := d.Token()
		if err == io.EOF {
			return pages, nil
		}
		if err != nil {
			return nil, err
		}
		if s, ok := t.(xml.StartElement); ok && s.Name.Local == "page" {
			var p xmlPage
			if err := d.DecodeElement(&p, &s); err != nil {
				return nil, err
			}
			pages = append(pages, p)
		}
	}
}

const gridLeft, colWidth = 66, 206

// A gap this tall between two lines of a column separates blocks.
const blockGap = 45

type heading struct {
	top, col int
	s        string
}

var (
	letterRe = regexp.MustCompile(`^\*\s?[A-Z]`) // "* E, F, G"
	notBoxRe = regexp.MustCompile(`^(TOP OF THE OX|REVIEWS|→)`)
	ignoreRe = regexp.MustCompile(`^(DER INHALT|DIE SYMBOLE|DIE BEWERTUNG|VERKAUFSCHARTS|DIE BANDS|PLAYLISTS)`)
)

type block struct {
	top, bottom int
	ls          [][]frag
}

func blocks(ls [][]frag) []block {
	var out []block
	for _, l := range ls {
		y := l[0].top
		if n := len(out); n > 0 && y-out[n-1].bottom < blockGap {
			out[n-1].bottom = y
			out[n-1].ls = append(out[n-1].ls, l)
		} else {
			out = append(out, block{y, y, [][]frag{l}})
		}
	}
	return out
}

// split follows the main reviews and each boxed section (reissues, singles,
// samplers) as separate streams. A box starts under its heading, below a gap
// in the columns, and continues on the next page below a gap at that height.
func split(pages []xmlPage, issue string) []Review {
	fonts := map[string]kind{}
	heads := map[string]bool{}
	topFonts := map[string]kind{} // "Top of the Ox" pages set the titles differently
	var revs []*Review
	open := map[string]*Review{} // unsigned last review of each stream
	box, boxTop, boxPage := "", 0, 0
	for _, p := range pages {
		for _, f := range p.Fonts {
			fonts[f.ID] = fontKind(f.Family, f.Size)
			switch {
			case strings.HasSuffix(f.Family, "+BebasNeueBold") && f.Size == 18:
				topFonts[f.ID] = artist
			case strings.HasSuffix(f.Family, "+HamburgTS-Light") && f.Size == 9:
				topFonts[f.ID] = album
			}
			heads[f.ID] = strings.HasSuffix(f.Family, "+Veneer") && f.Size >= 16 && f.Size <= 32
		}
		var cols [4][]frag
		var hs, letters []heading
		artists, top := 0, false
		for _, t := range p.Texts {
			top = top || strings.TrimSpace(tagRe.ReplaceAllString(t.Inner, "")) == "TOP OF THE OX"
		}
		for _, t := range p.Texts {
			s := unesc.Replace(tagRe.ReplaceAllString(t.Inner, ""))
			c := (t.Left - gridLeft) / colWidth
			if strings.TrimSpace(s) == "" || t.Left < gridLeft || c > 3 {
				continue
			}
			if heads[t.Font] {
				h := heading{t.Top, c, strings.TrimSpace(s)}
				if letterRe.MatchString(h.s) {
					letters = append(letters, h)
				} else if !notBoxRe.MatchString(h.s) {
					hs = append(hs, h)
				}
			}
			k := fonts[t.Font]
			if tk, ok := topFonts[t.Font]; top && ok {
				k = tk
			}
			if k == other {
				continue
			}
			if k == artist {
				artists++
			}
			cols[c] = append(cols[c], frag{p.Number, t.Top, t.Left, t.Width, k, s})
		}
		if artists == 0 {
			continue
		}
		newBox, newTop := "", 0
		for _, h := range hs {
			if !ignoreRe.MatchString(h.s) {
				newBox, newTop = h.s, h.top
			}
		}
		carried := false
		for c, col := range cols {
			stream, prevBottom := "main", 0
			for _, b := range blocks(lines(col)) {
				gapHas := func(y int) bool { return prevBottom < y && y < b.top+8 }
				letter := false
				for _, l := range letters {
					letter = letter || l.col == c && gapHas(l.top)
				}
				next := ""
				for _, h := range hs {
					if h.col <= c && gapHas(h.top) {
						next = h.s
					}
				}
				switch {
				case next != "":
					stream = next
				case ignoreRe.MatchString(stream):
					stream = "main"
				case letter: // alphabet heading inside the same stream
				case box != "" && newBox == "" && p.Number-boxPage == 1 && gapHas(boxTop):
					stream, carried = box, true
				}
				prevBottom = b.bottom
				if ignoreRe.MatchString(stream) && !hasReview(b) {
					continue
				}
				if ignoreRe.MatchString(stream) && strings.HasPrefix(stream, "DIE BANDS") {
					continue
				}
				cur, lead := splitColumn(b.ls, issue, p.Number)
				if r := open[stream]; lead != nil && r != nil && p.Number-r.Page <= 2 && fits(r.Text, lead.Text) {
					r.Text, r.Joined = join(r.Text, lead.Text), true
					if !lead.Open {
						r.Reviewer, r.Open = lead.Reviewer, false
						delete(open, stream)
					}
				}
				for _, r := range cur {
					r.Top = top
					revs = append(revs, r)
					delete(open, stream)
					if r.Open {
						open[stream] = r
					}
				}
			}
		}
		if newBox != "" {
			box, boxTop, boxPage = newBox, newTop, p.Number
		} else if carried {
			boxPage = p.Number
		}
	}
	res := []Review{}
	for _, r := range revs {
		// headings outside the review section have no label line
		if r.Label != "" && r.Text != "" {
			res = append(res, *r)
		}
	}
	return res
}

func hasReview(b block) bool {
	for _, l := range b.ls {
		if l[0].k == artist {
			return true
		}
	}
	return false
}

// fits rejects a continuation whose first letter contradicts how a ends: a
// word broken with a hyphen goes on, a finished sentence starts with a capital.
func fits(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" || b == "" {
		return true
	}
	c := []rune(b)[0]
	lower := unicode.IsLower(c)
	if strings.HasSuffix(a, ".") || strings.HasSuffix(a, "!") || strings.HasSuffix(a, "?") {
		return !lower
	}
	return true
}

func lines(fs []frag) [][]frag {
	sort.SliceStable(fs, func(i, j int) bool {
		if d := fs[i].top - fs[j].top; d < -5 || d > 5 {
			return d < 0
		}
		return fs[i].left < fs[j].left
	})
	var out [][]frag
	for _, f := range fs {
		if n := len(out); n > 0 && f.top-out[n-1][0].top <= 5 && f.top-out[n-1][0].top >= -5 {
			out[n-1] = append(out[n-1], f)
		} else {
			out = append(out, []frag{f})
		}
	}
	return out
}

func splitColumn(ls [][]frag, issue string, page int) (revs []*Review, lead *Review) {
	var r *Review
	done := false
	for _, l := range ls {
		hasArtist := l[0].k == artist
		if hasArtist && (r == nil || r.Text != "" || r.Label != "" || done) {
			r = &Review{Issue: issue, Page: page, Open: true}
			revs, done = append(revs, r), false
		}
		if r == nil {
			r = &Review{Page: page, Open: true}
			lead = r
		}
		for _, f := range l {
			s := strings.TrimSpace(f.s)
			switch f.k {
			case artist:
				r.Artist = strings.TrimSpace(r.Artist + " " + s)
			case album:
				if r.Text == "" {
					r.Album = strings.TrimSpace(r.Album + " " + s)
				}
			case meta:
				if r != lead && r.Text == "" || strings.Contains(s, "•") && len(r.Text) < 40 {
					r.Label = strings.TrimSpace(r.Label + " " + s)
				} else if !done && len(s) < 40 {
					r.Reviewer, r.Open, done = s, false, true
				}
			case body:
				if !done {
					r.Text = join(r.Text, s)
				}
			}
		}
	}
	if lead != nil && lead.Text == "" {
		lead = nil
	}
	return
}

var hyph = regexp.MustCompile(`\p{L}-$`)

func join(a, b string) string {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" {
		return b
	}
	if hyph.MatchString(a) && b != "" {
		c := []rune(b)[0]
		prev := []rune(a)[len([]rune(a))-2]
		// a band name in capitals breaks like any other word
		if unicode.IsLower(c) && !strings.HasPrefix(b, "und ") || unicode.IsUpper(c) && unicode.IsUpper(prev) {
			return a[:len(a)-1] + b
		}
		if strings.HasPrefix(b, "und ") {
			return a + " " + b
		}
		return a + b
	}
	return a + " " + b
}
