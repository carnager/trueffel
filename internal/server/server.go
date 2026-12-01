// Package server is the web UI and its API.
package server

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"trueffel/internal/covers"
	"trueffel/internal/history"
	"trueffel/internal/karma"
	"trueffel/internal/links"
	"trueffel/internal/llm"
	"trueffel/internal/ox"
	"trueffel/internal/score"
	"trueffel/internal/store"
)

//go:embed web
var web embed.FS

type Server struct {
	st     *store.Store
	mu     sync.Mutex
	job    *job
	covers *covers.Cache
}

type job struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Done   int    `json:"done"`
	Total  int    `json:"total"`
	Active bool   `json:"active"`
	Error  string `json:"error"`
	cancel context.CancelFunc
}

// New serves st. Covers are kept in the folder dir.
func New(st *store.Store, dir string) *Server { return &Server{st: st, covers: covers.New(dir)} }

func (s *Server) Handler() http.Handler {
	sub, _ := fs.Sub(web, "web")
	m := http.NewServeMux()
	m.Handle("GET /", http.FileServerFS(sub))
	m.HandleFunc("GET /api/items", s.items)
	m.HandleFunc("GET /api/items/{id}/text", s.text)
	m.HandleFunc("GET /api/items/{id}/cover", s.cover)
	m.HandleFunc("PUT /api/items/{id}/rating", s.rate)
	m.HandleFunc("DELETE /api/items/{id}/links/{kind}", s.dropLink)
	m.HandleFunc("GET /api/settings", s.getSettings)
	m.HandleFunc("PUT /api/settings", s.putSettings)
	m.HandleFunc("PUT /api/secret/{source}", s.putSecret)
	m.HandleFunc("DELETE /api/secret/{source}", s.deleteSecret)
	m.HandleFunc("GET /api/taste", s.taste)
	m.HandleFunc("POST /api/import", s.importPDF)
	m.HandleFunc("POST /api/sync", s.sync)
	m.HandleFunc("DELETE /api/history/{source}", s.forget)
	m.HandleFunc("POST /api/history/lastfm", s.addLastFM)
	m.HandleFunc("GET /trueffel.user.js", s.userscript)
	m.HandleFunc("POST /api/fetch", s.fetch)
	m.HandleFunc("GET /api/sites", s.listSites)
	m.HandleFunc("GET /api/karma", s.karmaState)
	m.HandleFunc("POST /api/karma", s.karmaConnect)
	m.HandleFunc("DELETE /api/karma", s.karmaOff)
	m.HandleFunc("POST /api/items/{id}/karma/search", s.karmaSearch)
	m.HandleFunc("POST /api/items/{id}/karma/wish", s.karmaWish)
	m.HandleFunc("POST /api/sites", s.addSite)
	m.HandleFunc("POST /api/sites/probe", s.probeSite)
	m.HandleFunc("DELETE /api/sites/{id}", s.removeSite)
	m.HandleFunc("GET /api/score", s.scoreCounts)
	m.HandleFunc("POST /api/score", s.score)
	m.HandleFunc("POST /api/links", s.findLinks)
	m.HandleFunc("GET /api/job", s.getJob)
	m.HandleFunc("DELETE /api/job", s.stopJob)
	return guard(m)
}

