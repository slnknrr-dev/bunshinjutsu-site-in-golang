# People, characters, studios and `key:"value"` search

How the site knows who directed, played and dubbed a setting, shows it on separate pages and searches by these links.

Русская версия: [PEOPLE_RU_RND.md](PEOPLE_RU_RND.md). Backlog: [BACKLOG.md](BACKLOG.md), epic 2, §8, §9.

## 1. Design

```mermaid
flowchart LR
    SEED["seed/people.json<br/>(from mockup/src/data2.ts)"] --> ST
    subgraph ST["store"]
      P["Person"]
      S["Studio"]
      C["Character<br/>original → Person"]
      D["Dub<br/>Studio × (Person → Character)"]
      CR["Credits<br/>role → Person, Studio"]
    end
    ST --> R["refs per request<br/>(visible settings only)"]
    R --> PG["/p · /c · /studio"]
    R --> TB["“Makers and voices” block"]
    R --> SR["/search, /api/suggest"]
```

| decision | why |
|---|---|
| Person, Studio, Character keyed by slug | the slug is both the page address and the link from other entities; no separate index is needed |
| a filmography is not stored | a single source of truth: roles are derived from Credits, Character.Original and Dub casts; editing one record shows everywhere at once |
| references are checked on write (`ErrBadRef`) | the journal cannot refer to a missing person or to another setting's character in a dub |
| reference data is assembled per request | a few hundred records; a cache and its invalidation on edits do not pay off (measurement §4) |
| drafts are hidden, access level is not | as in the catalogue: the access level closes only the video (backlog §2) |
| generated SVG portraits | as with posters: pages work without uploaded images |

## 2. Entities and pages

| entity | fields | page |
|---|---|---|
| Person | slug, name, original name, year, country, roles, biography | `/p/{slug}?role=` — roles as tabs, filmography by role, "Worked together", search links |
| Character | slug, name, setting, description, original performer | `/c/{slug}` — the original voice and the voices of all dubs |
| Studio | slug, name, kind `anim` / `live` / `dub`, year, country | `/studio/{slug}` — works, for a dub studio also its voices |
| Dub | setting, studio, `dub` / `voiceover`, cast "voice × character" | the "Dubs" table on the setting page |
| Credits | author, director, writer, composer, producer, studio | the "Makers" block on the setting page |

The original's role: seiyu for anime and cartoons, actor for everything else.

## 3. Search

`/search?q=…&type=all|titles|people|characters|studios`, for people also `&role=`.

| key | searches |
|---|---|
| `автор` `режиссёр` `сценарист` `композитор` `продюсер` | the setting's maker (name or original name); `режиссёр` also the setting's "Director" field |
| `актёр` / `сэйю` | a character's performer (live action / animation); `актёр` also the "Cast" field |
| `озвучка` | a dub studio or a voice in it |
| `студия` | a production or dub studio |
| `персонаж` | a character's name |
| `жанр` (word start), `год`, `страна`, `тип` | setting fields |

- A value is `key:word` or `key:"words with spaces"`; an empty value is dropped. An unknown key stays text.
- Keys combine (AND); text is searched in the title and the original title. Case and `ё/е` do not matter.
- A filter chip shows the value as typed and removes only its own key.
- Suggestions `/api/suggest`: titles, people, characters, studios; `hint` — keys by word start.

## 4. Checks and measurements (27.11.2026)

| what | how | result |
|---|---|---|
| reference data volume | `go test ./internal/seed` | 35 people, 8 studios, 144 characters, 85 dubs, makers of 48 settings |
| store | `go test ./internal/store` | references to missing entities are refused; data survives the journal and the snapshot |
| pages | `go test ./internal/web -run People` | all links of the setting block, 404 for an unknown slug, a draft hidden from a guest and visible to staff |
| search | `go test ./internal/web -run "Search\|Parse"` | every key finds the setting; a contradiction → "Nothing found"; a chip removes only its own key |
| whole project | `go test ./...`, `go vet ./...` | 29 tests, all pass; vet without findings |
| response time | 20 requests in a row, `dur` from the server log, Windows 11, Go 1.27.4 | search — median ~4.5 ms (3–15); `/p/…` ~4 ms; setting ~4.6 ms; suggestions ~1.1 ms |
| browser | 1024 px and 375 px | "Makers and voices" block, person, studio, character, search; no horizontal scroll at 375 px; the "＋ key" button puts the caret between the quotes |

