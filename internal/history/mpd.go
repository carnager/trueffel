package history

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

type mpd struct {
	nc net.Conn
	r  *bufio.Reader
}

func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// command sends one command and returns its answer without the final OK.
func (m *mpd) command(cmd string) ([]string, error) {
	if strings.ContainsAny(cmd, "\n\r") {
		return nil, fmt.Errorf("mpd: line break in command")
	}
	m.nc.SetDeadline(time.Now().Add(time.Minute))
	if _, err := m.nc.Write([]byte(cmd + "\n")); err != nil {
		return nil, fmt.Errorf("mpd: %w", err)
	}
	var out []string
	for {
		l, err := m.r.ReadString('\n')
		if err != nil {
			return nil, fmt.Errorf("mpd: %w", err)
		}
		l = strings.TrimRight(l, "\n")
		if l == "OK" {
			return out, nil
		}
		if strings.HasPrefix(l, "ACK ") {
			return nil, fmt.Errorf("mpd: %s", l)
		}
		out = append(out, l)
	}
}

// MPD reads the collection. Plays come from the stickers "playCount" (myMPD)
// and "playcount", if the server has a sticker database. addr may be
// host[:port], password@host[:port] or a socket path.
func MPD(ctx context.Context, addr, password string, progress func(done, total int, status string)) ([]Artist, error) {
	if i := strings.LastIndexByte(addr, '@'); i > 0 && !strings.HasPrefix(addr, "/") {
		if password == "" {
			password = addr[:i]
		}
		addr = addr[i+1:]
	}
	network := "tcp"
	if strings.HasPrefix(addr, "/") {
		network = "unix"
	} else if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(addr, "6600")
	}
	d := net.Dialer{Timeout: 5 * time.Second}
	nc, err := d.DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	defer nc.Close()
	defer context.AfterFunc(ctx, func() { nc.Close() })()
	m := &mpd{nc, bufio.NewReader(nc)}
	nc.SetDeadline(time.Now().Add(10 * time.Second))
	if g, err := m.r.ReadString('\n'); err != nil || !strings.HasPrefix(g, "OK MPD") {
		return nil, fmt.Errorf("mpd: unexpected greeting")
	}
	if password != "" {
		if _, err := m.command("password " + quote(password)); err != nil {
			return nil, fmt.Errorf("mpd: password refused")
		}
	}
	lib, err := m.command("list album group albumartist")
	if err != nil {
		return nil, err
	}
	c := newCollector()
	cur := ""
	for _, l := range lib {
		k, v, _ := strings.Cut(l, ": ")
		switch strings.ToLower(k) {
		case "albumartist":
			cur = v
		case "album":
			if cur != "" && v != "" {
				c.album(cur, v)
			}
		}
	}
	seen := map[string]bool{}
	for _, name := range []string{"playCount", "playcount"} {
		ls, err := m.command(`sticker find song "" ` + name)
		if err != nil {
			continue // no sticker database, or no such sticker
		}
		file := ""
		for i, l := range ls {
			k, v, _ := strings.Cut(l, ": ")
			if k == "file" {
				file = v
				continue
			}
			_, num, ok := strings.Cut(v, "=")
			n, err := strconv.Atoi(num)
			if k != "sticker" || !ok || err != nil || n <= 0 || seen[file] {
				continue
			}
			seen[file] = true
			if a := m.artist(file); a != "" {
				c.get(a).Plays += n
			}
			if i%200 < 2 {
				progress(i/2, len(ls)/2, "mpd play counts")
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
		}
	}
	return c.list(), nil
}

func (m *mpd) artist(file string) string {
	ls, err := m.command("lsinfo " + quote(file))
	if err != nil {
		return ""
	}
	track, album := "", ""
	for _, l := range ls {
		k, v, _ := strings.Cut(l, ": ")
		switch strings.ToLower(k) {
		case "artist":
			if track == "" {
				track = v
			}
		case "albumartist":
			if album == "" {
				album = v
			}
		}
	}
	// compilations: the track's own artist
	if album == "" || notArtistName(album) {
		return track
	}
	return album
}

// collector gathers artists in the order they appear.
type collector struct {
	by    map[string]*Artist
	order []string
}

func newCollector() *collector { return &collector{by: map[string]*Artist{}} }

func (c *collector) get(n string) *Artist {
	if c.by[n] == nil {
		c.by[n] = &Artist{Name: n}
		c.order = append(c.order, n)
	}
	return c.by[n]
}

func (c *collector) album(artist, album string) {
	a := c.get(artist)
	a.Albums = append(a.Albums, album)
}

func (c *collector) list() []Artist {
	out := make([]Artist, 0, len(c.order))
	for _, n := range c.order {
		out = append(out, *c.by[n])
	}
	return out
}
