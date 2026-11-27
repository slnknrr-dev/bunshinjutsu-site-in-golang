# BunshinJutsu — the Go site

A library of films, series and doramas. The design and addresses follow the mockup (`../mockup`, Bun).
Go standard library only: no frameworks, no ORM, no external modules.

Русская версия: [README_RU.md](README_RU.md). Backlog and internals: [BACKLOG.md](BACKLOG.md).

```bash
go run ./cmd/bunshinjutsu serve            # http://localhost:8080, data in ./var
go test ./...
```

Registration on the site hands out no roles. The administrator is appointed from the command line (with `serve` stopped: the base is busy while it runs):

```bash
go run ./cmd/bunshinjutsu user add -login admin -email admin@example.org       # a new account, prints a temporary password
go run ./cmd/bunshinjutsu user role -login owner -role admin                   # one already registered on the site
```

While there is no active administrator, `serve` logs a warning with these commands on start.

While `smtp.host` is not set, e-mails (confirmation, password reset) are saved to `var/outbox/*.eml`; take the link from there.

## What is there

- The catalogue in three views with filters and previews; setting → season → episode.
- Accounts: registration with e-mail confirmation, sign-in, password reset and change, active sessions.
- Roles and rights, video access level, edit presets.
- Setting edits with premoderation, history, merging and undo; setting leads.
- People, characters, studios, dubs; `key:"value"` search; editing them with history, premoderation and undo.
- Scores and the site rating, reviews and critiques, collections, forum.
- Follows, the feed, notifications on the site and by e-mail.
- Posts and quotes on people and studio pages, the studio landing by eras.
- Comments, admin panel, premoderation.
- Own store: an event journal with fsync and a snapshot.
- Command-line modes: the `proxy` relay, the lazy file mirror `cache`, moving files with `merge`, the `watch` watcher.

Details — Part II of [BACKLOG.md](BACKLOG.md); research — `*_RND.md`.

## Configuration

`serve` flags: `-c file`, `-addr :8080`, `-r ./var`, `-base-url https://…`, `--tls-cert`, `--tls-key`, `-no-seed`.
The `.kujojotaro` file (looked up in the current folder):

```ini
addr      = :8080
root      = ./var
base_url  = https://example.org
smtp.host = smtp.example.org
smtp.port = 587
smtp.user = robot@example.org
smtp.from = BunshinJutsu <robot@example.org>
smtp.tls  = starttls      # starttls | tls | none
# the password is better passed via BUNSHIN_SMTP_PASS
```

## Relay, mirror, watcher

```bash
bunshinjutsu proxy site-a:8080 site-b:8080 -addr :8081 -s SECRET   # round robin, sticky node, signed address
bunshinjutsu cache https://example.org -w ./mirror -addr :8081    # keeps public files, serves them with Range
bunshinjutsu merge ./mirror ./var                                   # media/ files from the mirror onto your site (-n — report only)
bunshinjutsu watch https://example.org -every 60s                    # what is new on the site — a line to stdout
```

A site behind `proxy -s` needs the same secret: `proxy_secret` in `.kujojotaro` or `BUNSHIN_PROXY_SECRET` — otherwise the address from the headers is not accepted.

## Video

```
var/media/<slug>/film/master.m3u8        film
var/media/<slug>/s1e2/master.m3u8        season 1 episode 2
var/media/<slug>/s1e2/video.mp4          fallback MP4
```

HLS plays natively in Safari, iOS and Android. Desktop Chrome and Firefox need an MSE player (epic VIDEO); MP4 is used for now.
