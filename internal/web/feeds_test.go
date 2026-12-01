package web

import (
	"strings"
	"testing"
)

func feed(id string) Feed {
	fs, broken := Feeds("/nonexistent")
	if broken != nil {
		panic(broken[0])
	}
	for _, f := range fs {
		if f.ID == id {
			return f
		}
	}
	panic(id)
}

func TestFeedTitles(t *testing.T) {
	for _, c := range []struct{ id, title, artist, album string }{
		{"obelisk", "Album Review: Queens of the Stone Age, Perfecth", "Queens of the Stone Age", "Perfecth"},
		{"obelisk", "Full Album Premiere &#038; Review: SEK, Wallensteins Garage", "SEK", "Wallensteins Garage"},
		{"obelisk", "Album Review: Lammping, So What, What?", "Lammping", "So What, What?"},
		{"obelisk", "Notes From In The Key of Doom Night One, 10.02.26", "", ""},
		{"treble", "Wayfarer : Riders of the Setting Sun", "Wayfarer", "Riders of the Setting Sun"},
		{"treble", "Various Artists : Clapton Hymns", "", ""},
		{"echoes", "Alex Henry Foster – The Fragile Beauty (Of New Morning Hopes)", "Alex Henry Foster", "The Fragile Beauty (Of New Morning Hopes)"},
		{"ylr", "Crossed Out – 1990-1993 Review", "Crossed Out", "1990-1993"},
		{"ylr", "Blast Rites: October Grind Spooktacular, Part Two", "", ""},
		{"distorted", "ALBUM REVIEW: Temporal Lapse – Rosetta", "Rosetta", "Temporal Lapse"},
		{"distorted", "LIVE REVIEW: Primitive Warfare @ Stereo, Glasgow", "", ""},
		{"ein", "Uredda – ”Nüwa Mends The Sky”", "Uredda", "Nüwa Mends The Sky"},
		{"bpm", "Album Review: HUG – HUG", "HUG", "HUG"},
		{"bearded", "Saba Lou – Nothing But Love | The Importance of Growing Up", "Saba Lou", "Nothing But Love"},
		{"bearded", "Ska, Punk, and Other Junk – November 2026", "", ""},
		{"amg", "Wolves in the Throne Room – Estuary Review", "Wolves in the Throne Room", "Estuary"},
		{"amg", "Record(s) o’ the Month – October 2026", "", ""},
	} {
		r, ok := feed(c.id).review(item{Title: c.title, Link: "https://x"})
		if ok != (c.artist != "") || r.Artist != c.artist && ok || r.Album != c.album && ok {
			t.Errorf("%s: %q: %v %q / %q", c.id, c.title, ok, r.Artist, r.Album)
		}
	}
}

func TestFeed(t *testing.T) {
	raw := `<?xml version="1.0" encoding="UTF-8"?><rss xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/"><channel>
<item><title>Iommi – From the Dark Review</title><link>https://x/1</link><dc:creator><![CDATA[Steel]]></dc:creator>
<category><![CDATA[Reviews]]></category><category>4.0</category><category>Nov26</category><category>Iommi</category><category>Doom Metal</category><category>Candlemass</category>
<content:encoded><![CDATA[<script>x()</script><p>One &amp; <em>two</em>.</p><p>Three.</p>]]></content:encoded></item></channel></rss>`
	its, err := parseFeed([]byte(raw))
	if err != nil || len(its) != 1 {
		t.Fatal(its, err)
	}
	r, _ := feed("ylr").review(its[0])
	if r.Text != "One & two. Three." || r.Rating != "4.0" || strings.Join(r.Tags, "|") != "Doom Metal|Candlemass" || r.Reviewer != "Steel" {
		t.Errorf("%+v", r)
	}
	if r, _ := feed("amg").review(its[0]); r.Text != "" {
		t.Error("text kept of a site that does not want AI input")
	}
}

func TestGuess(t *testing.T) {
	list := func(ts ...string) (out []item) {
		for _, x := range ts {
			out = append(out, item{Title: x, Link: "https://x"})
		}
		return
	}
	known := Names([]string{"Rosetta", "Northlane", "Down", "Opeth"})
	for _, c := range []struct {
		its  []item
		want string
	}{
		{list("ALBUM REVIEW: Temporal Lapse – Rosetta", "ALBUM REVIEW: Anemoia – Northlane", "ALBUM REVIEW: Volume V – Down"), "Album Review: {album} – {artist}"},
		{list("Album Review: Opeth - X", "Album Review: B - Y", "News about a band"), "Album Review: {artist} – {album}"},
		{list("Opeth – ‘X’ review: great", "U2 – ‘Y’ review: bloated", "Z – ‘A’ EP review: fine"), "{artist} – ‘{album}’ review: {*}"},
		{list("Wayfarer : Riders", "Gift Horse : A Career"), "{artist} : {album}"},
		{list("Band announces tour", "Another thing"), ""},
	} {
		got := ""
		if g := guess(c.its, known); g != nil {
			got = g[0]
		}
		if got != c.want {
			t.Errorf("%v: %q, want %q", c.its[0].Title, got, c.want)
		}
	}
}

func TestRobots(t *testing.T) {
	r := parseRobots("User-agent: *\nAllow: /\n\nUser-agent: ClaudeBot\nDisallow: /\n\nUser-agent: *\nCrawl-delay: 2\nDisallow: /wp-admin/\nDisallow: /*?s=\nAllow: /wp-admin/ok\n")
	for p, want := range map[string]bool{"/feed/": true, "/wp-admin/x": false, "/wp-admin/ok": true, "/a?s=1": false} {
		if r.allows("https://x"+p) != want {
			t.Errorf("%s: %v", p, !want)
		}
	}
	if !r.noAI || r.delay != 2 {
		t.Errorf("%+v", r)
	}
	if r := parseRobots("User-agent: *\nContent-Signal: ai-train=no, search=yes\nDisallow:\n"); r.noAI || !r.allows("https://x/") {
		t.Errorf("%+v", r)
	}
	if !parseRobots("User-agent: *\nContent-Signal: search=yes, ai-input=no\n").noAI {
		t.Error("ai-input=no missed")
	}
}

func TestFeedFiles(t *testing.T) {
	for _, f := range []Feed{
		{ID: "../x", Name: "a", URL: "https://x/", Titles: []string{"{artist} {album}"}},
		{ID: "x", Name: "Ox 1", URL: "https://x/", Titles: []string{"{artist} {album}"}},
		{ID: "x", Name: "a", URL: "http://x/", Titles: []string{"{artist} {album}"}},
		{ID: "x", Name: "a", URL: "https://x/", Titles: []string{"{artist}"}},
	} {
		if f.Check() == nil {
			t.Errorf("accepted: %+v", f)
		}
	}
}

func TestPrivateAddress(t *testing.T) {
	for _, u := range []string{"http://127.0.0.1:1/", "http://[::1]:1/", "http://192.168.0.1:1/", "http://169.254.1.1:1/"} {
		if _, err := get(t.Context(), u); err == nil || !strings.Contains(err.Error(), "not a public address") {
			t.Errorf("%s: %v", u, err)
		}
	}
}
