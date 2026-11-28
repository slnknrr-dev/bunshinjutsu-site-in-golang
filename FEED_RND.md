# Follows, the feed and notifications

How a member follows members, people, studios, collections and settings, sees what is new from them in the feed and gets notifications
on the site and by e-mail. Design and addresses come from the mockup ([MOCKUP_RND.md](MOCKUP_RND.md): `/feed`, `/notifications`; 🔔 in the header).

Русская версия: [FEED_RU_RND.md](FEED_RU_RND.md). Backlog: [BACKLOG.md](BACKLOG.md), epic 9, §6, §14.

## 1. Scope

| in the epic | outside the epic | why |
|---|---|---|
| following a member, person, studio, collection, setting ("Track") | lists "Watching / Planned / …", the calendar | a separate mockup topic (v3: lists), not about follows |
| a feed from what already exists: reviews, collections, forum topics, accepted edits, new episodes | posts and quotes of people and studios | they do not exist yet (epic PERSONA); the feed will take them as a new source |
| notifications: replies, moderation decisions, new followers, new episodes | achievements, "watch together", the digest | there are no achievements and no joint viewing; the digest is a separate mailing |
| e-mails for notifications, set per kind | unsubscribing by a link in the e-mail without signing in | it needs a signed token; in the epic — a setting in the account |

## 2. Follows

| decision | why |
|---|---|
| one entity `Follow{UserID, Target, At}`, the target is a string `u:<id>`, `p:<slug>`, `s:<slug>`, `c:<id>`, `t:<id>` | five kinds of targets without five tables; the key is `uid|target`, a repeat is the same record |
| the button is a toggle: follow / unfollow, one form `POST /follow` | like "Helpful" and the vote; works without scripts |
| any signed-in member (`User`) may follow; not oneself | a follow publishes nothing, it only builds the feed |
| a personal collection and an invisible setting (a draft) cannot be followed | the feed must not reveal what the viewer cannot see |
| the limit is 1000 follows per member | everything is in memory (§1); the feed walks the follows on every request |
| the follower count is a derived counter in `apply` | shown on the profile, person, studio and collection |

## 3. The feed

```mermaid
flowchart LR
    F["the member's follows"] --> U["u: reviews, public collections,<br/>forum topics"]
    F --> P["p: / s: accepted reference<br/>edits (RefRev)"]
    F --> C["c: the collection was updated"]
    F --> T["t: new episodes, reviews,<br/>accepted setting edits"]
    U & P & C & T --> M["merge by time,<br/>newest first, 50 per page"]
    M --> V["visibility filter:<br/>Sees, access level, public"]
```

| decision | why |
|---|---|
| the feed is not stored but built on request from existing records | the sources are already in the journal with their time; a separate copy would drift from them after moderation and hiding |
| a "new episode" comes from an accepted setting edit that raised `Aired` | episodes appear only through a setting edit now (§5) |
| visibility is checked for every item the same way as on the pages | a hidden review, a personal collection, a draft do not get into the feed |
| pages of 50 with the `before` parameter (time) | an endless feed; a time offset is stable against new items on top |

## 4. Notifications

```mermaid
sequenceDiagram
    participant A as action (web)
    participant N as notify()
    participant S as store: Notification
    participant M as e-mail
    A->>N: reply, moderation decision, follow, new episode
    N->>N: to whom? not oneself; the kind setting
    N->>S: record (op notif)
    N-->>M: an e-mail, if enabled for the kind
    Note over S: read — the event notifread{user, up to id}
```

| kind | when | to whom |
|---|---|---|
| `reply` | a reply to a comment; a reply in a forum topic | the comment's author; the topic's author (not oneself) |
| `moderation` | a review or critique accepted / rejected; a setting or reference edit accepted / rejected | the author |
| `follow` | someone followed a member | that member |
| `episode` | a tracked setting has more aired episodes | `t:` followers |

| decision | why |
|---|---|
| a notification is a record `Notification{ID, UserID, Kind, Text, Href, At}`; "read" is one event "everything up to an ID" | "Read all" does not write a hundred events; opening one is the same event with its ID if it is the last unread one, otherwise a mark of that one |
| the text is built at creation, without user markup; the link is a local path only | the template escapes; the link passes the same check as `back` |
| the last 300 per member are kept; older ones are dropped in `apply` | memory (§1) and a deterministic journal replay |
| 🔔 in the header with the unread count — in the member menu | header space is limited (widths of epic COMMUNITY §7) |
| e-mails per kind, set in the account; by default: replies and new episodes | as in the mockup; the e-mail goes asynchronously, like the e-mail confirmation (§11) |
| for a mass event (`episode`) e-mails go at most once per setting per hour per member | an edit "3 episodes aired" must not give three e-mails |

