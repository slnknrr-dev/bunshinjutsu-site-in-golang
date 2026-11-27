# Posts, quotes and the studio landing

How people and studio pages get posts (thoughts, techniques, references), people get quotes with a moment from a film,
and a studio gets a landing that scrolls through its eras and key works. Design comes from the mockup (`../mockup/src/pages/persona.ts`, `studio.ts`).

Русская версия: [PERSONA_RU_RND.md](PERSONA_RU_RND.md). Backlog: [BACKLOG.md](BACKLOG.md), epic 10, §8, §13, §15.

## 1. Scope

| in the epic | outside the epic | why |
|---|---|---|
| posts on people and studio pages: five kinds (thought, technique, reference, search query, text), a link to a setting / person / studio / character, an illustration — the frame of a moment | members' own pages (`/u/{name}/page`), `[img][txt]` blocks with an edit mode | a member's own showcase is a separate topic; blocks need a layout editor |
| a person's quotes: text, setting, season / episode, time; the frame of the moment | "📸 Capture the moment" from the player | there is no player with events yet (epic VIDEO): the moment is entered as "season, episode, mm:ss" |
| "♥" on a post, premoderation, hiding by staff; posts and quotes in the feed of `p:` / `s:` followers | replies to posts, reposts, `/embed/…` widgets | comments and the forum already have replies; widgets are a separate topic |
| the studio landing: "by eras" and "by key work" versions, screens with a frame and a description | uploading photos and role backgrounds | there is no image upload (epic VIDEO, the `upload` right) |

## 2. Who writes

```mermaid
flowchart LR
    W["member: contribute ≥ 1"] --> P{"contribute = 2<br/>or staff?"}
    P -->|"yes"| PUB["published"]
    P -->|"no"| Q["premoderation<br/>(Premoderation)"]
    Q -->|"approved"| PUB
    Q -->|"rejected"| R["rejected:<br/>notification to the author"]
    PUB -->|"staff"| H["hidden"]
    PUB --> F["followers' feed<br/>p: / s:"]
```

| decision | why |
|---|---|
| posts and quotes are written by members with `contribute` ≥ 1; with `contribute` < 2 they go through premoderation | people and studios have no accounts of their own: the community keeps their pages, as with reference data (§13, the "Open" preset) |
| the post's author is shown ("added by …"), the post is signed by the person or studio | that is how the mockup shows a quote: "added by …"; the reader knows who wrote it |
| a moderation decision is a notification to the author (§15) | as with reviews and edits |
| "♥" is a set of members, like "Helpful" on reviews (§14) | no inflation, one's own cannot be marked |

## 3. Post

| field | what | check |
|---|---|---|
| `Owner` | `p:<slug>` or `s:<slug>` | the record exists |
| `Kind` | `thought` / `technique` / `ref` / `query` / `text` | one of five |
| `Text` | up to 3000 characters, no markup | required |
| `Ref` | `title:<id>`, `person:<slug>`, `studio:<slug>`, `character:<slug>` — for "Reference" | the link exists and is visible to the author |
| `Query` | a `key:"value"` search string (§9) — for "Search query" | up to 200 characters; on the page — a link to `/search?q=` |
| `Illus` | a frame: setting, season, episode, second | the setting exists and is visible; the episode has aired |

The frame is the same picture as on episode pages: `/poster/<slug>.svg?wide=1&f=<number>`, the number derived from the moment's second. Real frames come with video (epic VIDEO):
then only the picture's address changes, the moment's data is already in the record.

## 4. Quote

`Quote{ID, Person, UserID, Text, TitleID, S, E, T, Status, Created, ModBy}`: text up to 500 characters, the setting is required, the moment is optional.
The caption is "Setting, season N episode M · mm:ss"; the link leads to the episode (or to the setting). A quote is unavailable if the viewer cannot see its setting.

## 5. Studio landing

