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

Not verified: behaviour on thousands of settings (BACKLOG "Not verified" №4).
