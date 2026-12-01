// Package store keeps releases, reviews, scores, links and ratings in SQLite.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"trueffel/internal/history"
	"trueffel/internal/karma"
	"trueffel/internal/links"
	"trueffel/internal/ox"
	"trueffel/internal/page"
	"trueffel/internal/score"
	"trueffel/internal/web"
)

type Store struct{ db *sql.DB }

const ddl = `
CREATE TABLE IF NOT EXISTS items(
 id INTEGER PRIMARY KEY, source TEXT NOT NULL, artist TEXT NOT NULL, album TEXT NOT NULL,
 akey TEXT NOT NULL, label TEXT NOT NULL DEFAULT '', page INTEGER NOT NULL DEFAULT 0,
 reviewer TEXT NOT NULL DEFAULT '', text TEXT NOT NULL DEFAULT '', top INTEGER NOT NULL DEFAULT 0,
 open INTEGER NOT NULL DEFAULT 0, picked INTEGER NOT NULL DEFAULT 0, blurb TEXT NOT NULL DEFAULT '',
 tick TEXT NOT NULL DEFAULT '', linked INTEGER NOT NULL DEFAULT 0, UNIQUE(source, akey));
CREATE TABLE IF NOT EXISTS scores(
 item INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE, backend TEXT NOT NULL,
 score INTEGER NOT NULL, blurb TEXT NOT NULL, at TEXT NOT NULL, PRIMARY KEY(item, backend));
CREATE TABLE IF NOT EXISTS links(
 item INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE, kind TEXT NOT NULL,
 url TEXT NOT NULL, label TEXT NOT NULL, PRIMARY KEY(item, kind));
CREATE TABLE IF NOT EXISTS ratings(
 item INTEGER PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
 rating TEXT NOT NULL CHECK(rating IN ('love','meh','no','heard')), at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS artists(
 source TEXT NOT NULL, name TEXT NOT NULL, plays INTEGER NOT NULL, recent INTEGER NOT NULL,
 albums TEXT NOT NULL, PRIMARY KEY(source, name));
CREATE TABLE IF NOT EXISTS settings(k TEXT PRIMARY KEY, v TEXT NOT NULL);
`

// changes are applied once each, in order.
var changes = []string{
	`ALTER TABLE items ADD COLUMN tags TEXT NOT NULL DEFAULT ''; ALTER TABLE items ADD COLUMN stars REAL NOT NULL DEFAULT 0;
 UPDATE items SET source='Picks '||substr(source,8) WHERE source LIKE 'Online %'`,
}

func upgrade(db *sql.DB) error {
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	for ; v < len(changes); v++ {
		if _, err := db.Exec(fmt.Sprintf("BEGIN; %s; PRAGMA user_version=%d; COMMIT", changes[v], v+1)); err != nil {
			db.Exec("ROLLBACK")
			return err
		}
	}
	return nil
}

func Open(file string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+file+"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(ddl); err != nil {
		db.Close()
		return nil, err
	}
	if err := upgrade(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("upgrade of the database: %w", err)
	}
	return &Store{db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func key(artist, album string) string { return links.Norm(artist) + "|" + links.Norm(album) }
func now() string                     { return time.Now().UTC().Format(time.RFC3339) }

// AddReviews inserts or updates the reviews of an issue. Ratings, scores and
// links of existing releases are kept.
func (s *Store) AddReviews(revs []ox.Review) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	for _, r := range revs {
		_, err := tx.Exec(`INSERT INTO items(source,artist,album,akey,label,page,reviewer,text,top,open) VALUES(?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(source,akey) DO UPDATE SET label=excluded.label,page=excluded.page,reviewer=excluded.reviewer,text=excluded.text,top=excluded.top,open=excluded.open`,
			"Ox "+r.Issue, r.Artist, r.Album, key(r.Artist, r.Album), strings.Trim(r.Label, " •"), r.Page, r.Reviewer, r.Text, r.Top, r.Open)
		if err != nil {
			return 0, err
		}
	}
	return len(revs), tx.Commit()
}

