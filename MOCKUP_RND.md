# The mockup: a prototype for checking UX/UI

Before the main work on the Go version, a clickable prototype was built — the "mockup". The project's documents refer to
it when they say "as in the mockup", "design comes from the mockup", "the mockup's tokens". Here is what it was, what
of it moved into Go and what did not.

Русская версия: [MOCKUP_RU_RND.md](MOCKUP_RU_RND.md). Backlog: [BACKLOG.md](BACKLOG.md).

## 1. What it is

| | |
|---|---|
| when | November 23–25, 2026, before the Go version's epics |
| built with | Bun and TypeScript with no dependencies: routing on `Bun.serve`, templates are functions returning HTML; static CSS and JS with no build step |
| size | about 5,600 lines: 9 page modules, 3 data files, 4 stylesheets, 6 scripts |
| data | made up: titles, people, studios, dubs, members with roles — in code, no database |
| behavior | the pages are real, the actions are imitated: forms answer "saved", the player plays without video |

The mockup's job was to check and work out the interface before the backend: which screens are needed, what their
addresses are, what a guest, a member and a staff member see, how the same looks on a phone. A mistake at this stage
costs a template edit, not a data migration.

```mermaid
flowchart LR
    Q["questions:<br/>who sees what,<br/>which screens"] --> M["mockup<br/>Bun, made-up data"]
    M -->|"role switcher,<br/>two styles, phone"| C{"clear?"}
    C -->|"no"| M
    C -->|"yes"| G["Go version<br/>the same addresses and markup"]
```

## 2. Three iterations

| iteration | what was checked |
|---|---|
| v1 — catalogue and setting | three catalogue views (grid, cards, an alphabetical list), hover preview, the setting, season and episode pages, editing with premoderation, uploads, sign-up with e-mail confirmation, an admin with the role × permission matrix |
| v2 — people and community | people, characters, studios and dubs; search with `key:"value"` refinements; posts and quotes on people's pages; a studio landing by eras; collections, forum, achievements |
| v3 — watching and service | "continue watching", notifications and a subscription feed, edit history, achievements for watching a moment, a mobile version with a bottom bar and sheets |

Two devices made the mockup useful for checking:

- **a role switcher** ("👁 role ▾") — the same page through the eyes of a guest, a member, a trusted member, a moderator and an administrator; this is how the permission matrix was checked before it became code;
- **two styles × two themes** — strict and retro, dark and light; this is how it was checked that the markup does not depend on the look.

## 3. What moved into Go

| from the mockup | in Go | described in |
|---|---|---|
| page addresses | the same paths: `/{kind}/{slug}/season-N/episode-M`, `/p/…`, `/c/…`, `/studio/…`, `/forum/…`, `/admin/…` | [BACKLOG.md](BACKLOG.md), part II |
| markup and styles | `html/template` templates repeat the markup; `style.css`, `v2.css`, `v3.css`, `mobile.css` are the mockup's tokens and classes; `site.css` holds the Go version's additions | `internal/web/static/` |
| the role and permission matrix | permissions with sublevels, edit presets — enforced on the server | [AUTH_RND.md](AUTH_RND.md), §2 of the backlog |
| data | made-up titles, people, studios, dubs, forum sections, achievements — the seed of an empty base | `internal/seed/` |
| the player | dub, subtitle, quality and speed menus; in Go there is real HLS behind them through Media Source Extensions | [VIDEO_RND.md](VIDEO_RND.md) |
| epics | people, reference editing, community, feed, posts, achievements, the site's look | the `*_RND.md` documents |

## 4. What stayed only in the mockup

These screens were in the prototype but were not made in Go — they are not needed for the first version or need
outside services.

| screen | why not |
|---|---|
| "Watching / Planned / Dropped" lists, an episode calendar, watching statistics | the next step after the feed; the data (`Watch`) is already there |
| watching together with a chat | needs a real-time channel |
| signing in through outside services, two-factor checks | outside dependencies; signing in with a password and e-mail is there |
| importing and exporting lists from other catalogues | other sites' formats |
| PWA, offline and downloads | not asked for in the first version |
| iframe widgets, a dashboard and reports in the admin | later, together with outside users |

## 5. Why the mockup is not published

The prototype is a tool, not a product: made-up data in code, imitated actions, markup that later moved into Go.
Everything worth keeping from it is already in this repository — in the templates, the styles, the seed and the
documents. So the mockup's code and the notes it started from stay with the author.

Wherever the documents say "mockup" or "as in the mockup", they mean this prototype.
