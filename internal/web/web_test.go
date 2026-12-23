package web

import (
	"compress/gzip"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"crono/internal/catalog"
	"crono/internal/media"
)

func server(t *testing.T, now *time.Time) http.Handler {
	t.Helper()
	c, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(c, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	return s.Handler()
}

func get(h http.Handler, path string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", path, nil)
	for i := 0; i < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

var dec22 = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

func TestPages(t *testing.T) {
	h := server(t, &dec22)
	c, _ := catalog.Load()
	paths := []string{"/"}
	for _, f := range c.Franchises {
		for _, g := range f.Guides {
			paths = append(paths, "/"+f.ID+"/"+g.ID)
		}
		paths = append(paths, "/"+f.ID, "/"+f.ID+"?view=all&order=release&depth=everything")
	}
	for _, p := range paths {
		w := get(h, p, "Accept-Encoding", "gzip")
		if w.Code != 200 {
			t.Errorf("%s: %d", p, w.Code)
		}
		if n := w.Body.Len(); n > 32<<10 {
			t.Errorf("%s: %d bytes gzipped, budget is 32 KB", p, n)
		}
		z, err := gzip.NewReader(w.Body)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		b, _ := io.ReadAll(z)
		if !strings.HasSuffix(string(b), "</html>\n") || strings.Contains(string(b), "ZgotmplZ") {
			t.Errorf("%s: truncated or badly escaped", p)
		}
	}
	for p, code := range map[string]int{"/nope": 404, "/a/b": 404, "/star-wars/nope": 404, "/title/nope": 404, "/api/plan/nope": 404, "/healthz": 200, "/favicon.svg": 200} {
		if w := get(h, p); w.Code != code {
			t.Errorf("%s: got %d, want %d", p, w.Code, code)
		}
	}
}

func TestMedia(t *testing.T) {
	c, _ := catalog.Load()
	s, err := New(c, func() time.Time { return dec22 })
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	const img = "https://image.tmdb.org/t/p/w185/end.jpg"
	if b := get(h, "/mcu").Body.String(); strings.Contains(b, "<img") || strings.Contains(b, "JustWatch") {
		t.Error("page shows posters or credits without data")
	}
	s.SetMedia(media.Library{"avengers-endgame": {Poster: "/end.jpg", Watch: map[string]media.Offers{"IN": {Stream: []string{"JioHotstar"}}}}})
	b := get(h, "/mcu").Body.String()
	if !strings.Contains(b, img) || !strings.Contains(b, "JustWatch") || !strings.Contains(b, "<option value=\"IN\">IN</option>") {
		t.Error("cached page wasn't replaced after new data arrived")
	}
	if b := get(h, "/api/where?country=IN").Body.String(); !strings.Contains(b, "JioHotstar") {
		t.Errorf("IN: %s", b)
	}
	if b := get(h, "/api/where?country=US").Body.String(); strings.TrimSpace(b) != "{}" {
		t.Errorf("US: %s", b)
	}
}

func TestTitle(t *testing.T) {
	c, _ := catalog.Load()
	s, err := New(c, func() time.Time { return dec22 })
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	for _, f := range c.Franchises {
		for _, x := range f.Titles {
			if w := get(h, "/title/"+x.ID); w.Code != 200 || !strings.HasSuffix(w.Body.String(), "</html>\n") {
				t.Errorf("%s: %d", x.ID, w.Code)
			}
		}
	}
	s.SetMedia(media.Library{
		"loki-s1":        {Overview: "A <b>variant</b>.", Episodes: []media.Episode{{Season: 1, Number: 1, Name: "Glorious Purpose", Overview: "Loki is arrested."}}, Watch: map[string]media.Offers{"IN": {Stream: []string{"JioHotstar"}}}},
		"the-clone-wars": {Episodes: []media.Episode{{Season: 2, Number: 16, Name: "Cat and Mouse"}, {Season: 9, Number: 1, Name: "Unknown to the guide"}}},
	})
	b := get(h, "/title/loki-s1?part&country=IN").Body.String()
	for _, want := range []string{"A &lt;b&gt;variant", "Glorious Purpose", "Loki is arrested.", `value="e1"`, "Streams on JioHotstar", "/title/avengers-endgame", "/title/loki-s2"} {
		if !strings.Contains(b, want) {
			t.Errorf("loki: missing %q", want)
		}
	}
	if strings.Contains(b, "<html") {
		t.Error("the part is a whole page")
	}
	if b := get(h, "/title/loki-s1?part&country=<x>").Body.String(); strings.Contains(b, "Where to watch") {
		t.Error("unknown country accepted")
	}
	b = get(h, "/title/the-clone-wars?part").Body.String()
	if !strings.Contains(b, `value="s2e16"`) || strings.Contains(b, `value="s9e1"`) {
		t.Error("episode keys should match the guide's")
	}
}

func TestTitleHidesPlotAndTrimsNames(t *testing.T) {
	c, _ := catalog.Load()
	s, err := New(c, func() time.Time { return dec22 })
	if err != nil {
		t.Fatal(err)
	}
	s.SetMedia(media.Library{"one-piece-s4": {Overview: strings.Repeat("plot ", 100)}, "naruto-s1": {Overview: "Short.", Episodes: []media.Episode{{Season: 1, Number: 1, Name: "Enter"}}}})
	h := s.Handler()
	b := get(h, "/title/one-piece-s4?part").Body.String()
	if !strings.Contains(b, "with spoilers") || !strings.Contains(b, ">Drum Island</a>") {
		t.Error("one piece: plot in the open, or long sibling names")
	}
	b = get(h, "/title/naruto-s1?part").Body.String()
	if strings.Contains(b, "with spoilers") || !strings.Contains(b, ">Season 2</a>") {
		t.Error("naruto: short summary hidden, or long sibling names")
	}
}

func TestETag(t *testing.T) {
	h := server(t, &dec22)
	tag := get(h, "/mcu").Header().Get("ETag")
	if w := get(h, "/mcu", "If-None-Match", tag); tag == "" || w.Code != 304 || w.Body.Len() != 0 {
		t.Errorf("tag %q: got %d with %d bytes", tag, w.Code, w.Body.Len())
	}
}

func TestCacheFollowsTheDate(t *testing.T) {
	now := dec22
	h := server(t, &now)
	const soon = "Out 9 Jul 2027"
	if !strings.Contains(get(h, "/dcu").Body.String(), soon) {
		t.Error("Man of Tomorrow should be upcoming")
	}
	now = time.Date(2027, 7, 9, 1, 0, 0, 0, time.UTC)
	if strings.Contains(get(h, "/dcu").Body.String(), soon) {
		t.Error("Man of Tomorrow should be out")
	}
}

func TestQueryIsUntrusted(t *testing.T) {
	h := server(t, &dec22)
	b := get(h, `/mcu?goal=%3Cscript%3Ealert(1)&seen=%22%3E%3Cimg%3E&depth=x&upto=zzz`).Body.String()
	if strings.Contains(b, "alert(1)") || strings.Contains(b, `"><img>`) {
		t.Error("query value reached the page")
	}
}

func TestAPI(t *testing.T) {
	h := server(t, &dec22)
	var r struct {
		Goal   string
		Todo   int
		Titles []struct{ ID, State string }
	}
	w := get(h, "/api/plan/mcu?upto=avengers-endgame&seen=loki-s1.loki-s2")
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	todo := map[string]bool{}
	for _, x := range r.Titles {
		if x.State == "todo" {
			todo[x.ID] = true
		}
	}
	if r.Goal != "avengers-doomsday" || r.Todo != len(todo) || todo["loki-s1"] || !todo["thunderbolts"] {
		t.Errorf("unexpected plan: %+v", r)
	}
	if last := r.Titles[len(r.Titles)-1]; last.ID != "avengers-doomsday" {
		t.Errorf("route ends at %s", last.ID)
	}
}

func TestSharing(t *testing.T) {
	c, _ := catalog.Load()
	s, err := New(c, func() time.Time { return dec22 })
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	if b := get(h, "/mcu").Body.String(); !strings.Contains(b, `property="og:title"`) || strings.Contains(b, "og:image") || strings.Contains(b, "canonical") {
		t.Error("without an address, previews should have text but no absolute links")
	}
	if w := get(h, "/sitemap.xml"); w.Code != 404 {
		t.Errorf("sitemap without an address: %d", w.Code)
	}
	if b := get(h, "/robots.txt").Body.String(); strings.Contains(b, "Sitemap") {
		t.Error("robots.txt points to a sitemap that isn't there")
	}

	s, _ = New(c, func() time.Time { return dec22 })
	s.URL = "https://example.com"
	h = s.Handler()
	for p, wants := range map[string][]string{
		"/":    {`<link rel="canonical" href="https://example.com/">`, `content="https://example.com/og.png"`, "summary_large_image"},
		"/mcu": {`<link rel="canonical" href="https://example.com/mcu">`, `og:title" content="Marvel Cinematic Universe watch order · Crono"`},
		"/mcu?upto=avengers-endgame&goal=avengers-doomsday": {`<link rel="canonical" href="https://example.com/mcu">`, `og:title" content="What to watch before Avengers: Doomsday"`},
		"/star-wars/clone-wars":                             {`href="https://example.com/star-wars/clone-wars"`},
		"/title/loki-s1":                                    {`href="https://example.com/title/loki-s1"`, "<title>Loki, season 1 · Crono</title>"},
		"/robots.txt":                                       {"Sitemap: https://example.com/sitemap.xml"},
	} {
		b := get(h, p).Body.String()
		for _, want := range wants {
			if !strings.Contains(b, want) {
				t.Errorf("%s: missing %s", p, want)
			}
		}
	}
	for _, p := range []string{"/", "/mcu", "/star-wars/clone-wars", "/title/loki-s1"} {
		b := get(h, p).Body.String()
		if !strings.Contains(b, `href="https://x.com/cashMoneyRs1ck"`) || !strings.Contains(b, `twitter:site" content="@cashMoneyRs1ck"`) {
			t.Errorf("%s: missing the X account", p)
		}
	}
	if b := get(h, "/nope").Body.String(); strings.Contains(b, "og:") || strings.Contains(b, "canonical") {
		t.Error("the 404 page shouldn't have a preview")
	}
	if w := get(h, "/og.png"); w.Header().Get("Content-Type") != "image/png" || http.DetectContentType(w.Body.Bytes()) != "image/png" {
		t.Error("og.png isn't a PNG")
	}

	var m struct {
		URL []struct {
			Loc string `xml:"loc"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal(get(h, "/sitemap.xml").Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if len(m.URL) < 100 {
		t.Errorf("sitemap has only %d pages", len(m.URL))
	}
	seen := map[string]bool{}
	for _, u := range m.URL {
		p, ok := strings.CutPrefix(u.Loc, s.URL)
		if w := get(h, p); !ok || seen[p] || w.Code != 200 {
			t.Errorf("sitemap: %s is repeated or broken (%d)", u.Loc, w.Code)
		}
		seen[p] = true
	}
}