// AddWeb stores a review read from a web site.
func (s *Store) AddWeb(r web.Review) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO items(source,artist,album,akey,label,reviewer,text,open,tags,stars) VALUES(?,?,?,?,?,?,?,?,?,CAST(? AS REAL))
 ON CONFLICT(source,akey) DO UPDATE SET text=CASE WHEN items.text='' THEN excluded.text ELSE items.text END`,
		r.Source, r.Artist, r.Album, key(r.Artist, r.Album), r.Label, r.Reviewer, r.Text, r.Cut, strings.Join(r.Tags, "\n"), r.Rating); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT OR IGNORE INTO links SELECT id,'review',?,'review' FROM items WHERE source=? AND akey=?`,
		r.URL, r.Source, key(r.Artist, r.Album)); err != nil {
		return err
	}
	return tx.Commit()
}

// HasReviewURL reports whether a review page is stored.
func (s *Store) HasReviewURL(u string) bool {
	var n int
	s.db.QueryRow(`SELECT count(*) FROM links JOIN items ON items.id=item WHERE kind='review' AND url=? AND (text<>'' OR tags<>'' OR stars>0) AND NOT (picked AND text='')`, u).Scan(&n)
	return n > 0
}

// AddPicks merges the picks page. Picks from an Ox issue are matched to its
// reviews by artist and album, or by artist if that is unique.
func (s *Store) AddPicks(ps []page.Pick) (matched, added int, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return
	}
	defer tx.Rollback()
	for _, p := range ps {
		source, _, _ := strings.Cut(p.Section, " · ")
		source = strings.Replace(source, "Ox #", "Ox ", 1)
		if !strings.HasPrefix(source, "Ox ") {
			source = "Picks " + strings.TrimSuffix(source, " reviews")
		}
		id, e := find(tx, source, p.Artist, p.Album)
		switch {
		case e == nil:
			matched++
			_, err = tx.Exec(`UPDATE items SET picked=1,artist=?,blurb=?,tick=?,linked=1 WHERE id=?`, p.Artist, p.Blurb, page.TickID(p.Artist, p.Album), id)
		case errors.Is(e, sql.ErrNoRows):
			added++
			var r sql.Result
			r, err = tx.Exec(`INSERT INTO items(source,artist,album,akey,picked,blurb,tick,linked) VALUES(?,?,?,?,1,?,?,1)`,
				source, p.Artist, p.Album, key(p.Artist, p.Album), p.Blurb, page.TickID(p.Artist, p.Album))
			if err == nil {
				id, err = r.LastInsertId()
			}
		default:
			err = e
		}
		if err != nil {
			return
		}
		for _, l := range []links.Link{{Kind: "bandcamp", URL: p.Bandcamp, Label: p.BandcampKind}, {Kind: "youtube", URL: p.YouTube, Label: p.YouTubeKind}, {Kind: "review", URL: p.Review, Label: "review"}} {
			if l.URL == "" {
				continue
			}
			if _, err = tx.Exec(`INSERT OR REPLACE INTO links VALUES(?,?,?,?)`, id, l.Kind, l.URL, l.Label); err != nil {
				return
			}
		}
	}
	err = tx.Commit()
	return
}

