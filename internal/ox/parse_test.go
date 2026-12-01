package ox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The PDFs are not in the repository; the test is skipped without them.
func TestIssues(t *testing.T) {
	dir := os.Getenv("OX_DIR")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, "ox")
	}
	for _, c := range []struct {
		issue string
		min   int
		ends  map[string]string // artist -> end of text
	}{
		{"188", 265, map[string]string{"DIE ANSTALT": "Ein großartiges Debütalbum."}},
		{"189", 325, map[string]string{
			"HIPPOTRAKTOR":    "mächtige Gitarren?",
			"HYPNO5E":         "Granden des Genres.",
			"TEENAGE FANCLUB": "wie TEENAGE FANCLUB.",
			"BAD RELIGION":    "Es lohnt sich tatsächlich.",
			"KRIME":           "zu ihren besten Zeiten.",
			"SEBADOH":         "im Schaffen der Band.",
		}},
	} {
		f := filepath.Join(dir, "Ox"+c.issue+".pdf")
		if _, err := os.Stat(f); err != nil {
			t.Skip(err)
		}
		revs, err := Parse(f, c.issue)
		if err != nil {
			t.Fatal(err)
		}
		if len(revs) < c.min {
			t.Errorf("%s: %d reviews, want at least %d", c.issue, len(revs), c.min)
		}
		open, top := 0, 0
		for _, r := range revs {
			if r.Top {
				top++
				if r.Album == "" {
					t.Errorf("%s %s: no album", c.issue, r.Artist)
				}
			}
			if r.Open {
				open++
				t.Logf("%s p.%d cut off: %s", c.issue, r.Page, r.Artist)
			}
			if n := len(r.Text); n > 2600 && !r.Top || n > 3200 {
				t.Errorf("%s %s: %d bytes, probably two reviews", c.issue, r.Artist, n)
			}
			if w := c.ends[r.Artist]; w != "" && !strings.HasSuffix(r.Text, w) {
				t.Errorf("%s %s ends %q", c.issue, r.Artist, r.Text[max(0, len(r.Text)-60):])
			}
		}
		if top != 8 {
			t.Errorf("%s: %d Top of the Ox reviews, want 8", c.issue, top)
		}
		if open > 3 {
			t.Errorf("%s: %d reviews cut off", c.issue, open)
		}
	}
}

func TestJoin(t *testing.T) {
	for _, c := range [][3]string{
		{"kolossalen Riff-", "gebirgen ab", "kolossalen Riffgebirgen ab"},
		{"Trio KRAT-", "ZEN denke", "Trio KRATZEN denke"},
		{"Post-", "Punk", "Post-Punk"},
		{"Noise-", "und Punk", "Noise- und Punk"},
		{"ein Satz", "geht weiter", "ein Satz geht weiter"},
	} {
		if got := join(c[0], c[1]); got != c[2] {
			t.Errorf("join(%q, %q) = %q", c[0], c[1], got)
		}
	}
}
