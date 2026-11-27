# Community: scores, reviews, collections, forum

How members score settings, write reviews and critiques, build collections and talk on the forum. The rights for all of this are already in the matrix (§2):
`review`, `collections`, `forum`. Design and addresses come from the mockup (`../mockup/src/pages/community.ts`, `title.ts`).

Русская версия: [COMMUNITY_RU_RND.md](COMMUNITY_RU_RND.md). Backlog: [BACKLOG.md](BACKLOG.md), epic 5, §2, §6.

## 1. Scope of the epic

| in the epic | outside the epic (separate backlog lines) | why deferred |
|---|---|---|
| a 1–10 score and 👍 / 👎 on a setting page; the site rating is computed from votes | achievements, icons next to the name, timing achievements | they need viewing events (the player, epic VIDEO) |
| reviews and critiques with a score, "Helpful", premoderation of critiques | posts and quotes on people pages, "Capture the moment" | they need a frame from the video |
| collections: personal and public, contents, editing | following collections and people, the feed | they need a notification mechanism |
| forum: sections with a minimum level, topics, replies, pinning and hiding by staff | the studio landing by eras | a separate showcase page, not about members |

## 2. Scores and the site rating

```mermaid
flowchart LR
    U["member: ★ 1–10<br/>and/or 👍 / 👎"] --> V["Vote{user, title}<br/>one record, overwritten"]
    V --> AG["in-memory aggregate<br/>sum, count, up, down"]
    SEED["seed: Ratings.Site,<br/>Votes.Up/Down (demo)"] --> R
    AG --> R["site rating =<br/>(site·N₀ + Σ) / (N₀ + n)"]
    R --> P["setting, catalogue, top,<br/>preview, search"]
```

| decision | why |
|---|---|
| one `Vote` record per "member × setting" pair; a vote can be changed or taken back | a repeated vote does not inflate the rating; the `x` event with the key `uid:tid` overwrites the previous one |
| the score and 👍 / 👎 are fields of one record (`Score` 0–10, `Like` −1 / 0 / 1) | it is one opinion of a member about a setting; 0 means "not given" |
| the seed demo rating is the prior part: `N₀ = Votes.Up + Votes.Down`, mean `Ratings.Site` | without it the first live vote would replace the demo rating entirely; with it, it shifts it like one vote out of `N₀ + 1` |
| the aggregate is recomputed on a vote, not on every request | the catalogue and the top sort 48+ settings by rating on every request |
| voting needs `review` ≥ 1 (registered members) | there is no separate right in the matrix, and a vote is the shortest form of a review; guests see the stars read-only |
| voting on a setting whose access level is above the member's level is refused | whoever can watch scores (the access level closes the video, §2) |

## 3. Reviews and critiques

```mermaid
stateDiagram-v2
    [*] --> published: review (review ≥ 1)
    [*] --> pending: critique (review ≥ 2, 1500+ characters)
    pending --> published: staff approved
    pending --> rejected: staff rejected
    published --> published: the author edits a review
    published --> pending: the author edits a critique
    published --> hidden: staff hid it
```

| decision | why |
|---|---|
| one review per member and setting; sending again edits one's own | as in the mockup: "Your review"; the list is not cluttered with repeats |
| a review's score is the vote (`Vote.Score`) | one score per member and setting; the rating does not count a review twice |
| a critique is 1500+ characters and always premoderated; a review is published at once if `comment` = 2, otherwise premoderated too | a critique is a long text highlighted on the page; with an unconfirmed e-mail comments are premoderated as well (§6) |
| "Helpful" is a set of members, toggled | a counter without inflation; one cannot mark one's own review |
| the premoderation queue is the same "Premoderation" page (§6) | staff see everything pending in one place |
| the text is plain, without markup; line breaks are kept | as comments: `html/template` escapes, CSP without inline |

## 4. Collections

