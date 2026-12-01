// Package karma hands searches and wishes to a Karma daemon (Soulseek). It
// downloads nothing.
package karma

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// URL is where karmad listens if nothing else is set.
const URL = "http://127.0.0.1:5030"

type Client struct{ URL, Token string }

var ErrKnown = errors.New("already on the wishlist")

func CheckURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("the Karma address must look like " + URL)
	}
	return nil
}

// LocalToken asks karmad for its token if base is on this machine.
func LocalToken(ctx context.Context, base string) string {
	u, err := url.Parse(base)
	if err != nil {
		return ""
	}
	if ip := net.ParseIP(u.Hostname()); u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "karmad", "token").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

var client = &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse // the token is for this host only
}}

func (c Client) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.URL, "/")+"/api/v1"+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := client.Do(req)
	if err != nil {
		return errors.New("Karma does not answer at " + c.URL)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return err
	}
	switch {
	case res.StatusCode == 401 || res.StatusCode == 403:
		return errors.New("Karma does not accept the token")
	case res.StatusCode == 409:
		return ErrKnown
	case res.StatusCode == 503:
		return errors.New("Karma is not connected to Soulseek")
	case res.StatusCode/100 != 2:
		return fmt.Errorf("Karma: %s", res.Status)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return errors.New("no Karma daemon at " + c.URL)
	}
	return nil
}

// Status returns the version of the daemon.
func (c Client) Status(ctx context.Context) (string, error) {
	var v struct{ Version string }
	if err := c.call(ctx, "GET", "/status", nil, &v); err != nil {
		return "", err
	}
	if v.Version == "" {
		return "", errors.New("no Karma daemon at " + c.URL)
	}
	return v.Version, nil
}

// Search starts a search and returns the address of its results.
func (c Client) Search(ctx context.Context, query string) (string, error) {
	var v struct{ ID int64 }
	if err := c.call(ctx, "POST", "/searches", map[string]any{"query": query}, &v); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s/#/search/%d", strings.TrimRight(c.URL, "/"), v.ID), nil
}

func (c Client) Wish(ctx context.Context, query string, lossless bool) error {
	return c.call(ctx, "POST", "/wishes", map[string]any{"query": query, "lossless": lossless}, nil)
}

// Wishes returns the queries on the wishlist in lower case.
func (c Client) Wishes(ctx context.Context) ([]string, error) {
	var v []struct{ Query string }
	if err := c.call(ctx, "GET", "/wishes", nil, &v); err != nil {
		return nil, err
	}
	out := []string{}
	for _, w := range v {
		out = append(out, strings.ToLower(w.Query))
	}
	return out, nil
}

var (
	extraRe = regexp.MustCompile(`\s*[(\[][^)\]]*[)\]]`)
	wordRe  = regexp.MustCompile(`[^\p{L}\p{M}\p{N}'’&.]+`)
)

// Query makes search words of a release. A leading minus would exclude words.
func Query(artist, album string) string {
	if a := strings.ToLower(strings.TrimSpace(album)); a == "s/t" {
		album = ""
	}
	if a, _, ok := strings.Cut(album, " / "); ok { // two reissues in one review
		album = a
	}
	if a := extraRe.ReplaceAllString(album, ""); strings.TrimSpace(a) != "" {
		album = a
	}
	return strings.TrimSpace(wordRe.ReplaceAllString(artist+" "+album, " "))
}
