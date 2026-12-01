package store

import (
	"path/filepath"
	"testing"
	"time"

	"trueffel/internal/history"
	"trueffel/internal/ox"
	"trueffel/internal/page"
	"trueffel/internal/score"
)

func TestStore(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	revs := []ox.Review{
		{Issue: "1", Artist: "CURT", Album: "s/t", Label: "x •", Text: "a"},
		{Issue: "1", Artist: "MIÐ", Album: "One", Label: "x", Text: "b"},
		{Issue: "2", Artist: "MIÐ", Album: "One", Label: "x", Text: "c"},
	}
	for range 2 { // importing twice keeps one row each
		if _, err := st.AddReviews(revs); err != nil {
			t.Fatal(err)
		}
	}
	m, n, err := st.AddPicks([]page.Pick{
		{Section: "Ox #1 · Discoveries", Artist: "Curt", Album: "Curt", Blurb: "hand", Bandcamp: "https://x", BandcampKind: "album"},
		{Section: "Oct–Nov reviews · Heavy", Artist: "New", Album: "Thing"},
	})
	if err != nil || m != 1 || n != 1 {
		t.Fatalf("matched %d, added %d, %v", m, n, err)
	}
	if _, err := st.ImportScores("claude", revs, []score.Score{{Score: 50, Blurb: "b"}, {Score: 90, Blurb: "good"}, {Score: 10}}); err != nil {
		t.Fatal(err)
	}
	get := func() map[string]*Item {
		all, err := st.Items()
		if err != nil {
			t.Fatal(err)
		}
		if len(all) != 4 {
			t.Fatalf("%d items, want 4", len(all))
		}
		by := map[string]*Item{}
		for _, i := range all {
			by[i.Source+i.Artist] = i
		}
		return by
	}
	by := get()
	if c := by["Ox 1Curt"]; c == nil || c.Blurb != "hand" || c.Links["bandcamp"][0] != "https://x" {
		t.Errorf("picks not merged: %+v", c)
	}
	if by["Ox 1MIÐ"].Fit <= by["Ox 1Curt"].Fit || by["Ox 1MIÐ"].Blurb != "good" {
		t.Errorf("ranking wrong: %+v", by["Ox 1MIÐ"])
	}
	// all tools count the same: Curt is last with claude, first with Ollama
	before1 := by["Ox 1Curt"].Fit
	if _, err := st.ImportScores("ollama", revs[:2], []score.Score{{Score: 100}, {Score: 0}}); err != nil {
		t.Fatal(err)
	}
	if by = get(); by["Ox 1Curt"].Fit <= before1 || by["Ox 1Curt"].Fit != by["Ox 1MIÐ"].Fit || by["Ox 1Curt"].Ranks["ollama"] != 1 {
		t.Errorf("ollama does not count the same: %+v", by["Ox 1Curt"])
	}
	if err := st.Rate(by["Ox 1MIÐ"].ID, "love"); err != nil {
		t.Fatal(err)
	}
	if by = get(); by["Ox 2MIÐ"].Rating != "love" || by["Ox 1Curt"].Rating != "" {
		t.Error("rating should cover the same release in both issues only")
	}
	if st.Rate(1, "bad") == nil {
		t.Error("unknown rating accepted")
	}
	if n, err := st.ImportTicks([]string{"curt-curt", "nope"}); err != nil || n != 1 {
		t.Errorf("ticks: %d, %v", n, err)
	}
	count := func(source, backend, mode string, want int) {
		t.Helper()
		u, err := st.ToScore(source, backend, mode)
		if err != nil || len(u) != want {
			t.Errorf("%s %s %s: %d, want %d, %v", source, backend, mode, len(u), want, err)
		}
	}
	count("Ox 1", "codex", Missing, 2)
	count("", "codex", Missing, 3)
	count("", "claude", Missing, 0)
	count("", "claude", Outdated, 0)
	count("", "claude", All, 3)
	if _, err := st.ToScore("", "claude", "x"); err == nil {
		t.Error("unknown mode accepted")
	}
	as := []history.Artist{{Name: "A", Plays: 1}}
	old := time.Now().Add(-time.Hour)
	if err := st.SetScore(1, "claude", score.Score{Score: 1}, old); err != nil {
		t.Fatal(err)
	}
	if err := st.SetArtists("melody", as); err != nil {
		t.Fatal(err)
	}
	count("", "claude", Outdated, 1)
	if err := st.SetSetting(tasteChanged, "2000"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetArtists("melody", as); err != nil { // same data
		t.Fatal(err)
	}
	count("", "claude", Outdated, 0)
	if err := st.TasteChanged(); err != nil {
		t.Fatal(err)
	}
	before := st.Setting(tasteChanged, "")
	st.SetSetting(tasteChanged, "2000")
	page := []history.Artist{{Name: "A", Plays: 5}, {Name: "B", Plays: 3}}
	for i, want := range []bool{true, false} { // the second time nothing is new
		n, err := st.MergeArtists("lastfm", page)
		if got := st.Setting(tasteChanged, "") != "2000"; err != nil || n != 2 || got != want {
			t.Errorf("merge %d: %d, changed %v, %v", i, n, got, err)
		}
		st.SetSetting(tasteChanged, "2000")
	}
	if n, err := st.MergeArtists("lastfm", []history.Artist{{Name: "C", Plays: 1}}); err != nil || n != 3 {
		t.Errorf("merge: %d, %v", n, err)
	}
	st.SetSetting(tasteChanged, before)
	cs, err := st.Counts([]string{"claude", "codex"})
	if err != nil || len(cs) != 4 || cs[0] != (Count{"Ox 1", "claude", 2, 0, 1}) || cs[2] != (Count{"Ox 1", "codex", 2, 2, 2}) {
		t.Errorf("counts: %v, %v", cs, err)
	}
}
