package history

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var subsonicClient = &http.Client{
	Timeout: 60 * time.Second,
	// the query carries the login token
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Subsonic reads the collection of a Subsonic server (Navidrome, gonic,
// Airsonic ...), with album play counts where the server reports them.
func Subsonic(ctx context.Context, base, user, password string, progress func(done, total int, status string)) ([]Artist, error) {
	u, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("subsonic: the address must start with http:// or https://")
	}
	if user == "" || password == "" {
		return nil, errors.New("subsonic: user or password missing")
	}
	const size = 500
	c := newCollector()
	seen := map[string]bool{}
	for off := 0; off < 500000; off += size {
		salt := make([]byte, 8)
		if _, err := rand.Read(salt); err != nil {
			return nil, err
		}
		s := hex.EncodeToString(salt)
		t := md5.Sum([]byte(password + s))
		q := url.Values{"u": {user}, "t": {hex.EncodeToString(t[:])}, "s": {s}, "v": {"1.16.1"}, "c": {"trueffel"}, "f": {"json"},
			"type": {"alphabeticalByArtist"}, "size": {fmt.Sprint(size)}, "offset": {fmt.Sprint(off)}}
		var v struct {
			R struct {
				Status string
				Error  *struct{ Message string }
				List   struct {
					Album []struct {
						ID, Name, Artist string
						PlayCount        int
					}
				} `json:"albumList2"`
			} `json:"subsonic-response"`
		}
		if err := subsonicGet(ctx, u.String()+"/rest/getAlbumList2?"+q.Encode(), &v); err != nil {
			return nil, err
		}
		if v.R.Status != "ok" {
			if v.R.Error != nil {
				return nil, fmt.Errorf("subsonic: %s", v.R.Error.Message)
			}
			return nil, errors.New("subsonic: unexpected answer")
		}
		fresh := 0
		for _, a := range v.R.List.Album {
			if seen[a.ID] {
				continue
			}
			seen[a.ID] = true
			fresh++
			if a.Artist != "" && a.Name != "" {
				c.album(a.Artist, a.Name)
				c.get(a.Artist).Plays += max(a.PlayCount, 0)
			}
		}
		progress(len(seen), 0, fmt.Sprintf("%d albums", len(seen)))
		// servers may cap the page size, so only an empty page ends the list
		if fresh == 0 {
			break
		}
		off += len(v.R.List.Album) - size
	}
	return c.list(), nil
}

func subsonicGet(ctx context.Context, u string, v any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return errors.New("subsonic: bad address")
	}
	res, err := subsonicClient.Do(req)
	if err != nil {
		// keep the token in the URL out of messages
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("subsonic: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("subsonic: %s", res.Status)
	}
	if err := json.NewDecoder(res.Body).Decode(v); err != nil {
		return fmt.Errorf("subsonic: %w", err)
	}
	return nil
}