```mermaid
flowchart TB
    W["studio's works<br/>(makers §8, dubs)"] --> Y["by release year"]
    Y --> E["eras: three equal parts<br/>Early years / Coming of age / Maturity"]
    W --> K["key works:<br/>the two best rated on the site"]
    E & K --> V["version ?v=… → screens:<br/>frame, year, title, setting description, moments"]
```

| decision | why |
|---|---|
| versions are built from data on request, nothing is stored | eras and key works derive from the works and the rating (§14); hand-written landing texts are outside the epic |
| a screen's text is the setting's description, the moments are the premiere year, the rating, the number of episodes | the mockup has placeholder texts; the site has real data |
| screens are plain scrolling with `scroll-snap`, no scripts | CSP without inline scripts; the mockup relies on CSS the same way |
| a studio with fewer than three works has one era; without works — only the intro | the landing must not break on empty reference data |

## 6. Store

| entity | key | derived in `apply` |
|---|---|---|
| `PagePost` | ID | posts by owner |
| `Quote` | ID | quotes by person |

The name `PagePost` avoids confusion with the forum message `Post` (§14).

## 7. Order

| step | what | commits |
|---|---|---|
| 1 | posts: store, the form and the list of posts on people and studios, "♥", premoderation, hiding, notifications, the follows feed | `[feat] persona: posts` + `[test]` |
| 2 | quotes: store, the block on a person, the form with a moment, the frame, premoderation, the feed | `[feat] persona: quotes` + `[test]` |
| 3 | the studio landing: versions, screens, navigation dots | `[feat] persona: studio landing` + `[test]` |
| 4 | browser at 1024 / 375, measurements, BACKLOG §, English versions | `[docs]` |

## 8. Checks and measurements (27.11.2026)

All steps of §7 are done; commits `829760a` … `1d9a752`.

| what | how | result |
|---|---|---|
| posts | `go test ./internal/store -run PagePosts`, `./internal/web -run PagePostsFlow` | a guest and a member without `contribute` get no form, 403; a member with `contribute` = 1 goes to premoderation, staff publish at once; references to a setting, person, studio, character; a search query leads to `/search?q=` (encoded once — `51d683e`); the illustration is an episode frame; a refused form keeps the text; "♥" toggles, one's own — 409; only staff hide; the post is in a `p:` follower's feed |
| quotes | `./internal/store -run Quotes`, `./internal/web -run 'QuotesFlow\|QuoteHiddenTitle'` | without a setting and with the time `7:99` — 422 with the text kept; the moment `7:05` is stored as 425 s; a link to the episode `?t=425` and a frame; premoderation, the feed, hiding; the quote disappears for a guest when its setting becomes a draft, staff still see it |
| landing | `./internal/web -run StudioLanding` | "⌛ era" and "★ key work" versions, `class="on"` on the chosen one, an unknown `?v=` falls back to the first era; three screens for a key work; a studio without works has only the intro and the works block |
| mutations | premoderation switched off; a quote on an invisible setting is shown; a post without the `contribute` right | all three are caught; at first no test caught the second — `TestQuoteHiddenTitle` added (`1d9a752`) |
| whole project | `go test ./...`, `go vet ./...` | 60 tests, all pass; vet without findings |
| live server | fresh database, an administrator and a member via `user add`; the member raised to "verified" in the admin panel | a "Thought" post with a frame, a "Reference" post to a studio, a `12:34` quote — published at once; the member's post and quote — `?m=…-pending`; in "Premoderation" the post was approved and appeared on the page, the quote was rejected and is not shown |
| width | person, studio, both landing versions, the admin panel, the feed — in a frame at 1024 and 375 px | no horizontal scrolling (`scrollWidth` 1005–1013 and 356–371), all pictures (up to 15 per page) load |
| time | 20 requests in a row, `dur` from the server log | a person with posts and quotes 3.5–20 ms (median ~7), a studio with the landing 1.6–17 ms (~6) |

