# The "Site" section: name, logo, favicon, OpenGraph, colors

How the administrator changes the look of the site without a rebuild: the name and the tagline, the logo, the tab icon,
the description and the picture for links in messengers, the accent colors and the default appearance.
Before, all of it was hard-coded in `layout.html`, `static/icon.svg` and the e-mail subjects.

Русская версия: [SITE_RU_RND.md](SITE_RU_RND.md). Backlog: [BACKLOG.md](BACKLOG.md), epic 11, §20.

## 1. Scope

| in the epic | outside the epic | why |
|---|---|---|
| the name, the highlighted part of the name in the logo, the footer tagline | interface translations | the site has one language |
| a logo picture instead of the ▶ sign, optionally without the text | a logo editor | uploading a ready file is simpler |
| favicon: an own file or the sign repainted in the accent | an icon set for every platform (`apple-touch-icon`, manifest) | one PNG / SVG covers browsers; the rest — later |
| OpenGraph and `description` on every page; a setting has its own description | a poster picture for every setting | the site's posters are SVG, messengers do not show it; the common picture is taken |
| an accent for each of the three mockup looks: strict, retro light, retro dark | free editing of every token (`--page`, `--panel` …) | the accent is what sets a brand apart; backgrounds and text are matched for contrast in the mockup |
| the default appearance (style and theme) and forbidding visitors to change it | own styles besides the two of the mockup | styles come from the mockup |
| the `site_settings` permission — the administrator only | giving the permission to moderators | the look of the site is the owner's decision |

## 2. What is stored

One `Site` record — the `site` event in the journal (§1 of the backlog), the `site` field in the snapshot. An empty field is the mockup value.

| field | default | where it shows |
|---|---|---|
| `name` — the name | `BunshinJutsu` | `<title>`, the logo, `og:site_name`, e-mail subjects |
| `highlight` — the highlighted part | `Jutsu` | in the logo — on the accent plate; must be the end of the name, otherwise nothing is highlighted |
| `tagline` | "A library of films, series and doramas." | the footer |
| `description` — the site description | the tagline | `<meta name="description">`, `og:description` of pages without their own |
| `logo`, `logo_only` | none — the ▶ sign | the header and the footer |
| `favicon` | the ▶ sign on a square of the strict accent | the tab, `/favicon.ico` |
| `og_image` | none | `og:image`, `twitter:image` |
| `accent_strict`, `accent_retro_light`, `accent_retro_dark` | `#d9534f`, `#8b1e1e`, `#e0a13a` | buttons, plates, the player, accent links |
| `skin` (`strict` / `retro`), `theme` (`auto` / `dark` / `light`) | `strict`, `auto` | the first visit |
| `lock` | no | the style and theme switches are hidden, the visitor's choice does not apply |

## 3. Files

```mermaid
flowchart LR
    F["the Site form<br/>multipart, CSRF"] --> C{"type and size"}
    C -->|"logo: PNG, JPEG, GIF, SVG ≤ 512 KB<br/>favicon: PNG, SVG ≤ 256 KB<br/>link picture: PNG, JPEG ≤ 4 MB"| D["raster is decoded,<br/>re-encoded (no metadata)"]
    C -->|"anything else"| E["422, the form with an error<br/>and the text typed"]
    D --> W["var/site/&lt;kind&gt;-&lt;sha256:12&gt;.&lt;ext&gt;"]
    W --> S["the site event:<br/>the file name"]
    S --> G["GET /site/&lt;file&gt;<br/>immutable — the name changes with the content"]
```

| decision | why |
|---|---|
| raster is decoded by the standard library and re-encoded: the logo and the favicon — PNG, the link picture — JPEG (quality 88) | a broken file does not pass; metadata (a camera geotag) does not leak |
| sizes: the logo and the favicon — up to 1024 px a side; the link picture — from 200 × 200 to 4096 px | 200 × 200 is the minimum messengers show |
| SVG is accepted if the root element is `svg`; it is served with `Content-Security-Policy: default-src 'none'; style-src 'unsafe-inline'; sandbox` | in `<img>` SVG scripts do not run; a file opened directly runs nothing either |
| the file name is the content hash; the old file is removed after the event is written | cached forever, no stale copies |
| "remove" for every file — a checkbox in the form | to get the mockup sign back |

## 4. Colors

The accent is set in the form as a `#rrggbb` color (a `type=color` field). The server derives the rest from it:

