// Package web serves the site. Every page is one self-contained HTML response:
// CSS and JS are inlined, so nothing else has to load before it works.
package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"crono/internal/catalog"
	"crono/internal/media"
	"crono/internal/plan"
)

//go:embed assets
var assets embed.FS

type Server struct {
	// URL is the site's public address, like https://example.com, with no slash
	// at the end. Link previews need it for their image, and so does the sitemap.
	// Without it both are left out. Set it before serving.
	URL string

	cat     *catalog.Catalog
	now     func() time.Time
	tpl     *template.Template
	css     template.CSS
	homeJS  template.JS
	titleJS template.JS
	owner   map[string]*catalog.Franchise // title ID to the franchise that lists it
	pageJS  template.JS
	guideJS template.JS
	csp     string
	media   atomic.Pointer[library]

	mu    sync.Mutex
	cache map[string]*page
}

// library is the current posters and streaming data. The version changes with
// every update, which retires pages rendered from the one before.
type library struct {
	media.Library
	version   int
	countries []string
}

// SetMedia swaps in new posters and streaming data. Safe while serving.
func (s *Server) SetMedia(l media.Library) {
	s.media.Store(&library{l, s.media.Load().version + 1, l.Countries()})
}

// page is a rendered response. It's good for one day, since "not out yet"
// depends on the date, and for one version of the media library.
type page struct {
	stamp, etag string
	raw, gz     []byte
}

func New(cat *catalog.Catalog, now func() time.Time) (*Server, error) {
	s := &Server{cat: cat, now: now, cache: map[string]*page{}}
	s.media.Store(&library{})
	read := func(name string) string {
		b, err := assets.ReadFile("assets/" + name)
		if err != nil {
			panic(err) // embedded at build time
		}
		return string(b)
	}
	css := read("style.css")
	for _, f := range cat.Franchises {
		css += fmt.Sprintf(".l-%s{--line:%s}\n", f.ID, f.Color)
	}
	s.css = template.CSS(css)
	shared := read("store.js") + read("where.js") + read("title.js")
	s.homeJS = template.JS(shared + read("shelf.js") + read("home.js"))
	s.pageJS = template.JS(shared + read("shelf.js") + read("plan.js") + read("app.js"))
	s.titleJS = template.JS(shared)
	s.owner = map[string]*catalog.Franchise{}
	for _, f := range cat.Franchises {
		for _, t := range f.Titles {
			if !t.Guest {
				s.owner[t.ID] = f
			}
		}
	}
	s.guideJS = template.JS(read("store.js") + read("guide.js"))
	_, prefetch, _ := strings.Cut(read("head.html"), `<script type="speculationrules">`)
	prefetch, _, _ = strings.Cut(prefetch, "</script>")
	s.csp = fmt.Sprintf("default-src 'none'; img-src 'self' https://image.tmdb.org; connect-src 'self'; style-src %s; script-src %s %s %s %s %s; form-action 'self'; base-uri 'none'; frame-ancestors 'none'",
		hash(css), hash(string(s.homeJS)), hash(string(s.pageJS)), hash(string(s.guideJS)), hash(string(s.titleJS)), hash(prefetch))
	var err error
	s.tpl, err = template.ParseFS(assets, "assets/*.html")
	return s, err
}

func hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return "'sha256-" + base64.StdEncoding.EncodeToString(h[:]) + "'"
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("GET /{franchise}", s.franchise)
	mux.HandleFunc("GET /{franchise}/{guide}", s.guide)
	mux.HandleFunc("GET /api/plan/{franchise}", s.api)
	mux.HandleFunc("GET /title/{id}", s.title)
	mux.HandleFunc("GET /api/where", s.where)
	mux.HandleFunc("GET /favicon.svg", file("favicon.svg", "image/svg+xml"))
	mux.HandleFunc("GET /tmdb.svg", file("tmdb.svg", "image/svg+xml"))
	mux.HandleFunc("GET /og.png", file("og.png", "image/png"))
	mux.HandleFunc("GET /robots.txt", s.robots)
	mux.HandleFunc("GET /sitemap.xml", s.sitemap)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintln(w, "ok") })
	mux.HandleFunc("GET /", s.notFound)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", s.csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		mux.ServeHTTP(w, r)
	})
}

