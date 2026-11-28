# Pictures: posters, stills, photos — and a public domain demo

How a setting gets a real poster and stills, and a person, a character and a studio a photo or a logo.
Before, every picture of the site was drawn by the server: an SVG with the name on a colored background (`/poster/…svg`, `/img/…svg`).
That was enough for a catalogue of made-up titles; for real films the picture matters more than the text.

The second part is the demo: a set of public domain films, serials, cartoons and anime with stills from
Wikimedia Commons. The README screenshots are made from it.

Русская версия: [PICTURES_RU_RND.md](PICTURES_RU_RND.md). Backlog: [BACKLOG.md](BACKLOG.md), epic 12, §21.

## 1. Scope

| in the epic | outside the epic | why |
|---|---|---|
| a setting's poster and up to 6 stills | stills for every episode | the setting's stills cover the episode, season and character hero pages |
| a photo of a person and a character, a studio logo | several photos per role, as in the mockup | one photo does the job of "recognize by the picture" |
| a source line ("Wikimedia Commons, public domain") | storing a license for every file | one line per record's set of pictures |
| upload by staff with the `pictures` permission | upload by members with premoderation | pictures are the face of the catalogue; text edits stay with the community |
| shrinking and re-encoding to JPEG on the server | WebP, AVIF, `srcset` | the Go standard library writes only JPEG, PNG and GIF |
| `tools/demo` — building a demo base from a Commons list | demo files in the repository | the pictures are reproduced from the list, like Clipper's corpus |

## 2. What is stored

One `Picture` record per "kind × slug" pair — the `picture` event in the journal, the `pictures` field in the snapshot.
Setting edits (§5 of the backlog) do not touch the record: undoing the text does not undo the poster.

| field | what |
|---|---|
| `kind` | `title`, `person`, `char`, `studio` |
| `slug` | the record's slug |
| `main` | a setting's poster, a person's and a character's photo, a studio's logo — a file name in `var/pics` |
| `stills` | a setting's stills, up to 6 |
| `credit` | the source line, up to 200 characters |
| `updated`, `by` | when and who |

A record with neither `main` nor `stills` is removed.

## 3. Where it shows

The picture addresses in the templates do not change: `/poster/{slug}.svg` and `/img/{kind}/{slug}.svg` stay the entry point.
If a picture is uploaded, the answer is a `302` to the file; if not — the old SVG.

```mermaid
flowchart LR
    T["template:<br/>/poster/slug.svg?wide=1&amp;f=2"] --> H{"is there a Picture?"}
    H -->|"no"| S["SVG, as before"]
    H -->|"poster / still"| R["302 → /pics/&lt;sha12&gt;.jpg"]
    R --> F["the file, immutable"]
```

| address | without a picture | with a picture |
|---|---|---|
| `/poster/{slug}.svg` | an SVG poster | the poster (`main`); no poster — the first still |
| `/poster/{slug}.svg?wide=1&f=N` | a wide SVG, the hue by `N` | still `N`, cycling; no stills — the poster is not put in, SVG |
| `/img/person/{slug}.svg`, `/img/char/…`, `/img/studio/…` | an SVG portrait / logo | `main` |

So the pictures reach every place at once: catalogue tiles, hover previews, search suggestions, a setting's stills,
the player's cover, a character's hero, stills in posts. On a setting's and a person's page, under the stills or the photo,
there is the source line. A setting's poster becomes its `og:image`.

The `302` answer is cached for an hour, like the SVG; the file — forever (the name changes with the content).

## 4. Upload

`GET / POST /admin/pictures/{kind}/{slug}` — a form: the main file, stills (several files at once), the source line,
"remove" checkboxes. The "🖼 Pictures" link — on the record's page for those who have the permission.

| decision | why |
|---|---|
| the `pictures` permission ("Pictures"), group "Settings", for the moderator and the administrator | staff already edit everything (`edit_all`); a separate permission — to grant it without the rest |
| PNG, JPEG, GIF up to 8 MB, from 100 px on the shorter side | enough for scans and stills; under 100 px it is an icon, not a picture |
| shrinking on the server by area: a poster into a 600 × 900 frame, a photo and a logo — 600 × 600, a still — 1280 × 720 | a catalogue tile cannot carry a four-megabyte scan; no outside libraries |
| re-encoding to JPEG, quality 85, no metadata | as the link picture in the "Site" section (SITE_RND §3) |
| the name is the first 12 characters of the content's sha256; the old file is removed after the event is written | cached forever, no stale copies |
| CSRF — the common middleware, multipart up to 8 MB a file and 40 MB a form | as in the "Site" section |

## 5. A public domain demo

`go run ./tools/demo -r DIR` builds an empty base: titles, people, studios, makers, stills and posters.
The list is `tools/demo/demo.json`: for every record — a Russian name and a description in our own words, the year, the country,
the genres, the makers and the file names on Wikimedia Commons. The pictures are downloaded through the Commons API as a scaled copy
(`iiurlwidth`), go the same way as an upload from the form (§4) and are cached in `-cache DIR`, so a second build
does not go to the network.

