# BunshinJutsu (Go) backlog and engineering log

Two documents in one. **Part I** is the backlog: what is not done and what is not verified, by priority.
**Part II** is a reference on how things work: sections §1…§N (code comments refer to these numbers).
Research and design live in `*_RND.md`. Overview and how to run: [README.md](README.md).

Русская версия: [BACKLOG_RU.md](BACKLOG_RU.md).

State as of 28 November 2026: catalogue, accounts, setting edits, leads (§7), people, characters and studios (§8), `key:"value"` search (§9), editing reference data (§13), the administrator only from the command line (§3), scores, reviews, collections and the forum (§14), follows, the feed and notifications (§15), posts, quotes and the studio landing (§16), the command-line modes proxy / cache / merge / watch (§17), video uploads, the transcoder and the player (§18), achievements, name icons and timed achievements (§19), the site's look (§20), posters, stills and photos, a public domain demo (§21), builds and releases in GitHub Actions (§22);
`go test ./...` — 95 tests on Windows and Linux, all pass; `go vet ./...` — no findings. Go 1.27, standard library only.

---

# Part I. Backlog

Priority: **P1** — security, data loss; **P2** — visible to visitors or members; **P3** — improvements and R&D.

```mermaid
flowchart LR
    PPL["PEOPLE<br/>people, studios, search"] --> REF["REFEDIT<br/>editing reference data"]
    LEAD["LEADS<br/>setting leads"] --> REF
    REF --> COM["COMMUNITY<br/>reviews, collections, forum"]
    VID["VIDEO<br/>transcoder, MSE player"] --> COM
    CLI["CLI<br/>proxy · cache · merge · watch"]
```

## Epics

| # | priority | epic | what | document |
|---|---|---|---|---|
| 1 | P2 | LEADS | "Become a lead", application, appointment and removal by staff, stepping down; undoing edits — only for the lead of that setting. **Done** (§7) | — |
| 2 | P2 | PEOPLE | people, characters, studios, dubs, setting makers; pages `/p` `/c` `/studio`; `key:"value"` search. **Done** (§8, §9, PEOPLE_RND) | [PEOPLE_RND.md](PEOPLE_RND.md) |
| 3 | P2 | REFEDIT | editing, creation, history, undo and premoderation of people, studios, characters, dubs and setting makers — as for settings (§5). **Done** (§13, REFEDIT_RND). Deliberately absent: deleting records (breaks references) and changing a slug | [REFEDIT_RND.md](REFEDIT_RND.md) |
| 4 | P2 | VIDEO | upload (`upload` right, premoderation) → ffmpeg → HLS fMP4 with a quality ladder (`-min/-max/-lazy`, `-j -k`, `-webm`), separate dub tracks, WebVTT; MSE player with dub, subtitle and quality menus, as in the mockup ([MOCKUP_RND.md](MOCKUP_RND.md)). **Done** (§18, VIDEO_RND). `-webm` needs an ffmpeg with VP9 / VP8 | [VIDEO_RND.md](VIDEO_RND.md) |
| 5 | P3 | COMMUNITY | scores and the site rating, reviews and critiques, collections, forum. **Done** (§14, COMMUNITY_RND). The rest of the mockup — epics 8–10 | [COMMUNITY_RND.md](COMMUNITY_RND.md) |
| 6 | P3 | CLI | modes `proxy / cache / merge / watch` from the author's notes (not published, [MOCKUP_RND.md](MOCKUP_RND.md) §5). **Done** (§17, CLI_RND). `-webm`, `-j -k`, `-min/-max/-lazy` are the transcoder, epic 4; `-pwd -phc -l` are undescribed in the notes | [CLI_RND.md](CLI_RND.md) |
| 7 | P1 | AUTH | the first administrator without "whoever registers first": `user add` / `user role` commands, last-admin protection, one process per base. **Done** (§3, §1, AUTH_RND) | [AUTH_RND.md](AUTH_RND.md) |
| 8 | P3 | ACHIEVEMENTS | achievements, icons next to the name, timing achievements. **Done** (§19, ACHIEVEMENTS_RND). "Keeper" and "Curator" not checked live | [ACHIEVEMENTS_RND.md](ACHIEVEMENTS_RND.md) |
| 9 | P3 | FEED | following members, people, studios, collections and settings; the feed; notifications on the site and by e-mail. **Done** (§15, FEED_RND) | [FEED_RND.md](FEED_RND.md) |
| 10 | P3 | PERSONA | posts and quotes on people and studio pages, the studio landing by eras. **Done** (§16, PERSONA_RND). "📸 Capture the moment" and real frames — after VIDEO, the browser takes the frame (PERSONA_RND §9); outside the epic — members' own pages and widgets | [PERSONA_RND.md](PERSONA_RND.md) |
| 11 | P2 | SITE | the "Site" admin section: name, logo, favicon, OpenGraph, accent colors, the default appearance. **Done** (§20, SITE_RND) | [SITE_RND.md](SITE_RND.md) |
| 12 | P2 | PICTURES | a setting's poster and stills, a person's and a character's photo, a studio logo — uploaded by staff; `tools/demo` — a public domain demo base with Wikimedia Commons pictures, the README screenshots. **Done** (§21, PICTURES_RND) | [PICTURES_RND.md](PICTURES_RND.md) |
| 13 | P2 | DEVOPS | GitHub Actions: tests on Ubuntu and Windows on every push; on a `v*` tag — archives for Linux and Windows (amd64, arm64), `SHA256SUMS.txt`, a GitHub Release; the `version` command. **Done** (§22, DEVOPS_RND); CI is checked after the push | [DEVOPS_RND.md](DEVOPS_RND.md) |

