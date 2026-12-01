package history

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTaste(t *testing.T) {
	x := NewTaste()
	x.Add("lastfm", []Artist{{Name: "Harmful", Plays: 323}, {Name: "Mark Lanegan", Plays: 60}, {Name: "The Cure", Plays: 779}, {Name: "Can", Plays: 3}, {Name: "Curt", Plays: 1}, {Name: "Gruesome", Plays: 50}, {Name: "Various Artists", Plays: 900}})
	x.Add("melody", []Artist{{Name: "Harmful", Albums: []string{"Counterbalance", "Harmful"}}})
	text := "Vier Frankfurter aus Bands wie HARMFUL, RINDERWAHNSINN und THE CURE. Erinnert an Mark Lanegan. Das CAN man so sagen. JOANA GRUESOME."
	h := x.Hint("CURT", "s/t", text)
	if !strings.Contains(h, "Harmful (323 plays, owns 2)") || !strings.Contains(h, "The Cure (779 plays)") || !strings.Contains(h, "Mark Lanegan") {
		t.Error(h)
	}
	if strings.Contains(h, "Can (") {
		t.Error("barely known artist named: " + h)
	}
	if strings.Contains(h, "Gruesome") || x.Get("Various Artists") != nil {
		t.Error("part of a name or pseudo-artist: " + h)
	}
	if !x.Owns("HARMFUL", "s/t") || x.Owns("Harmful", "Other") || x.Owns("Nobody", "x") {
		t.Error("owns")
	}
	if x.Get("CURE") == nil || x.Get("The Harmful") == nil || x.Get("The") != nil {
		t.Error("leading The")
	}
	if s := x.Summary(); !strings.HasPrefix(s, "Most played on Last.fm: The Cure 779, Harmful 323") || strings.Contains(s, "12 months") {
		t.Error(s)
	}
}

func TestLastFM(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.URL.RawQuery != "" || r.Form.Get("api_key") != "k" {
			t.Error("key must be in the body")
		}
		if r.Form.Get("user") == "bad" {
			fmt.Fprint(w, `{"error":6,"message":"User not found"}`)
			return
		}
		n := map[string]string{"overall": "100", "12month": "7"}[r.Form.Get("period")]
		fmt.Fprintf(w, `{"topartists":{"artist":[{"name":"A","playcount":"%s"}],"@attr":{"totalPages":"1"}}}`, n)
	}))
	defer srv.Close()
	as, err := lastFM(context.Background(), srv.URL, "u", "k", func(int, int, string) {})
	if err != nil || len(as) != 1 || as[0].Plays != 100 || as[0].Recent != 7 {
		t.Errorf("%+v %v", as, err)
	}
	if _, err := lastFM(context.Background(), srv.URL, "bad", "k", func(int, int, string) {}); err == nil || strings.Contains(err.Error(), "api_key") {
		t.Error(err)
	}
}

func TestMelody(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		for s := bufio.NewScanner(c); s.Scan(); {
			var q struct {
				ID     int
				Method string
				Params map[string]any
			}
			json.Unmarshal(s.Bytes(), &q)
			res := `{"entries":[],"more":false}`
			switch {
			case q.Method == "session.authenticate":
				res = fmt.Sprintf(`{"authenticated":%v}`, q.Params["password"] == "pw")
			case q.Method == "catalogue.query":
				res = `{"entries":[{"artist":"A","album":"One"},{"artist":"A","album":"Two"}],"more":false}`
			case q.Params["query"] == "HISTORY(playcount) GREATER 0":
				res = `{"entries":[{"artist":"A"},{"artist":"A"}],"more":false}`
			case q.Params["query"] == "HISTORY(playcount) GREATER 1":
				res = `{"entries":[{"artist":"A"}],"more":false}`
			}
			fmt.Fprintf(c, "{\"event\":\"x\"}\n{\"id\":%d,\"result\":%s}\n", q.ID, res)
		}
	}()
	as, err := Melody(context.Background(), l.Addr().String(), "pw")
	if err != nil || len(as) != 1 || as[0].Plays != 3 || len(as[0].Albums) != 2 {
		t.Errorf("%+v %v", as, err)
	}
}
