package karma

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClient(t *testing.T) {
	var wishes []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		var b struct {
			Query    string
			Lossless bool
		}
		json.NewDecoder(r.Body).Decode(&b)
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/status":
			w.Write([]byte(`{"version":"0.1"}`))
		case "POST /api/v1/searches":
			if b.Query == "offline" {
				w.WriteHeader(503)
				return
			}
			w.WriteHeader(201)
			w.Write([]byte(`{"id":7}`))
		case "POST /api/v1/wishes":
			if len(wishes) > 0 {
				w.WriteHeader(409)
				return
			}
			if !b.Lossless {
				t.Error("lossless lost")
			}
			wishes = append(wishes, b.Query)
			w.WriteHeader(201)
		case "GET /api/v1/wishes":
			w.Write([]byte(`[{"query":"A B"}]`))
		}
	}))
	defer s.Close()
	c, ctx := Client{s.URL + "/", "tok"}, t.Context()
	if v, err := c.Status(ctx); v != "0.1" || err != nil {
		t.Error(v, err)
	}
	if u, err := c.Search(ctx, "x"); u != s.URL+"/#/search/7" || err != nil {
		t.Error(u, err)
	}
	if _, err := c.Search(ctx, "offline"); err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Error(err)
	}
	if err := c.Wish(ctx, "A B", true); err != nil {
		t.Error(err)
	}
	if err := c.Wish(ctx, "A B", true); !errors.Is(err, ErrKnown) {
		t.Error(err)
	}
	if w, err := c.Wishes(ctx); err != nil || len(w) != 1 || w[0] != "a b" {
		t.Error(w, err)
	}
	c.Token = "secret-x"
	if _, err := c.Status(ctx); err == nil || strings.Contains(err.Error(), "secret-x") {
		t.Error(err)
	}
}

func TestQuery(t *testing.T) {
	for _, c := range [][3]string{
		{"The Let’s Go’s", "One (Reissue)", "The Let’s Go’s One"},
		{"NOFX", "The War / Wolves", "NOFX The War"},
		{"Curt", "s/t", "Curt"},
		{"A", "-B: \"C\"", "A B C"},
		{"Sunn O)))", "(X)", "Sunn O X"},
	} {
		if got := Query(c[0], c[1]); got != c[2] {
			t.Errorf("%q, want %q", got, c[2])
		}
	}
}

func TestLocalToken(t *testing.T) {
	for _, u := range []string{"http://192.0.2.1:5030", "https://karma.example", "http://127.0.0.1.example:1"} {
		if LocalToken(t.Context(), u) != "" {
			t.Errorf("token for %s", u)
		}
	}
}
