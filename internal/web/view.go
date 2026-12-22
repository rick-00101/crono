package web

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"crono/internal/catalog"
	"crono/internal/plan"
)

// options is everything a franchise page can be asked for through its URL.
type options struct {
	plan.Options
	Order  string // story, release or first
	All    bool   // list every title, not just the route
	Seen   map[string]bool
	Shared bool // the URL says what has been seen, so ignore saved progress
	UpTo   string
}

func parseOptions(f *catalog.Franchise, q url.Values) options {
	o := options{Seen: map[string]bool{}}
	o.Goal = f.Goal
	if g, ok := q["goal"]; ok {
		if i, known := f.Index[g[0]]; g[0] == "" || known && f.CanTarget(f.Titles[i]) {
			o.Goal = g[0]
		}
	}
	switch d := plan.Depth(q.Get("depth")); d {
	case plan.Essential, plan.Everything:
		o.Depth = d
	default:
		o.Depth = plan.Recommended
	}
	o.FilmsOnly = q.Get("films") == "1" && f.HasFilms()
	if h, err := strconv.Atoi(q.Get("hours")); err == nil && h > 0 && h <= maxHours {
		o.Hours = h
	}
	o.Filler = q.Get("filler") == "1"
	switch d := q.Get("order"); {
	case d == "story", d == "release", d == "first" && f.FirstWatch != nil:
		o.Order = d
	case f.FirstWatch != nil:
		o.Order = "first"
	default:
		o.Order = "story"
	}
	o.All = q.Get("view") == "all"
	if _, ok := f.Index[q.Get("upto")]; ok {
		o.UpTo, o.Shared = q.Get("upto"), true
		o.Seen = plan.UpTo(f, o.UpTo)
	}
	// "seen" repeats when the plain form is submitted and is dot-separated in
	// links made by the share button. Unknown IDs are ignored.
	if vals, ok := q["seen"]; ok {
		o.Shared = true
		for _, v := range vals {
			for _, id := range strings.Split(v, ".") {
				if _, known := f.Index[id]; known {
					o.Seen[id] = true
				}
			}
		}
	}
	return o
}

// maxHours matches the limit on the page's input.
const maxHours = 999

// depthHours is how long each depth takes without a time budget, for the labels.
func depthHours(f *catalog.Franchise, o options, today string) map[string]string {
	out := map[string]string{}
	for _, d := range []plan.Depth{plan.Essential, plan.Recommended, plan.Everything} {
		p := o.Options
		p.Depth, p.Hours = d, 0
		m := 0
		for i, s := range plan.Build(f, o.Seen, p) {
			if s == plan.Todo && f.Titles[i].Date <= today {
				m += plan.Minutes(f.Titles[i], p)
			}
		}
		out[string(d)] = fmt.Sprintf("%d h", (m+30)/60)
	}
	return out
}

type row struct {
	Heading string // set for era headings, which carry no title
	Era     int
	I       int
	T       catalog.Title
	State   plan.State
	Hidden  bool
	Soon    bool // not released yet
	Goal    bool
	Meta    string
	Poster  string
}

type summary struct {
	Todo, Seen, Skip, Cut, Soon int
	Minutes                     int
	Next                        string
}

func rows(f *catalog.Franchise, o options, today string) ([]row, summary) {
	states := plan.Build(f, o.Seen, o.Options)
	idx := make([]int, len(f.Titles))
	for i := range idx {
		idx[i] = i
	}
	switch o.Order {
	case "release":
		sort.SliceStable(idx, func(a, b int) bool { return f.Titles[idx[a]].Date < f.Titles[idx[b]].Date })
	case "first":
		sort.Slice(idx, func(a, b int) bool { return f.Titles[idx[a]].First < f.Titles[idx[b]].First })
	}
	// On a route, the destination comes last even if its story is set earlier.
	goal, hasGoal := f.Index[o.Goal]
	if hasGoal && !o.All {
		for p, i := range idx {
			if i == goal {
				idx = append(append(idx[:p:p], idx[p+1:]...), goal)
				break
			}
		}
	}

	var s summary
	out := make([]row, 0, len(idx)+len(f.Eras))
	placed := make([]int, len(f.Eras)) // era to its heading's position + 1
	for _, i := range idx {
		t := f.Titles[i]
		r := row{I: i, Era: t.Era, T: t, State: states[i], Soon: t.Date > today, Goal: hasGoal && i == goal, Meta: brief(t, today)}
		r.Hidden = !o.All && r.State != plan.Todo
		switch r.State {
		case plan.Todo:
			s.Todo++
			if r.Soon {
				s.Soon++
				break
			}
			s.Minutes += plan.Minutes(t, o.Options)
			if s.Next == "" {
				s.Next = t.Name
			}
		case plan.Seen:
			s.Seen++
		case plan.Skip:
			s.Skip++
		case plan.Cut:
			s.Cut++
		}
		if placed[t.Era] == 0 && !(r.Goal && !o.All) {
			out = append(out, row{Heading: f.Eras[t.Era].Name, Era: t.Era, Hidden: true})
			placed[t.Era] = len(out)
		}
		if !r.Hidden && o.Order == "story" && !(r.Goal && !o.All) {
			out[placed[t.Era]-1].Hidden = false
		}
		out = append(out, r)
	}
	for e, p := range placed { // an era holding only the destination
		if p == 0 {
			out = append(out, row{Heading: f.Eras[e].Name, Era: e, Hidden: true})
		}
	}
	return out, s
}

// brief is the one line that fits under a cover.
func brief(t catalog.Title, today string) string {
	d, _ := time.Parse(time.DateOnly, t.Date) // validated on load
	switch {
	case t.Date > today:
		return "Out " + d.Format("2 Jan 2006")
	case t.Kind == "series" && t.Eps == 1:
		return d.Format("2006") + " · 1 episode"
	case t.Kind == "series" && t.Eps > 0:
		if n := t.Filler(); n > 0 {
			return fmt.Sprintf("%s · %d episodes, %d filler", d.Format("2006"), t.Eps, n)
		}
		return fmt.Sprintf("%s · %d episodes", d.Format("2006"), t.Eps)
	case t.Minutes > 0:
		return d.Format("2006") + " · " + duration(t.Minutes)
	}
	return d.Format("2006")
}

func meta(t catalog.Title, today string) string {
	d, _ := time.Parse(time.DateOnly, t.Date) // validated on load
	var parts []string
	if t.Date > today {
		parts = append(parts, "Out "+d.Format("2 January 2006"))
	} else {
		parts = append(parts, d.Format("2006"))
	}
	if t.Kind == "series" && t.Eps > 0 {
		if n := t.Filler(); n > 0 {
			parts = append(parts, fmt.Sprintf("%d episodes, %d of them filler", t.Eps, n))
		} else {
			parts = append(parts, fmt.Sprintf("%d episodes", t.Eps))
		}
	} else if t.Kind == "special" {
		parts = append(parts, "special")
	}
	if t.Minutes > 0 {
		m := duration(t.Minutes)
		if t.Kind == "series" {
			m = "about " + duration((t.Minutes+30)/60*60)
		}
		parts = append(parts, m)
	}
	if t.Set != "" {
		parts = append(parts, "set: "+t.Set)
	}
	return strings.Join(parts, " · ")
}

// duration formats minutes the way app.js does.
func duration(m int) string {
	h := m / 60
	switch {
	case h == 0:
		return fmt.Sprintf("%d min", m)
	case m%60 == 0 || h >= 100:
		return fmt.Sprintf("%d h", h)
	}
	return fmt.Sprintf("%d h %d min", h, m%60)
}
