// Package media fetches posters and streaming availability from TMDB.
//
// It's optional. Without a key the site works as before, with plain tiles where
// posters would be.
package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"crono/internal/catalog"
)

// Offers says where a title can be watched in one country.
type Offers struct {
	Stream []string `json:"s,omitempty"` // included with a subscription, or free
	Rent   []string `json:"r,omitempty"` // to rent or buy
}

// Episode is one episode of a series.
type Episode struct {
	Season   int    `json:"s"`
	Number   int    `json:"n"`
	Name     string `json:"t,omitempty"`
	Overview string `json:"o,omitempty"`
	Still    string `json:"i,omitempty"` // path on TMDB's image server
	Minutes  int    `json:"m,omitempty"`
}

type Info struct {
	Backdrop string            `json:"backdrop,omitempty"` // wide art without a title, on TMDB\'s image server
	Overview string            `json:"overview,omitempty"`
	Episodes []Episode         `json:"episodes,omitempty"`
	Poster   string            `json:"poster,omitempty"` // path on TMDB's image server
	Watch    map[string]Offers `json:"watch,omitempty"`  // by country code
}

// Library maps title IDs to what is known about them.
type Library map[string]Info

// Countries lists every country with data, in alphabetical order of code.
func (l Library) Countries() []string {
	set := map[string]bool{}
	for _, i := range l {
		for c := range i.Watch {
			set[c] = true
		}
	}
	out := make([]string, 0, len(set))
	for c := range set {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

type Client struct {
	Key  string // v3 API key or v4 read access token
	Base string // defaults to TMDB; replaced in tests
	HTTP *http.Client
}

var errKey = errors.New("TMDB rejected the key")

type response struct {
	Backdrop string `json:"backdrop_path"`
	Overview string `json:"overview"`
	Poster   string `json:"poster_path"`
	Seasons  []struct {
		Number int    `json:"season_number"`
		Poster string `json:"poster_path"`
	} `json:"seasons"`
	Watch struct {
		Results map[string]struct {
			Flatrate []provider
			Free     []provider
			Ads      []provider
			Rent     []provider
			Buy      []provider
		} `json:"results"`
	} `json:"watch/providers"`
	details map[int]season // by season number
}

type season struct {
	Overview string `json:"overview"`
	Episodes []struct {
		Number   int    `json:"episode_number"`
		Name     string `json:"name"`
		Overview string `json:"overview"`
		Still    string `json:"still_path"`
		Runtime  int    `json:"runtime"`
	} `json:"episodes"`
}

// batch is how many seasons to ask for per request. TMDB leaves out the ones that
// don't exist, and allows 20 extras.
const batch = 15

type provider struct {
	Name string `json:"provider_name"`
}

// Fetch looks up every title in the catalog. Titles that fail keep what prev
// says about them, and the error reports how many failed. If TMDB can't be used at
// all, it says so right away and returns no library.
func (c *Client) Fetch(ctx context.Context, cat *catalog.Catalog, prev Library) (Library, error) {
	if _, err := c.get(ctx, "configuration"); err != nil {
		return nil, fmt.Errorf("can't use TMDB (some networks block it): %w", err)
	}
	byPath := map[string][]catalog.Title{} // seasons of one show share a request
	for _, f := range cat.Franchises {
		for _, t := range f.Titles {
			if t.TMDB != "" && !t.Guest {
				path, _ := t.Source()
				byPath[path] = append(byPath[path], t)
			}
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		failed   int
		firstErr error
		out      = Library{}
		slots    = make(chan struct{}, 8)
	)
	for path, titles := range byPath {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			r, err := c.get(ctx, path)
			<-slots
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failed++
				if firstErr == nil || errors.Is(err, errKey) {
					firstErr = err
				}
				if errors.Is(err, errKey) {
					cancel() // the rest would fail the same way
				}
			}
			for _, t := range titles {
				if err != nil {
					if old, ok := prev[t.ID]; ok {
						out[t.ID] = old
					}
					continue
				}
				out[t.ID] = r.info(t)
			}
		}()
	}
	wg.Wait()
	if failed > 0 {
		return out, fmt.Errorf("%d of %d lookups failed: %w", failed, len(byPath), firstErr)
	}
	return out, nil
}

func (r *response) info(t catalog.Title) Info {
	i := Info{Backdrop: r.Backdrop, Overview: r.Overview, Poster: r.Poster, Watch: map[string]Offers{}}
	_, pieces := t.Source()
	main := 0 // the regular season this title is about, if it's a single one
	for _, p := range pieces {
		if p.Season > 0 && p.To == 0 && main == 0 {
			main = p.Season
		}
	}
	for _, s := range r.Seasons {
		if s.Number == main && main > 0 && s.Poster != "" {
			i.Poster = s.Poster
		}
	}
	if o := r.details[main].Overview; main > 0 && o != "" {
		i.Overview = o
	}
	if pieces == nil {
		for _, s := range r.Seasons {
			if s.Number > 0 {
				pieces = append(pieces, catalog.Piece{Season: s.Number})
			}
		}
	}
	for _, p := range pieces {
		for _, e := range r.details[p.Season].Episodes {
			if p.To == 0 || e.Number >= p.From && e.Number <= p.To {
				i.Episodes = append(i.Episodes, Episode{p.Season, e.Number, e.Name, e.Overview, e.Still, e.Runtime})
			}
		}
	}
	// Specials share one poster and summary, so use the episode's own.
	if main == 0 && len(i.Episodes) > 0 && i.Episodes[0].Season == 0 {
		i.Overview = i.Episodes[0].Overview
		if s := i.Episodes[0].Still; s != "" {
			i.Poster = s
		}
	}
	for code, w := range r.Watch.Results {
		o := Offers{Stream: names(w.Flatrate, w.Free, w.Ads), Rent: names(w.Rent, w.Buy)}
		if len(code) == 2 && len(o.Stream)+len(o.Rent) > 0 {
			i.Watch[code] = o
		}
	}
	return i
}

// names merges provider lists. Price tiers of one service count as that service.
func names(lists ...[]provider) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range lists {
		for _, p := range l {
			n := strings.TrimSpace(p.Name)
			for _, tier := range []string{" Standard with Ads", " basic with Ads", " with Ads", " Kids"} {
				n = strings.TrimSuffix(n, tier)
			}
			if n != "" && !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	// Channels sold inside another app are a detour if the service itself has it.
	sort.SliceStable(out, func(a, b int) bool {
		return !strings.HasSuffix(out[a], " Channel") && strings.HasSuffix(out[b], " Channel")
	})
	return out
}

// get fetches a title along with its streaming offers and, for a show, all seasons.
func (c *Client) get(ctx context.Context, path string) (*response, error) {
	extra := []string{"watch/providers"}
	tv := strings.HasPrefix(path, "tv/")
	if tv {
		for n := 0; n < batch; n++ {
			extra = append(extra, fmt.Sprintf("season/%d", n))
		}
	}
	r, err := c.fetch(ctx, path, extra)
	if err != nil || !tv {
		return r, err
	}
	var rest []string
	for _, s := range r.Seasons {
		if s.Number >= batch {
			rest = append(rest, fmt.Sprintf("season/%d", s.Number))
		}
	}
	for len(rest) > 0 {
		n := min(batch, len(rest))
		more, err := c.fetch(ctx, path, rest[:n])
		if err != nil {
			return nil, err
		}
		for k, v := range more.details {
			r.details[k] = v
		}
		rest = rest[n:]
	}
	return r, nil
}

func (c *Client) fetch(ctx context.Context, path string, extra []string) (*response, error) {
	base := c.Base
	if base == "" {
		base = "https://api.themoviedb.org/3/"
	}
	q := url.Values{"append_to_response": {strings.Join(extra, ",")}}
	token := strings.Contains(c.Key, ".")
	if !token {
		q.Set("api_key", c.Key)
	}
	for try := 0; ; try++ {
		req, err := http.NewRequestWithContext(ctx, "GET", base+path+"?"+q.Encode(), nil)
		if err != nil {
			return nil, errors.New("bad TMDB address")
		}
		if token {
			req.Header.Set("Authorization", "Bearer "+c.Key)
		}
		res, err := c.HTTP.Do(req)
		if err != nil {
			var u *url.Error // its message includes the address, and so the key
			if errors.As(err, &u) {
				err = u.Err
			}
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
		res.Body.Close()
		switch {
		case res.StatusCode == http.StatusUnauthorized:
			return nil, errKey
		case res.StatusCode == http.StatusTooManyRequests && try < 3:
			wait, _ := strconv.Atoi(res.Header.Get("Retry-After"))
			select {
			case <-time.After(time.Duration(min(max(wait, 1), 10)) * time.Second):
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		case res.StatusCode != http.StatusOK:
			return nil, fmt.Errorf("%s: status %d", path, res.StatusCode)
		case err != nil:
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		r := &response{}
		if err := json.Unmarshal(body, r); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if strings.HasPrefix(path, "tv/") {
			raw := map[string]json.RawMessage{}
			json.Unmarshal(body, &raw) // parsed once already
			r.details = map[int]season{}
			for _, x := range extra {
				var s season
				n, err := strconv.Atoi(strings.TrimPrefix(x, "season/"))
				if b, ok := raw[x]; ok && err == nil && json.Unmarshal(b, &s) == nil {
					r.details[n] = s
				}
			}
		}
		return r, nil
	}
}

// Read loads a library saved by Write. A missing file is an empty library.
func Read(path string) (Library, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Library{}, nil
	}
	if err != nil {
		return Library{}, err
	}
	l := Library{}
	if err := json.Unmarshal(b, &l); err != nil {
		return Library{}, fmt.Errorf("%s: %w", path, err)
	}
	return l, nil
}

// Write saves the library so posters are there right after a restart.
func (l Library) Write(path string) error {
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
