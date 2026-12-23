# Crono

Watch orders for film franchises. Tick off what you've seen, pick the film you're
catching up for, and get a route of what's left.

    go run ./cmd/crono          # http://localhost:8080
    go test ./...               # needs node for the JS parity test, else it's skipped
    go build -o bin/crono ./cmd/crono

## Posters and streaming data

These need a free TMDB key. Create one at <https://www.themoviedb.org/settings/api>
(either the API key or the read access token works), then:

    TMDB_API_KEY=your-key go run ./cmd/crono

Some Indian networks, Jio included, block TMDB's website and API. If the log says
`can't use TMDB`, switch the machine's DNS to 1.1.1.1 or 8.8.8.8, or run the server
somewhere else. Only the server needs that access: visitors load posters from a
separate image address, which isn't blocked on the Jio line we tried.

Posters appear a few seconds after the first start. The data refreshes daily and is
saved to `MEDIA_FILE` (by default `crono/media.json` in your user cache folder), so
later starts have it right away. In Docker, set `MEDIA_FILE` to a path on a volume.
Without a key, titles get a plain tile and the streaming section is hidden.

TMDB is free for non-commercial use only. If the site makes money, including from
ads, you need a written agreement with them. Their rules also ask for credit
with their logo, which is in the footer.

## Settings

Set `SITE_URL` to the public address, like `https://example.com`. Link previews on X,
Reddit and the like need it for their image, and `/sitemap.xml` only exists with it. On
Render it's picked up automatically; set it anyway if you use your own domain.

Set `PORT` or `ADDR` to change where it listens. The binary contains everything
else: no database and no dependencies outside Go's standard library.

See [ARCHITECTURE.md](ARCHITECTURE.md) for how it works and how to add a franchise.
