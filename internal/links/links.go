// Package links finds Bandcamp and YouTube pages for a release. A result that
// does not clearly name the artist and the album is dropped.
package links

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

type Link struct{ Kind, URL, Label string }

// Norm reduces a name to lower-case letters and digits without accents.
func Norm(s string) string {
	s = strings.NewReplacer("ø", "o", "Ø", "o", "ð", "d", "ł", "l", "ß", "ss", "æ", "ae", "&", "and").Replace(s)
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func selfTitled(album string) bool {
	a := strings.ToLower(strings.TrimSpace(album))
	return a == "s/t" || a == ""
}

func Find(ctx context.Context, artist, album string) []Link {
	if selfTitled(album) {
		album = artist
	}
	// two reissues in one review: "First / Second"
	titles := []string{album}
	if a, _, ok := strings.Cut(album, " / "); ok && len(Norm(a)) >= 6 {
		titles = append(titles, a)
	}
	var out []Link
	for _, f := range []func(context.Context, string, string) *Link{bandcamp, youtube} {
		for _, t := range titles {
			if l := f(ctx, artist, t); l != nil {
				out = append(out, *l)
				break
			}
		}
	}
	return out
}

var (
	editionRe = regexp.MustCompile(`\s*[(\[][^)\]]*[)\]]\s*$`) // "(Reissue)"
	notAlbum  = regexp.MustCompile(`(?i)review|reaction|interview|\blive\b|\bshow\b|track by track|making of|teaser|trailer|unboxing|podcast`)
)

type bcResult struct {
	Type string `json:"type"`
	Band string `json:"band_name"`
	Name string `json:"name"`
	URL  string `json:"item_url_path"`
}

func bandcamp(ctx context.Context, artist, album string) *Link {
	body, _ := json.Marshal(map[string]any{"search_text": artist + " " + album, "search_filter": "a", "full_page": false, "fan_id": nil})
	c, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(c, "POST", "https://bandcamp.com/api/bcsearch_public_api/1/autocomplete_elastic", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	var v struct {
		Auto struct{ Results []bcResult } `json:"auto"`
	}
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&v) != nil {
		return nil
	}
	return pickBandcamp(v.Auto.Results, artist, album)
}

func pickBandcamp(rs []bcResult, artist, album string) *Link {
	a, t := Norm(artist), Norm(album)
	var label *Link
	for _, r := range rs {
		if !strings.HasPrefix(r.URL, "https://") {
			continue
		}
		n, band := Norm(editionRe.ReplaceAllString(r.Name, "")), Norm(r.Band)
		l := &Link{"bandcamp", r.URL, "album"}
		switch {
		case band == a && titleMatch(n, t):
			return l
		case label == nil && n == a+t: // label page: "Artist - Album"
			label = l
		}
	}
	return label
}

// titleMatch allows additions such as "(Reissue)" after titles long enough to
// be distinctive.
func titleMatch(got, want string) bool {
	return got == want || len(want) >= 8 && strings.HasPrefix(got, want)
}

type ytResult struct {
	id, title, channel string
	secs               int
}

// rest is the video title without the names, which may contain any word.
func rest(title, artist, album string) string {
	t := strings.ToLower(title)
	t = strings.Replace(t, strings.ToLower(album), " ", 1)
	return strings.Replace(t, strings.ToLower(artist), " ", 1)
}

func youtube(ctx context.Context, artist, album string) *Link {
	c, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(c, "yt-dlp", "--ignore-config", "--flat-playlist", "--no-warnings", "--print",
		"%(id)s\t%(title)s\t%(channel)s\t%(duration)s", "ytsearch5:"+artist+" "+album+" full album")
	cmd.WaitDelay = 3 * time.Second
	out, _ := cmd.Output()
	var rs []ytResult
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Split(l, "\t")
		if len(f) != 4 || len(f[0]) != 11 {
			continue
		}
		d, _ := strconv.ParseFloat(f[3], 64)
		rs = append(rs, ytResult{f[0], f[1], f[2], int(d)})
	}
	return pickYouTube(rs, artist, album)
}

func pickYouTube(rs []ytResult, artist, album string) *Link {
	a, t := Norm(artist), Norm(album)
	var track *Link
	for _, r := range rs {
		n, ch := Norm(r.title), Norm(strings.TrimSuffix(r.channel, " - Topic"))
		own := ch == a || ch == a+"official"
		low := strings.ToLower(r.title)
		if notAlbum.MatchString(rest(r.title, artist, album)) {
			continue
		}
		after := strings.Replace(n, a, "", 1)
		named := strings.HasPrefix(n, a) && (len(a) >= 6 || strings.Contains(low, strings.ToLower(artist)+" -"))
		hasAlbum := strings.Contains(after, t)
		if a == t {
			hasAlbum = named
		}
		if (own || named) && hasAlbum && r.secs >= 12*60 && r.secs < 3*3600 {
			return &Link{"youtube", "https://www.youtube.com/watch?v=" + r.id, "full album"}
		}
		if track == nil && own && len(a) >= 5 && r.secs > 60 && r.secs < 12*60 && a != t && hasAlbum {
			track = &Link{"youtube", "https://www.youtube.com/watch?v=" + r.id, "track"}
		}
	}
	return track
}
