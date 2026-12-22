# Architecture

    internal/catalog   franchise data (JSON, embedded) + loading and validation
    internal/plan      works out a route from what someone has seen
    internal/media     posters and streaming data from TMDB (optional)
    internal/web       pages, JSON API, caching; assets/ holds HTML, CSS and JS
    cmd/crono          the server

## Pages

- `/` has one sliding shelf per franchise: its cover, then every title in story order.
- `/mcu` is a franchise's road: the route, sideways, with a circle to tick at each stop.
- `/star-wars/clone-wars` is an episode guide, kept vertical because it's a long text list.
- `/title/loki-s1` has the summary, seasons and episodes. Clicking a cover anywhere
  opens the same content in a side panel (`?part` returns just that piece).

Episodes can be ticked there too. They use the same keys as the guides, so progress
matches everywhere.

## Decisions

**One request per page.** CSS and JS are inlined and there are no web fonts
or frameworks. Posters load lazily from TMDB's image server, only once on screen, and
streaming data arrives in a separate small request after the route is showing. Default pages are rendered and gzipped once a day, then
served from memory. A test fails if any page passes 32 KB gzipped.

**Progress lives in the browser** (`localStorage`), so there are no accounts and
no database. Share links carry the state in the URL instead,
so a link is a snapshot: it doesn't update as you watch more. Opening one never
changes your own progress unless you choose "Add to my progress". The cost is
that progress doesn't sync between devices; that would need accounts.

**The planner exists twice.** `plan.go` renders the first page, share links, the
API and the no-JavaScript version. `plan.js` makes ticking a box instant, with no
network trip. `TestJSParity` runs both on thousands of random cases.

## How a route is worked out

Each title can list two kinds of link:

- `needs`: the story doesn't follow without it
- `helps`: worth seeing first, but not required

Starting at the destination, the planner follows `needs` backwards and stops at
anything already seen. If you've seen Endgame, you aren't sent back to what led
up to it; those titles become optional. So be strict with `needs`: one loose
link can pull a dozen films back into someone's route.

| Depth       | Includes                                                       |
|-------------|----------------------------------------------------------------|
| Essentials  | everything reached through `needs`                             |
| Recommended | the same, plus the destination's own `helps` and their `needs` |
| Everything  | all titles released up to the destination                      |

### Orders

Story order is the order of the data file. A franchise can also list a `first` order
for newcomers, for stories where neither story nor release order is a good start (Fate,
Monogatari). If it does, that's the default. `tv: true` marks franchises led by a
series, where "seen up to" follows the story instead of film releases.

### Filler

`filler` lists episodes that aren't from the manga, numbered from the start of each show.
They don't count towards the time, seasons made only of filler drop out, and a title is
watched once its other episodes are. A switch on the page brings them back.

### Time budget

With a budget set, the destination always stays. The planner then adds whatever still
fits, closest to the destination first (its own `needs`, then theirs, then `helps`), so
the order inside `needs` and `helps` is a priority. A season only gets in along with the
unseen seasons before it. Everything else is marked `cut`.

## Episode guides

`internal/catalog/data/guides/` holds orders finer than whole titles. Each step names a
title (`t`) and a part (`k`): an episode, or a stretch of a film with timestamps in `at`.
Progress on a part is shared by every guide that lists it. When all parts of a title are
ticked it counts as seen, so a series must be listed in full by at least one guide (a
test checks this).

## Adding or editing titles

Edit or add a file in `internal/catalog/data/`. Titles are listed in story order,
grouped into eras. `{"ref": "logan"}` borrows a title from another franchise, so
ticking it counts in both.

- `date` is the US release. `min` is exact for films and an estimate for series.
- `note` says why to watch it, without spoilers. `recap` says what to remember from
  earlier titles; it may spoil those, never the title itself.
- `tmdb` is `movie/ID`, `tv/ID` or `tv/ID/SEASON`, from the address on themoviedb.org.
  `tv/46195/1,0:2-4` puts together season 1 and specials 2 to 4.
- Leave `min` out until a title has a confirmed length.
- `genre` groups the franchise in the library, and `art` names the title whose TMDB
  backdrop stands for it there.
- `rank` sets the position on the home page. `color` needs enough contrast for
  white text and for both themes; a test checks it.

The server refuses to start on unknown links, duplicates or bad dates, and tests
check that nothing needs a title released after it.

## Where the data comes from

Checked in December 2026. Film dates and lengths follow Wikipedia. Star Wars
order follows the StarWars.com viewing guide. MCU order mostly follows
marvelwatchorder.com, with years from Man of Many. The recommended Doomsday route
covers Disney's published watchlist. `needs`, `helps` and the notes are our own
editorial calls.

Clone Wars seasons 1–6 follow the order StarWars.com published in 2014. The Episode III
pause points come from fans (via Dork Side of the Force and CultureSlate) and haven't been
timed against the film. Arrowverse episodes come from TVmaze (CC BY-SA), sorted by US
air time. TMDB IDs come from Wikidata.
Anime dates and lengths come from TMDB, with films checked against Wikipedia; filler
lists come from animefillerlist.com. Dates for anime are Japanese releases. Streaming data covers whole shows, not seasons.

## JSON API

    GET /api/plan/mcu?goal=avengers-doomsday&depth=essential&seen=iron-man.thor

Pages take the same parameters: `goal`, `depth` (essential, recommended,
everything), `films=1`, `order=release`, `view=all`, `hours`, `seen` (IDs joined by dots)
and `upto` (every film released up to that title).

    GET /api/where?country=IN

returns, per title, `s` (streams on) and `r` (rent or buy).
