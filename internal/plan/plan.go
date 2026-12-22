// Package plan works out which titles someone still has to watch.
//
// The rules, which assets/plan.js mirrors for instant updates in the browser
// (TestJSParity keeps the two in step):
//
//   - Walk back from the destination through "needs". Stop at anything already
//     seen: if you've seen Endgame, you aren't sent back to what led up to it.
//   - Recommended depth also adds the destination's own "helps".
//   - Everything depth takes every title released up to the destination, and
//     never skips on your behalf.
//   - A time budget keeps the destination, then adds whatever fits, closest to
//     the destination first. A season only gets in along with the unseen seasons
//     before it.
//   - Filler doesn't count towards the time, and seasons that are nothing else drop out.
//   - Films-only hides shows but still follows prerequisites through them.
package plan

import "crono/internal/catalog"

type Depth string

const (
	Essential   Depth = "essential"
	Recommended Depth = "recommended"
	Everything  Depth = "everything"
)

type State uint8

const (
	Off  State = iota // not part of this route
	Todo              // still to watch
	Seen              // part of this route, already watched
	Skip              // led up to something already seen, so optional
	Cut               // would be on the route, but doesn't fit the time budget
)

func (s State) String() string { return [...]string{"off", "todo", "seen", "skip", "cut"}[s] }

type Options struct {
	Goal      string // title ID; empty means the whole franchise
	Depth     Depth
	FilmsOnly bool
	Filler    bool // count and include filler episodes
	Hours     int  // time budget; 0 means no limit
}

// Minutes is how long t takes, leaving out filler unless it's wanted.
func Minutes(t catalog.Title, o Options) int {
	if o.Filler || t.Eps == 0 {
		return t.Minutes
	}
	return t.Minutes * t.Canon / t.Eps
}

// Build returns one State per title, in the same order as f.Titles.
func Build(f *catalog.Franchise, seen map[string]bool, o Options) []State {
	n := len(f.Titles)
	full, open := make([]bool, n), make([]bool, n)

	var walk func(marks []bool, i int, stopAtSeen bool)
	walk = func(marks []bool, i int, stopAtSeen bool) {
		if marks[i] || stopAtSeen && seen[f.Titles[i].ID] {
			return
		}
		marks[i] = true
		for _, id := range f.Titles[i].Needs {
			walk(marks, f.Index[id], stopAtSeen)
		}
	}

	goal, hasGoal := f.Index[o.Goal]
	everything := !hasGoal || o.Depth == Everything
	if hasGoal {
		roots := []int{goal}
		if o.Depth != Essential {
			for _, id := range f.Titles[goal].Helps {
				roots = append(roots, f.Index[id])
			}
		}
		for _, r := range roots {
			walk(full, r, false)
			// Having seen the destination doesn't make its prerequisites
			// required again, so an already seen goal leaves nothing open.
			if !seen[f.Titles[goal].ID] {
				walk(open, r, true)
			}
		}
	}
	if everything {
		for i, t := range f.Titles {
			if !t.Guest && (!hasGoal || t.Date <= f.Titles[goal].Date) {
				full[i] = true
			}
			open[i] = full[i]
		}
	}

	out := make([]State, n)
	for i, t := range f.Titles {
		switch {
		case !full[i],
			i != goalOr(goal, hasGoal) && (o.FilmsOnly && t.Kind == "series" || !o.Filler && t.Eps > 0 && t.Canon == 0):
			out[i] = Off
		case seen[t.ID]:
			out[i] = Seen
		case open[i]:
			out[i] = Todo
		default:
			out[i] = Skip
		}
	}
	if o.Hours > 0 {
		fit(f, out, goalOr(goal, hasGoal), o)
	}
	return out
}

// fit turns every Todo that doesn't fit the budget into Cut.
func fit(f *catalog.Franchise, states []State, goal int, o Options) {
	visited := make([]bool, len(states))
	var queue []int
	near := func(root int) { // breadth first, so closer titles come earlier
		at := len(queue)
		if !visited[root] {
			visited[root] = true
			queue = append(queue, root)
		}
		for ; at < len(queue); at++ {
			for _, id := range f.Titles[queue[at]].Needs {
				if j := f.Index[id]; !visited[j] {
					visited[j] = true
					queue = append(queue, j)
				}
			}
		}
	}
	if goal >= 0 {
		near(goal)
		if o.Depth != Essential {
			for _, id := range f.Titles[goal].Helps {
				near(f.Index[id])
			}
		}
	}
	for i := range states {
		if !visited[i] {
			queue = append(queue, i)
		}
	}

	left := o.Hours * 60
	keep := make([]bool, len(states))
	for _, i := range queue {
		if states[i] != Todo || keep[i] {
			continue
		}
		group, cost := []int{i}, Minutes(f.Titles[i], o)
		for at := 0; at < len(group); at++ {
			t := f.Titles[group[at]]
			for _, id := range t.Needs {
				if j := f.Index[id]; catalog.Show(id) == catalog.Show(t.ID) && states[j] == Todo && !keep[j] {
					group = append(group, j)
					cost += Minutes(f.Titles[j], o)
				}
			}
		}
		if cost > left && i != goal {
			continue
		}
		left -= cost
		for _, j := range group {
			keep[j] = true
		}
	}
	for i := range states {
		if states[i] == Todo && !keep[i] {
			states[i] = Cut
		}
	}
}

func goalOr(i int, ok bool) int {
	if ok {
		return i
	}
	return -1
}

// UpTo returns what someone has seen if they got as far as the given title. In a
// film franchise that's every film released by then; shows aren't assumed, since
// many people skip them. In a TV franchise it's everything the title builds on.
func UpTo(f *catalog.Franchise, id string) map[string]bool {
	seen := map[string]bool{}
	i, ok := f.Index[id]
	if !ok {
		return seen
	}
	if f.TV {
		var walk func(id string)
		walk = func(id string) {
			if !seen[id] {
				seen[id] = true
				for _, n := range f.Titles[f.Index[id]].Needs {
					walk(n)
				}
			}
		}
		walk(id)
		return seen
	}
	for _, t := range f.Titles {
		if t.ID == id || !t.Guest && t.Kind == "film" && t.Date <= f.Titles[i].Date {
			seen[t.ID] = true
		}
	}
	return seen
}
