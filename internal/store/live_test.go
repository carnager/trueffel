package store

import (
	"os"
	"testing"
)

// LIVE=trueffel.db go test -run Hints -v ./internal/store
func TestHints(t *testing.T) {
	f := os.Getenv("LIVE")
	if f == "" {
		t.Skip("LIVE not set")
	}
	s, err := Open(f)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	x, err := s.Taste()
	if err != nil {
		t.Fatal(err)
	}
	revs, err := s.ToScore("Ox 189", "none", Missing)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range revs {
		if h := x.Hint(r.Artist, r.Album, r.Text); h != "" {
			n++
			if n%9 == 0 || r.Artist == "Curt" || r.Artist == "FELT" {
				t.Log(r.Artist, "::", h)
			}
		}
	}
	t.Log(n, "of", len(revs), "with hints;", len(x.Summary()), "bytes summary:", x.Summary()[:400])
}