// guard accepts requests addressed to this machine only, so a web page cannot
// reach the API through a host name of its own, and requires a header that
// other origins cannot send on everything that changes state.
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		ip := net.ParseIP(strings.Trim(host, "[]"))
		if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			http.Error(w, "unknown host", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-Trueffel") != "1" {
			http.Error(w, "missing X-Trueffel header", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, v any, err error) {
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func body(w http.ResponseWriter, r *http.Request, v any) bool {
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v)
	if err != nil {
		reply(w, nil, err)
	}
	return err == nil
}

func id(r *http.Request) int64 {
	n, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return n
}

func (s *Server) items(w http.ResponseWriter, r *http.Request) {
	v, err := s.st.Items()
	reply(w, v, err)
}

func (s *Server) text(w http.ResponseWriter, r *http.Request) {
	t, err := s.st.Text(id(r))
	reply(w, map[string]string{"text": t}, err)
}

func (s *Server) cover(w http.ResponseWriter, r *http.Request) {
	// a lookup asks other sites, so it is done for this page only
	if f := r.Header.Get("Sec-Fetch-Site"); f != "" && f != "same-origin" {
		http.Error(w, "other origin", http.StatusForbidden)
		return
	}
	artist, album, page, err := s.st.Release(id(r))
	var f string
	if err == nil {
		f, err = s.covers.Get(r.Context(), artist, album, page)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=604800")
	raw, err := os.ReadFile(f)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(raw))
	w.Write(raw)
}

func (s *Server) rate(w http.ResponseWriter, r *http.Request) {
	var b struct{ Rating string }
	if body(w, r, &b) {
		reply(w, "ok", s.st.Rate(id(r), b.Rating))
	}
}

func (s *Server) dropLink(w http.ResponseWriter, r *http.Request) {
	reply(w, "ok", s.st.DeleteLink(id(r), r.PathValue("kind")))
}

var settingKeys = []string{"profile", "lastfm.user", "melody.addr", "mpd.addr", "subsonic.url", "subsonic.user", "model.claude", "model.codex", "model.agy", "model.ollama", "ollama.url", "karma.url", "karma.lossless", "tools", "sites.off", "sites.daily"}

// envOf names the variables used for settings left empty.
var envOf = map[string]string{"melody.addr": "MELODY_SERVER", "mpd.addr": "MPD_HOST", "subsonic.url": "SUBSONIC_URL", "subsonic.user": "SUBSONIC_USER", "karma.url": "KARMA_URL"}

// secretOf gives the variable and the file of a key or password.
var secretOf = map[string][2]string{
	"lastfm": {"LASTFM_API_KEY", "lastfm.key"}, "melody": {"MELODY_PASSWORD", "melody.password"},
	"mpd": {"MPD_PASSWORD", "mpd.password"}, "subsonic": {"SUBSONIC_PASSWORD", "subsonic.password"}, "karma": {"KARMA_TOKEN", "karma.token"},
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	v := map[string]string{}
	for _, k := range settingKeys {
		v[k] = s.st.Setting(k, "")
	}
	for _, k := range historySources {
		v["synced."+k] = s.st.Setting("synced."+k, "")
	}
	if s.st.Setting("tools", "-") == "-" {
		v["tools"] = llm.Names[0]
	}
	env := map[string][2]string{}
	for k, name := range envOf {
		// MPD_HOST may be password@host
		if x := os.Getenv(name); x != "" && !strings.Contains(x, "@") {
			env[k] = [2]string{name, x}
		}
	}
	from, own := map[string]string{}, map[string]bool{}
	for k, x := range secretOf {
		_, from[k] = findSecret(x[0], x[1])
		_, err := os.Stat(configFile(x[1]))
		own[k] = err == nil
	}
	have := map[string]bool{}
	for _, p := range append([]string{"pdftohtml", "yt-dlp"}, llm.Names...) {
		_, err := exec.LookPath(p)
		have[p] = err == nil
	}
	models, err := llm.OllamaModels(r.Context(), v["ollama.url"])
	have["ollama"] = err == nil && len(models) > 0
	reply(w, map[string]any{"settings": v, "ollamaModels": models, "ollamaURL": llm.OllamaURL, "backends": llm.Names, "env": env, "secrets": from, "ownSecret": own,
		"programs": have, "configDir": configFile("")}, nil)
}

// putSecret stores a key or password in a file only the user can read.
func (s *Server) putSecret(w http.ResponseWriter, r *http.Request) {
	x, ok := secretOf[r.PathValue("source")]
	var b struct{ Value string }
	if !body(w, r, &b) {
		return
	}
	v := strings.TrimSpace(b.Value)
	if !ok || v == "" || len(v) > 500 || strings.ContainsAny(v, "\r\n\x00") {
		reply(w, nil, errors.New("not a usable key or password"))
		return
	}
	reply(w, "ok", writeSecret(configFile(x[1]), v))
}

func writeSecret(name, v string) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(name), ".secret-*") // mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(v + "\n")
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), name)
}

func (s *Server) deleteSecret(w http.ResponseWriter, r *http.Request) {
	x, ok := secretOf[r.PathValue("source")]
	if !ok {
		reply(w, nil, errors.New("unknown source"))
		return
	}
	err := os.Remove(configFile(x[1]))
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	reply(w, "ok", err)
}

var modelRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/\[\]-]{0,80}$|^$`)

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var b map[string]string
	if !body(w, r, &b) {
		return
	}
	for _, k := range settingKeys {
		v, ok := b[k]
		if !ok {
			continue
		}
		if strings.HasPrefix(k, "model.") && !modelRe.MatchString(v) {
			reply(w, nil, fmt.Errorf("invalid model name %q", v))
			return
		}
		if k == "karma.url" && v != "" {
			if err := karma.CheckURL(v); err != nil {
				reply(w, nil, err)
				return
			}
		}
		if k == "ollama.url" && v != "" {
			if err := llm.CheckURL(v); err != nil {
				reply(w, nil, err)
				return
			}
		}
		if k == "tools" {
			for _, n := range strings.Split(v, ",") {
				if n != "" && !slices.Contains(llm.Names, n) {
					reply(w, nil, fmt.Errorf("unknown tool %q", n))
					return
				}
			}
		}
		if k == "mpd.addr" && strings.Contains(v, "@") {
			reply(w, nil, fmt.Errorf("put the MPD password into %s", configFile("mpd.password")))
			return
		}
		changed := k == "profile" && v != s.st.Setting(k, "")
		if err := s.st.SetSetting(k, v); err != nil {
			reply(w, nil, err)
			return
		}
		if changed {
			if err := s.st.TasteChanged(); err != nil {
				reply(w, nil, err)
				return
			}
		}
	}
	reply(w, "ok", nil)
}

// taste tells what is known about the listener.
func (s *Server) taste(w http.ResponseWriter, r *http.Request) {
	t, err := s.st.Taste()
	if err != nil {
		reply(w, nil, err)
		return
	}
	reply(w, t.Facts(24), nil)
}

var issueRe = regexp.MustCompile(`^[0-9]{1,4}$`)

func (s *Server) importPDF(w http.ResponseWriter, r *http.Request) {
	issue := r.URL.Query().Get("issue")
	if !issueRe.MatchString(issue) {
		reply(w, nil, errors.New("issue number missing"))
		return
	}
	f, err := os.CreateTemp("", "trueffel-*.pdf")
	if err != nil {
		reply(w, nil, err)
		return
	}
	_, err = io.Copy(f, http.MaxBytesReader(w, r.Body, 300<<20))
	f.Close()
	head := make([]byte, 5)
	if g, e := os.Open(f.Name()); e == nil {
		io.ReadFull(g, head)
		g.Close()
	}
	if err == nil && !bytes.Equal(head, []byte("%PDF-")) {
		err = errors.New("not a PDF file")
	}
	if err != nil {
		os.Remove(f.Name())
		reply(w, nil, err)
		return
	}
	err = s.start("import Ox "+issue, func(ctx context.Context, j *progress) error {
		defer os.Remove(f.Name())
		revs, err := ox.Parse(f.Name(), issue)
		if err != nil {
			return err
		}
		if len(revs) == 0 {
			return errors.New("no reviews found in this PDF")
		}
		n, err := s.st.AddReviews(revs)
		j.set(n, n, fmt.Sprintf("%d reviews", n))
		return err
	})
	if err != nil {
		os.Remove(f.Name())
	}
	reply(w, "started", err)
}

func configFile(name string) string {
	dir, _ := os.UserConfigDir()
	return filepath.Join(dir, "trueffel", name)
}

// secret reads a key or password from the environment or the config folder.
// Secrets are never sent to the page.
func secret(env, file string) string {
	v, _ := findSecret(env, file)
	return v
}

// findSecret also tells where it is from: $VARIABLE or a file name.
func findSecret(env, file string) (v, from string) {
	if v := os.Getenv(env); v != "" {
		return v, "$" + env
	}
	names := []string{configFile(file)}
	if f := os.Getenv(env + "_FILE"); f != "" {
		names = append(names, f)
	}
	for _, n := range names {
		if raw, err := os.ReadFile(n); err == nil {
			if v := strings.TrimSpace(string(raw)); v != "" {
				return v, n
			}
		}
	}
	return "", ""
}

func (s *Server) setting(key, env string) string {
	if v := s.st.Setting(key, ""); v != "" {
		return v
	}
	return os.Getenv(env)
}

var historySources = []string{"lastfm", "melody", "mpd", "subsonic"}

func (s *Server) sync(w http.ResponseWriter, r *http.Request) {
	var b struct{ Source string }
	if !body(w, r, &b) {
		return
	}
	var f func(context.Context, *progress) ([]history.Artist, error)
	var err error
	need := func(v, what string) string {
		if v == "" && err == nil {
			err = errors.New(what + " is not set")
		}
		return v
	}
	switch b.Source {
	case "lastfm":
		user := need(s.setting("lastfm.user", ""), "the Last.fm user")
		key := need(secret("LASTFM_API_KEY", "lastfm.key"), "the Last.fm API key ("+configFile("lastfm.key")+")")
		f = func(ctx context.Context, j *progress) ([]history.Artist, error) {
			return history.LastFM(ctx, user, key, j.set)
		}
	case "melody":
		addr := need(s.setting("melody.addr", "MELODY_SERVER"), "the melody address")
		pw := secret("MELODY_PASSWORD", "melody.password")
		f = func(ctx context.Context, j *progress) ([]history.Artist, error) { return history.Melody(ctx, addr, pw) }
	case "mpd":
		addr := need(s.setting("mpd.addr", "MPD_HOST"), "the MPD address")
		pw := secret("MPD_PASSWORD", "mpd.password")
		f = func(ctx context.Context, j *progress) ([]history.Artist, error) {
			return history.MPD(ctx, addr, pw, j.set)
		}
	case "subsonic":
		base := need(s.setting("subsonic.url", "SUBSONIC_URL"), "the Subsonic address")
		user := need(s.setting("subsonic.user", "SUBSONIC_USER"), "the Subsonic user")
		pw := need(secret("SUBSONIC_PASSWORD", "subsonic.password"), "the Subsonic password ("+configFile("subsonic.password")+")")
		f = func(ctx context.Context, j *progress) ([]history.Artist, error) {
			return history.Subsonic(ctx, base, user, pw, j.set)
		}
	default:
		err = fmt.Errorf("unknown source %q", b.Source)
	}
	if err != nil {
		reply(w, nil, err)
		return
	}
	reply(w, "started", s.start("sync "+b.Source, func(ctx context.Context, j *progress) error {
		as, err := f(ctx, j)
		if err != nil {
			return err
		}
		if len(as) == 0 {
			return errors.New("no artists found, nothing changed")
		}
		j.set(len(as), len(as), fmt.Sprintf("%d artists", len(as)))
		return s.st.SetArtists(b.Source, as)
	}))
}

// forget removes the data of a history source.
func (s *Server) forget(w http.ResponseWriter, r *http.Request) {
	reply(w, "ok", s.st.ForgetArtists(r.PathValue("source")))
}

func (s *Server) scoreCounts(w http.ResponseWriter, r *http.Request) {
	v, err := s.st.Counts(llm.Names)
	reply(w, v, err)
}

func (s *Server) score(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Source, Mode string
		Backends     []string
	}
	if !body(w, r, &b) {
		return
	}
	at := time.Now()
	prof := s.st.Setting("profile", "")
	taste, err := s.st.Taste()
	if err == nil && strings.TrimSpace(prof) == "" && taste.Len() == 0 {
		err = errors.New("no taste profile and no listening history")
	}
	if err != nil {
		reply(w, nil, err)
		return
	}
	prof += "\n" + taste.Summary()
	hint := func(r ox.Review) string { return taste.Hint(r.Artist, r.Album, r.Text) }
	type run struct {
		be   llm.Backend
		revs []store.Review
	}
	var runs []run
	total := 0
	for _, n := range llm.Names {
		if !slices.Contains(b.Backends, n) {
			continue
		}
		revs, err := s.st.ToScore(b.Source, n, b.Mode)
		if err != nil {
			reply(w, nil, err)
			return
		}
		if len(revs) > 0 {
			runs = append(runs, run{llm.Backend{Name: n, Model: s.st.Setting("model."+n, ""), URL: s.st.Setting("ollama.url", "")}, revs})
			total += len(revs)
		}
	}
	if total == 0 {
		reply(w, nil, errors.New("nothing to score"))
		return
	}
	name := "score " + b.Source
	if b.Source == "" {
		name = "score all sources"
	}
	reply(w, "started", s.start(name, func(ctx context.Context, j *progress) error {
		// the tools run side by side, one failing does not stop the others
		var mu sync.Mutex
		done := 0
		add := func(n int) {
			mu.Lock()
			defer mu.Unlock()
			done += n
			j.set(done, total, "")
		}
		add(0)
		errs := make([]error, len(runs))
		var wg sync.WaitGroup
		for i, u := range runs {
			wg.Go(func() { errs[i] = s.scoreWith(ctx, u.be, prof, u.revs, hint, at, add) })
		}
		wg.Wait()
		var msg []string
		for _, e := range errs {
			if e != nil {
				msg = append(msg, e.Error())
			}
		}
		if msg != nil {
			return errors.New(strings.Join(msg, "; "))
		}
		return nil
	}))
}

// scoreWith scores revs in batches of the same group and stores each batch, so
// a stopped run keeps what is done. Old scores stay until replaced.
func (s *Server) scoreWith(ctx context.Context, be llm.Backend, prof string, revs []store.Review, hint func(ox.Review) string, at time.Time, add func(int)) error {
	missing := 0
	for len(revs) > 0 {
		maxN, maxSize := be.Batch()
		n, size := 1, len(revs[0].Text) // agy gets all of it as one argument
		for n < len(revs) && n < maxN && revs[n].Group == revs[0].Group && size+len(revs[n].Text) < maxSize {
			size += len(revs[n].Text)
			n++
		}
		part := revs[:n]
		revs = revs[n:]
		in := make([]ox.Review, n)
		for k, p := range part {
			in[k] = p.Review
		}
		got, err := score.Run(ctx, be, prof, in, hint, 8*time.Minute)
		for k, v := range got {
			if err := s.st.SetScore(part[k].ID, be.Name, v, at); err != nil {
				return err
			}
		}
		if err != nil {
			return err // names the tool
		}
		missing += n - len(got)
		add(n)
	}
	if missing > 0 {
		return fmt.Errorf("%s: %d reviews got no score, run it again", be.Name, missing)
	}
	return nil
}

func (s *Server) findLinks(w http.ResponseWriter, r *http.Request) {
	var b struct{ IDs []int64 }
	if !body(w, r, &b) {
		return
	}
	reply(w, "started", s.start("look up links", func(ctx context.Context, j *progress) error {
		items, err := s.st.Items()
		if err != nil {
			return err
		}
		by := map[int64]*store.Item{}
		for _, i := range items {
			by[i.ID] = i
		}
		found := 0
		for n, id := range b.IDs {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			it := by[id]
			if it == nil {
				continue
			}
			ls := links.Find(ctx, it.Artist, it.Album)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			found += len(ls)
			if err := s.st.SetLinks(id, ls); err != nil {
				return err
			}
			j.set(n+1, len(b.IDs), fmt.Sprintf("%d links found", found))
			time.Sleep(500 * time.Millisecond)
		}
		return nil
	}))
}

type progress struct{ s *Server }

func (p *progress) set(done, total int, status string) {
	p.s.mu.Lock()
	defer p.s.mu.Unlock()
	p.s.job.Done, p.s.job.Total, p.s.job.Status = done, total, status
}

// start runs one job at a time.
func (s *Server) start(name string, f func(context.Context, *progress) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job != nil && s.job.Active {
		return fmt.Errorf("busy: %s", s.job.Name)
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{Name: name, Active: true, cancel: cancel}
	s.job = j
	go func() {
		defer cancel()
		err := f(ctx, &progress{s})
		s.mu.Lock()
		defer s.mu.Unlock()
		j.Active = false
		switch {
		case ctx.Err() != nil:
			j.Error = "stopped"
		case err != nil:
			j.Error = err.Error()
			log.Printf("%s: %v", name, err)
		}
	}()
	return nil
}

func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job == nil {
		reply(w, job{}, nil)
		return
	}
	reply(w, *s.job, nil)
}

func (s *Server) stopJob(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job != nil && s.job.Active {
		s.job.cancel()
	} else {
		s.job = nil
	}
	reply(w, "ok", nil)
}