## Not verified

| # | what | why it matters |
|---|---|---|
| 1 | ~~Leads (§7) in a browser~~ **Checked** 27.11.2026 on a live server | a trusted member applied → staff appointed them in "Premoderation" → the setting's "Leads" block lists the member, who has "Stop leading" → stepped down, "Become a lead" again. Undoing edits by a lead — only by the test |
| 2 | ~~Header at ~1000 px width sticks out~~ **Fixed** (`e90b3b3`): the mockup was the same — its header needs ~1120 px (strict) and ~1290 px (retro). Up to 1320 px the logo text hides, up to 1100 px the menu goes under the burger (`static/site.css`) | verified: 360–1440 px in steps of 40 in both styles, a long login, 5 pages — no horizontal scroll |
| 3 | ~~HLS in desktop Chrome and Firefox~~ **Checked**: Chrome 27.11.2026, Firefox (LibreWolf 150) 28.11.2026 — the MSE player (§18), VIDEO_RND §8 | Safari (native HLS) — not checked: needs a Mac or an iPhone. Found and fixed (`be782b7`): a manual quality did not replace what was already buffered behind |
| 4 | ~~Search and people pages on large data~~ **Measured and sped up** 27.11.2026 (PEOPLE_RND §5): the reference set is cached (§8) | on 5000 settings: suggestions 189 → 17 ms, search 87 → 7, person 59 → 7, home 49 → 16. Linear: on 20 000 suggestions ~100 ms. The achievement check after a POST — ~30 ms on 200 000 watches |
| 5 | "📸" in browsers with anti-fingerprinting | LibreWolf and Tor Browser spoof the canvas pixels: the player now does not send such a frame and explains why (PICTURES_RND §7). Not checked how a regular Firefox behaves with `privacy.resistFingerprinting` and its prompt to allow canvas extraction |

---

# Part II. How it works

One process, one data folder. Templates and static files are embedded in the binary.

```mermaid
flowchart TB
    CLI["cmd/bunshinjutsu<br/>serve · user · proxy · cache · merge · watch"] --> CFG["config<br/>flags + .kujojotaro"]
    CLI --> REL["relay · merge · watch<br/>modes without a database"]
    CLI --> WEB["web<br/>routes, templates, CSRF"]
    WEB --> PERM["perm<br/>roles × rights, presets"]
    WEB --> AUTH["auth<br/>PBKDF2, tokens, limiter"]
    WEB --> MAIL["mail<br/>SMTP or outbox"]
    WEB --> ST["store<br/>memory + journal + snapshot"]
    SEED["seed<br/>demo from the mockup"] --> ST
```

## §1. Store

