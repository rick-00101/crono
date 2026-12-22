// Package catalog loads and validates the embedded franchise data.
package catalog

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed data/*.json data/guides/*.json
var files embed.FS

// Title is one film, season or special.
type Title struct {
	ID      string   `json:"id"`
	Name    string   `json:"title"`
	Kind    string   `json:"kind"` // film, series or special
	Date    string   `json:"date"` // US release, YYYY-MM-DD
	Minutes int      `json:"min"`  // exact for films, approximate for series
	Eps     int      `json:"eps"`
	Set     string   `json:"set"`   // when the story takes place
	Needs   []string `json:"needs"` // the story doesn't follow without these
	Helps   []string `json:"helps"` // worth seeing first, not required
	Note    string   `json:"note"`  // why it's worth watching, spoiler-free
	Recap   string   `json:"recap"` // what to remember from earlier titles
	TMDB    string   `json:"tmdb"`  // see Source
	Ref     string   `json:"ref"`   // set in data files to borrow a title from another franchise

	Guest bool `json:"-"` // borrowed from another franchise
	Era   int  `json:"-"` // index into Franchise.Eras
	First int  `json:"-"` // position in the recommended first-watch order
	Canon int  `json:"-"` // episodes that aren't filler

	filler []bool // per episode, if the franchise lists filler for this show
}

// IsFiller reports whether the i-th episode of the title, from 0, is filler.
func (t *Title) IsFiller(i int) bool { return i < len(t.filler) && t.filler[i] }

// Filler is how many episodes are filler.
func (t Title) Filler() int { return t.Eps - t.Canon }

// Piece is one stretch of a TMDB show that belongs to a title.
type Piece struct{ Season, From, To int } // To 0 means the whole season

// Source reads the tmdb field. It is "movie/ID", "tv/ID" for a whole show, or
// "tv/ID/" and a comma-separated list of seasons, each optionally cut down to an
// episode range: "tv/46195/1,0:2-4" is season 1 plus specials 2 to 4.
func (t Title) Source() (path string, pieces []Piece) {
	p := strings.SplitN(t.TMDB, "/", 3)
	if len(p) < 2 {
		return "", nil
	}
	if len(p) == 3 {
		for _, s := range strings.Split(p[2], ",") {
			var x Piece
			season, span, cut := strings.Cut(s, ":")
			x.Season, _ = strconv.Atoi(season)
			if cut {
				a, b, _ := strings.Cut(span, "-")
				x.From, _ = strconv.Atoi(a)
				x.To, _ = strconv.Atoi(b)
			}
			pieces = append(pieces, x)
		}
	}
	return p[0] + "/" + p[1], pieces
}

var seasonRE = regexp.MustCompile(`-s\d+$`)

// Show strips the season from a title ID, so seasons of one show compare equal.
func Show(id string) string { return seasonRE.ReplaceAllString(id, "") }

type Era struct {
	Name   string  `json:"name"`
	Titles []Title `json:"titles"`
}

// Franchise lists its titles in story order.
type Franchise struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Short string `json:"short"`
	Code  string `json:"code"`
	Color string `json:"color"`
	Genre string `json:"genre"`
	Art   string `json:"art"`  // title whose backdrop stands for the franchise
	Goal  string `json:"goal"` // default destination; empty means the whole franchise
	Rank  int    `json:"rank"`
	Blurb string `json:"blurb"`
	Tip   string `json:"tip"`
	TV    bool   `json:"tv"` // mainly a series, so "seen up to" follows the story, not the films
	Eras  []Era  `json:"eras"`

	// FirstWatch is the order recommended to newcomers, if it differs from story
	// order. Titles left out come after it, by release.
	FirstWatch []string `json:"first"`
	// Filler lists episodes that aren't from the source manga, as ranges like
	// "26,97,101-106", numbered from the start of each show.
	FillerEps map[string]string `json:"filler"`

	Titles []Title        `json:"-"` // all eras flattened, in story order
	Index  map[string]int `json:"-"` // title ID to position in Titles
	Guides []*Guide       `json:"-"`
}

// Step is one sitting in a guide: an episode, a stretch of a film, or a whole title.
type Step struct {
	Title   string `json:"t"`
	Part    string `json:"k"`  // unique within the title; empty means the whole title
	At      string `json:"at"` // "S2 E16" or "0:50:19 to 1:25:14"
	Name    string `json:"n"`
	Heading string `json:"h"` // starts a new section
	Cross   string `json:"x"` // crossover this belongs to
}

// Key identifies a step in saved progress. Guides that share a step share its key.
func (s Step) Key() string {
	if s.Part == "" {
		return s.Title
	}
	return s.Title + "@" + s.Part
}

// Guide is an order finer than whole titles, for stories that interleave.
type Guide struct {
	ID        string `json:"id"`
	Franchise string `json:"franchise"`
	Name      string `json:"name"`
	Blurb     string `json:"blurb"`
	Tip       string `json:"tip"`
	Steps     []Step `json:"steps"`
}

// Guide returns the guide with the given ID, or nil.
func (f *Franchise) Guide(id string) *Guide {
	for _, g := range f.Guides {
		if g.ID == id {
			return g
		}
	}
	return nil
}

// Parts lists every known part key per title, across all of f's guides. A title
// counts as seen once all its parts are.
func (f *Franchise) Parts() map[string][]string {
	out, dup := map[string][]string{}, map[string]bool{}
	for _, g := range f.Guides {
		for _, s := range g.Steps {
			if s.Part != "" && !dup[s.Key()] {
				dup[s.Key()] = true
				out[s.Title] = append(out[s.Title], s.Part)
			}
		}
	}
	return out
}

// HasFilms is false for TV-only franchises, where film filters make no sense.
func (f *Franchise) HasFilms() bool {
	for _, t := range f.Titles {
		if t.Kind == "film" {
			return true
		}
	}
	return false
}

// CanTarget reports whether t can be picked as a destination. Borrowed titles
// belong to their own franchise's page, unless this one leads up to them.
func (f *Franchise) CanTarget(t Title) bool { return !t.Guest || t.ID == f.Goal }

type Catalog struct {
	Franchises []*Franchise
	ByID       map[string]*Franchise
}

// Load parses the embedded data. Any inconsistency is an error, so a bad edit
// stops the server from starting instead of showing someone a wrong route.
func Load() (*Catalog, error) { return load(files) }

func load(fsys fs.FS) (*Catalog, error) {
	paths, err := fs.Glob(fsys, "data/*.json")
	if err != nil {
		return nil, err
	}
	c := &Catalog{ByID: map[string]*Franchise{}}
	owned := map[string]Title{}
	for _, p := range paths {
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return nil, err
		}
		f := &Franchise{}
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		if err := dec.Decode(f); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		if !idRE.MatchString(f.ID) || f.Name == "" || !colorRE.MatchString(f.Color) {
			return nil, fmt.Errorf("%s: missing or invalid id, name or color", p)
		}
		if c.ByID[f.ID] != nil {
			return nil, fmt.Errorf("%s: duplicate franchise %q", p, f.ID)
		}
		c.ByID[f.ID] = f
		c.Franchises = append(c.Franchises, f)
		for _, e := range f.Eras {
			for _, t := range e.Titles {
				if t.Ref != "" {
					continue
				}
				if _, dup := owned[t.ID]; dup {
					return nil, fmt.Errorf("%s: duplicate title %q", p, t.ID)
				}
				if t.Kind == "" {
					t.Kind = "film"
				}
				if err := check(t); err != nil {
					return nil, fmt.Errorf("%s: %w", p, err)
				}
				owned[t.ID] = t
			}
		}
	}
	for _, f := range c.Franchises {
		if err := f.link(owned); err != nil {
			return nil, fmt.Errorf("%s: %w", f.ID, err)
		}
	}
	if err := c.loadGuides(fsys); err != nil {
		return nil, err
	}
	sort.Slice(c.Franchises, func(i, j int) bool { return c.Franchises[i].Rank < c.Franchises[j].Rank })
	return c, nil
}

func (c *Catalog) loadGuides(fsys fs.FS) error {
	paths, err := fs.Glob(fsys, "data/guides/*.json")
	if err != nil {
		return err
	}
	for _, p := range paths {
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		g := &Guide{}
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		if err := dec.Decode(g); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		f := c.ByID[g.Franchise]
		if f == nil || !idRE.MatchString(g.ID) || g.Name == "" || f.Guide(g.ID) != nil {
			return fmt.Errorf("%s: unknown franchise, or a missing, invalid or repeated id or name", p)
		}
		seen := map[string]bool{}
		for _, s := range g.Steps {
			if _, ok := f.Index[s.Title]; !ok {
				return fmt.Errorf("%s: unknown title %q", p, s.Title)
			}
			if s.Name == "" || s.At == "" || s.Part != "" && !idRE.MatchString(s.Part) || seen[s.Key()] {
				return fmt.Errorf("%s: step %q is incomplete or repeated", p, s.Key())
			}
			seen[s.Key()] = true
		}
		f.Guides = append(f.Guides, g)
	}
	return nil
}

var (
	tmdbRE  = regexp.MustCompile(`^(movie/\d+|tv/\d+(/\d+(:\d+-\d+)?(,\d+(:\d+-\d+)?)*)?)$`)
	idRE    = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	colorRE = regexp.MustCompile(`^#[0-9a-f]{6}$`)
)

func check(t Title) error {
	if !idRE.MatchString(t.ID) || t.Name == "" {
		return fmt.Errorf("title %q: missing or invalid id or title", t.ID)
	}
	if t.TMDB != "" && !tmdbRE.MatchString(t.TMDB) {
		return fmt.Errorf("%s: invalid tmdb %q", t.ID, t.TMDB)
	}
	if t.Kind != "film" && t.Kind != "series" && t.Kind != "special" {
		return fmt.Errorf("%s: unknown kind %q", t.ID, t.Kind)
	}
	if _, err := time.Parse(time.DateOnly, t.Date); err != nil {
		return fmt.Errorf("%s: %w", t.ID, err)
	}
	return nil
}

// link flattens the eras, resolves borrowed titles and checks prerequisites.
func (f *Franchise) link(owned map[string]Title) error {
	f.Index = map[string]int{}
	for ei, e := range f.Eras {
		for _, t := range e.Titles {
			id := t.ID
			if t.Ref != "" {
				id = t.Ref
			}
			full, ok := owned[id]
			if !ok {
				return fmt.Errorf("unknown ref %q", id)
			}
			if _, dup := f.Index[id]; dup {
				return fmt.Errorf("%q is listed twice", id)
			}
			full.Guest = t.Ref != ""
			full.Era = ei
			f.Index[id] = len(f.Titles)
			f.Titles = append(f.Titles, full)
		}
	}
	for i := range f.Titles {
		t := &f.Titles[i]
		var err error
		if t.Needs, err = f.resolve(t, t.Needs); err != nil {
			return err
		}
		if t.Helps, err = f.resolve(t, t.Helps); err != nil {
			return err
		}
	}
	if err := f.orderAndFiller(); err != nil {
		return err
	}
	if _, ok := f.Index[f.Art]; f.Art != "" && !ok {
		return fmt.Errorf("unknown art %q", f.Art)
	}
	if _, ok := f.Index[f.Goal]; f.Goal != "" && !ok {
		return fmt.Errorf("unknown goal %q", f.Goal)
	}
	return nil
}

// orderAndFiller works out each title's place in the first-watch order and which of
// its episodes are filler.
func (f *Franchise) orderAndFiller() error {
	place := map[string]int{}
	for i, id := range f.FirstWatch {
		if _, ok := f.Index[id]; !ok || place[id] != 0 {
			return fmt.Errorf("first: unknown or repeated %q", id)
		}
		place[id] = i + 1
	}
	order := make([]int, len(f.Titles))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		x, y := f.Titles[order[a]], f.Titles[order[b]]
		px, py := place[x.ID], place[y.ID]
		if px != 0 || py != 0 {
			return py == 0 || px != 0 && px < py
		}
		return x.Date < y.Date
	})
	for pos, i := range order {
		f.Titles[i].First = pos
	}

	used := map[string]int{} // episodes of each show before the current title
	for i := range f.Titles {
		t := &f.Titles[i]
		t.Canon = t.Eps
		spec, ok := f.FillerEps[Show(t.ID)]
		if !ok {
			continue
		}
		start := used[Show(t.ID)]
		used[Show(t.ID)] += t.Eps
		t.filler = make([]bool, t.Eps)
		for _, r := range strings.Split(spec, ",") {
			a, b, isRange := strings.Cut(r, "-")
			from, err := strconv.Atoi(a)
			to := from
			if err == nil && isRange {
				to, err = strconv.Atoi(b)
			}
			if err != nil || from < 1 || to < from {
				return fmt.Errorf("filler: bad range %q", r)
			}
			for n := max(from-1-start, 0); n < min(to-start, t.Eps); n++ {
				if !t.filler[n] {
					t.filler[n] = true
					t.Canon--
				}
			}
		}
	}
	for show := range f.FillerEps {
		if used[show] == 0 {
			return fmt.Errorf("filler: unknown show %q", show)
		}
	}
	return nil
}

// resolve checks prerequisites. A borrowed title may depend on things that only
// its home franchise lists; those are dropped here.
func (f *Franchise) resolve(t *Title, ids []string) ([]string, error) {
	out := []string{}
	for _, id := range ids {
		if _, ok := f.Index[id]; !ok {
			if t.Guest {
				continue
			}
			return nil, fmt.Errorf("%s: unknown prerequisite %q", t.ID, id)
		}
		out = append(out, id)
	}
	return out, nil
}
