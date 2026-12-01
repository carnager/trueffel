// Package page reads the hand-made picks page (arrays SECTIONS and A).
package page

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
)

type Pick struct {
	Section, Artist, Album, Blurb string
	Bandcamp, BandcampKind        string
	YouTube, YouTubeKind, Review  string
}

var (
	secRe = regexp.MustCompile(`(?s)const SECTIONS=(\[.*?\n\]);`)
	arrRe = regexp.MustCompile(`(?s)const A=(\[.*?\n\]);`)
)

func Read(file string) ([]Pick, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	s, a := secRe.FindSubmatch(raw), arrRe.FindSubmatch(raw)
	if s == nil || a == nil {
		return nil, fmt.Errorf("%s: no SECTIONS or A array", file)
	}
	var secs [][]string
	var rows [][]any
	if err := json.Unmarshal(s[1], &secs); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(a[1], &rows); err != nil {
		return nil, err
	}
	var out []Pick
	for _, r := range rows {
		str := func(i int) string {
			if i < len(r) {
				s, _ := r[i].(string)
				return s
			}
			return ""
		}
		n, ok := r[0].(float64)
		if !ok || int(n) >= len(secs) {
			return nil, fmt.Errorf("bad section in %v", r)
		}
		p := Pick{secs[int(n)][0], str(1), str(2), str(3), str(4), str(5), "", str(7), str(8)}
		if id := str(6); id != "" {
			p.YouTube = "https://www.youtube.com/watch?v=" + id
		}
		out = append(out, p)
	}
	return out, nil
}

// TickID is the id the page uses for its checkboxes.
func TickID(artist, album string) string {
	return nonAlnum.ReplaceAllString(strings.ToLower(artist+"-"+album), "-")
}

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)
