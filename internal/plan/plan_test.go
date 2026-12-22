package plan

import (
	"encoding/json"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"crono/internal/catalog"
)

func load(t *testing.T) *catalog.Catalog {
	t.Helper()
	c, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func state(f *catalog.Franchise, s []State, id string) State { return s[f.Index[id]] }

func TestStoppedAtEndgame(t *testing.T) {
	f := load(t).ByID["mcu"]
	s := Build(f, UpTo(f, "avengers-endgame"), Options{Goal: "avengers-doomsday", Depth: Recommended})
	for id, want := range map[string]State{
		"avengers-doomsday": Todo, "loki-s1": Todo, "loki-s2": Todo, "thunderbolts": Todo,
		"black-widow": Todo, "the-fantastic-four-first-steps": Todo, "x2": Todo,
		"avengers-endgame": Seen, "iron-man": Seen, "moon-knight": Off, "what-if-s1": Off,
	} {
		if got := state(f, s, id); got != want {
			t.Errorf("%s: got %v, want %v", id, got, want)
		}
	}
}

func TestJumpedInMidway(t *testing.T) {
	f := load(t).ByID["mcu"]
	// Saw only Endgame: what led to it is optional, what follows is not.
	s := Build(f, map[string]bool{"avengers-endgame": true}, Options{Goal: "avengers-doomsday", Depth: Essential})
	if got := state(f, s, "avengers-infinity-war"); got != Skip {
		t.Errorf("infinity war: got %v, want skip", got)
	}
	if got := state(f, s, "loki-s1"); got != Todo {
		t.Errorf("loki: got %v, want todo", got)
	}
	// Nothing after Endgame should drag its lead-up back in.
	for i, x := range f.Titles {
		if s[i] == Todo && x.Kind == "film" && x.Date < "2019-04-26" {
			t.Errorf("%s shouldn't be required", x.ID)
		}
	}
	// Starting past Endgame is different: Doomsday needs it, so its lead-up counts.
	s = Build(f, map[string]bool{"shang-chi": true}, Options{Goal: "avengers-doomsday", Depth: Essential})
	if got := state(f, s, "avengers-infinity-war"); got != Todo {
		t.Errorf("infinity war: got %v, want todo", got)
	}
}

// Disney's published pre-Doomsday list, as reported by Yahoo in December 2026.
func TestRecommendedCoversOfficialDoomsdayList(t *testing.T) {
	f := load(t).ByID["mcu"]
	s := Build(f, nil, Options{Goal: "avengers-doomsday", Depth: Recommended})
	for _, id := range []string{"x-men", "x2", "captain-america-the-first-avenger", "the-avengers",
		"avengers-infinity-war", "avengers-endgame", "loki-s1", "shang-chi", "spider-man-no-way-home",
		"doctor-strange-in-the-multiverse-of-madness", "black-panther-wakanda-forever",
		"deadpool-and-wolverine", "captain-america-brave-new-world", "thunderbolts",
		"the-fantastic-four-first-steps"} {
		if state(f, s, id) != Todo {
			t.Errorf("%s is missing", id)
		}
	}
}

func TestGoalSeenLeavesNothingToDo(t *testing.T) {
	f := load(t).ByID["mcu"]
	for i, x := range Build(f, map[string]bool{"avengers-doomsday": true}, Options{Goal: "avengers-doomsday", Depth: Recommended}) {
		if x == Todo {
			t.Errorf("%s is still on the route", f.Titles[i].ID)
		}
	}
}

func TestEverythingAndFilmsOnly(t *testing.T) {
	f := load(t).ByID["star-wars"]
	seen := map[string]bool{"return-of-the-jedi": true}
	s := Build(f, seen, Options{Goal: "the-force-awakens", Depth: Everything})
	for i, x := range f.Titles {
		want := Off
		if x.Date <= "2015-12-18" {
			want = Todo
		}
		if seen[x.ID] {
			want = Seen
		}
		if s[i] != want {
			t.Errorf("%s: got %v, want %v", x.ID, s[i], want)
		}
	}
	for i, x := range Build(f, nil, Options{FilmsOnly: true}) {
		if (x == Todo) != (f.Titles[i].Kind != "series") {
			t.Errorf("films only: %s is %v", f.Titles[i].ID, x)
		}
	}
}

func TestTimeBudget(t *testing.T) {
	f := load(t).ByID["mcu"]
	for _, h := range []int{1, 3, 8, 15, 30, 60, 500} {
		for _, d := range []Depth{Essential, Recommended, Everything} {
			for _, seen := range []map[string]bool{nil, UpTo(f, "avengers-endgame")} {
				s := Build(f, seen, Options{Goal: "avengers-doomsday", Depth: d, Hours: h})
				free := Build(f, seen, Options{Goal: "avengers-doomsday", Depth: d})
				total := 0
				for i, x := range f.Titles {
					if s[i] == Todo {
						total += x.Minutes
					}
					if (s[i] == Todo || s[i] == Cut) != (free[i] == Todo) {
						t.Errorf("%dh %s: %s is %v, was %v without a budget", h, d, x.ID, s[i], free[i])
					}
				}
				if state(f, s, "avengers-doomsday") != Todo {
					t.Errorf("%dh %s: the destination was cut", h, d)
				}
				if total > h*60 && total > 150 {
					t.Errorf("%dh %s: route takes %d min", h, d, total)
				}
				if state(f, s, "loki-s2") == Todo && state(f, s, "loki-s1") != Todo {
					t.Errorf("%dh %s: Loki season 2 without season 1", h, d)
				}
			}
		}
	}
}

// Every depth contains the one below it.
func TestDepthsNest(t *testing.T) {
	for _, f := range load(t).Franchises {
		for _, g := range f.Titles {
			var prev []State
			for _, d := range []Depth{Essential, Recommended, Everything} {
				s := Build(f, nil, Options{Goal: g.ID, Depth: d})
				for i := range prev {
					if prev[i] == Todo && s[i] != Todo {
						t.Errorf("%s to %s: %s drops %s", f.ID, g.ID, d, f.Titles[i].ID)
					}
				}
				prev = s
			}
		}
	}
}

// Runs the browser's planner against this one on random inputs.
func TestJSParity(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	type opts struct {
		Goal  string `json:"goal"`
		Depth Depth  `json:"depth"`
		Films bool   `json:"films"`
		Hours int    `json:"hours"`
		Fill  bool   `json:"filler"`
	}
	type tc struct {
		T    int      `json:"t"`
		TV   bool     `json:"tv"`
		Seen []string `json:"seen"`
		O    opts     `json:"o"`
		Up   int      `json:"up"`
	}
	type result struct {
		Plan []string
		Up   []string
	}
	var titles [][]map[string]any
	var cases []tc
	var want []result
	rng := rand.New(rand.NewSource(1))
	for fi, f := range load(t).Franchises {
		idx := func(ids []string) []int {
			out := []int{}
			for _, id := range ids {
				out = append(out, f.Index[id])
			}
			return out
		}
		var ts []map[string]any
		for _, x := range f.Titles {
			ts = append(ts, map[string]any{"id": x.ID, "d": x.Date, "k": x.Kind, "g": x.Guest, "n": idx(x.Needs), "h": idx(x.Helps), "m": x.Minutes, "ep": x.Eps, "c": x.Canon})
		}
		titles = append(titles, ts)
		for n := 0; n < 300; n++ {
			c := tc{T: fi, TV: f.TV, Seen: []string{}, Up: rng.Intn(len(f.Titles))}
			seen, p := map[string]bool{}, rng.Float64()
			for _, x := range f.Titles {
				if rng.Float64() < p {
					seen[x.ID] = true
					c.Seen = append(c.Seen, x.ID)
				}
			}
			if g := rng.Intn(len(f.Titles) + 1); g < len(f.Titles) {
				c.O.Goal = f.Titles[g].ID
			}
			c.O.Depth = []Depth{Essential, Recommended, Everything}[rng.Intn(3)]
			c.O.Films, c.O.Fill = rng.Intn(4) == 0, rng.Intn(2) == 0
			if rng.Intn(3) > 0 {
				c.O.Hours = 1 + rng.Intn(80)
			}
			r := result{Up: []string{}}
			for _, s := range Build(f, seen, Options{Goal: c.O.Goal, Depth: c.O.Depth, FilmsOnly: c.O.Films, Filler: c.O.Fill, Hours: c.O.Hours}) {
				r.Plan = append(r.Plan, s.String())
			}
			up := UpTo(f, f.Titles[c.Up].ID)
			for _, x := range f.Titles {
				if up[x.ID] {
					r.Up = append(r.Up, x.ID)
				}
			}
			cases, want = append(cases, c), append(want, r)
		}
	}
	src, err := os.ReadFile("../web/assets/plan.js")
	if err != nil {
		t.Fatal(err)
	}
	in, _ := json.Marshal(map[string]any{"titles": titles, "cases": cases})
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "in.json"), in, 0o600)
	script := string(src) + `
const {titles, cases} = JSON.parse(require('fs').readFileSync(process.argv[2]))
console.log(JSON.stringify(cases.map(c => ({Plan: plan(titles[c.t], new Set(c.seen), c.o), Up: upTo(titles[c.t], c.up, c.tv)}))))`
	js := filepath.Join(dir, "run.cjs")
	os.WriteFile(js, []byte(script), 0o600)
	out, err := exec.Command(node, js, filepath.Join(dir, "in.json")).Output()
	if err != nil {
		t.Fatal(err)
	}
	var got []result
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("got %d results, want %d", len(got), len(want))
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Fatalf("case %+v differs\n js %v\n go %v", cases[i], got[i], want[i])
		}
	}
}