`internal/store`. All state lives in memory; every change is a JSON line in `var/db/journal.log` with fsync; every 5000 events — a snapshot
`snapshot.json` and a truncated journal. On start: the snapshot, then the journal tail; a torn last line is dropped, a torn line elsewhere is an error.
Event `x` writes a whole entity, `x-` deletes by key. A setting edit and its revision are one `edit` event.
One process holds the base folder: an OS lock on `var/db/lock` (`flock` / `LockFileEx`), a second `Open` gets `ErrLocked`; commands refuse while `serve` runs.
Entities: User, Title, Season, Session, Token, Comment, Revision, Lead (§7), Person, Studio, Character, Dub, Credits (§8), RefRev (§13), Vote, Review, Collection, ForumSection, Topic, Post (§14), Follow, Notification (§15), PagePost, Quote (§16), Frame (§16), Upload (§18), Award, TimedAch, Watch (§19), Site (§20).

## §2. Roles and rights

`internal/perm`. Roles guest / user / verified / trusted / moderator / admin; rights with sub-levels (matrix from the mockup). A setting's access level
closes only the video: the setting is visible in the catalogue with a lock. Edit presets `open` / `community` / `staff` decide who edits and whether premoderation applies.

## §3. Accounts and security

`internal/auth`, `web/account.go`.
- Passwords: PBKDF2-SHA256, 600,000 iterations, rehash on sign-in; constant-time comparison; equal response time for any login.
- A session is a random token in an `HttpOnly; SameSite=Lax` cookie (`Secure` behind HTTPS), only its SHA-256 is stored. E-mail tokens are one-time, also hashed.
- CSRF: double submit on every POST form. CSP without inline scripts, `nosniff`, `X-Frame-Options`, `Referrer-Policy`.
- Limits: sign-in, registration, reset — per IP; comments — per user. Safe `back` redirect.
- Blocking, a role downgrade, reset and password change end the sessions.
- Registration always gives `user`. The administrator is appointed from the command line: `user add` (a new account) or `user role` (an existing one).
  Without an active admin the site works, the admin panel is closed, `serve` warns on start. The admin panel does not demote or ban
  the last active admin — the check and the write share one lock (AUTH_RND).

## §4. Catalogue and setting

`web/catalog.go`, `web/title.go`. Three catalogue views, filters, sorting, hover preview. Setting → season → episode,
navigation across a season boundary. Drafts are visible only to their author and to staff.
The ends of the year slider ("earlier", "later") set no bound — silent films get into the catalogue too. Unset KinoPoisk and IMDb ratings are not shown.

## §5. Setting edits

`web/edit.go`, `web/fields.go`. A field registry: label, `get` for the diff, `copy` for merging.
- A revision keeps snapshots before and after. A stale form is merged field by field (three-way merge); a conflict only on the same field.
- Premoderation accepts an edit with the same merge onto the current state.
- Undo reverts one edit and refuses if its fields were changed later; an undo is an edit too.
- A new setting from a non-staff member is a draft until approved.

## §6. Comments and moderation

`web/title.go`, `web/admin.go`. Two-level threads; premoderation without a confirmed e-mail. "Premoderation" in the admin panel: edits, comments, lead applications.

## §7. Setting leads

`store/leads.go`, `web/leads.go`. A Lead record: pending → active | rejected, active → left; one live record per "setting × member" pair.
A member with the `maintain` right applies (not for a draft). Staff appoints, rejects or removes; appointing is refused if the right is already gone.
Undoing edits: `edit_all`, or (`maintain` and the active lead of this setting). The right is checked on every request; a demotion takes it away.

## §8. People, characters, studios

`store/people.go`, `web/people.go`, `seed/people.json`. Details — PEOPLE_RND §1–§4.
- Person, Studio, Character are keyed by slug (it is also the address); Dub — by ID; Credits — by setting ID. References are checked on write.
- A filmography and a studio's works are not stored; they are derived from Credits, Character.Original and Dub casts.
- The reference set (`refs`) is built once and lives until a change: `Store.RefsGen` — two counters, references and votes; a vote rebuilds only the settings. Names are folded (`fold`) and sorted when it is built. While a rebuild runs, other requests get the previous cache. Drafts are not in the shared cache: a viewer who sees them gets a copy of the settings map (PEOPLE_RND §5).
- The seed also loads the reference data into an existing database (if it has no people).
- Editing, creation and history — §13.

