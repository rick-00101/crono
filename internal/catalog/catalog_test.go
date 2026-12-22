package catalog

import (
	"math"
	"strconv"
	"testing"
	"testing/fstest"
)

func TestDataIsConsistent(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range c.Franchises {
		if f.Genre == "" || f.Art == "" {
			t.Errorf("%s: missing genre or art", f.ID)
		}
		for _, x := range f.Titles {
			if x.Kind != "film" && x.Kind != "special" && x.Eps == 0 && x.Minutes > 0 {
				t.Errorf("%s: series has a length but no episode count", x.ID)
			}
			for _, id := range x.Needs {
				// Also rules out cycles.
				// The Last came out while the arc it follows was still airing.
				if p := f.Titles[f.Index[id]]; p.Date >= x.Date && x.ID != "the-last-naruto-the-movie" {
					t.Errorf("%s needs %s, which came out later", x.ID, id)
				}
			}
			for _, id := range x.Helps {
				if id == x.ID {
					t.Errorf("%s helps itself", id)
				}
			}
		}
	}
}

// A title is ticked off once all its parts are, so a series' parts must be complete.
func TestGuidesCoverWholeSeries(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, f := range c.Franchises {
		for id, parts := range f.Parts() {
			n++
			if x := f.Titles[f.Index[id]]; x.Kind == "series" && len(parts) != x.Eps {
				t.Errorf("%s: guides list %d episodes, title says %d", id, len(parts), x.Eps)
			}
		}
	}
	if n == 0 {
		t.Error("no guides loaded")
	}
}

// Line colors carry white text and show up on the dark panel.
func TestLineColorContrast(t *testing.T) {
	c, _ := Load()
	for _, f := range c.Franchises {
		for _, p := range []struct {
			bg  string
			min float64
		}{{"#ffffff", 4.5}, {"#121419", 3}} {
			if r := contrast(f.Color, p.bg); r < p.min {
				t.Errorf("%s %s on %s: contrast %.2f, want %.1f", f.ID, f.Color, p.bg, r, p.min)
			}
		}
	}
}

func contrast(a, b string) float64 {
	lum := func(s string) float64 {
		var l float64
		for i, w := range []float64{.2126, .7152, .0722} {
			n, _ := strconv.ParseUint(s[1+2*i:3+2*i], 16, 8)
			v := float64(n) / 255
			if v <= .04045 {
				v /= 12.92
			} else {
				v = math.Pow((v+.055)/1.055, 2.4)
			}
			l += w * v
		}
		return l
	}
	x, y := lum(a), lum(b)
	return (math.Max(x, y) + .05) / (math.Min(x, y) + .05)
}

func TestLoadRejectsBadData(t *testing.T) {
	wrap := func(titles string) string {
		return `{"id":"a","name":"A","color":"#112233","eras":[{"name":"E","titles":[` + titles + `]}]}`
	}
	for name, body := range map[string]string{
		"unknown prerequisite": wrap(`{"id":"x","title":"X","date":"2020-01-01","needs":["nope"]}`),
		"duplicate":            wrap(`{"id":"x","title":"X","date":"2020-01-01"},{"id":"x","title":"X","date":"2020-01-01"}`),
		"bad date":             wrap(`{"id":"x","title":"X","date":"2020-13-01"}`),
		"bad kind":             wrap(`{"id":"x","title":"X","date":"2020-01-01","kind":"play"}`),
		"unknown field":        wrap(`{"id":"x","title":"X","date":"2020-01-01","need":[]}`),
		"unknown ref":          wrap(`{"ref":"nope"}`),
	} {
		if _, err := load(fstest.MapFS{"data/a.json": {Data: []byte(body)}}); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestFillerAndFirstWatch(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	get := func(f, id string) Title { x := c.ByID[f]; return x.Titles[x.Index[id]] }
	// Naruto has 220 episodes. Filler 26 is in season 1; 143-219 fill nearly all of season 4.
	if x := get("naruto", "naruto-s1"); x.Filler() != 1 || !x.IsFiller(25) || x.IsFiller(24) {
		t.Errorf("naruto-s1: %d filler", x.Filler())
	}
	if x := get("naruto", "naruto-s4"); x.Canon != 1 || x.IsFiller(61) {
		t.Errorf("naruto-s4: %d canon", x.Canon)
	}
	if x := get("naruto", "naruto-shippuden-s7"); x.Canon != 0 {
		t.Errorf("naruto-shippuden-s7 is all filler, got %d canon", x.Canon)
	}
	if x := get("fate", "fate-stay-night-ubw-s1"); x.First != 0 {
		t.Errorf("Unlimited Blade Works should come first, got %d", x.First)
	}
	if a, b := get("monogatari", "kizumonogatari-1"), get("monogatari", "bakemonogatari"); a.First < b.First {
		t.Error("Bakemonogatari comes before Kizumonogatari on a first watch")
	}
	if _, p := get("monogatari", "bakemonogatari").Source(); len(p) != 2 || p[1] != (Piece{0, 2, 4}) {
		t.Errorf("bakemonogatari pieces: %v", p)
	}
}
