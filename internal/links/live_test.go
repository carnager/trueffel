package links

import (
	"context"
	"encoding/json"
	"os"
	"testing"
)

// Compares lookups with hand-chosen links: LIVE=items.json go test -run Live -v
func TestLive(t *testing.T) {
	f := os.Getenv("LIVE")
	if f == "" {
		t.Skip("LIVE not set")
	}
	raw, _ := os.ReadFile(f)
	var items []struct {
		Source, Artist, Album string
		Picked                bool
		Links                 map[string][2]string
	}
	json.Unmarshal(raw, &items)
	n := 0
	for _, i := range items {
		if !i.Picked || i.Source != "Ox 189" {
			continue
		}
		n++
		got := map[string]Link{}
		for _, l := range Find(context.Background(), i.Artist, i.Album) {
			got[l.Kind] = l
		}
		for _, k := range []string{"bandcamp", "youtube"} {
			w, g := i.Links[k][0], got[k].URL
			switch {
			case g == w:
				t.Logf("same    %s %s", k, i.Artist)
			case g == "":
				t.Logf("missing %s %s", k, i.Artist)
			default:
				t.Logf("DIFF    %s %s: %s (%s) / hand: %s", k, i.Artist, g, got[k].Label, w)
			}
		}
	}
	t.Log(n, "releases")
}