Found: §5 of the design said "fewer than three works — one era"; it is done as in the mockup — eras of ⌈n/3⌉ works, so two works give two eras of one each.
Posts sent with `curl` from Git Bash arrive as "?" characters (the arguments go out in the ANSI code page) — that is the environment, not the site: text sent from the browser is stored correctly.

Not checked: with screenshots at 375 px (the application window was minimized; checked through frames and `scrollWidth`); `scroll-snap` scrolling on a touch screen.

## 9. Capturing a moment and real frames (an addition, 27.11.2026)

In §1 "📸 Capture the moment" and real frames were outside the epic: there was no player. Now there is one (VIDEO_RND §5) — the frame is taken in the browser, without ffmpeg.

```mermaid
sequenceDiagram
    participant P as player (episode)
    participant S as site
    participant F as post / quote form
    P->>P: 📸 → canvas ← the current video frame → JPEG
    P->>S: POST /frames {title, season, episode, second, file}
    S-->>S: decode JPEG/PNG, ≤ 4096 px, re-encode JPEG → var/frames/<id>.jpg
    S-->>P: 200 → "Moment captured"
    F->>S: a post or quote with frame=<id> (the last 6 captured to pick from)
    S-->>S: moment = the frame's moment; picture = /frames/<id>.jpg
```

| decision | why |
|---|---|
| the browser draws the frame (`canvas.drawImage(video)` → `toBlob("image/jpeg")`), the site only checks and keeps it | the browser already has an H.264 decoder; ffmpeg is not needed |
| the server decodes the picture with the standard `image/jpeg` / `image/png` and re-encodes it as JPEG, up to 2 MB and 4096 px | nothing but pixels gets into the file; metadata is dropped |
| `Frame{ID, TitleID, S, E, T, UserID, Created}`; those who write posts (`contribute` ≥ 1) and see the title's video may capture; at most 500 frames per member | a frame is a blank for an illustration |
| `/frames/<id>.jpg` is seen by the author and staff, by others only once the frame is in a published post or quote, and with the title's access check | any picture can be slipped in from the browser: while the post awaits moderation it is not public |
| post and quote forms have "Captured moments": the member's last 6 frames; the chosen one sets the moment instead of the "title, episode, mm:ss" fields | manual input stays |
| a moment gains `Frame`; where there is no frame — the old SVG placeholder | old posts do not change |

## 10. Checks and measurements of capturing (27.11.2026)

Commits `fb77814`, `909a31b`; along the way `ad057a8` — a race in the video queue: "done" was set before the source was removed, the upload test failed now and then (1 of 5), after the fix — 15 of 15.

| what | how | result |
|---|---|---|
| frames | `go test ./internal/web -run Frames` | without the `contribute` right — 403; not a picture (`<svg onload…>`) — 400; a missing episode — 400; JPEG → `/frames/1.jpg` with the caption "season 1 episode 2 · 1:23"; the author sees it, a guest gets 404 while the post is in premoderation, 200 after publishing; post and quote forms offer the frame; a post and a quote take the moment from the frame (title, episode, second); someone else's frame — 422 |
| mutations | a frame public before a post; someone else's frame in a post; no size check | the first two are caught; the third is harmless — garbage is still cut off by `image.Decode` |
| whole project | `go test ./...`, `go vet ./...` | 83 tests, all pass; vet without findings |
| live server | an episode with video (ffmpeg from Krita), `?t=5`, the "📸 Capture the moment" button in the player | the browser took the frame in the player's current quality (256×144 — auto was still at 144p), `POST /frames` 7–9 ms, a 5.6 KB JPEG, a toast with a thumbnail; on the person's page the frame is in "Captured moments", a post with it shows `/frames/2.jpg`; without cookies: an unused frame — 404, a published one — 200, `public` |
| width | the person's page with the frame picker, 1024 and 375 px | no horizontal scrolling |

Accepted limitations: the frame is taken in the quality the player shows at the moment of the click; the member could swap the picture — so it is not public until the post is moderated; ffmpeg is not needed for frames.
