// Command crono serves the watch-order site from a single binary.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"crono/internal/catalog"
	"crono/internal/media"
	"crono/internal/web"
)

func main() {
	cat, err := catalog.Load()
	if err != nil {
		log.Fatal("catalog: ", err)
	}
	site, err := web.New(cat, time.Now)
	if err != nil {
		log.Fatal("web: ", err)
	}
	if site.URL, err = siteURL(); err != nil {
		log.Fatal(err)
	}
	if site.URL == "" {
		log.Print("web: SITE_URL isn't set, so link previews have no image and there's no sitemap")
	}
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
		if p := os.Getenv("PORT"); p != "" {
			addr = ":" + p
		}
	}
	srv := &http.Server{
		Addr: addr, Handler: site.Handler(),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 15 * time.Second, IdleTimeout: 2 * time.Minute,
		MaxHeaderBytes: 32 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go syncMedia(ctx, cat, site)
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(c)
	}()
	log.Printf("crono: %d franchises on %s", len(cat.Franchises), addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-done
}

// siteURL is the public address from SITE_URL, or the one Render provides.
func siteURL() (string, error) {
	raw := os.Getenv("SITE_URL")
	if raw == "" {
		raw = os.Getenv("RENDER_EXTERNAL_URL")
	}
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || strings.Trim(u.Path, "/") != "" {
		return "", fmt.Errorf("SITE_URL should look like https://example.com, not %q", raw)
	}
	return u.Scheme + "://" + u.Host, nil
}

// syncMedia keeps posters and streaming data fresh. It shows the copy saved by
// the last run first, then asks TMDB once a day if there's a key.
func syncMedia(ctx context.Context, cat *catalog.Catalog, site *web.Server) {
	path := os.Getenv("MEDIA_FILE")
	if dir, err := os.UserCacheDir(); path == "" && err == nil {
		path = filepath.Join(dir, "crono", "media.json")
	}
	lib := media.Library{}
	if path != "" {
		var err error
		if lib, err = media.Read(path); err != nil {
			log.Print("media: ignoring the saved copy: ", err)
		}
		site.SetMedia(lib)
	}
	client := &media.Client{Key: os.Getenv("TMDB_API_KEY"), HTTP: &http.Client{Timeout: 60 * time.Second}}
	if client.Key == "" {
		log.Print("media: TMDB_API_KEY isn't set, so posters and streaming data won't update")
		return
	}
	for {
		wait := 24 * time.Hour
		next, err := client.Fetch(ctx, cat, lib)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Print("media: ", err)
			wait = 30 * time.Minute
		}
		if len(next) > 0 {
			lib = next
			site.SetMedia(lib)
			log.Printf("media: updated %d titles", len(lib))
			if path != "" {
				if err := lib.Write(path); err != nil {
					log.Print("media: couldn't save: ", err)
				}
			}
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return
		}
	}
}
