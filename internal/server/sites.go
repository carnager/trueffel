package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	sites "trueffel/internal/web"
)

// firstDays is how far back a site is read the first time.
const firstDays = 60

type site struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Note string `json:"note"`
	On   bool   `json:"on"`
	Last string `json:"last"`
	Err  string `json:"error"`
	Own  bool   `json:"own"` // added by the user
	read func(ctx context.Context, since time.Time, k sites.Sink) error
}

func (s *Server) sites() []site {
	off := strings.Split(s.st.Setting("sites.off", ""), ",")
	out := []site{
		{ID: "visions", Name: "Visions", Note: "paid reviews: opening only", read: sites.Visions},
		{ID: "ox", Name: "Ox-Fanzine", Note: "the issue that is online", read: func(ctx context.Context, _ time.Time, k sites.Sink) error {
			n, err := sites.OxOnline(ctx, s.st.Setting("read.ox.issue", ""), k)
			if err == nil {
				err = s.st.SetSetting("read.ox.issue", n)
			}
			return err
		}},
	}
	feeds, broken := sites.Feeds(configFile("sites"))
	for _, err := range broken {
		log.Printf("sites: %v", err)
	}
	for _, f := range feeds {
		x := site{ID: f.ID, Name: f.Name, Own: f.Own, read: f.Read}
		if f.NoAI {
			x.Note = "no AI, matched by tags"
		}
		out = append(out, x)
	}
	for i := range out {
		x := &out[i]
		x.On = !slices.Contains(off, x.ID)
		x.Last = s.st.Setting("read."+x.ID, "")
		x.Err = s.st.Setting("read."+x.ID+".error", "")
	}
	return out
}

func (s *Server) listSites(w http.ResponseWriter, r *http.Request) { reply(w, s.sites(), nil) }

func (s *Server) fetch(w http.ResponseWriter, r *http.Request) { reply(w, "started", s.readSites("")) }

// readSites reads one site, or all that are switched on, side by side. One failing
// does not stop the others.
func (s *Server) readSites(only string) error {
	var on []site
	for _, x := range s.sites() {
		if only == x.ID || only == "" && x.On {
			on = append(on, x)
		}
	}
	if len(on) == 0 {
		return errors.New("no site is switched on")
	}
	return s.start("read reviews", func(ctx context.Context, j *progress) error {
		var mu sync.Mutex
		done, added := 0, 0
		var bad []string
		show := func() { j.set(done, len(on), fmt.Sprintf("sites, %d new reviews", added)) }
		show()
		var wg sync.WaitGroup
		for _, x := range on {
			wg.Go(func() {
				began := time.Now()
				since := began.AddDate(0, 0, -firstDays)
				if t, err := time.Parse(time.RFC3339, x.Last); err == nil {
					// a few days more, for reviews published late
					since = t.AddDate(0, 0, -4)
				}
				err := x.read(ctx, since, sites.Sink{Known: s.st.HasReviewURL, Progress: func(int, int, string) {},
					Add: func(r sites.Review) error {
						if err := s.st.AddWeb(r); err != nil {
							return err
						}
						mu.Lock()
						defer mu.Unlock()
						added++
						show()
						return nil
					}})
				mu.Lock()
				defer mu.Unlock()
				done++
				show()
				if ctx.Err() != nil {
					return
				}
				msg := ""
				if err != nil {
					msg = err.Error()
					bad = append(bad, x.Name)
				} else {
					s.st.SetSetting("read."+x.ID, began.UTC().Format(time.RFC3339))
				}
				s.st.SetSetting("read."+x.ID+".error", msg)
			})
		}
		wg.Wait()
		j.set(done, len(on), fmt.Sprintf("%d new reviews", added))
		if bad != nil {
			return fmt.Errorf("%d new reviews; failed: %s", added, strings.Join(bad, ", "))
		}
		return nil
	})
}

// Daily reads the sites once a day while the program runs.
func (s *Server) Daily(ctx context.Context) {
	for t := time.NewTimer(20 * time.Second); ; t.Reset(10 * time.Minute) {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		last, err := time.Parse(time.RFC3339, s.st.Setting("read.daily", ""))
		if s.st.Setting("sites.daily", "") == "off" || err == nil && time.Since(last) < 24*time.Hour {
			continue
		}
		if s.readSites("") == nil {
			s.st.SetSetting("read.daily", time.Now().UTC().Format(time.RFC3339))
		}
	}
}

// probeSite shows what a new site would give.
func (s *Server) probeSite(w http.ResponseWriter, r *http.Request) {
	var b struct {
		URL    string
		Titles []string
	}
	if !body(w, r, &b) {
		return
	}
	names, err := s.st.Artists()
	if err != nil {
		reply(w, nil, err)
		return
	}
	feeds, _ := sites.Feeds(configFile("sites"))
	for _, f := range feeds {
		if sites.SameSite(f.URL, b.URL) {
			reply(w, nil, fmt.Errorf("%s is there already", f.Name))
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	p, err := sites.Probe(ctx, b.URL, b.Titles, sites.Names(names))
	reply(w, p, err)
}

// addSite stores a site as a file and reads it.
func (s *Server) addSite(w http.ResponseWriter, r *http.Request) {
	var f sites.Feed
	if !body(w, r, &f) {
		return
	}
	f.Name, f.Own = strings.TrimSpace(f.Name), false
	err := f.Check()
	for _, x := range s.sites() {
		if err == nil && (x.ID == f.ID || strings.EqualFold(x.Name, f.Name)) {
			err = fmt.Errorf("%s is there already", x.Name)
		}
	}
	if err != nil {
		reply(w, nil, err)
		return
	}
	id := f.ID
	f.ID = "" // the file name
	raw, err := json.MarshalIndent(f, "", " ")
	if err == nil {
		err = os.MkdirAll(configFile("sites"), 0o700)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(configFile("sites"), id+".json"), append(raw, '\n'), 0o600)
	}
	if err != nil {
		reply(w, nil, err)
		return
	}
	// a busy program reads it with the next daily run
	started := s.readSites(id) == nil
	reply(w, map[string]bool{"reading": started}, nil)
}

// removeSite removes the file of a site the user added. Its reviews stay.
func (s *Server) removeSite(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	for _, x := range s.sites() {
		if x.ID == id && x.Own {
			err := os.Remove(filepath.Join(configFile("sites"), id+".json"))
			if err == nil {
				err = s.st.SetSetting("read."+id, "")
			}
			reply(w, "ok", err)
			return
		}
	}
	reply(w, nil, errors.New("only added sites can be removed"))
}