| kind | what is in the demo |
|---|---|
| films | silent cinema of 1902–1927 (Méliès, Murnau, Lang, Wiene, Chaplin, Keaton, Lloyd), "His Girl Friday", "Night of the Living Dead", Japanese cinema of 1948–1950 |
| serials | film serials of 1914–1916: "Les Vampires", "The Perils of Pauline" |
| cartoons | "Gertie the Dinosaur", "Felix the Cat" |
| anime | "Namakura Gatana" (1917), "Momotaro: Sacred Sailors" (1945) |

Selection: a file on Commons marked as public domain (Public domain, PD-old, PD-US-no-notice, PD-Japan-film),
a poster or a still of the film itself, not a photo of a museum or a poster on a wall. Every record's source line is `Wikimedia Commons`
and the file's author, if given.

The video is one: "Namakura Gatana" (1917, about 4 minutes), a scaled copy from Commons. It is loaded through the usual
upload (§18 of the backlog) and checks the player and the "📸" stills on a real scene. The demo files — pictures and video — are not
part of the repository; the repository holds only the list and the screenshots.

## 6. Checks

| what | how |
|---|---|
| store | `Picture` survives the journal and the snapshot; an empty record is removed |
| processing | shrinking keeps proportions and does not enlarge; a PNG with transparency — on white; a broken file, 50 × 50 and HTML — an error |
| end-to-end | a member without the permission — 403; a moderator uploads a poster, 3 stills and a source line; `/poster/…svg` — 302 to `/pics/…jpg`, `?wide=1&f=4` — still 2 (cycling); a person's photo — at `/img/person/…svg`; the source line on the page; "remove" — SVG again, files deleted; `/pics/../db` — 404 |
| mutations | without the permission check, without the file name check, without removing old files, a still not cycling |
| live | the demo base: catalogue, setting, episode with the player, person, search, phone — the README screenshots |

## 7. Checks (28.11.2026)

Commits `353fc5a` … `afb2251`.

| what | how | result |
|---|---|---|
| store | `go test ./internal/store -run Pictures` | the record is restored from the journal and from the snapshot after `compact`; a record without files is removed; the seventh still is dropped |
| processing | `go test ./internal/pics` | 2000 × 1000 → 1280 × 640 in the still frame, 1000 × 3000 → 300 × 900 in the poster frame, 400 × 300 is not enlarged; transparent — white, a checker — grey; HTML, 50 × 50, a cut PNG and a file over 8 MB — an error; the same content — one name |
| end-to-end | `go test ./internal/web -run Pictures` | a member — 403 on `GET` and `POST`, nothing saved; an unknown setting and kind — 404; HTML instead of a poster and 7 stills — 422; a 1200 × 1800 poster is served as 600 × 900, `image/jpeg`, `immutable`, no cookie; `/poster/…svg` — 302 to the poster, `?wide=1&f=4` — the second still of three, `f=-3` — the first; without a poster — the first still; a person's photo — at `/img/person/…svg`; the source line and `og:image` on the page, the "🖼 Pictures" link — only for staff; "remove" — SVG again, the `pics` folder empties; `/pics/..%2Fdb%2Fjournal.log` and other names — 404 |
| mutations | 6 changes to `pictures.go`: without the permission check, without the file name check, old files are not removed, a still not cycling, no stills limit, no first-still fallback | all 6 are caught; the last one was at first caught by no test — a "no poster — the first still" check was added |
| whole project | `go test ./...`, `go vet ./...` | 94 tests, all pass; vet is clean |
| demo | `go run ./tools/demo -r DIR` | 20 titles, 31 people, 17 studios, 5 characters, 103 pictures (9.9 MB) in 1 min 32 s; again from the cache — in seconds; not one skip |
| demo video | "Namakura Gatana", a Commons 480p VP9 copy (27.7 MB, 4:18) through `/upload` | 144–480p, sound; the player in Chromium and LibreWolf; "📸" in Chromium — a real frame |
| screenshots | windowless LibreWolf over WebDriver BiDi: 1280 × 860 and 390 × 844 (×2) | 13 shots in `docs/img`: catalogue, setting, player, person, character, search, retro, phone, the pictures form |

Found and fixed along the way:
- by default the catalogue cut off everything older than 1980: the slider's ends read "earlier" and "later", but the filter took them as bounds (`65978b1`, a test in `TestFilter`);
- unset KinoPoisk and IMDb ratings were shown as "0.0" — now they are not shown (`ca789bd`);
- in LibreWolf "📸" sent striped noise to the server: anti-fingerprinting spoofs the canvas pixels. The player now draws a red square, reads it back and on a mismatch explains why no frame was taken (`e1c8af0`). In Chromium the frame is taken as before.

A difference from the design: the 40 MB form limit is not introduced — the common middleware parses the multipart before the handler; every file is checked (8 MB), as in the "Site" section.
