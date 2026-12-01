// Package history reads listening data and libraries: Last.fm, melody, MPD
// and Subsonic servers.
package history

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Artist struct {
	Name   string
	Plays  int      // all time
	Recent int      // last 12 months; Last.fm only
	Albums []string // owned; players only
}

// LastFM reads the artists of a user. The key is sent in the request body, so
// it does not show up in errors or logs.
func LastFM(ctx context.Context, user, key string, progress func(done, total int, status string)) ([]Artist, error) {
	return lastFM(ctx, "https://ws.audioscrobbler.com/2.0/", user, key, progress)
}

func lastFM(ctx context.Context, base, user, key string, progress func(done, total int, status string)) ([]Artist, error) {
	by := map[string]*Artist{}
	var order []string
	for _, period := range []string{"overall", "12month"} {
		pages := 1
		for p := 1; p <= pages && p <= 60; p++ {
			f := url.Values{"method": {"user.gettopartists"}, "user": {user}, "api_key": {key}, "period": {period},
				"limit": {"500"}, "page": {strconv.Itoa(p)}, "format": {"json"}}
			var v struct {
				Error   int
				Message string
				Top     struct {
					Artist []struct{ Name, Playcount string }
					Attr   struct{ TotalPages string } `json:"@attr"`
				} `json:"topartists"`
			}
			if err := post(ctx, base, f, &v); err != nil {
				return nil, err
			}
			if v.Error != 0 {
				return nil, fmt.Errorf("last.fm: %s", v.Message)
			}
			pages, _ = strconv.Atoi(v.Top.Attr.TotalPages)
			low := false
			for _, a := range v.Top.Artist {
				n, _ := strconv.Atoi(a.Playcount)
				low = low || n < 2
				x := by[a.Name]
				if x == nil {
					x = &Artist{Name: a.Name}
					by[a.Name] = x
					order = append(order, a.Name)
				}
				if period == "overall" {
					x.Plays = n
				} else {
					x.Recent = n
				}
			}
			progress(p, pages, "last.fm "+period)
			if low {
				break // single plays say little
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(300 * time.Millisecond):
			}
		}
	}
	out := make([]Artist, 0, len(order))
	for _, n := range order {
		out = append(out, *by[n])
	}
	return out, nil
}

func post(ctx context.Context, u string, f url.Values, v any) error {
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(c, "POST", u, strings.NewReader(f.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "trueffel")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := json.NewDecoder(res.Body).Decode(v); err != nil {
		return fmt.Errorf("last.fm: %s: %w", res.Status, err)
	}
	return nil
}

// Melody reads the library of a melody engine, with the plays it counted.
func Melody(ctx context.Context, addr, password string) ([]Artist, error) {
	network := "tcp"
	if strings.HasPrefix(addr, "/") {
		network = "unix"
	} else if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(addr, "6603")
	}
	d := net.Dialer{Timeout: 5 * time.Second}
	nc, err := d.DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	defer nc.Close()
	nc.SetDeadline(time.Now().Add(2 * time.Minute))
	defer context.AfterFunc(ctx, func() { nc.SetDeadline(time.Now()) })()
	m := &melody{nc: nc, r: bufio.NewReader(nc)}
	if password != "" {
		var a struct{ Authenticated bool }
		if err := m.call("session.authenticate", map[string]any{"password": password}, &a); err != nil {
			return nil, err
		}
		if !a.Authenticated {
			return nil, errors.New("melody: authentication refused")
		}
	}
	c := newCollector()
	type page struct {
		Entries []struct{ Artist, Album string }
		More    bool
	}
	const limit = 100000
	var lib page
	if err := m.call("catalogue.query", map[string]any{"kind": 1, "offset": 0, "limit": limit, "fields": []string{"artist", "album"}}, &lib); err != nil {
		return nil, err
	}
	for _, e := range lib.Entries {
		if e.Artist != "" && e.Album != "" {
			c.album(e.Artist, e.Album)
		}
	}
	// The protocol filters by play count but does not return it: a track with
	// n plays shows up in the first n of these lists.
	for n := 0; n < 200; n++ {
		var p page
		if err := m.call("catalogue.filter", map[string]any{"query": fmt.Sprintf("HISTORY(playcount) GREATER %d", n), "offset": 0, "limit": limit, "fields": []string{"artist"}}, &p); err != nil {
			if n == 0 {
				break // engine without history
			}
			return nil, err
		}
		if len(p.Entries) == 0 {
			break
		}
		for _, e := range p.Entries {
			if e.Artist != "" {
				c.get(e.Artist).Plays++
			}
		}
	}
	return c.list(), nil
}

type melody struct {
	nc net.Conn
	r  *bufio.Reader
	id int
}

func (m *melody) call(method string, params, out any) error {
	m.id++
	req, err := json.Marshal(map[string]any{"id": m.id, "method": method, "params": params})
	if err != nil {
		return err
	}
	if _, err := m.nc.Write(append(req, '\n')); err != nil {
		return fmt.Errorf("melody: %w", err)
	}
	for {
		line, err := m.r.ReadBytes('\n')
		if err != nil {
			return fmt.Errorf("melody: %s: %w", method, err)
		}
		var v struct {
			ID     *int
			Result json.RawMessage
			Error  *struct{ Message string }
		}
		if err := json.Unmarshal(line, &v); err != nil {
			return fmt.Errorf("melody: %w", err)
		}
		if v.ID == nil || *v.ID != m.id {
			continue // event
		}
		if v.Error != nil {
			return fmt.Errorf("melody: %s: %s", method, v.Error.Message)
		}
		return json.Unmarshal(v.Result, out)
	}
}