func file(name, contentType string) http.HandlerFunc {
	b, err := assets.ReadFile("assets/" + name)
	if err != nil {
		panic(err) // embedded at build time
	}
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "public, max-age=604800")
		w.Write(b)
	}
}

// robots lets crawlers in everywhere but the API.
func (s *Server) robots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprint(w, "User-agent: *\nDisallow: /api/\n")
	if s.URL != "" {
		fmt.Fprintf(w, "\nSitemap: %s/sitemap.xml\n", s.URL)
	}
}

// sitemap lists every page. Its addresses must be absolute, so there's none
// until the site knows its own.
func (s *Server) sitemap(w http.ResponseWriter, r *http.Request) {
	if s.URL == "" {
		s.notFound(w, r)
		return
	}
	paths := []string{"/"}
	for _, f := range s.cat.Franchises {
		paths = append(paths, "/"+f.ID)
		for _, g := range f.Guides {
			paths = append(paths, "/"+f.ID+"/"+g.ID)
		}
		for _, t := range f.Titles {
			if !t.Guest {
				paths = append(paths, "/title/"+t.ID)
			}
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?>`+"\n"+`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`+"\n")
	for _, p := range paths {
		fmt.Fprint(w, "<url><loc>")
		template.HTMLEscape(w, []byte(s.URL+p))
		fmt.Fprint(w, "</loc></url>\n")
	}
	fmt.Fprint(w, "</urlset>\n")
}

func (s *Server) today() string { return s.now().UTC().Format(time.DateOnly) }

// line is a franchise on the home page.
type line struct {
	F             *catalog.Franchise
	Art           string
	Films, Others int
	Cards         []row
}

// genre is a group in the library.
type genre struct {
	Name  string
	Lines []libraryLine
}

type libraryLine struct {
	F   *catalog.Franchise
	Art string
}

// genres groups franchises, in the order each genre first shows up by rank.
func (s *Server) genres() []genre {
	lib := s.media.Load()
	var out []genre
	at := map[string]int{}
	for _, f := range s.cat.Franchises {
		i, ok := at[f.Genre]
		if !ok {
			i = len(out)
			at[f.Genre] = i
			out = append(out, genre{Name: f.Genre})
		}
		out[i].Lines = append(out[i].Lines, libraryLine{f, lib.Library[f.Art].Backdrop})
	}
	return out
}

func (s *Server) lines() []line {
	lib, today := s.media.Load(), s.today()
	var out []line
	for _, f := range s.cat.Franchises {
		l := line{F: f, Art: lib.Library[f.Art].Backdrop}
		for i, t := range f.Titles {
			if t.Guest {
				continue // counted and shown on its own line
			}
			if t.Kind == "film" {
				l.Films++
			} else {
				l.Others++
			}
			l.Cards = append(l.Cards, row{I: i, T: t, Soon: t.Date > today, Meta: brief(t, today), Poster: lib.Library[t.ID].Poster})
		}
		if f.FirstWatch != nil { // match the order its own page opens with
			sort.Slice(l.Cards, func(a, b int) bool { return l.Cards[a].T.First < l.Cards[b].T.First })
		}
		out = append(out, l)
	}
	return out
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	s.serve(w, r, "/", 200, func() (string, map[string]any) {
		// The gap that prompted this site: saw Endgame, now Doomsday is out.
		mcu := s.cat.ByID["mcu"]
		_, gap := rows(mcu, options{
			Options: plan.Options{Goal: "avengers-doomsday", Depth: plan.Recommended},
			Seen:    plan.UpTo(mcu, "avengers-endgame"),
		}, s.today())
		return "home.html", map[string]any{
			"Title": "Crono: what to watch, in what order",
			"Desc":  "Watch orders for Marvel, Star Wars, DC and more. Tick off what you've seen and get a route to the film you want to catch up on.",
			"Lines": s.lines(), "Genres": s.genres(), "Gap": gap.Todo - 1, "Media": len(s.media.Load().Library) > 0,
			"Countries": s.media.Load().countries, "CSS": s.css, "JS": s.homeJS,
		}
	})
}

// jsTitle is the compact form plan.js works on.
type jsTitle struct {
	ID    string `json:"id"`
	Name  string `json:"t"`
	Date  string `json:"d"`
	Kind  string `json:"k"`
	Guest bool   `json:"g,omitempty"`
	Era   int    `json:"e"`
	Min   int    `json:"m"`
	Eps   int    `json:"ep,omitempty"`
	Canon int    `json:"c"`
	First int    `json:"p"`
	Soon  bool   `json:"s,omitempty"`
	Needs []int  `json:"n"`
	Helps []int  `json:"h"`
}

func jsTitles(f *catalog.Franchise, today string) []jsTitle {
	index := func(ids []string) []int {
		out := make([]int, len(ids))
		for i, id := range ids {
			out[i] = f.Index[id]
		}
		return out
	}
	out := make([]jsTitle, len(f.Titles))
	for i, t := range f.Titles {
		out[i] = jsTitle{t.ID, t.Name, t.Date, t.Kind, t.Guest, t.Era, t.Minutes, t.Eps, t.Canon, t.First, t.Date > today, index(t.Needs), index(t.Helps)}
	}
	return out
}

func (s *Server) franchise(w http.ResponseWriter, r *http.Request) {
	f := s.cat.ByID[r.PathValue("franchise")]
	if f == nil {
		s.notFound(w, r)
		return
	}
	render := func() (string, map[string]any) {
		o := parseOptions(f, r.URL.Query())
		list, sum := rows(f, o, s.today())
		lib := s.media.Load()
		for i := range list {
			list[i].Poster = lib.Library[list[i].T.ID].Poster
		}
		counts := map[string]int{}
		for _, t := range f.Titles {
			if n := len(f.Parts()[t.ID]); n > 0 {
				counts[t.ID] = n
			} else if n := len(lib.Library[t.ID].Episodes); n > 0 {
				counts[t.ID] = n
			}
		}
		goal, upTo := "", ""
		if i, ok := f.Index[o.Goal]; ok {
			goal = f.Titles[i].Name
		}
		if o.UpTo != "" {
			upTo = f.Titles[f.Index[o.UpTo]].Name
		}
		// A shared route is previewed as what it's for, not as the whole franchise.
		share := ""
		if o.Shared && goal != "" {
			share = "What to watch before " + goal
		}
		return "franchise.html", map[string]any{
			"Title": f.Name + " watch order · Crono", "Share": share,
			"Desc":   f.Name + " in story or release order. Tick off what you've seen and get a route to what's left.",
			"Genres": s.genres(), "F": f, "O": o, "Rows": list, "Art": lib.Library[f.Art].Backdrop, "Sum": sum, "Time": duration(sum.Minutes),
			"GoalName": goal, "UpToName": upTo, "Hours": depthHours(f, o, s.today()),
			"Media": len(lib.Library) > 0, "Countries": lib.countries,
			"Data": map[string]any{"titles": jsTitles(f, s.today()), "parts": counts},
			"CSS":  s.css, "JS": s.pageJS,
		}
	}
	key := "/" + f.ID
	if r.URL.RawQuery != "" {
		key = "" // endless variations, so render each one
	}
	s.serve(w, r, key, 200, render)
}

func (s *Server) guide(w http.ResponseWriter, r *http.Request) {
	f := s.cat.ByID[r.PathValue("franchise")]
	if f == nil || f.Guide(r.PathValue("guide")) == nil {
		s.notFound(w, r)
		return
	}
	g := f.Guide(r.PathValue("guide"))
	s.serve(w, r, "/"+f.ID+"/"+g.ID, 200, func() (string, map[string]any) {
		parts, used := f.Parts(), map[string][]string{}
		for _, st := range g.Steps {
			if st.Part != "" {
				used[st.Title] = parts[st.Title]
			}
		}
		return "guide.html", map[string]any{"Title": g.Name + " · Crono", "Desc": g.Blurb, "Genres": s.genres(), "F": f, "G": g, "Art": s.media.Load().Library[f.Art].Backdrop, "Data": used, "CSS": s.css, "JS": s.guideJS}
	})
}

// parts lists the episodes (or stretches of a film) that make up t, as keys for
// saved progress. Guides decide where there are any, since they share those keys.
// Filler is left out: a title counts as watched without it.
func (s *Server) parts(f *catalog.Franchise, t catalog.Title) []string {
	if p := f.Parts()[t.ID]; p != nil {
		return p
	}
	var out []string
	for i, e := range s.media.Load().Library[t.ID].Episodes {
		if !t.IsFiller(i) || t.Canon == 0 {
			out = append(out, partKey(t, i, e))
		}
	}
	return out
}

// partKey matches the keys guides use: a season's own title only needs the number.
// Titles put together from pieces count from 1.
func partKey(t catalog.Title, i int, e media.Episode) string {
	switch _, pieces := t.Source(); {
	case len(pieces) == 0:
		return fmt.Sprintf("s%de%d", e.Season, e.Number)
	case len(pieces) == 1 && pieces[0].To == 0:
		return fmt.Sprintf("e%d", e.Number)
	}
	return fmt.Sprintf("e%d", i+1)
}

type link struct{ ID, Name string }

type episode struct {
	media.Episode
	Key    string // empty if it can't be ticked off
	Filler bool
}

type season struct {
	Number   int
	Episodes []episode
}

// title shows everything about one title: a page of its own, or with "part" just
// the contents, which the other pages open in a side panel.
func (s *Server) title(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	f := s.owner[id]
	if f == nil {
		s.notFound(w, r)
		return
	}
	q := r.URL.Query()
	name, key := "title.html", "/title/"+id
	if q.Has("part") {
		name = "title-part"
	}
	if r.URL.RawQuery != "" {
		key = ""
	}
	s.serve(w, r, key, 200, func() (string, map[string]any) {
		t, lib := f.Titles[f.Index[id]], s.media.Load()
		info, parts := lib.Library[id], s.parts(f, t)
		known := map[string]bool{}
		for _, p := range parts {
			known[p] = true
		}
		var seasons []season
		_, pieces := t.Source()
		for i, e := range info.Episodes {
			if n := len(seasons); n == 0 || len(pieces) == 0 && seasons[n-1].Number != e.Season {
				seasons = append(seasons, season{Number: e.Season})
			}
			k := partKey(t, i, e)
			if !known[k] && !t.IsFiller(i) {
				k = ""
			}
			if len(pieces) > 1 || len(pieces) == 1 && pieces[0].To > 0 {
				e.Number = i + 1
			}
			last := &seasons[len(seasons)-1]
			last.Episodes = append(last.Episodes, episode{e, k, t.IsFiller(i)})
		}
		var needs, siblings []link
		for _, n := range t.Needs {
			needs = append(needs, link{n, f.Titles[f.Index[n]].Name})
		}
		for _, x := range f.Titles {
			if !x.Guest && catalog.Show(x.ID) == catalog.Show(id) {
				siblings = append(siblings, link{x.ID, x.Name})
			}
		}
		if len(siblings) == 1 {
			siblings = nil
		}
		trimShared(siblings)
		offers, country := media.Offers{}, ""
		if c := q.Get("country"); slices.Contains(lib.countries, c) {
			offers, country = info.Watch[c], c
		}
		desc := t.Note
		if desc == "" {
			desc = t.Name + ", part of " + f.Name + "."
		}
		return name, map[string]any{
			"Title": t.Name + " · Crono", "Desc": desc,
			"Genres": s.genres(), "F": f, "T": t, "Info": info, "Meta": meta(t, s.today()), "Soon": t.Date > s.today(),
			"Parts": strings.Join(parts, " "), "Seasons": seasons, "Needs": needs, "Siblings": siblings,
			"Spoils": t.Kind == "series" && utf8.RuneCountInString(info.Overview) > maxBlurb,
			"Offers": offers, "Country": country, "JustWatch": justWatch(t.Name, country),
			"Media": len(lib.Library) > 0, "CSS": s.css, "JS": s.titleJS,
		}
	})
}

// maxBlurb separates a teaser from a plot summary. TMDB's text for a season is
// often the whole story, and those run long.
const maxBlurb = 320

// trimShared drops the part all names start with, up to a separator: "One Piece:
// Alabasta" becomes "Alabasta" next to its siblings.
func trimShared(links []link) {
	if len(links) < 2 {
		return
	}
	for _, sep := range []string{": ", ", "} {
		head, _, ok := strings.Cut(links[0].Name, sep)
		for _, l := range links {
			ok = ok && strings.HasPrefix(l.Name, head+sep)
		}
		if ok {
			for i := range links {
				n := []rune(links[i].Name[len(head+sep):])
				links[i].Name = strings.ToUpper(string(n[:1])) + string(n[1:])
			}
			return
		}
	}
}

func justWatch(name, country string) string {
	c := strings.ToLower(country)
	if c == "gb" {
		c = "uk"
	}
	name, _, _ = strings.Cut(name, ", season ")
	return "https://www.justwatch.com/" + c + "/search?q=" + url.QueryEscape(name)
}

// where answers which services have each title in one country.
func (s *Server) where(w http.ResponseWriter, r *http.Request) {
	country, out := r.URL.Query().Get("country"), map[string]media.Offers{}
	for id, i := range s.media.Load().Library {
		if o, ok := i.Watch[country]; ok {
			out[id] = o
		}
	}
	b, _ := json.Marshal(out) // plain strings always encode
	w.Header().Set("Cache-Control", "public, max-age=3600")
	pack(b, gzip.BestSpeed).write(w, r, http.StatusOK, "application/json")
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	s.serve(w, r, "404", http.StatusNotFound, func() (string, map[string]any) {
		return "404.html", map[string]any{"Title": "Page not found · Crono", "Genres": s.genres(), "CSS": s.css}
	})
}

func (s *Server) api(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	f := s.cat.ByID[r.PathValue("franchise")]
	if f == nil {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprintln(w, `{"error":"unknown franchise"}`)
		return
	}
	type item struct {
		ID       string `json:"id"`
		Title    string `json:"title"`
		Kind     string `json:"kind"`
		Released string `json:"released"`
		Minutes  int    `json:"minutes,omitempty"`
		State    string `json:"state"`
	}
	o := parseOptions(f, r.URL.Query())
	list, sum := rows(f, o, s.today())
	items := []item{}
	for _, x := range list {
		if x.Heading == "" && x.State != plan.Off {
			items = append(items, item{x.T.ID, x.T.Name, x.T.Kind, x.T.Date, x.T.Minutes, x.State.String()})
		}
	}
	json.NewEncoder(w).Encode(map[string]any{
		"franchise": f.ID, "goal": o.Goal, "depth": o.Depth,
		"todo": sum.Todo, "minutes": sum.Minutes, "titles": items,
	})
}

// serve renders a page, or reuses today's copy when key is set.
func (s *Server) serve(w http.ResponseWriter, r *http.Request, key string, status int, render func() (string, map[string]any)) {
	stamp := fmt.Sprint(s.today(), " ", s.media.Load().version)
	s.mu.Lock()
	p := s.cache[key]
	s.mu.Unlock()
	if key == "" || p == nil || p.stamp != stamp {
		name, data := render()
		data["Site"], data["Path"] = s.URL, r.URL.Path
		if share, _ := data["Share"].(string); share == "" {
			data["Share"] = data["Title"]
		}
		var raw bytes.Buffer
		if err := s.tpl.ExecuteTemplate(&raw, name, data); err != nil {
			log.Printf("render %s: %v", name, err)
			http.Error(w, "Something went wrong on our side.", http.StatusInternalServerError)
			return
		}
		level := gzip.BestSpeed
		if key != "" {
			level = gzip.BestCompression
		}
		p = pack(raw.Bytes(), level)
		p.stamp = stamp
		if key != "" {
			s.mu.Lock()
			s.cache[key] = p
			s.mu.Unlock()
		}
	}
	if status == http.StatusOK {
		w.Header().Set("Cache-Control", "public, max-age=60, stale-while-revalidate=86400")
	}
	p.write(w, r, status, "text/html; charset=utf-8")
}

func pack(raw []byte, level int) *page {
	var gz bytes.Buffer
	z, _ := gzip.NewWriterLevel(&gz, level)
	z.Write(raw)
	z.Close()
	sum := sha256.Sum256(raw)
	return &page{etag: fmt.Sprintf(`W/"%x"`, sum[:8]), raw: raw, gz: gz.Bytes()}
}

func (p *page) write(w http.ResponseWriter, r *http.Request, status int, contentType string) {
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Vary", "Accept-Encoding")
	if status == http.StatusOK {
		h.Set("ETag", p.etag)
		if r.Header.Get("If-None-Match") == p.etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	body := p.raw
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		h.Set("Content-Encoding", "gzip")
		body = p.gz
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	w.Write(body)
}
