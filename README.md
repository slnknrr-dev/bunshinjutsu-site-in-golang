# BunshinJutsu — the Go site

A library of films, series and doramas. The design and addresses follow the mockup — a prototype for checking UX/UI ([MOCKUP_RND.md](MOCKUP_RND.md)).
Go standard library only: no frameworks, no ORM, no external modules.

Русская версия: [README_RU.md](README_RU.md). Backlog and internals: [BACKLOG.md](BACKLOG.md).

```bash
go run ./cmd/bunshinjutsu serve            # http://localhost:8080, data in ./var; needs ffmpeg (below)
go run ./cmd/bunshinjutsu serve -ffmpeg bypass   # without video uploads
go test ./...
```

Registration on the site hands out no roles. The administrator is appointed from the command line (with `serve` stopped: the base is busy while it runs):

```bash
go run ./cmd/bunshinjutsu user add -login admin -email admin@example.org       # a new account, prints a temporary password
go run ./cmd/bunshinjutsu user role -login owner -role admin                   # one already registered on the site
```

While there is no active administrator, `serve` logs a warning with these commands on start.

The name, the logo, the tab icon, the picture for links in messengers and the colors are changed by the administrator in "Admin → Site" — without a rebuild.

While `smtp.host` is not set, e-mails (confirmation, password reset) are saved to `var/outbox/*.eml`; take the link from there.

## What is there

- The catalogue in three views with filters and previews; setting → season → episode.
- Accounts: registration with e-mail confirmation, sign-in, password reset and change, active sessions.
- Roles and rights, video access level, edit presets.
- Setting edits with premoderation, history, merging and undo; setting leads.
- People, characters, studios, dubs; `key:"value"` search; editing them with history, premoderation and undo.
- Scores and the site rating, reviews and critiques, collections, forum.
- Follows, the feed, notifications on the site and by e-mail.
- Posts and quotes on people and studio pages with frames captured from the player; the studio landing by eras.
- Comments, admin panel, premoderation.
- Own store: an event journal with fsync and a snapshot.
- Video: uploads with premoderation, ffmpeg → HLS with 144–1080p qualities, dubs and subtitles, a player with the mockup's menus.
- The look of the site from the admin panel: the name, the logo, the tab icon, the description and the picture for links (OpenGraph), accent colors, the default style and theme.
- Achievements, icons next to the name, "continue from …" and timed achievements — for a moment watched without seeking.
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

Uploading is the "▲ Upload video" button on a setting's page (the `upload` right). Processing is done by ffmpeg; without it `serve` does not start. It is looked for in `PATH` and in the places of package managers (winget, Chocolatey, Scoop, apt and others, snap, Homebrew); ffprobe — next to it. If it is not found, `serve` says where it looked and gives the install command for your system. The path can be set with `-ffmpeg` or `ffmpeg = …` in `.kujojotaro`; `-ffmpeg bypass` — a site without video uploads:

```bash
go run ./cmd/bunshinjutsu serve -ffmpeg /usr/bin/ffmpeg                 # HLS 144…1080p
go run ./cmd/bunshinjutsu serve -ffmpeg ffmpeg -min 360 -max 720 -lazy  # 360p first, the rest on the first view
go run ./cmd/bunshinjutsu serve -ffmpeg ffmpeg -j -k                    # plus one file video.mp4
```

```
var/media/<slug>/s1e2/master.m3u8              season 1 episode 2 (film/ — a film)
var/media/<slug>/s1e2/video/720p/…             H.264, fMP4 segments of 6 s
var/media/<slug>/s1e2/audio/orig|dub-<id>/…    sound and dubs
var/media/<slug>/s1e2/subs/ru/subs.vtt         subtitles
var/media/<slug>/s1e2/video.mp4                with -j
```

The player plays HLS through Media Source Extensions (Chrome, Firefox, Edge), natively in Safari, otherwise `video.mp4`. The queue's state is "Admin → Uploads".

## License

[GNU AGPL-3.0-only](LICENSE), © 2026 Yury Slinkin. Whoever runs a modified version as a service must offer its users the source code.
