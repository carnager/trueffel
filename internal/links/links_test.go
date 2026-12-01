package links

import "testing"

func TestNorm(t *testing.T) {
	for in, want := range map[string]string{"Mið": "mid", "Sárga Erdő": "sargaerdo", "A & B": "aandb", "s/t!": "st"} {
		if got := Norm(in); got != want {
			t.Errorf("Norm(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPickBandcamp(t *testing.T) {
	rs := []bcResult{
		{Band: "POUTRE", Name: "STEAKs", URL: "https://steak.bandcamp.com/album/steaks"},
		{Band: "Lagwagon", Name: "Hoss (Reissue)", URL: "https://lagwagon.bandcamp.com/album/hoss-reissue"},
		{Band: "Shield Recordings", Name: "Distral - Reclaimer", URL: "https://shieldrecordings.bandcamp.com/album/distral-reclaimer"},
		{Band: "Distral", Name: "Reclaimer", URL: "https://distral.bandcamp.com/album/reclaimer"},
	}
	if l := pickBandcamp(rs, "LAGWAGON", "Hoss"); l == nil {
		t.Error("reissue not found")
	}
	if l := pickBandcamp(rs, "STEAK", "Steak"); l != nil {
		t.Errorf("wrong artist accepted: %v", l)
	}
	if l := pickBandcamp(rs, "DISTRAL", "Reclaimer"); l == nil || l.URL != rs[3].URL {
		t.Errorf("want the band's own page, got %v", l)
	}
	if l := pickBandcamp(rs[:3], "DISTRAL", "Reclaimer"); l == nil || l.URL != rs[2].URL {
		t.Errorf("want the label page, got %v", l)
	}
}

func TestPickYouTube(t *testing.T) {
	rs := []ytResult{
		{"AAAAAAAAAAA", "DOWN - Volume V (2026 Full Album)", "Someone", 3400},
		{"BBBBBBBBBBB", "I built a SECRET ROOM", "steak", 900},
		{"CCCCCCCCCCC", "HYPNO5E - Trame Noire (Full Album Stream)", "Pelagic Records", 2361},
		{"DDDDDDDDDDD", "Junius - Eternal Rituals [Full Album]", "Universe Momentum", 2719},
	}
	rs = append(rs, ytResult{"EEEEEEEEEEE", `Babe Haven "Nuisance" Release Show`, "Babe Haven", 3713},
		ytResult{"FFFFFFFFFFF", "Harvey Band - 'White' Track by Track", "Mute", 1300})
	if l := pickYouTube(rs, "BABE HAVEN", "Nuisance"); l != nil {
		t.Errorf("concert accepted: %v", l)
	}
	if l := pickYouTube(rs, "HARVEY BAND", "White"); l != nil {
		t.Errorf("track by track accepted: %v", l)
	}
	if l := pickYouTube(rs, "STEAK", "Steak"); l != nil {
		t.Errorf("wrong channel accepted: %v", l)
	}
	if l := pickYouTube(rs, "JUNIUS", "Sotera"); l != nil {
		t.Errorf("older album accepted: %v", l)
	}
	if l := pickYouTube(rs, "HYPNO5E", "Trame Noire"); l == nil || l.Label != "full album" {
		t.Errorf("got %v", l)
	}
}
