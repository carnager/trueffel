package history

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"trueffel/internal/links"
)

// Known is what all sources say about an artist.
type Known struct {
	Name                   string
	Plays, Recent, PlayerN int               // Last.fm, its last 12 months, players
	Albums                 map[string]string // normalised -> title
}

type Taste struct {
	by map[string]*Known
}

var notArtist = map[string]bool{"soundtrack": true, "sampler": true, "tribute": true, "variousartists": true,
	"various": true, "va": true, "unknown": true, "unknownartist": true, "compilation": true}

func notArtistName(n string) bool { return notArtist[links.Norm(n)] }

func NewTaste() *Taste { return &Taste{map[string]*Known{}} }

func (t *Taste) Add(source string, as []Artist) {
	for _, a := range as {
		k := artistKey(a.Name)
		if k == "" || notArtist[k] {
			continue
		}
		x := t.by[k]
		if x == nil {
			x = &Known{Name: a.Name, Albums: map[string]string{}}
			t.by[k] = x
		}
		if source == "lastfm" {
			x.Plays += a.Plays
			x.Recent += a.Recent
		} else {
			// two players may count the same listening
			x.PlayerN = max(x.PlayerN, a.Plays)
		}
		for _, al := range a.Albums {
			x.Albums[links.Norm(al)] = al
		}
	}
}

func (t *Taste) Len() int { return len(t.by) }

func (t *Taste) Get(artist string) *Known { return t.by[artistKey(artist)] }

// artistKey ignores a leading "The": "Afghan Whigs" is "The Afghan Whigs".
func artistKey(n string) string {
	if f := strings.Fields(n); len(f) > 1 && strings.EqualFold(f[0], "the") {
		n = strings.Join(f[1:], " ")
	}
	return links.Norm(n)
}

func (t *Taste) Owns(artist, album string) bool {
	x := t.Get(artist)
	if x == nil {
		return false
	}
	if a := strings.ToLower(strings.TrimSpace(album)); a == "s/t" {
		album = artist
	}
	_, ok := x.Albums[links.Norm(album)]
	return ok
}

// weight makes plays and owned albums comparable.
func (k *Known) weight() int { return k.Plays + k.PlayerN + 10*len(k.Albums) }

func (k *Known) String() string {
	var p []string
	if n := k.Plays; n > 0 {
		p = append(p, fmt.Sprintf("%d plays", n))
	} else if k.PlayerN > 0 {
		p = append(p, fmt.Sprintf("%d plays", k.PlayerN))
	}
	if n := len(k.Albums); n > 0 {
		p = append(p, fmt.Sprintf("owns %d", n))
	}
	return strings.Join(p, ", ")
}

// Summary describes the listener for the scoring prompt.
func (t *Taste) Summary() string {
	all := make([]*Known, 0, len(t.by))
	plays := false
	for _, k := range t.by {
		all = append(all, k)
		plays = plays || k.Plays > 0
	}
	list := func(title string, n int, val func(*Known) int) string {
		s := append([]*Known{}, all...)
		sort.Slice(s, func(i, j int) bool {
			if a, b := val(s[i]), val(s[j]); a != b {
				return a > b
			}
			return s[i].Name < s[j].Name
		})
		var out []string
		for _, k := range s[:min(n, len(s))] {
			if v := val(k); v > 0 {
				out = append(out, fmt.Sprintf("%s %d", k.Name, v))
			}
		}
		if len(out) == 0 {
			return ""
		}
		return title + ": " + strings.Join(out, ", ") + ".\n"
	}
	s := ""
	if plays {
		s += list("Most played on Last.fm", 150, func(k *Known) int { return k.Plays })
		s += list("Most played in the last 12 months", 60, func(k *Known) int { return k.Recent })
	}
	s += list("Most albums in the music collection", 80, func(k *Known) int { return len(k.Albums) })
	return s
}

var capsRe = regexp.MustCompile(`[\p{Lu}0-9][\p{Lu}0-9’'&./!-]*(?:\s+[\p{Lu}0-9&][\p{Lu}0-9’'&./!-]*)*`)

// Named lists known artists a review names, best known first. Ox sets band
// names in capitals; other texts are matched by the exact name.
func (t *Taste) Named(text, self string) []*Known {
	seen := map[*Known]bool{}
	var out []*Known
	add := func(k *Known) {
		if k != nil && !seen[k] && k.weight() >= 5 && artistKey(k.Name) != artistKey(self) {
			seen[k] = true
			out = append(out, k)
		}
	}
	for _, m := range capsRe.FindAllString(text, -1) {
		w := strings.Fields(strings.TrimRight(m, ".!-/’'"))
		for i := 0; i < len(w); {
			found := 0
			for j := min(len(w), i+7); j > i; j-- {
				n := strings.Join(w[i:j], " ")
				// one word out of a longer name is another band
				if len([]rune(n)) < 3 || !hasLetter(n) || j-i == 1 && len(w) > 1 {
					continue
				}
				if k := t.Get(n); k != nil {
					add(k)
					found = j - i
					break
				}
			}
			i += max(found, 1)
		}
	}
	// "Harmful", "Mark Lanegan": capitalised names outside the capitals
	words := strings.Fields(text)
	for i := range words {
		for j := min(len(words), i+5); j > i+1; j-- {
			n := strings.Trim(strings.Join(words[i:j], " "), `.,;:!?()„“"”‚‘'`)
			if len(n) < 7 || !unicode.IsUpper([]rune(n)[0]) {
				continue
			}
			if k := t.Get(n); k != nil && strings.EqualFold(k.Name, n) {
				add(k)
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].weight() > out[j].weight() })
	return out[:min(len(out), 12)]
}

func hasLetter(s string) bool {
	return strings.IndexFunc(s, unicode.IsLetter) >= 0
}

// Hint is the line about the listener that goes with a review.
func (t *Taste) Hint(artist, album, text string) string {
	var p []string
	if k := t.Get(artist); k != nil && k.weight() > 0 {
		h := "listener knows this artist (" + k.String()
		if t.Owns(artist, album) {
			h += ", owns this release"
		}
		p = append(p, h+")")
	}
	var names []string
	for _, k := range t.Named(text, artist) {
		names = append(names, k.Name+" ("+k.String()+")")
	}
	if len(names) > 0 {
		p = append(p, "known artists named: "+strings.Join(names, ", "))
	}
	return strings.Join(p, "; ")
}
