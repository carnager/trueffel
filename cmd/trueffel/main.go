// Command trueffel finds releases worth hearing in Ox-Fanzine reviews.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"trueffel/internal/ox"
	"trueffel/internal/page"
	"trueffel/internal/score"
	"trueffel/internal/server"
	"trueffel/internal/store"
)

const usage = `usage:
  trueffel [-db FILE] serve [-addr 127.0.0.1:8094]
  trueffel [-db FILE] import ISSUE FILE.pdf
  trueffel [-db FILE] import-page index.html
  trueffel [-db FILE] import-scores BACKEND FILE.json
  trueffel [-db FILE] import-ticks FILE.json
  trueffel [-db FILE] set-profile FILE.txt
  trueffel parse ISSUE FILE.pdf`

func main() {
	log.SetFlags(0)
	// the scoring tools install themselves there, a service may not look there
	if home, err := os.UserHomeDir(); err == nil {
		os.Setenv("PATH", os.Getenv("PATH")+":"+filepath.Join(home, ".local", "bin"))
	}
	db := flag.String("db", env("TRUEFFEL_DB", defaultDB()), "database")
	flag.Usage = func() { fmt.Fprintln(os.Stderr, usage) }
	flag.Parse()
	a := flag.Args()
	need := map[string]int{"serve": 0, "import": 2, "import-page": 1, "import-scores": 2, "import-ticks": 1, "set-profile": 1, "parse": 2}
	if len(a) == 0 {
		a = []string{"serve"}
	}
	n, ok := need[a[0]]
	if !ok || a[0] != "serve" && len(a) != n+1 {
		log.Fatal(usage)
	}
	if err := run(*db, a[0], a[1:]); err != nil {
		log.Fatal(err)
	}
}

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func defaultDB() string {
	dir := os.Getenv("XDG_DATA_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(dir, "trueffel", "trueffel.db")
}

func run(db, cmd string, a []string) error {
	if cmd == "parse" {
		r, err := ox.Parse(a[1], a[0])
		if err != nil {
			return err
		}
		e := json.NewEncoder(os.Stdout)
		e.SetIndent("", " ")
		return e.Encode(r)
	}
	st, err := store.Open(db)
	if err != nil {
		return err
	}
	defer st.Close()
	switch cmd {
	case "serve":
		f := flag.NewFlagSet("serve", flag.ExitOnError)
		addr := f.String("addr", env("TRUEFFEL_ADDR", "127.0.0.1:8094"), "loopback listen address")
		f.Parse(a)
		host, _, err := net.SplitHostPort(*addr)
		if err != nil {
			return err
		}
		if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return fmt.Errorf("%s: there is no login, so only loopback addresses are allowed", *addr)
		}
		log.Printf("database %s", db)
		log.Printf("http://%s", *addr)
		ln, err := net.Listen("tcp", *addr)
		if err != nil {
			return err
		}
		app := server.New(st, filepath.Join(filepath.Dir(db), "covers"))
		go app.Daily(context.Background())
		s := &http.Server{Handler: app.Handler(), ReadHeaderTimeout: 10 * time.Second}
		return s.Serve(ln)
	case "import":
		r, err := ox.Parse(a[1], a[0])
		if err != nil {
			return err
		}
		n, err := st.AddReviews(r)
		log.Printf("%d reviews", n)
		return err
	case "import-page":
		p, err := page.Read(a[0])
		if err != nil {
			return err
		}
		m, n, err := st.AddPicks(p)
		log.Printf("%d matched, %d added", m, n)
		return err
	case "import-ticks":
		raw, err := os.ReadFile(a[0])
		if err != nil {
			return err
		}
		var m map[string]bool
		if err := json.Unmarshal(raw, &m); err != nil {
			return err
		}
		var ids []string
		for k, v := range m {
			if v {
				ids = append(ids, k)
			}
		}
		n, err := st.ImportTicks(ids)
		log.Printf("%d of %d imported", n, len(ids))
		return err
	case "import-scores":
		raw, err := os.ReadFile(a[1])
		if err != nil {
			return err
		}
		var rs []ox.Review
		var sc []score.Score
		if err := json.Unmarshal(raw, &rs); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &sc); err != nil {
			return err
		}
		n, err := st.ImportScores(a[0], rs, sc)
		log.Printf("%d of %d scores", n, len(rs))
		return err
	case "set-profile":
		raw, err := os.ReadFile(a[0])
		if err != nil {
			return err
		}
		return st.SetSetting("profile", string(raw))
	}
	return nil
}
