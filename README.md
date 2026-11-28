# BunshinJutsu

[![test](https://github.com/slnknrr-dev/bunshinjutsu-site-in-golang/actions/workflows/test.yml/badge.svg)](https://github.com/slnknrr-dev/bunshinjutsu-site-in-golang/actions/workflows/test.yml)
[![release](https://github.com/slnknrr-dev/bunshinjutsu-site-in-golang/actions/workflows/release.yml/badge.svg)](https://github.com/slnknrr-dev/bunshinjutsu-site-in-golang/releases)
[![code: AGPL-3.0](https://img.shields.io/badge/code-AGPL--3.0-blue.svg)](LICENSE)
[![Go 1.27](https://img.shields.io/badge/Go-1.27-00add8.svg)](https://go.dev/dl/)
[![standard library only](https://img.shields.io/badge/dependencies-0-brightgreen.svg)](go.mod)
[![Ko-fi](https://img.shields.io/badge/Ko--fi-slnknrr-FF5E5B?logo=ko-fi&logoColor=white)](https://ko-fi.com/slnknrr)
[![PayPal](https://img.shields.io/badge/PayPal-slnknrrdev-00457C?logo=paypal&logoColor=white)](https://paypal.me/slnknrrdev)

**An online library of films, series, anime and doramas with a community — in a single Go executable.**
A catalogue and a player, people and studios, edits with premoderation, reviews, collections, a forum, a feed and achievements.
Video is cut by ffmpeg into HLS with a quality ladder, dubs and subtitles; it is played by our own MSE player.
Go standard library only: no frameworks, no ORM, no database server and no frontend build step.

<table>
<tr>
<td><img src="docs/img/catalog.jpg" alt="catalogue" width="400"></td>
<td><img src="docs/img/setting.jpg" alt="setting" width="400"></td>
</tr>
<tr>
<td align="center">the catalogue</td>
<td align="center">a film page: poster, details, stills</td>
</tr>
<tr>
<td><img src="docs/img/player.jpg" alt="player" width="400"></td>
<td><img src="docs/img/person.jpg" alt="person" width="400"></td>
</tr>
<tr>
<td align="center">the player: HLS, qualities, speed</td>
<td align="center">a person: roles and filmography</td>
</tr>
<tr>
<td><img src="docs/img/retro-light.jpg" alt="retro, light theme" width="400"></td>
<td><img src="docs/img/search.jpg" alt="search" width="400"></td>
</tr>
<tr>
<td align="center">the "retro" style, light theme</td>
<td align="center">search <code>режиссёр:"Акира Куросава"</code> (director)</td>
</tr>
</table>

<p align="center">
<img src="docs/img/mobile-home.jpg" alt="phone: home" width="200">
<img src="docs/img/mobile-setting.jpg" alt="phone: a serial" width="200">
</p>

Two styles (strict and retro), dark and light themes, a mobile version with a bottom bar and sheets. The interface is in Russian.
The screenshots show a demo of public domain films with stills from Wikimedia Commons ([below](#a-public-domain-demo)).

Русская версия: [README_RU.md](README_RU.md). Backlog and internals: [BACKLOG.md](BACKLOG.md).

| | |
|---|---|
| language | Go 1.27, standard library only, about 22,000 lines |
| storage | our own: state in memory, an event journal with fsync and a snapshot |
| pages | `html/template`, CSS and JS with no build step, CSP without inline scripts |
| video | ffmpeg → HLS fMP4 144–1080p, separate dub tracks, WebVTT; an MSE player |
| network | the standard library HTTP server, TLS, a relay and a mirror (`proxy`, `cache`) |
| license | [AGPL-3.0-only](LICENSE) |

---

## Who it is for

- **A club of film, anime or dorama lovers.** A catalogue with people and studios, reviews, collections, a forum and a feed — all on your own server, without someone else's platform.
- **An archive and a film library.** Your own video, dubs and subtitles: uploads with premoderation, a transcoder, a player with quality and track choice.
- **A community that keeps the catalogue.** Setting and reference edits — with history, merging, undo and premoderation; a setting has leads.
- **Developers and students.** A mid-sized site in plain Go: an own store with a journal, permissions with sublevels, an HLS transcoder, an MSE player with no libraries. Every decision is described in the `*_RND.md` documents — with the rejected paths and measurements.

```mermaid
flowchart LR
    U1[browser] & U2[phone] --> N["NGINX or --tls-cert<br/>:443"]
    N --> S["bunshinjutsu serve<br/>:8080"]
    S --> V[("var/:<br/>db · media · pics")]
    S --> F["ffmpeg<br/>upload queue"]
    F --> V
```

## Quick start

### A ready-made build

Download the archive for your system from the [Releases](https://github.com/slnknrr-dev/bunshinjutsu-site-in-golang/releases) page, unpack it and run:

| archive | system |
|---|---|
| `bunshinjutsu-<version>-linux-amd64.tar.gz` | Linux x86_64, any distribution (a static file) |
| `bunshinjutsu-<version>-linux-arm64.tar.gz` | Linux ARM64: Raspberry Pi 4/5, ARM servers |
| `bunshinjutsu-<version>-windows-amd64.zip` | Windows 10+ x86_64 |
| `bunshinjutsu-<version>-windows-arm64.zip` | Windows 11 ARM64 |

```bash
./bunshinjutsu user add -login admin -email admin@example.org   # the first administrator, prints a temporary password
./bunshinjutsu serve                                             # http://localhost:8080, data in ./var
./bunshinjutsu version
```

ffmpeg is not in the archive: `serve` finds an installed one or suggests the install command; `-ffmpeg bypass` — no video.
Checksums are in `SHA256SUMS.txt` next to the archives. How releases are made — [DEVOPS_RND.md](DEVOPS_RND.md).

### From source

You need [Go 1.27](https://go.dev/dl/) and an ffmpeg with H.264 and AAC (`-ffmpeg bypass` — a site without video uploads).

```bash
git clone https://github.com/slnknrr-dev/bunshinjutsu-site-in-golang
cd bunshinjutsu-site-in-golang
go build -o bin/bunshinjutsu ./cmd/bunshinjutsu
bin/bunshinjutsu user add -login admin -email admin@example.org   # the first administrator, prints a temporary password
bin/bunshinjutsu serve                                             # http://localhost:8080, data in ./var
```

An empty base is filled with a made-up catalogue (the seed) — so there is something to look at. Signing up on the site grants no roles:
the administrator is appointed from the command line (with `serve` stopped — the base is busy while it runs).
While there is no active administrator, `serve` prints a warning with the commands at start.

```bash
bin/bunshinjutsu user role -login owner -role admin   # someone already signed up on the site
go test ./... && go vet ./...
```

While `smtp.host` is not set, e-mails (confirmation, password reset) are saved to `var/outbox/*.eml` — take the link from there.

## A public domain demo

Instead of the made-up catalogue you can build a base of real films whose rights have expired: silent cinema, film serials
of the 1910s, the first cartoons and anime, Japanese cinema of the 1940s. Posters, stills and photos come from Wikimedia Commons.

```bash
go run ./tools/demo -r ./var-demo -cache ./demo-cache                 # ~1.5 min, 20 titles, 31 people, 103 pictures
bin/bunshinjutsu user add -r ./var-demo -login admin -email admin@example.org
bin/bunshinjutsu serve -r ./var-demo
```

| kind | in the demo |
|---|---|
| films | "A Trip to the Moon", "The Cabinet of Dr. Caligari", "Nosferatu", "The Kid", "Metropolis", "The General", "Sherlock Jr.", "The Phantom of the Opera", "His Girl Friday", "Night of the Living Dead", "Rashomon", "Late Spring", "Drunken Angel" … |
| serials | "Les Vampires" (1915), "The Perils of Pauline" (1914) |
| cartoons | "Gertie the Dinosaur", "Felix the Cat" |
| anime | "Namakura Gatana" (1917), "Momotaro: Sacred Sailors" (1945) |

The list with sources — [tools/demo/demo.json](tools/demo/demo.json); how the files were chosen — [PICTURES_RND.md](PICTURES_RND.md) §5.
The demo downloads no video: to try the player, upload any clip with the "▲ Выложить видео" button — on the screenshots it is
"Namakura Gatana" from Commons.

## Features

| area | what is there |
|---|---|
| catalogue | three views (grid, cards, alphabetical), filters and sorting, hover preview; setting → season → episode |
| accounts | sign-up with e-mail confirmation, sign-in, password reset and change, active sessions |
| permissions | roles, permissions with sublevels, a video access level, edit presets |
| edits | settings and reference data — with premoderation, history, three-way merging and undo; setting leads |
| people | people, characters, studios, dubs; `key:"value"` search: director, actor, seiyu, studio, dub … |
| pictures | a setting's poster and stills, a person's and a character's photo, a studio logo; the server shrinks and re-encodes |
| community | scores and the site rating, reviews and critiques, collections, a forum, comments |
| feed | following members, people, studios, collections, settings; notifications on the site and by e-mail |
| posts | posts and quotes on people's and studios' pages with frames taken in the player ("📸"); a studio landing by eras |
| video | upload with premoderation → ffmpeg → HLS 144–1080p, dubs, subtitles; a player with dub, subtitle, quality and speed menus |
| achievements | achievements, name icons, "continue from …", achievements for a moment watched without seeking |
| look | name, logo, tab icon, OpenGraph, accent colors, the default style and theme — from the admin |
| command line | `proxy` — a relay, `cache` — a lazy file mirror, `merge` — moving files, `watch` — what is new on the site, line by line |

Details — part II of [BACKLOG.md](BACKLOG.md).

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

The backup is the data folder (`var/`): the journal, the snapshot, video, pictures.

## Video

Uploading is the "▲ Выложить видео" button on a setting page (the `upload` right). Processing is done by ffmpeg; without it `serve` does not start.
It is looked up in `PATH` and in package manager places (winget, Chocolatey, Scoop, apt and others, snap, Homebrew); ffprobe — next to it.
If it is not found, `serve` prints where it looked and the install command for your system. The path can be set with `-ffmpeg` or `ffmpeg = …`
in `.kujojotaro`; `-ffmpeg bypass` — a site without video uploads:

```bash
bin/bunshinjutsu serve -ffmpeg /usr/bin/ffmpeg                 # HLS 144…1080p
bin/bunshinjutsu serve -ffmpeg ffmpeg -min 360 -max 720 -lazy  # 360p first, the rest on the first view
bin/bunshinjutsu serve -ffmpeg ffmpeg -j -k                    # plus one video.mp4 file
```

```
var/media/<slug>/s1e2/master.m3u8              season 1 episode 2 (film/ — a film)
var/media/<slug>/s1e2/video/720p/…             H.264, 6 s fMP4 segments
var/media/<slug>/s1e2/audio/orig|dub-<id>/…    sound and dubs
var/media/<slug>/s1e2/subs/ru/subs.vtt         subtitles
var/media/<slug>/s1e2/video.mp4                with -j
```

The player plays HLS through Media Source Extensions (checked in Chrome and Firefox), natively in Safari, otherwise `video.mp4`.
The queue's state — "Admin → Uploads".

## Relay, mirror, watcher

```bash
bunshinjutsu proxy site-a:8080 site-b:8080 -addr :8081 -s SECRET   # round robin, sticky node, signed address
bunshinjutsu cache https://example.org -w ./mirror -addr :8081    # keeps public files, serves them with Range
bunshinjutsu merge ./mirror ./var                                   # media/ files from the mirror to your site (-n — report only)
bunshinjutsu watch https://example.org -every 60s                    # what is new on the site — a line in stdout
```

A site behind `proxy -s` needs the same secret: `proxy_secret` in `.kujojotaro` or `BUNSHIN_PROXY_SECRET` — otherwise the address from the headers is not accepted.

## How it works

```mermaid
flowchart LR
    R[request] --> M["middleware:<br/>member, CSRF, achievements"]
    M --> H["handler<br/>internal/web"]
    H --> P{"perm:<br/>role × permission"}
    P --> S[("store: state in memory")]
    S -->|"event"| J[("JSON lines journal<br/>fsync")]
    J -.->|"compact"| N[("snapshot")]
    H --> T["html/template"]
    U[upload] --> Q["queue → ffmpeg → HLS"]
```

All state is in memory; every change is an event in the journal, written before the answer. At start the snapshot and the journal's tail
rebuild the state. The reference set for search and the catalogue is cached and rebuilt only after edits.

## Documentation and research

Every epic is first described (the design and diagrams), then built, then checked — with commands, numbers and the bugs found.

| document | about |
|---|---|
| [MOCKUP_RND.md](MOCKUP_RND.md) | the prototype for checking UX/UI: what of it moved into Go |
| [AUTH_RND.md](AUTH_RND.md) | the first administrator from the command line, protecting the last admin |
| [PEOPLE_RND.md](PEOPLE_RND.md) | people, characters, studios, `key:"value"` search, large data |
| [REFEDIT_RND.md](REFEDIT_RND.md) | editing reference data: history, merging, undo, premoderation |
| [COMMUNITY_RND.md](COMMUNITY_RND.md) | scores, reviews, collections, the forum |
| [FEED_RND.md](FEED_RND.md) | follows, the feed, notifications |
| [PERSONA_RND.md](PERSONA_RND.md) | posts, quotes, frames from the player, the studio landing |
| [VIDEO_RND.md](VIDEO_RND.md) | the transcoder, HLS, the MSE player; checks in Chrome and Firefox |
| [ACHIEVEMENTS_RND.md](ACHIEVEMENTS_RND.md) | achievements, icons, timed achievements |
| [CLI_RND.md](CLI_RND.md) | `proxy`, `cache`, `merge`, `watch` |
| [SITE_RND.md](SITE_RND.md) | the site's look from the admin |
| [PICTURES_RND.md](PICTURES_RND.md) | posters, stills, photos; a public domain demo |
| [DEVOPS_RND.md](DEVOPS_RND.md) | building, CI in GitHub Actions, releases for Linux and Windows |
| [BACKLOG.md](BACKLOG.md) | backlog and engineering log: what is not done or verified, the reference by section |

## Support the project

BunshinJutsu is a one-author project. The site already works as a whole: the catalogue, the player, edits, the community. But it has
a "not done and not verified" list: Safari and the iPhone, "Watching / Planned / Dropped" lists, an episode calendar, watching
together, signing in through outside services.

If the idea resonates — your own cinema and club without someone else's platform, a catalogue kept by its community — help it grow:

- ⭐ star the repository — that is how the people who need it will find it;
- 🧭 tell how you use it: an issue with your case is worth more than any plan;
- 🛠 pick an item from "Not checked" in [BACKLOG.md](BACKLOG.md) or from what stayed only in the mockup ([MOCKUP_RND.md](MOCKUP_RND.md) §4) — and do it;
- ☕ support it with a donation — every donation turns into hours of work on this list.

**[☕ Ko-fi](https://ko-fi.com/slnknrr) · [PayPal](https://paypal.me/slnknrrdev)**

## License

- Code — [GNU AGPL-3.0-only](LICENSE), © 2026 Yury Slinkin. Whoever runs a modified version as a service must offer its users the source code.
- The demo pictures and the stills on the screenshots (`docs/img/`) are public domain films and photos from Wikimedia Commons; the list of files — [tools/demo/demo.json](tools/demo/demo.json). The pictures themselves are not part of the repository and are downloaded by `tools/demo`.