func find(tx *sql.Tx, source, artist, album string) (id int64, err error) {
	err = tx.QueryRow(`SELECT id FROM items WHERE source=? AND akey=?`, source, key(artist, album)).Scan(&id)
	if !errors.Is(err, sql.ErrNoRows) {
		return
	}
	rows, err := tx.Query(`SELECT id FROM items WHERE source=? AND substr(akey,1,?)=?`, source, len([]rune(links.Norm(artist)))+1, links.Norm(artist)+"|")
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		n++
		if err := rows.Scan(&id); err != nil {
			return 0, err
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if n != 1 {
		return 0, sql.ErrNoRows
	}
	return id, nil
}

// ImportScores stores scores made with the command line tool.
func (s *Store) ImportScores(backend string, rs []ox.Review, sc []score.Score) (int, error) {
	n := 0
	for i, r := range rs {
		res, err := s.db.Exec(`INSERT OR REPLACE INTO scores SELECT id,?,?,?,? FROM items WHERE source=? AND akey=?`,
			backend, sc[i].Score, sc[i].Blurb, now(), "Ox "+r.Issue, key(r.Artist, r.Album))
		if err != nil {
			return n, err
		}
		k, _ := res.RowsAffected()
		n += int(k)
	}
	return n, nil
}

// SetArtists replaces what a history source knows.
func (s *Store) SetArtists(source string, as []history.Artist) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	old, err := dump(tx, source)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM artists WHERE source=?`, source); err != nil {
		return err
	}
	for _, a := range as {
		al, err := json.Marshal(a.Albums)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO artists VALUES(?,?,?,?,?)`, source, a.Name, a.Plays, a.Recent, string(al)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT OR REPLACE INTO settings VALUES(?,?)`, "synced."+source, fmt.Sprintf("%d artists, %s", len(as), time.Now().Format("2006-01-02 15:04"))); err != nil {
		return err
	}
	cur, err := dump(tx, source)
	if err != nil {
		return err
	}
	if cur != old {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO settings VALUES(?,?)`, tasteChanged, now()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// dump returns the data of a history source as text, to see changes.
func dump(tx *sql.Tx, source string) (v string, err error) {
	err = tx.QueryRow(`SELECT COALESCE(group_concat(name||char(9)||plays||char(9)||recent||char(9)||albums,char(10)),'')
 FROM (SELECT * FROM artists WHERE source=? ORDER BY name)`, source).Scan(&v)
	return
}

// MergeArtists adds part of what a history source knows and returns how many
// artists it has then.
func (s *Store) MergeArtists(source string, as []history.Artist) (total int, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	changed := false
	for _, a := range as {
		res, err := tx.Exec(`INSERT INTO artists VALUES(?,?,?,0,'[]') ON CONFLICT(source,name) DO UPDATE SET plays=excluded.plays WHERE plays<>excluded.plays`, source, a.Name, a.Plays)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		changed = changed || n > 0
	}
	if err := tx.QueryRow(`SELECT COUNT(*) FROM artists WHERE source=?`, source).Scan(&total); err != nil {
		return 0, err
	}
	set := map[string]string{"synced." + source: fmt.Sprintf("%d artists, %s", total, time.Now().Format("2006-01-02 15:04"))}
	if changed {
		set[tasteChanged] = now()
	}
	for k, v := range set {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO settings VALUES(?,?)`, k, v); err != nil {
			return 0, err
		}
	}
	return total, tx.Commit()
}

func (s *Store) ForgetArtists(source string) error {
	if _, err := s.db.Exec(`DELETE FROM artists WHERE source=?`, source); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM settings WHERE k=?`, "synced."+source); err != nil {
		return err
	}
	return s.TasteChanged()
}

// Taste combines all history sources.
func (s *Store) Taste() (*history.Taste, error) {
	rows, err := s.db.Query(`SELECT source,name,plays,recent,albums FROM artists`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	by := map[string][]history.Artist{}
	for rows.Next() {
		var src, al string
		var a history.Artist
		if err := rows.Scan(&src, &a.Name, &a.Plays, &a.Recent, &al); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(al), &a.Albums); err != nil {
			return nil, err
		}
		by[src] = append(by[src], a)
	}
	t := history.NewTaste()
	for src, as := range by {
		t.Add(src, as)
	}
	return t, rows.Err()
}

// Artists lists all known names, of the history and of releases.
func (s *Store) Artists() (out []string, err error) {
	rows, err := s.db.Query(`SELECT name FROM artists UNION SELECT artist FROM items`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

type Review struct {
	ID    int64
	Group string // reviews ranked together
	ox.Review
}

// What to score: reviews without a score, also those scored before the taste
// last changed, or all.
const (
	Missing  = "missing"
	Outdated = "outdated"
	All      = "all"
)

// tasteChanged is the setting with the time of the last change of the profile
// or the history.
const tasteChanged = "taste.changed"

// group joins the months of Visions and the web sites, some have few reviews.
func group(source string) string {
	if strings.HasPrefix(source, "Visions ") {
		return "Visions"
	}
	if !strings.HasPrefix(source, "Ox ") {
		return "Web"
	}
	return source
}

// ToScore lists the reviews to score with backend, of all sources if source is
// empty.
func (s *Store) ToScore(source, backend, mode string) ([]Review, error) {
	before := ""
	switch mode {
	case Missing:
	case Outdated:
		before = s.Setting(tasteChanged, "")
	case All:
		before = "~"
	default:
		return nil, fmt.Errorf("unknown mode %q", mode)
	}
	rows, err := s.db.Query(`SELECT id,source,artist,album,label,text FROM items i WHERE (?1='' OR source=?1) AND text<>''
 AND NOT EXISTS(SELECT 1 FROM scores WHERE item=i.id AND backend=?2 AND at>=?3) ORDER BY source DESC,id`, source, backend, before)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Review
	for rows.Next() {
		var r Review
		var src string
		if err := rows.Scan(&r.ID, &src, &r.Artist, &r.Album, &r.Label, &r.Text); err != nil {
			return nil, err
		}
		r.Group = group(src)
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Group < out[j].Group })
	return out, rows.Err()
}

// Count says how many reviews of a source are scored with a backend.
type Count struct {
	Source   string `json:"source"`
	Backend  string `json:"backend"`
	All      int    `json:"all"`
	Missing  int    `json:"missing"`
	Outdated int    `json:"outdated"` // includes missing
}

func (s *Store) Counts(backends []string) ([]Count, error) {
	out := []Count{}
	for _, b := range backends {
		rows, err := s.db.Query(`SELECT source,COUNT(*),SUM(at IS NULL),SUM(at IS NULL OR at<?) FROM items
 LEFT JOIN scores ON item=id AND backend=? WHERE text<>'' GROUP BY source`, s.Setting(tasteChanged, ""), b)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			c := Count{Backend: b}
			if err := rows.Scan(&c.Source, &c.All, &c.Missing, &c.Outdated); err != nil {
				rows.Close()
				return nil, err
			}
			out = append(out, c)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// SetScore replaces a score. at is when the taste used for it was read.
func (s *Store) SetScore(item int64, backend string, v score.Score, at time.Time) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO scores VALUES(?,?,?,?,?)`, item, backend, v.Score, v.Blurb, at.UTC().Format(time.RFC3339))
	return err
}

// TasteChanged marks the existing scores as outdated.
func (s *Store) TasteChanged() error { return s.SetSetting(tasteChanged, now()) }

func (s *Store) SetLinks(item int64, ls []links.Link) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, l := range ls {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO links VALUES(?,?,?,?)`, item, l.Kind, l.URL, l.Label); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE items SET linked=1 WHERE id=?`, item); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) DeleteLink(item int64, kind string) error {
	_, err := s.db.Exec(`DELETE FROM links WHERE item=? AND kind=?`, item, kind)
	return err
}

// Rate sets the rating of a release in every source that lists it; an empty
// one removes it.
func (s *Store) Rate(item int64, rating string) error {
	const same = `SELECT id FROM items WHERE akey=(SELECT akey FROM items WHERE id=?)`
	var err error
	switch rating {
	case "":
		_, err = s.db.Exec(`DELETE FROM ratings WHERE item IN (`+same+`)`, item)
	case "love", "meh", "no", "heard":
		_, err = s.db.Exec(`INSERT OR REPLACE INTO ratings SELECT id,?,? FROM items WHERE id IN (`+same+`)`, rating, now(), item)
	default:
		err = fmt.Errorf("unknown rating %q", rating)
	}
	return err
}

// ImportTicks marks releases ticked on the picks page as heard.
func (s *Store) ImportTicks(ids []string) (int, error) {
	n := 0
	for _, id := range ids {
		r, err := s.db.Exec(`INSERT OR IGNORE INTO ratings SELECT id,'heard',? FROM items WHERE akey IN (SELECT akey FROM items WHERE tick=? AND tick<>'')`, now(), id)
		if err != nil {
			return n, err
		}
		k, _ := r.RowsAffected()
		n += int(k)
	}
	return n, nil
}

func (s *Store) Setting(k, def string) string {
	var v string
	if s.db.QueryRow(`SELECT v FROM settings WHERE k=?`, k).Scan(&v) != nil {
		return def
	}
	return v
}

func (s *Store) SetSetting(k, v string) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO settings VALUES(?,?)`, k, v)
	return err
}

type Item struct {
	ID       int64                `json:"id"`
	Key      string               `json:"key"` // same release in other sources
	Source   string               `json:"source"`
	Artist   string               `json:"artist"`
	Name     string               `json:"name"` // artist without print capitals
	Album    string               `json:"album"`
	Label    string               `json:"label"`
	Page     int                  `json:"page"`
	Reviewer string               `json:"reviewer"`
	Top      bool                 `json:"top"`
	Open     bool                 `json:"open"`
	Picked   bool                 `json:"picked"`
	Blurb    string               `json:"blurb"`
	Match    string               `json:"match"` // why it fits, if no tool may score it
	Rating   string               `json:"rating"`
	HasText  bool                 `json:"hasText"`
	Linked   bool                 `json:"linked"`
	Scores   map[string]int       `json:"scores"`
	Ranks    map[string]int       `json:"ranks"` // 1 = best of its group and backend
	Links    map[string][2]string `json:"links"`
	Query    string               `json:"query"` // as Karma searches it, lower case
	Plays    int                  `json:"plays"`
	Owned    int                  `json:"owned"` // albums of the artist in the collection
	Owns     bool                 `json:"owns"`  // this release
	Fit      float64              `json:"fit"`   // 0..1, mean rank over backends; -1 = not scored
}

// Items returns everything, best fit first. Fit compares ranks, because the
// backends use the score range differently.
func (s *Store) Items() ([]*Item, error) {
	rows, err := s.db.Query(`SELECT id,akey,source,artist,album,label,page,reviewer,top,open,picked,blurb,text<>'',linked,tags,stars,
 COALESCE((SELECT rating FROM ratings WHERE item=items.id),'') FROM items`)
	if err != nil {
		return nil, err
	}
	byID, local := map[int64]*Item{}, map[*Item]localInfo{}
	all := []*Item{}
	for rows.Next() {
		var tags string
		var stars float64
		i := &Item{Scores: map[string]int{}, Ranks: map[string]int{}, Links: map[string][2]string{}, Fit: -1}
		if err := rows.Scan(&i.ID, &i.Key, &i.Source, &i.Artist, &i.Album, &i.Label, &i.Page, &i.Reviewer, &i.Top, &i.Open, &i.Picked, &i.Blurb, &i.HasText, &i.Linked, &tags, &stars, &i.Rating); err != nil {
			rows.Close()
			return nil, err
		}
		if !i.HasText && !i.Picked && (tags != "" || stars > 0) {
			local[i] = localInfo{strings.Split(tags, "\n"), stars}
		}
		byID[i.ID] = i
		all = append(all, i)
	}
	rows.Close()
	type sc struct {
		it *Item
		v  int
	}
	groups := map[string][]sc{}
	blurbs := map[int64]map[string]string{}
	rows, err = s.db.Query(`SELECT item,backend,score,blurb FROM scores`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var b, blurb string
		var v int
		if err := rows.Scan(&id, &b, &v, &blurb); err != nil {
			rows.Close()
			return nil, err
		}
		it := byID[id]
		it.Scores[b] = v
		g := group(it.Source)
		groups[g+"\x00"+b] = append(groups[g+"\x00"+b], sc{it, v})
		if blurb != "" {
			if blurbs[id] == nil {
				blurbs[id] = map[string]string{}
			}
			blurbs[id][b] = blurb
		}
	}
	rows.Close()
	sum, cnt := map[int64]float64{}, map[int64]int{}
	for k, g := range groups {
		_, b, _ := strings.Cut(k, "\x00")
		sort.SliceStable(g, func(i, j int) bool { return g[i].v > g[j].v })
		for i := 0; i < len(g); {
			j := i
			for j < len(g) && g[j].v == g[i].v {
				j++
			}
			for k := i; k < j; k++ {
				g[k].it.Ranks[b] = i + 1
				sum[g[k].it.ID] += 1 - float64(i)/float64(len(g))
				cnt[g[k].it.ID]++
			}
			i = j
		}
	}
	for id, n := range cnt {
		it := byID[id]
		it.Fit = sum[id] / float64(n)
		if it.Blurb == "" {
			for _, b := range []string{"claude", "codex", "agy", "ollama"} {
				if x := blurbs[id][b]; x != "" {
					it.Blurb = x
					break
				}
			}
		}
	}
	rows, err = s.db.Query(`SELECT item,kind,url,label FROM links`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var k, u, l string
		if err := rows.Scan(&id, &k, &u, &l); err != nil {
			rows.Close()
			return nil, err
		}
		byID[id].Links[k] = [2]string{u, l}
	}
	rows.Close()
	taste, err := s.Taste()
	if err != nil {
		return nil, err
	}
	for i, x := range local {
		x.match(i, taste)
	}
	for _, i := range all {
		i.Name = spell(i.Artist)
		i.Query = strings.ToLower(karma.Query(i.Artist, i.Album))
		// picks begin with the plays of the artist
		if m := playsRe.FindStringSubmatch(i.Blurb); m != nil {
			i.Plays, _ = strconv.Atoi(m[1])
			i.Blurb = i.Blurb[len(m[0]):]
			if strings.HasSuffix(m[0], ", ") {
				i.Blurb = "(" + i.Blurb
			}
		}
		if k := taste.Get(i.Artist); k != nil {
			if k.Name != "" && i.Name != i.Artist {
				i.Name = k.Name
			}
			i.Plays, i.Owned, i.Owns = max(i.Plays, k.Plays, k.PlayerN), len(k.Albums), taste.Owns(i.Artist, i.Album)
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return order(all[i]) > order(all[j]) })
	return all, nil
}

// order places hand-picked releases without scores among the best fits.
func order(i *Item) float64 {
	if i.Fit < 0 && i.Picked {
		return 0.9
	}
	return i.Fit
}

// Release returns the names of a release and its Bandcamp page, if known.
func (s *Store) Release(id int64) (artist, album, page string, err error) {
	err = s.db.QueryRow(`SELECT artist,album,COALESCE((SELECT url FROM links WHERE kind='bandcamp' AND item IN
 (SELECT id FROM items WHERE akey=i.akey) LIMIT 1),'') FROM items i WHERE id=?`, id).Scan(&artist, &album, &page)
	return
}

func (s *Store) Text(id int64) (t string, err error) {
	err = s.db.QueryRow(`SELECT text FROM items WHERE id=?`, id).Scan(&t)
	if errors.Is(err, sql.ErrNoRows) {
		err = fmt.Errorf("no release %d", id)
	}
	return
}
