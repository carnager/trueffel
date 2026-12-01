package server

import (
	_ "embed"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"

	"trueffel/internal/history"
)

//go:embed trueffel.user.js
var userscript string

// userscript is set up for the address it is fetched from, which guard has
// checked to be this machine.
func (s *Server) userscript(w http.ResponseWriter, r *http.Request) {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	fmt.Fprint(w, strings.NewReplacer("__ORIGIN__", "http://"+r.Host, "__HOST__", host).Replace(userscript))
}

// addLastFM takes the artists of one library page.
func (s *Server) addLastFM(w http.ResponseWriter, r *http.Request) {
	var b struct {
		User    string
		Artists []history.Artist
	}
	if !body(w, r, &b) {
		return
	}
	user := s.st.Setting("lastfm.user", "")
	switch {
	case user == "":
		reply(w, nil, errors.New("set the Last.fm user under Settings first"))
		return
	case !strings.EqualFold(user, b.User):
		reply(w, nil, fmt.Errorf("this is not the library of %s", user))
		return
	case len(b.Artists) == 0 || len(b.Artists) > 500:
		reply(w, nil, errors.New("no artists"))
		return
	}
	as := make([]history.Artist, 0, len(b.Artists))
	for _, a := range b.Artists {
		a.Name = strings.TrimSpace(a.Name)
		if a.Name == "" || len(a.Name) > 300 || a.Plays < 1 || a.Plays > 10_000_000 {
			reply(w, nil, errors.New("not a usable list of artists"))
			return
		}
		as = append(as, history.Artist{Name: a.Name, Plays: a.Plays})
	}
	n, err := s.st.MergeArtists("lastfm", as)
	reply(w, map[string]int{"total": n}, err)
}