## 5. Store

| entity | key | fields |
|---|---|---|
| `Follow` | `uid|target` | UserID, Target, At |
| `Notification` | ID | UserID, Kind, Text, Href, At |
| `NotifRead` (event) | — | UserID, UpTo, One (a single ID) |
| `NotifPrefs` (in `User`) | — | Mail map[kind]bool |

Derived in `apply`: followers by target, follows by member, unread by member (`readUpTo` + the set of singly read ones).

## 6. Order

| step | what | commits |
|---|---|---|
| 1 | store: `Follow`, followers; `POST /follow`; buttons on the profile, person, studio, collection, setting | `[feat] feed: follows` + `[test]` |
| 2 | the feed `/feed`: sources, visibility, pages | `[feat] feed: the feed` + `[test]` |
| 3 | store: `Notification`, reading; `/notifications`, 🔔; hooks for replies, moderation, follows, episodes | `[feat] feed: notifications` + `[test]` |
| 4 | e-mails and settings in the account | `[feat] feed: e-mail notifications` + `[test]` |
| 5 | browser, header width, measurements, BACKLOG §, English versions | `[docs]` |

## 7. Checks and measurements (27.11.2026)

All steps of §6 are done; commits `c7d34fd` … `fe5ced8`.

| what | how | result |
|---|---|---|
| follows | `go test ./internal/store -run Follows`, `./internal/web -run FollowButtons` | toggling, follower order after the journal and the snapshot; a guest gets a sign-in link; oneself — not allowed (409, no button); a personal collection, a draft, missing targets — 400 |
| the feed | `./internal/web -run TestFeed` | a review, a public collection, a member's topic, "1 new episode aired" of a tracked setting, an accepted person edit; no personal collection and no topic of the closed club; a review that comes both through the member and through the setting — once; a hidden review disappears; pages of 50 via `before` |
| notifications | `./internal/store -run Notifications`, `./internal/web -run NotificationsFlow` | a reply to a comment (one's own reply to oneself — none), 🔔 with a count; opening marks it read and follows the link, someone else's — 404; a follower — one notification a day however often one refollows; a rejected critique with the moderator's note; a reply in a forum topic; an edit with a new episode accepted by staff — "accepted" to the author, "1 new episode aired" to the setting's follower; tabs; "Read all"; at most 300 per member, others are not affected |
| e-mails | `./internal/web -run NotificationMail` | by default — replies and episodes; a disabled kind is not sent; an unconfirmed address gets no e-mails even if enabled; two new episodes of one setting within an hour — one e-mail |
| mutations | a notification to oneself, a personal collection in the feed, an e-mail to an unconfirmed address, following a personal collection | each is caught by its own test |
| the whole project | `go test ./...`, `go vet ./...` | 53 tests, all pass; vet clean |
| live server | a fresh base, two members, e-mails confirmed by links from `outbox`, one made staff via `user role` | "Track" → "✓ Tracked"; a follow and a reply → 🔔 2; opening a notification leads to the comment; "Read all" → 0; a staff edit with a new episode → 🔔 1 for the follower, a line in the feed; in `outbox` — "You got a reply" and "New episode", no follower e-mail (off by default) |
| time | 20 requests in a row, `dur` from the server log | the feed 0.5–11 ms (median ~3.3), notifications 1.4–8 ms (~3.5), an edit that notifies the followers — 5 ms |
| width | a signed-in member with a 32-character login and 🔔: 360–1800 px in steps of 20, both styles, home / feed / notifications — 146 measurements; 4 pages at 375 px | no scroll after `2846e1e`: 🔔 added ~40 px, the compact header holds up to 1460 px, in retro up to 1700 px; the search is never narrower than 192 px |

Found and fixed: the header with 🔔 stuck out at 1420–1440 px (strict) and 1660 px (retro) — `2846e1e`; the feed said "вышло 1 новая серия" (wrong agreement) — `fe5ced8`.

Not verified: by screenshots (the browser pane was hidden); SMTP live — e-mails were checked in `outbox`. Accepted limits: feed items with the same time to the nanosecond at a page boundary may miss the next page; the "episode e-mails once an hour" limit lives in memory and resets on restart.
