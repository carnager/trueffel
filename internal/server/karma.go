package server

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"trueffel/internal/karma"
)

func (s *Server) karma(ctx context.Context) (karma.Client, error) {
	c := karma.Client{URL: s.setting("karma.url", "KARMA_URL")}
	if c.URL == "" {
		c.URL = karma.URL
	}
	if err := karma.CheckURL(c.URL); err != nil {
		return c, err
	}
	c.URL = strings.TrimRight(c.URL, "/")
	if c.Token = secret("KARMA_TOKEN", "karma.token"); c.Token == "" {
		c.Token = karma.LocalToken(ctx, c.URL)
	}
	if c.Token == "" {
		return c, errors.New("the Karma token is missing; karmad token prints it")
	}
	return c, nil
}

// karmaState gives the wishes, so that wished releases can be marked.
func (s *Server) karmaState(w http.ResponseWriter, r *http.Request) {
	v := map[string]any{"on": s.st.Setting("karma", "") == "on", "url": karma.URL, "wishes": []string{}, "error": ""}
	if v["on"] == true {
		c, err := s.karma(r.Context())
		var wishes []string
		if err == nil {
			wishes, err = c.Wishes(r.Context())
		}
		if err != nil {
			v["error"] = err.Error()
		} else {
			v["wishes"] = wishes
		}
	}
	reply(w, v, nil)
}

func (s *Server) karmaConnect(w http.ResponseWriter, r *http.Request) {
	c, err := s.karma(r.Context())
	if err == nil {
		_, err = c.Status(r.Context())
	}
	if err == nil {
		err = s.st.SetSetting("karma", "on")
	}
	reply(w, "ok", err)
}

func (s *Server) karmaOff(w http.ResponseWriter, r *http.Request) {
	reply(w, "ok", s.st.SetSetting("karma", ""))
}

func (s *Server) karmaQuery(r *http.Request) (karma.Client, string, error) {
	if s.st.Setting("karma", "") != "on" {
		return karma.Client{}, "", errors.New("Karma is not connected")
	}
	artist, album, _, err := s.st.Release(id(r))
	if err != nil {
		return karma.Client{}, "", err
	}
	q := karma.Query(artist, album)
	if q == "" {
		return karma.Client{}, "", errors.New("nothing to search for")
	}
	c, err := s.karma(r.Context())
	return c, q, err
}

func (s *Server) karmaSearch(w http.ResponseWriter, r *http.Request) {
	c, q, err := s.karmaQuery(r)
	u := ""
	if err == nil {
		u, err = c.Search(r.Context(), q)
	}
	reply(w, map[string]string{"url": u}, err)
}

func (s *Server) karmaWish(w http.ResponseWriter, r *http.Request) {
	c, q, err := s.karmaQuery(r)
	if err == nil {
		err = c.Wish(r.Context(), q, s.st.Setting("karma.lossless", "") == "on")
	}
	if errors.Is(err, karma.ErrKnown) {
		err = nil
	}
	reply(w, map[string]string{"query": strings.ToLower(q)}, err)
}