## §9. Search

`web/search.go`. Free text and refinements `key:value` / `key:"value"`, case- and `ё`-insensitive. Details — PEOPLE_RND §3.

## §10. Video and `/media`

`web/media.go`. `var/media/<slug>/film/…` and `…/s<N>e<M>/…`: `master.m3u8`, `video.mp4` or `video.webm` (layout — §18). The access level is checked for every file,
Range is supported, escaping the root (including via `\`) is refused. Without files — a placeholder.

## §11. Configuration and mail

`internal/config`, `internal/mail`. `serve` flags and the `.kujojotaro` file; SMTP (starttls / tls / none) or `var/outbox/*.eml`.

## §12. Seed

`internal/seed`. 48 titles (`titles.json`) and reference data (`people.json`) exported from the mockup. Titles go only into an empty database.

## §13. Editing reference data

`web/refedit.go` (engine), `web/refkinds.go` (kinds and routes), `store/refrevs.go`. Details — REFEDIT_RND §1–§6.
- One generic engine for five kinds: `refKind[T]` defines the fields (`fieldset[T]`, shared with settings §5), loading, addresses, form parsing and rights.
- `RefRev` stores the kind, the key, snapshots before and after (JSON) and a status; the record and the revision are one `refedit` event (§1). Reference records have a `Version` for merging a stale form.
- Rights: person and studio — `contribute` (premoderation below level 2, as the "Open" preset); character, dub, makers — the edit right of their setting. Undo — `edit_all`, for setting-bound records also the setting's lead (§7).
- References are checked on write and on approval of premoderation (`ErrBadRef`); the slug does not change; there is no deletion.
- Addresses: `/p/{slug}/edit|history`, `/p/new`, `/studio/…` the same, `/c/{slug}/edit|history`, `/dub/{id}/edit|history`, `{setting}/credits/edit|history`, `{setting}/characters/new`, `{setting}/dubs/new`; undo — `…/history/{id}/undo`.
- "Premoderation" in the admin panel: the "Reference edits" section, `POST /admin/refrevs/{id}`.

## §14. Community

`web/community.go`, `web/collections.go`, `web/forum.go`; `store/votes.go`, `reviews.go`, `collections.go`, `forum.go`. Details — COMMUNITY_RND.
- A vote is one record per "member × setting" pair: a 1–10 score and 👍 / 👎; the same value again takes it back. The right — `review` ≥ 1 and access to the setting's video.
- Site rating = the seed demo rating as `Votes.Up + Votes.Down` votes plus live scores. The aggregate is built in `apply`; the store returns a setting with the live rating already,
  and `PutTitle` / `CommitEdit` put the previous demo rating back into the record (`keepRating`): the rating is not edited as a field.
- A review is one per pair; its score is the author's vote, they are written in one event (`reviewvote`). A critique is 1500+ characters and always premoderated;
  a review is premoderated while the e-mail is unconfirmed. "Helpful" is a set of members. The queue is in "Premoderation".
- A collection: `collections` = 1 — personal, 2 — public. Limits: 100 collections, 500 settings. Settings the viewer cannot see are not shown in a collection.
- Forum: sections from the seed with a minimum access level (`StaffNew` — topics from staff only); `forum` = 1 reading, 2 replies, 3 topics.
  A topic and its first post are one event (`topicnew`); the last-post time and post lists are built in `apply`. Staff pin, close, hide.

## §15. Follows, the feed, notifications

`web/follows.go`, `web/feed.go`, `web/notify.go`; `store/follows.go`, `notifications.go`. Details — FEED_RND.
- A follow is `Follow{UserID, Target}`, the target `u:` / `p:` / `s:` / `c:` / `t:`; one form `POST /follow` toggles. The target is checked for existence and visibility; not oneself.
- The feed `/feed` is not stored: it is built on request from reviews, collections, topics, accepted reference and setting edits; a "new episode" is an accepted edit that raised `Aired`.
  Every item passes the same visibility check as its page. Pages of 50, `before` is Unix nanoseconds.
- Notifications: replies (comments, forum topics), moderation decisions, followers (once a day from one), new episodes (through the `commitEdit` wrapper — all setting edits go through it).
  Never to oneself. 🔔 in the header, "read" is an event "everything up to an ID" or one ID; the last 300 are kept.
- E-mails: per kind in the account (replies and episodes by default), only to a confirmed address; about episodes of one setting — at most once an hour.
- The signed-in header with 🔔: compact up to 1460 px, in retro up to 1700 px (`static/site.css`).

## §16. Posts, quotes, the studio landing

`web/persona.go`; `store/pageposts.go`, `quotes.go`. In detail — PERSONA_RND.
- A post is a `PagePost` (not to be confused with the forum message `Post`, §14): owner `p:` / `s:`, kind (thought, technique, reference, search query, text), up to 3000 characters, a reference to a setting / person / studio / character, a `key:"value"` query (§9), an illustration — a moment.
- A moment is a setting, season, episode and second; entered as "mm:ss". The episode must have aired and the setting must be visible to the author. The frame is `/poster/<slug>.svg?wide=1&f=…` (a placeholder until epic VIDEO).
- A quote is a `Quote`: text up to 500 characters, the setting is required, the moment is optional; a link to the episode with `?t=`. Not shown if the viewer cannot see its setting.
- Written by members with `contribute` ≥ 1; with `contribute` < 2 and not staff — premoderation ("Premoderation": "Posts", "Quotes"), the decision is a notification to the author (§15). Staff hide. "♥" is a set of members, one's own cannot be marked.
- Posts and quotes go to the feed of the person's or studio's followers (§15).
- The studio landing is built on request: works by year are split into eras of ⌈n/3⌉ ("Early years / Coming of age / Maturity"), plus the two works with the best site rating (§14) — three screens each: the work, "How it was made" (the makers), "What it left" (reviews). The version is `?v=`, an unknown one falls back to the first era. Scrolling is CSS `scroll-snap`, no scripts.
- Frames: the player's "📸 Capture the moment" draws the `<video>` frame on a canvas and sends a JPEG to `POST /frames` (the `contribute` right, access to the video); the site decodes it with the standard library, re-encodes it and keeps a `Frame` + `var/frames/<id>.jpg`. Before sending, the player draws a red square and reads it back: a mismatch means the browser spoofs the pixels (anti-fingerprinting), and no frame is sent (PICTURES_RND §7). Post and quote forms offer the member's last 6 frames; `Moment.Frame` gives the moment and the picture. `/frames/<id>.jpg` — for the author and staff, for others once the frame is in a published post or quote.

## §17. Command-line modes

`internal/relay` (proxy, cache, signature), `internal/merge`, `internal/watch`, `web/changes.go`; commands — `cmd/bunshinjutsu/relay.go`. In detail — CLI_RND.
- `proxy ORIGIN…` — round robin, a dead node is skipped for 30 s (the connection is checked before sending, so a POST body goes to a live one), the `bj_node` cookie keeps a viewer on a node; the answer carries `X-Bunshin-Node`.
- `-s SECRET`: `X-Bunshin-Client` / `-Time` / `-Sig` = HMAC-SHA256; `serve` with `proxy_secret` (or `BUNSHIN_PROXY_SECRET`) takes the address from a signature no older than 60 s — for limits and the list of sessions (§3). The proxy removes the same headers coming from a viewer.
- `cache … -w DIR` keeps GETs to `/media`, `/poster`, `/static`: a miss is downloaded anonymously (no cookies or Range) and kept only if 200, `Cache-Control: public` and no `Set-Cookie`; otherwise the viewer's request goes to a node. The site's `/media` is `public` only for a setting with no access level and not a draft (§10); the site sets no CSRF cookie on files.
- Mirror layout: `DIR/media/<slug>/…` as on the site, the rest — `DIR/x/<sha256>.<ext>`; writing is a temporary file and a rename; one download per file; serving is `ServeContent` with Range and `X-Bunshin-Cache: hit|miss`.
- `merge FROM TO [-n] [-force]` moves only `media/`: `+` new, the same (size and SHA-256) — silently, `!` conflict, `~` replaced with `-force`; links and `.part-*` are skipped.
- `/changes.json?after=<ns>` — the feed (§15) of a guest following everything: up to 100 events, newest first. `watch ORIGIN` prints the last 20 and then only what is new.

## §18. Video uploads, the transcoder, the player

`internal/media` (ffprobe / ffmpeg, the ladder, playlists, srt → vtt), `web/video.go` (uploads, the queue, the admin panel), `static/player.js`; `store/uploads.go`. In detail — VIDEO_RND.
- `{setting}/upload`: a video, a dub track (for one of the title's Dub records) or subtitles (.vtt / .srt, a language) for a film or an episode. The `upload` right and access to the title's video; 1 — premoderation ("Premoderation" → "Uploads"), 2 and staff — straight to the queue.
- The file is streamed to `var/uploads/.incoming-*`, then `var/uploads/<id>/`; the limit is `upload_max_mb`. The CSRF field comes first in the form: the middleware leaves multipart unparsed only at `/{kind}/{slug}/upload`.
- `Upload`: pending → queued → working → done | failed, pending → rejected, `lazy` — waiting for the first view. One worker (`serve` starts it unless `-ffmpeg bypass`), jobs by ID, `working` after a restart → `queued`. The source is removed after success and on rejection. The author gets notifications about the decision and the result (§15).
- A part's layout: `video/<h>p/` (H.264 without sound), `audio/orig`, `audio/dub-<id>` (AAC), `subs/<lang>/` (WebVTT), all fMP4 in 6 s with matching boundaries; `master.m3u8` is written by Go: `CODECS` and the size from `avcC` in `init.mp4`, `BANDWIDTH` — the segments' peak; `meta.json` — a track's name and language.
- ffmpeg is required: `serve` looks for it before opening the database — `-ffmpeg`, `.kujojotaro`, `PATH`, the places of winget, Chocolatey, Scoop, packages, snap, Homebrew, MacPorts (`media/find.go`); not found or a build without H.264 / AAC — exit with an error: where it looked, the install command for the manager found, `-ffmpeg PATH`, copies inside other programs, `-ffmpeg bypass` (a site without video uploads).
- `serve` flags: `-ffmpeg PATH|bypass` (ffprobe next to it), `-min/-max`, `-lazy` (the lowest quality first, the rest after the first `master.m3u8`), `-j` (`video.mp4`), `-k` (with `-j` — HLS too), `-webm` (with `-j` — `video.webm`, needs VP9 / VP8). File keys: `ffmpeg`, `video.min`…, `upload_max_mb`.
- `/media` serves `video.webm` too; the player is the mockup's markup on `<video>`: MSE (video and sound in separate SourceBuffers, 30 s ahead, up to 60 s behind), auto quality by measured throughput × 0.8, manual — from the next segment, dubs, subtitles in the mockup's box, speed, `?t=`; without MSE — native HLS or the single file. Events `hp:time` / `hp:play`.

## §19. Achievements, icons, watching

`web/achievements.go`, `store/achievements.go`, `static/player.js`. In detail — ACHIEVEMENTS_RND.
- The mockup's 11 achievements; rules over the member's statistics (`Store.Stats`: reviews, critiques, accepted edits of settings and reference data, forum posts, processed videos, episodes watched through in 30 days, followers of the best collection, the start of leading) and over User (e-mail, age). "I am a connoisseur" is granted and revoked by staff: `POST /u/{login}/award`.
- The check is a middleware after every POST of a signed-in member, `notifyDecision` (accepted — for the author), the end of an upload's processing, opening a profile and `/achievements`. `Award{UserID, ID, At, By}` is the `award` event; not taken away (except the "connoisseur"). A notification of kind `award` — its own tab and its own e-mail checkbox (no e-mail by default).
- Icons next to the name: up to three newest achievements with an icon (the mockup's `ICONS`) — in `ulink`, in a review's header, in the profile's heading; the template function `icons` belongs to each server (`loadTemplates(…, extra)`).
- `POST /watch` {title, s, e, pos, dur}: `Watch` per "member × part", written at most every 30 s (the end of an episode — always), "watched through" from 90 %. Without `?t=` the player continues from a position below 95 %.
- `TimedAch` moments — "Admin → Timed achievements" (`/admin/timed`), the seed has 4 from the mockup. The player counts a moment if since the last seek the stretch covers it with a margin of 3 % of the duration, and sends `POST /achievements/timed/{id}`; the site checks sign-in, visibility, the access level and that the part has video, and grants `t:<id>`. Marks on the timeline, a toast, the line "an achievement is hidden".

## §20. The look of the site

`web/site.go`, `store/site.go`, `static/boot.js`. In detail — SITE_RND.
- One `Site` record (the `site` event): the name and its highlighted end for the logo, the tagline, the description, the files of the logo, the icon and the link picture, three accents (strict, retro light, retro dark), the default style and theme, the lock. An empty field is the mockup value.
- "Admin → Site" (`/admin/site`) — the `site_settings` permission, the administrator only. Raster is decoded and re-encoded (the logo and the icon — PNG, the link picture — JPEG); SVG — if the root is `svg`, served with CSP `sandbox`. Files — `var/site/<kind>-<sha256:12>.<ext>`, `GET /site/{file}` cached forever, old ones removed; without an own icon — `/site/icon.svg`, the ▶ sign in the accent color.
- `render` puts `S` (`siteView`), the address and the description into every page: `<title>`, the logo, the footer, `description`, `og:*`, `twitter:card`; a setting, a season and an episode — their own description and `og:type` `video.*`. E-mail subjects carry the site name.
- Accents — a `<style>` after the style files: `:root[data-skin][data-theme]` selectors as strong as the mockup's; `--accent-2` is 15 % darker, `--accent-ink` — by lightness. `boot.js`: the visitor's choice, else `data-skin` / `data-site-theme` (`auto` — the system theme); `data-lock` — only the site's values, the switches are not rendered.

## §21. Pictures and the demo

`store/pictures.go`, `pics/`, `web/pictures.go`, `tools/demo/`. In detail — PICTURES_RND.
- A `Picture` record per "kind × slug" pair (the `picture` event): `main` — a poster, a photo or a logo, `stills` — up to 6 stills of a setting, `credit` — the source line. Apart from the setting: edits and undoing the text do not touch it. A record without files is removed.
- `pics.Process`: PNG, JPEG, GIF up to 8 MB, the shorter side from 100 px, at most 50 Mpx; shrinking by area into a frame (a poster 600 × 900, a photo 600 × 600, a still 1280 × 720), transparent — on white, JPEG 85 without metadata. The name is 12 characters of sha256, `var/pics`, `GET /pics/{file}` cached forever.
- `/poster/{slug}.svg` and `/img/{kind}/{slug}.svg` are still the entry point: with a picture — a 302 to the file (still `f` cycling; without a poster — the first still), without — SVG. The poster is the setting's `og:image`.
- `/admin/pictures/{kind}/{slug}` — the `pictures` permission (moderator, administrator); the source line and the "🖼" link — on the setting, person, character and studio pages. Old files are removed unless another record refers to them.
- `go run ./tools/demo -r DIR` — an empty base from `tools/demo/demo.json`: studios, people, titles, makers, characters, Commons pictures (the API, a scaled copy, the `-cache`), members with scores. The video is uploaded with the usual form.

## §22. Builds and releases

`.github/workflows/`, `tools/dist.sh`, `cmd/bunshinjutsu/version.go`. In detail — DEVOPS_RND.
- `test.yml`: push to `main`, pull request, by hand — `go vet` and `go test` on `ubuntu-latest` (with ffmpeg from apt: the transcoder test runs too) and `windows-latest`. The Go version comes from `go.mod`.
- `release.yml`: a `v*` tag — tests, then `tools/dist.sh`: `CGO_ENABLED=0 -trimpath -ldflags "-s -w -X main.version=<tag>"` for linux/amd64, linux/arm64, windows/amd64, windows/arm64; a folder with the file, `LICENSE`, the READMEs → `tar.gz` (Linux) or `zip` (Windows), `SHA256SUMS.txt`; a GitHub Release with notes from the commits. By hand — archives as run artifacts, no release.
- `bunshinjutsu version`: the tag (or `dev`), the revision from the Go build info, the Go version, the target; `serve` puts the version into its `listening` line.

