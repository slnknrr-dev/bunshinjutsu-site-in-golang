# Achievements, name icons, timed achievements

How a member gets achievements for what they already do on the site, how these turn into icons next to the name,
and how the player grants an achievement for a moment watched without seeking. Design comes from the mockup (`../mockup/src/pages/community.ts`: `achievementsPage`, `profilePage`;
`data.ts`: `ACHIEVEMENTS`; `data2.ts`: `ICONS`, `TIMED`; `public/player.js`: `checkTimed`).

Русская версия: [ACHIEVEMENTS_RU_RND.md](ACHIEVEMENTS_RU_RND.md). Backlog: [BACKLOG.md](BACKLOG.md), epic 8, §7, §14, §15, §18.

## 1. Scope

| in the epic | outside the epic | why |
|---|---|---|
| the mockup's 11 achievements; rules over the site's data (e-mail, reviews, critiques, edits, forum, uploads, age, leading, collection followers, watching) | achievements invented beyond the mockup | the list comes from the mockup |
| "I am a connoisseur" is granted by staff | a computed rule for the "connoisseur" | in the mockup it is the right to pick an illustration outside the top 40; the site has no top-40 pick — it stays a mark of distinction |
| icons next to the name (the mockup's `ICONS`) — from the awards a member has | a member choosing their icons | showing the earned ones is enough |
| watching: the player reports the position, the site keeps "how far watched"; "continue from …" | watching statistics `/u/{name}/stats` | a separate topic |
| timed achievements: staff set a moment of a part; the player counts it if the stretch around the moment (±3 % of the duration) was watched without seeking | checking "without seeking" on the server | the server does not see playback; we trust the player of a signed-in member with access to the video — it is a game, not money |

## 2. Achievements and rules

| id | icon | rule | from |
|---|---|---|---|
| `mail` | ❄ | the e-mail is confirmed | User.Verified |
| `first-review` | | at least one published review or critique | Review (§14) |
| `critic` | ✒ | 5 published critiques | Review.Kind = critique |
| `marathon` | 🎞 | 100 episodes watched through in 30 days | Watch (§4) |
| `curator` | 🕊 | a collection followed by 50+ members | Follow `c:` (§15) |
| `keeper` | 🏮 | leads a setting for more than half a year | Lead active (§7) |
| `editor` | | 25 accepted edits of settings and reference data | Revision, RefRev |
| `forum` | | 100 visible forum posts | Post (§14) |
| `uploader` | 🎙 | 10 processed videos | Upload done / lazy (§18) |
| `veteran` | ✦ | 3 years on the site | User.Created |
| `connoisseur` | ❖ | granted by staff | — |

```mermaid
flowchart LR
    A["a member's action<br/>(any POST of a signed-in member)"] --> C["checkAwards(member)"]
    M["a moderation decision,<br/>a finished upload"] --> C2["checkAwards(author)"]
    P["a profile is opened"] --> C3["checkAwards(owner)<br/>age, leading"]
    C & C2 & C3 --> S["the member's statistics<br/>in one pass"]
    S --> N{"a new achievement?"}
    N -->|"yes"| AW["Award — a journal event<br/>+ a notification (§15)"]
```

| decision | why |
|---|---|
| an achievement, once received, is stored (`Award{UserID, ID, At, By}`) and not taken away | icons must not flicker if a review is hidden; so it is in games |
| the check runs after every POST of a signed-in member, after moderation decisions and a finished upload (for the author), when a profile is opened (age, leading) | no timer and no pass over all members |
| a member's statistics are one pass over the entities under the store lock | milliseconds on hundreds of thousands of records; per-member indexes — when needed |

## 3. Icons next to the name

`ulink` shows up to three icons of the received achievements (newest first), like the mockup's `USER_ICONS`: ❄ ✒ 🎞 🏮 🕊 ❖ 🎙 ✦ with the name as a hint.
The template function reads the store's memory by login — no queries for every `ulink`.

## 4. Watching and timing

```mermaid
sequenceDiagram
    participant P as player
    participant S as site
    P->>S: POST /watch {part, position, duration} every 30 s and on pause
    S-->>S: Watch: position, maximum, "watched through" at ≥ 90 %
    P->>P: stretch [t − 3 %, t + 3 %] without seeking?
    P->>S: POST /achievements/timed/{id}
    S-->>S: signed in, sees the part's video → Award "t:<id>"
    S-->>P: 200 → toast "Achievement: …", a mark on the timeline
```

| decision | why |
|---|---|
| `Watch` is one record per "member × part": the last position, the maximum, the duration, when watched through | "continue from …" and "marathon" |
| written at most every 30 s per member and part; more frequent requests — 204 without a write | the journal does not grow with every `timeupdate` |
| without `?t=` the player starts from the saved position if it is below 95 % | like the mockup's "▶ Continuing from …" |
| timed achievements are `TimedAch{ID, TitleID, S, E, T, Icon, Title, Desc}`; staff add and remove them in the admin panel; the seed has 4 from the mockup | only a human knows the moments |
| "without seeking" is counted by the player: the start of the uninterrupted playback stretch is no later than `t − 3 %`, the current position no earlier than `t + 3 %` | so it is in the mockup (`segStart`, `margin`) |
| the profile has "Timed achievements" with the moment's frame; the player's timeline has marks of received ones; under the player — "an achievement is hidden in this episode" | as in the mockup |

## 5. Store

| entity | key | event |
|---|---|---|
| `Award` | member + achievement ID (`mail`, `t:3`) | `award` (grant), `award-` (removal by staff — only the "connoisseur") |
| `TimedAch` | ID | `timed`, `timed-` |
| `Watch` | member + title + season + episode | `watch` |

## 6. Order

| step | what | commits |
|---|---|---|
| 1 | store: Award, TimedAch, Watch, a member's statistics; seeding moments | `[feat] achievements: store` + `[test]` |
| 2 | rules, checks, notifications, the `/achievements` page, the profile, icons next to the name, "connoisseur" | `[feat] achievements: awards and icons` + `[test]` |
| 3 | `/watch`, "continue from", "marathon"; timed achievements: the admin panel, the player, `/achievements/timed/{id}` | `[feat] achievements: watching and timed moments` + `[test]` |
| 4 | browser, measurements, BACKLOG §, README, English versions | `[docs]` |

## 7. Checks and measurements (27.11.2026)

All steps of §6 are done; commits `4332280` … `4a9edfc`. Steps 2 and 3 went into one server commit (`0e76ef8`): the pages, `/watch` and `/achievements/timed/{id}` share code; the player is separate (`14407ac`).

| what | how | result |
|---|---|---|
| store | `go test ./internal/store -run Achievements` | an award is given once, the "newest first" order survives the journal and a snapshot; moments by part, deletion; the watching position: a repeat 10 s later is not written, the end of an episode is always written, "watched through" from 90 %, the maximum stays when going back to the start |
| rules and icons | `./internal/web -run Achievements` | a confirmed e-mail → "E-mail confirmed" and a notification of kind `award`; the first review — right after the form; 5 critiques, 4 years on the site, 100 watched episodes — when the profile is opened; nothing ahead of time; ❄ next to the name in a review, three icons for four achievements; "I am a connoisseur" is granted and revoked only by staff (a member gets 403); `/achievements` — 11 cards and the moments |
| watching and timing | `./internal/web -run WatchingAndTimed` | `/watch`: 200, a second one at once — 204, garbage — 400, a part above the access level — 400; the player gets `start` = the saved position and `resumed`, `?t=` wins; staff add a moment (`7:99` — 422, a member — 403), the player knows it and says "an achievement is hidden"; a guest — 401, a member — `new:true`, a repeat — `new:false`; a part without video — 409, a title above the access level — 404; the moment on the profile; deletion |
| mutations | no check after forms; claiming a moment without an access check; "veteran" at once; no gap between watch writes; "connoisseur" from a member | all are caught |
| whole project | `go test ./...`, `go vet ./...` | 82 tests, all pass; vet without findings |
| live server | staff added the moment "🛰 Signal" at 0:15 to an episode with video (§18); playback from 0:01 at 2× speed | at 0:16 — the toast "Achievement: Signal… without seeking ±3%", the 🛰 mark on the timeline (50 %), the notification "Achievement received «🛰 Signal»", the moment on the profile; the moment at 0:25 after seeking to 0:24.5 — not counted; position 0:12 → without `?t=` the player gets "continue from 0:12" |
| width | `/achievements`, the profile, "Timed achievements" in the admin panel, an episode with a moment — in a frame at 1024 and 375 px | no horizontal scrolling |
| time | 20 requests in a row, `dur` from the server log | `/achievements` 1.7–5.3 ms (median ~2.4), the profile with the rule check 1.0–5.6 ms (~2) |

Found and fixed before committing: replacing every occurrence put an admin block into a menu link's attribute (the template failed with 500) — template edits only with a single-occurrence check; the achievement notification broke the unread count in the feed test — achievements have their own kind `award` (and their own tab and their own e-mail checkbox).

Accepted limitations: "without seeking" is checked by the player and the server trusts it (§1); a member's statistics are a pass over all entities on each POST of a signed-in member (milliseconds on the current data); achievements are not taken away, except the "connoisseur".

Not checked: "Setting keeper" and "Curator" live (half a year of leading and 50 followers) — the rules are covered by the statistics but not by an end-to-end test; with screenshots (the pane is hidden).
