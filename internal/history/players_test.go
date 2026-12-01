package history

import (
	"bufio"
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func quiet(int, int, string) {}

func TestMPD(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			fmt.Fprint(c, "OK MPD 0.24.0\n")
			auth := false
			for s := bufio.NewScanner(c); s.Scan(); {
				switch cmd := s.Text(); {
				case cmd == `password "p\"w"`:
					auth = true
					fmt.Fprint(c, "OK\n")
				case !auth:
					fmt.Fprint(c, "ACK [4@0] {} no permission\n")
				case cmd == "list album group albumartist":
					fmt.Fprint(c, "AlbumArtist: A\nAlbum: One\nAlbum: Two\nAlbumArtist: \nAlbum: X\nAlbumArtist: B: C\nAlbum: T: U\nOK\n")
				case cmd == `sticker find song "" playCount`:
					fmt.Fprint(c, "file: a \"1\".mp3\nsticker: playCount=3\nfile: v.mp3\nsticker: playCount=2\nOK\n")
				case cmd == `lsinfo "a \"1\".mp3"`:
					fmt.Fprint(c, "file: a\nArtist: A feat. Z\nAlbumArtist: A\nOK\n")
				case cmd == `lsinfo "v.mp3"`:
					fmt.Fprint(c, "file: v\nArtist: Guest\nAlbumArtist: Various Artists\nOK\n")
				default:
					fmt.Fprint(c, "ACK [5@0] {} unknown\n")
				}
			}
			c.Close()
		}
	}()
	as, err := MPD(context.Background(), `p"w@`+l.Addr().String(), "", quiet)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(as) != "[{A 3 0 [One Two]} {B: C 0 0 [T: U]} {Guest 2 0 []}]" {
		t.Error(as)
	}
	if _, err := MPD(context.Background(), l.Addr().String(), "wrong", quiet); err == nil || strings.Contains(err.Error(), "wrong") {
		t.Error(err)
	}
}

// LIVE_MPD=host:port go test -run LiveMPD -v
func TestLiveMPD(t *testing.T) {
	a := os.Getenv("LIVE_MPD")
	if a == "" {
		t.Skip("LIVE_MPD not set")
	}
	as, err := MPD(context.Background(), a, "", quiet)
	t.Log(as, err)
	if err != nil || len(as) == 0 {
		t.Fail()
	}
}

func TestSubsonic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		h := md5.Sum([]byte("pw" + q.Get("s")))
		if q.Get("p") != "" || q.Get("t") != hex.EncodeToString(h[:]) {
			fmt.Fprint(w, `{"subsonic-response":{"status":"failed","error":{"code":40,"message":"Wrong username or password"}}}`)
			return
		}
		al := []string{ // a server that caps pages at two albums
			`{"id":"1","name":"One","artist":"A","playCount":4},{"id":"2","name":"Two","artist":"A"}`,
			`{"id":"3","name":"Three","artist":"B","playCount":1}`, ``}
		i := map[string]int{"0": 0, "2": 1}
		n, ok := i[q.Get("offset")]
		if !ok {
			n = 2
		}
		fmt.Fprintf(w, `{"subsonic-response":{"status":"ok","albumList2":{"album":[%s]}}}`, al[n])
	}))
	defer srv.Close()
	as, err := Subsonic(context.Background(), srv.URL+"/", "u", "pw", quiet)
	if err != nil || fmt.Sprint(as) != "[{A 4 0 [One Two]} {B 1 0 [Three]}]" {
		t.Error(as, err)
	}
	if _, err := Subsonic(context.Background(), srv.URL, "u", "bad", quiet); err == nil || !strings.Contains(err.Error(), "Wrong username") {
		t.Error(err)
	}
	if _, err := Subsonic(context.Background(), "file:///etc", "u", "x", quiet); err == nil {
		t.Error("bad address accepted")
	}
	_, err = Subsonic(context.Background(), "http://127.0.0.1:1", "u", "x", quiet)
	if err == nil || strings.Contains(err.Error(), "t=") {
		t.Error(err)
	}
}