| token | how |
|---|---|
| `--accent` | as set |
| `--accent-2` (pressed, borders) | the same color, 15 % darker |
| `--accent-ink` (text on the accent) | white or the dark `#17120d` — by the accent's lightness (relative luminance > 0.45 → dark) |

The override is a `<style>` block in `<head>` after the style files, only for the accents set:
`:root[data-skin="strict"][data-theme] {…}` and `:root[data-skin="retro"][data-theme="light"] {…}`.
The selectors are no weaker than the mockup's (`:root[data-skin][data-theme]`) and come later — they win without `!important`.
Values are checked with a regular expression before they are written; they reach the template as a `template.CSS` built by the server.

## 5. The default appearance

```mermaid
flowchart TB
    H["&lt;html data-skin=… data-theme=…<br/>data-site-theme=auto|dark|light data-lock&gt;"] --> B["boot.js before painting"]
    B --> L{"data-lock?"}
    L -->|"yes"| D["the site's style and theme;<br/>auto → the system theme"]
    L -->|"no"| P{"the visitor's choice<br/>in localStorage?"}
    P -->|"yes"| U["the visitor's choice"]
    P -->|"no"| D
```

With `lock` the switches in the header and in the mobile menu are not rendered.

## 6. OpenGraph

| tag | value |
|---|---|
| `og:site_name` | the name |
| `og:title` | the page title |
| `og:description`, `description` | the page description, else the site description; at most 200 characters |
| `og:type` | `video.movie` / `video.tv_show` / `video.episode` on a setting, a season and an episode; otherwise `website` |
| `og:url` | `base_url` + the path (without the query) |
| `og:image`, `twitter:card=summary_large_image` | the link picture, if set; without it — `twitter:card=summary` and no `og:image` |

A setting's description is its description field cut at a word. Pages of drafts and closed settings answer a guest with 404 — nobody outside sees their tags.

## 7. Permissions and checks

| what | how |
|---|---|
| permission | the new `site_settings` ("Site look"), group "Administration", the administrator only |
| addresses | `GET /admin/site`, `POST /admin/site` (multipart up to 4 MB a file; CSRF is checked by the common middleware, as for player frames), `GET /site/{file}`; `/favicon.ico` → the current icon (302) |
| a form with an error | 422, the typed values are kept, files are not |
| tests | an end-to-end scenario: a moderator gets 403; the administrator changes the name, the accent, uploads a logo, a favicon and a link picture; the home page and a setting show the name, `<style>` with the accent, OG tags; `/site/…` serves the files; `lock` hides the switches; a wrong color and file — 422; an e-mail comes with the new name in the subject |

## 8. Checks (27.11.2026)

Commits `6bc33aa` … `ad9e190`.

| what | how | result |
|---|---|---|
| store | `go test ./internal/store -run Site` | the `site` record is restored from the journal and from the snapshot after `compact` |
| end-to-end | `go test ./internal/web -run SiteSettings` | a moderator: 403 on `GET` and `POST`; six wrong forms (color `red;}body{…`, style `neon`, not a picture, a 100 × 100 link picture, JPEG as the icon, HTML as SVG) — 422, nothing saved, the typed name in place; saving — the name in `<title>`, the logo, the footer, `og:*` and the password reset e-mail subject; yellow `#ffd700` gets dark text and `#d8b600`; the SVG logo is served with `sandbox` and without a cookie; `/site/..%2Fdb%2Fjournal.log` — 404; replacing and "remove" delete the old files, the `var/site` folder ends up empty |
| mutations | 8 changes to `site.go`: without the color check, the file name check, the permission, SVG at all and its root, the 200 px minimum, CSP on SVG, removing old files | all 8 are caught |
| whole project | `go test ./...`, `go vet ./...` | 87 tests, all pass |
| live (Chrome, a temporary base, `-ffmpeg bypass`) | the form through `fetch`: a green accent, an icon and a picture from canvas; then retro, light, lock, an SVG logo; 1440 and 375 px | the `#2e8b57` accent on buttons and plates; the lock overrides the visitor's choice from `localStorage` (`strict`/`dark` → `retro`/`light`), no switches either in the header or in the mobile menu; no horizontal scrolling |

Found and fixed before committing:
- at 375 px the form went 50 px past the right edge: the grid cell did not shrink below the file input — `min-width: 0` (`ad9e190`);
- `/favicon.ico` set the CSRF cookie, as a page does — added to the file addresses.

A difference from the design: the form's CSRF is checked by the common middleware, not by the handler on the first field — the files are small, streaming is not needed.