Behaviour on thousands of settings — §5.

## 5. Large data (27.11.2026)

The `BenchmarkLarge` benchmark (`internal/web/large_test.go`) adds to the seed n settings, 2n people, n/10 studios, 4n characters, n dubs,
the makers of every setting and n/2 members with 20 finished episodes and 5 forum topics each. Guest requests go through `httptest`, the full response.
Windows 11, 12 threads, Go 1.27.4; `BUNSHIN_BIG=n go test ./internal/web -run '^$' -bench Large -benchtime 20x`.

```mermaid
flowchart LR
    W["a journal write"] --> G{"what changed"}
    G -->|"a setting, person, studio,<br/>character, dub, makers"| R["RefsGen.refs +1 →<br/>a full rebuild"]
    G -->|"a vote"| V["RefsGen.votes +1 →<br/>only the titles with ratings"]
    G -->|"a session, comment,<br/>watch, …"| N["the cache is left alone"]
    R & V --> C["refsCache:<br/>one for all guests and members"]
    C --> Q["search, suggestions, person,<br/>studio, catalogue, home"]
```

Response time, ms (mean of 20):

| page | 1000 before | 1000 after | 5000 before | 5000 after | 20 000 after |
|---|---|---|---|---|---|
| home | 13.2 | 6.5 | 48.6 | 16.2 | 60.3 |
| catalogue | 8.3 | 3.4 | 35.8 | 7.7 | 27.1 |
| text search | 21.0 | 2.2 | 86.6 | 7.0 | 46.9 |
| `режиссёр:"…"` search | 19.3 | 3.3 | 76.4 | 10.7 | 52.9 |
| suggestions | 37.6 | 3.5 | 188.6 | 16.9 | 96.6 |
| person | 14.6 | 1.9 | 58.9 | 7.0 | 38.5 |
| studio | 14.9 | 2.6 | 52.0 | 3.2 | 7.7 |
| setting | 13.9 | 1.6 | 58.6 | 2.5 | 1.7 |
| reference rebuild (after an edit) | — | 21.5 | — | 102–107 | 535–556 |
| rebuild after a vote | — | — | — | 7.5 | 38.5 |

| what it was | what was done |
|---|---|
| the reference set was assembled on every request (a copy of all settings, people, characters) | a cache until the next change of the references (`Store.RefsGen`); a member with drafts gets a copy of the settings map with their drafts, the shared cache is not changed |
| any event (a session, a comment, a watch position every 30 s) would reset the cache | two counters: references and votes; a vote rebuilds only the settings (the rating), the rest is taken from the previous cache |
| while one request rebuilds, the others would wait | they get the previous cache (a moment old), no queue builds up |
| `titleMatches` built a map of 14 closures for every setting | `switch` |
| `has` did `ToLower` + `ReplaceAll` on every comparison | names are folded once when the cache is built; for the rest — a rune comparison without allocations |
| matches were sorted on every request (20 000 characters in suggestions) | people, characters, studios are sorted in the cache; suggestions take the first 4 / 3 / 3 |
| the catalogue sorted copies of `Title` (hundreds of bytes) and compared `ruKey` with a new `Replacer` on every comparison | pointers are sorted, keys are computed once; only the page shown is copied |

Still linear: time grows with the base. On 20 000 settings suggestions take ~100 ms, the home page ~60 ms. A rebuild after a reference edit takes half a second, but requests do not wait for it.
The achievement check after every POST of a signed-in member (`Store.Stats`) walks all reviews, edits, posts, watches: 0.3 ms (1000), 2.5 ms (5000), ~30 ms (20 000: 200 000 watches, 50 000 posts).

Checks: `TestRefsCacheFollowsChanges` (a new person is visible at once; a draft — only to its author, and does not leak into the shared cache; a vote changes the rating in the cache, people are not rebuilt), `TestRefsGen` (a session, a comment, a watch, the site settings do not move the counters), `TestHasFold`; cache mutations — 6 of 6 caught; 90 tests, all pass.
