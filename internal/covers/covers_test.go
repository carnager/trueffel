package covers

import (
	"context"
	"net/url"
	"os"
	"testing"
)

func TestAllowed(t *testing.T) {
	for u, want := range map[string]bool{
		"https://x.bandcamp.com/album/y": true, "https://f4.bcbits.com/img/a1_2.jpg": true, "https://cdn-images.dzcdn.net/x": true,
		"http://x.bandcamp.com/": false, "https://bandcamp.com.evil.org/": false, "https://evilbandcamp.com/": false,
		"https://127.0.0.1/": false, "https://x.bandcamp.com:8080/": false, "https://api.deezer.com@evil.org/": false,
	} {
		p, _ := url.Parse(u)
		if allowed(p) != want {
			t.Errorf("%s: %v", u, !want)
		}
	}
}

func TestSame(t *testing.T) {
	if !same("The Afghan Whigs", "AFGHAN WHIGS") || same("Low", "Lowly") || same("!!!", "???") {
		t.Error("names compared wrong")
	}
}

func TestNone(t *testing.T) {
	c := New(t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// cancelled while looking up: nothing is remembered
	c.slot <- struct{}{}
	c.slot <- struct{}{}
	c.slot <- struct{}{}
	if _, err := c.Get(ctx, "a", "b", ""); err != context.Canceled {
		t.Error(err)
	}
	if d, _ := os.ReadDir(c.Dir); len(d) != 0 {
		t.Error("stored", d)
	}
}
