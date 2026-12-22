package media

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"crono/internal/catalog"
)

func setup(t *testing.T, h http.HandlerFunc) (*Client, *catalog.Catalog) {
	t.Helper()
	cat, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return &Client{Key: "secretkey", Base: s.URL + "/", HTTP: s.Client()}, cat
}

func TestFetch(t *testing.T) {
	c, cat := setup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api_key") != "secretkey" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/movie/299534":
			w.Write([]byte(`{"poster_path":"/end.jpg","watch/providers":{"results":{"IN":{"flatrate":[{"provider_name":"JioHotstar"}],"rent":[{"provider_name":"Apple TV"}],"buy":[{"provider_name":"Apple TV"}]},"US":{"flatrate":[{"provider_name":"Netflix"}],"ads":[{"provider_name":"Netflix Standard with Ads"}]}}}}`))
		case "/tv/84958":
			w.Write([]byte(`{"poster_path":"/loki.jpg","seasons":[{"season_number":2,"poster_path":"/loki2.jpg"}],"overview":"Show","season/1":{"overview":"","episodes":[{"episode_number":1,"name":"Glorious Purpose","overview":"Loki is arrested.","runtime":51}]},"season/2":{"overview":"Second","episodes":[{"episode_number":1,"name":"Ouroboros"},{"episode_number":2,"name":"Breaking Brad"}]}}`))
		case "/movie/1726":
			w.WriteHeader(500)
		default:
			w.Write([]byte(`{"poster_path":null}`))
		}
	})
	l, err := c.Fetch(context.Background(), cat, Library{"iron-man": {Poster: "/old.jpg"}})
	if err == nil || !strings.HasPrefix(err.Error(), "1 of ") {
		t.Errorf("want one failure, got %v", err)
	}
	if got := l["avengers-endgame"]; got.Poster != "/end.jpg" ||
		!reflect.DeepEqual(got.Watch["IN"], Offers{Stream: []string{"JioHotstar"}, Rent: []string{"Apple TV"}}) ||
		!reflect.DeepEqual(got.Watch["US"], Offers{Stream: []string{"Netflix"}}) {
		t.Errorf("endgame: %+v", got)
	}
	for id, want := range map[string]string{"loki-s1": "/loki.jpg", "loki-s2": "/loki2.jpg", "iron-man": "/old.jpg", "thor": ""} {
		if l[id].Poster != want {
			t.Errorf("%s: got %q, want %q", id, l[id].Poster, want)
		}
	}
	if a, b := l["loki-s1"], l["loki-s2"]; a.Overview != "Show" || b.Overview != "Second" || len(a.Episodes) != 1 || len(b.Episodes) != 2 ||
		a.Episodes[0] != (Episode{1, 1, "Glorious Purpose", "Loki is arrested.", "", 51}) {
		t.Errorf("loki: %+v %+v", a, b)
	}
	p := filepath.Join(t.TempDir(), "a", "media.json")
	if err := l.Write(p); err != nil {
		t.Fatal(err)
	}
	if back, err := Read(p); err != nil || back["loki-s2"].Poster != "/loki2.jpg" {
		t.Errorf("round trip: %v", err)
	}
}

func TestErrorsNeverShowTheKey(t *testing.T) {
	c, cat := setup(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) })
	_, err := c.Fetch(context.Background(), cat, nil)
	if err == nil || !strings.Contains(err.Error(), "rejected the key") || strings.Contains(err.Error(), "secretkey") {
		t.Errorf("bad key: %v", err)
	}
	c.Base = "http://127.0.0.1:1/"
	l, err := c.Fetch(context.Background(), cat, nil)
	if err == nil || l != nil || strings.Contains(err.Error(), "secretkey") {
		t.Errorf("no connection: %v", err)
	}
}