| decision | why |
|---|---|
| `Collection{owner, title, desc, public, items[]}`; the order is as added | mockup: a stack of the first four posters and a grid |
| `collections` = 1 — personal only, 2 — public | the mockup matrix; a public collection with an unconfirmed e-mail is refused with a hint |
| a setting is added and removed from the setting page (picking one's collection) and on the collection page | the main path is "put what I watch into a collection" |
| a personal collection is seen only by the owner and staff; settings the viewer cannot see (a draft) are not shown in a collection | rights on a setting outrank the collection |
| limits: 100 collections per member, 500 settings per collection | memory protection: all state is in memory (§1) |
| a collection is deleted by its owner, confirmed in the form | a collection is one's own, not shared reference data |

## 5. Forum

```mermaid
flowchart TB
    S["sections: from the seed,<br/>min access level"] --> T["topic: title + first post<br/>forum ≥ 3"]
    T --> P["reply: forum ≥ 2,<br/>the topic is not closed"]
    ST["staff"] --> PIN["pin / close a topic,<br/>hide a post"]
    G["guest: forum = 1"] --> RD["reading open sections"]
```

| decision | why |
|---|---|
| sections are set by the seed (as in the mockup, six sections); editing sections is outside the epic | sections change rarely; an admin interface for them is not needed for launch |
| a section with `MinLevel` above the viewer's level is listed with a lock, inside — 403 | as in the mockup; the level is the same "access level" (§2) |
| a topic and its posts are separate records (`Topic`, `Post`); the first post is an ordinary `Post` | replies, hiding and counters work the same for all posts |
| the time of the last post is kept in the topic | a section list is sorted by it without walking all posts |
| a hidden post is seen by its author and staff, marked | as a rejected comment: the trace of moderation stays |
| the rate limit is shared with comments (`postLimit`) | one mechanism against flooding |
| posts are paged by 30 | topics with hundreds of replies (mockup: 214) |

## 6. Store

New entities follow the rules of §1 (own `op`, a branch in `apply`, the snapshot, `applyPut`):

| entity | key | fields |
|---|---|---|
| `Vote` | `uid:tid` | UserID, TitleID, Score, Like, At |
| `Review` | ID | TitleID, UserID, Kind (`review` / `critique`), Score, Text, Status, Helpful []uid, Created, Edited, ModBy |
| `Collection` | ID | OwnerID, Title, Desc, Public, Items []tid, Created, Updated |
| `ForumSection` | ID | Title, Desc, MinLevel, Order |
| `Topic` | ID | SectionID, UserID, Title, Pinned, Closed, Created, LastAt, Posts |
| `Post` | ID | TopicID, UserID, Text, Hidden, HiddenBy, Created |

Related changes are one event: a new topic and its first post; a vote and a review with a score. Rating aggregates and post counters
are not stored but built in `apply` (like indexes), so the snapshot and the journal cannot disagree about them.

## 7. Header

The mockup menu has two more items — "Collections" and "Forum". The widths from the header fix (`static/site.css`: 1320 and 1100 px) are to be recomputed
once they appear: 8 items instead of 6.

Recomputed (§9): with eight items the mockup header needs ~1400 px in the strict style and ~1600 px in retro. The compact header holds up to 1400 px,
the burger up to 1100 px; in retro there is also the burger at 1101–1240 px and the compact header at 1401–1640 px.

## 8. Order

| step | what | commits |
|---|---|---|
| 1 | store: `Vote` and the aggregate; the site rating from votes; stars and 👍 / 👎 on the setting | `[feat] community: votes and the site rating` + `[test]` |
| 2 | store + web: reviews and critiques, "Helpful", premoderation of critiques in "Premoderation" | `[feat] community: reviews and critiques` + `[test]` |
| 3 | collections: list, "mine", page, creation, editing, deletion, a button on the setting | `[feat] community: collections` + `[test]` |
| 4 | forum: sections from the seed, topics, replies, pages, pinning, closing, hiding | `[feat] community: forum` + `[test]` |
| 5 | profile: the member's reviews and collections; menu and footer; header widths | `[feat]` |
| 6 | browser 1024 / 375, measurements, BACKLOG §, English versions | `[docs]` |

## 9. Checks and measurements (27.11.2026)

All steps of §8 are done; commits `4e5820c` … `d178027`.

| what | how | result |
|---|---|---|
| votes | `go test ./internal/store -run VotesAndSiteRating`, `./internal/web -run Votes` | one record per pair, repeating a score takes it back; the seed demo rating counts as prior votes; editing a setting (`PutTitle`, `CommitEdit`) does not write the live rating into the seed; everything survives the journal and the snapshot; a guest sees read-only stars; a setting with an access level above the member's — 403 |
| reviews | `./internal/store -run Reviews`, `./internal/web -run ReviewFlow` | one review per pair, sending again edits it; a review's score is the vote, the stars change it, it cannot be taken back; an unconfirmed e-mail — the review goes to moderation, a critique — 403; a short critique — 422 with the text kept; a critique goes to moderation, approval in "Premoderation"; "Helpful" — not one's own, toggles; hiding by staff, the author sees the mark |
| collections | `./internal/store -run Collections`, `./internal/web -run CollectionsFlow` | a missing or repeated setting — `ErrBadRef`; the owner does not change; the limit of 100 collections; a public one with an unconfirmed e-mail — 422; "into a new collection" from a setting page; a personal one is seen by the owner and staff, a guest gets 404; someone else's collection cannot be changed, by staff either; deletion only with confirmation |
| forum | `./internal/store -run Forum`, `./internal/web -run ForumFlow` | a topic and its first post are one event; order by the last post, pinned ones above; a closed topic accepts no replies; hidden posts are not counted; pages of 30; a level 2 section — 403 for a guest; "News" — staff only; topics — with a confirmed e-mail, replies — for registered members |
| profile | `./internal/web -run ProfileCommunity` | published reviews and the collections the viewer may see; links to the forum and collections in the menu |
| mutations | `keepRating` turned off, a personal collection visible to all, no section level check, a critique without premoderation | each is caught by its own test |
| the whole project | `go test ./...`, `go vet ./...` | 47 tests, all pass; vet clean |
| live server | a fresh base; two accounts, the role via `user role`, the e-mail via a link from `outbox` | vote 9 → "your score: 9"; a short critique — 422 with the text; a critique → moderation → approved by staff and visible; a collection and "＋ Add" from a setting page (✓ in the box); a topic, a reply, pinning; the collection on the profile |
| page time | 20 requests in a row, `dur` from the server log | a forum topic 4–14 ms (median ~8), a setting page with reviews and the collections box 7–24 ms (~9); a write (vote, review, collection, topic) with fsync — 2–37 ms |
| width | iframe 360–1800 px in steps of 20, both styles, a guest and a signed-in member with a 32-character login, home / forum / collections — 292 measurements; 8 community pages at 375 px | no horizontal scroll; the header search is never narrower than 200 px |

Found during the checks and fixed: the header with eight items stuck out in retro (1120–1140 and from 1340 px) and in the strict style with a long login (1340–1360 px) — `d178027`; on a refused review form the text was lost — now the page is shown again with the error and the text.

Not verified: by screenshots (the browser pane was hidden); the time measurements ran with drive C: full — a write with fsync may have been slower than usual. The number of a deleted collection may go to a new collection after the journal is compacted into a snapshot — an old link would open someone else's collection (if that one is public).
