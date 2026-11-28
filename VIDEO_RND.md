# Video: uploads, the transcoder, the player

How a file uploaded by a member becomes HLS with a quality ladder, separate dub tracks and WebVTT subtitles,
and how the player plays it on `<video>` with Media Source Extensions — with the same menus as in the mockup (`../mockup/src/player.ts`, `public/player.js`).

Русская версия: [VIDEO_RU_RND.md](VIDEO_RU_RND.md). Backlog: [BACKLOG.md](BACKLOG.md), epic 4, §2, §10, §15, §17.

## 1. Scope

| in the epic | outside the epic | why |
|---|---|---|
| uploading video, dub tracks and subtitles for a film or an episode; the `upload` right (1 — premoderation, 2 — at once) | uploading pictures (posters, photos of people) | different processing; frames for posts (PERSONA) are placeholders for now |
| a job queue and a transcoder on ffmpeg: H.264 + AAC, HLS fMP4, a ladder 144…1080 within `-min/-max`, not above the source | encoding of our own without ffmpeg | "hand-written" is about the Go code; codecs are an external program whose path is configured |
| `-lazy`, `-j`, `-k`, `-webm` from `../a-lot-of.txt` | DRM, watermarks | not asked for |
| the player: MSE for HLS where there is no native HLS; dub, subtitle, quality (auto and manual) and speed menus; `?t=` | timed achievements, timecoded comments | epic ACHIEVEMENTS; the player only sends `hp:time` events |
| an "Uploads" page in the admin panel, retrying a failed job, a notification to the author | distributed workers | one process per database (§1) |

## 2. The way of a file

```mermaid
flowchart LR
    U["member: upload ≥ 1<br/>{setting}/upload"] -->|"multipart → var/uploads/<id>/source"| P{"upload = 2<br/>or staff?"}
    P -->|"no"| Q["pending<br/>Premoderation → Uploads"]
    P -->|"yes"| QU["queued"]
    Q -->|"approve"| QU
    Q -->|"reject"| X["rejected,<br/>source removed"]
    QU --> W["worker: ffprobe → ffmpeg<br/>one track at a time"]
    W -->|"done"| D["media/<slug>/<part>/…<br/>master.m3u8 rebuilt"]
    W -->|"error"| F["failed: the error text,<br/>Retry"]
    D --> N["notification to the author (§15)"]
```

| decision | why |
|---|---|
| the file is streamed from `multipart` to disk, the limit is `upload_max_mb` (4096 by default) | gigabytes must not pass through memory |
| `Upload{ID, TitleID, S, E, UserID, Kind, Dub, Lang, Label, Forced, Size, Status, Error, …}`; `Kind` — `video` / `dub` / `subs` | one record per file; the status is a state machine |
| one worker, jobs in ID order; on start `working` → `queued` | transcoding eats the processor; after a restart the job starts over |
| the source is removed after success; after an error it stays for "Retry" | disk |
| without a configured ffmpeg uploads are off, the page says why | an honest refusal is better than a queue that does not move |

## 3. What is on disk

The layout follows the mockup's `hlsUrl` and `masterPlaylist`, inside `media/<slug>/<part>/` (§10):

```
master.m3u8                       written by Go from what is in the folder
video/<h>p/index.m3u8 init.mp4 seg_000.m4s …     H.264, no sound
audio/orig/…  audio/dub-<id>/…    AAC, fMP4 segments
subs/<lang>/index.m3u8 subs.vtt   WebVTT (from .vtt or .srt)
video.mp4 | video.webm            with -j: one file with sound, faststart
```

| decision | why |
|---|---|
| video and sound are separate tracks (`EXT-X-MEDIA TYPE=AUDIO`) | dubs are added later without re-encoding the video; so it is in the mockup |
| 6 s segments, keyframes forced every 6 s in all qualities | segment boundaries match — the player switches quality between segments |
| `CODECS` in `master.m3u8` is read from `init.mp4` (`avcC`: profile, compatibility, level) | MSE needs the exact codec string, and the profile depends on the encoder |
| `BANDWIDTH` is the peak over the track's segments | the player picks a quality by it |
| ladder: 144, 240, 360, 480, 720, 1080 ∩ [`-min`, `-max`] ∩ ≤ the source height; if none fits — one quality at the source height | do not stretch a small source |
| encoder: `libx264`, else `libopenh264`; sound — `aac` | we take what the ffmpeg build has (`-encoders`) |

## 4. `-lazy`, `-j`, `-k`, `-webm`

| flag | what |
|---|---|
| `-min 144 -max 1080` | bounds of the ladder |
| `-lazy` | on upload only the lowest quality is made; the rest — when someone first opens this part's `master.m3u8` (a `fill` job); `master.m3u8` lists only finished ones |
| `-j` | one more file `video.mp4` (with the source's sound) — a direct link; without `-k` no HLS is made |
| `-k` | with `-j`: HLS is kept too ("like jut.su with kujo-jotaro — `-j -k`") |
| `-webm` | the `-j` file is `video.webm` (VP9 / VP8 + Opus); if ffmpeg has no VP9 / VP8 encoder, `serve` does not start, with a clear error |

## 5. Player

```mermaid
flowchart TB
    M["master.m3u8"] --> N{"video.canPlayType<br/>(HLS)?"}
    N -->|"yes (Safari, iOS)"| NAT["video.src = master<br/>tracks — audioTracks / textTracks"]
    N -->|"no"| MSE["MediaSource:<br/>a video SourceBuffer + an audio SourceBuffer"]
    MSE --> L["loading 30 s ahead<br/>segment by segment"]
    L --> ABR["auto: throughput<br/>of the last segments × 0.8"]
    M -.->|"no master"| MP4["video.mp4 / .webm directly"]
```

| decision | why |
|---|---|
| markup and `hp-*` classes come from the mockup (`v2.css` is already there); `<video>` instead of the frame picture | the design does not change |
| a quality change happens at the next segment boundary: a new `init.mp4`, then segments; the buffer behind is not touched | no pause; segment boundaries match (§3) |
| a dub change resets the audio buffer and loads the new track from the current time | sound is small, cheaper to re-download |
| subtitles — `<track kind="subtitles">` on `.vtt`; size — a class | the browser draws them itself |
| `?t=` — start at a second (links of quotes and posts, PERSONA) | the "moment" is already stored in seconds |
| `hp:time` / `hp:play` events on the player root | for timed achievements (epic ACHIEVEMENTS) |
| the script is `static/player.js`, no bundler and no external libraries; the CSP already allows `media-src blob:` | hand-written, no inline |

## 6. Checking without a browser

ffmpeg on the machine comes from Krita (`libopenh264`, `aac`, the `hls` muxer). The transcoder tests run if `BUNSHIN_FFMPEG` is set or ffmpeg is in `PATH`;
the source is `testsrc` + `sine` for 5 s. The rest (the queue, uploads, rights, playlists, `avcC`, srt → vtt) is tested without ffmpeg.

## 7. Order

| step | what | commits |
|---|---|---|
| 1 | `internal/media`: probe, ladder, ffmpeg arguments, `avcC`, `master.m3u8`, srt → vtt | `[feat] video: transcoder` + `[test]` |
| 2 | store `Upload`, uploading, premoderation, the worker, the admin panel, notifications; `serve` flags | `[feat] video: uploads and the queue` + `[test]` |
| 3 | the player: MSE, menus, `?t=` | `[feat] video: player` |
| 4 | `-lazy`, `-j`, `-k`, `-webm` | `[feat] video: lazy renditions and single files` + `[test]` |
| 5 | live check in a browser (1024 / 375), measurements, BACKLOG §, README, English versions | `[docs]` |

## 8. Checks and measurements (27.11.2026)

All steps of §7 are done; commits `317f5ea` … `bb7280c`. The flags `-lazy`, `-j`, `-k`, `-webm` (step 4) went into the transcoder and the queue (`317f5ea`, `625e04b`).
ffmpeg is 7.1.1 shipped with Krita (`libopenh264`, `aac`, no VP8/VP9 and no `lavfi` device: the test source is `-filter_complex testsrc…`).

| what | how | result |
|---|---|---|
| transcoder | `go test ./internal/media`; with `BUNSHIN_FFMPEG` — a real ffmpeg | the ladder and the plan (`-lazy`, `-j`, `-j -k`, `-max`); SubRip → WebVTT, foreign markup dropped, a cue going "backwards" is an error; a 640×360 8 s source → 144/240/360p, 2 segments of 6 s in every quality, the `avc1.…` codec and the size from `init.mp4`, `BANDWIDTH` grows with quality; a dub and subtitles join `master.m3u8`, a dub without video is an error; `-lazy` + `Fill` → 3 qualities; `-webm` without VP9 — a clear error |
| uploads | `./internal/web -run 'Uploads\|UploadGuards'` with a fake transcoder | a guest → sign-in, `user` — 403, without a token and with a foreign token — 403; a wrong file or a wrong episode — 422 with no record and no file on disk; `upload` = 1 — "waits for a check", in "Premoderation", a member cannot approve (403), staff approve → queue → done, the source removed, the author gets "accepted" and "done" with a link to the episode; staff — straight to the queue; `-lazy` — the source waits, the first `master.m3u8` queues the rest; an error is shown with its reason, "Retry" → done; a dub of the title's own, a foreign one — 422; .srt subtitles → `subs.vtt`; a rejected source removed; without ffmpeg — an explanation and 503 |
| mutations | no token check in the handler; no premoderation; the CSRF exemption on any multipart; `-lazy` never fills; uploading without access to the video | all are caught; the third and the fifth were not caught by any test at first — `TestUploadGuards` added (`bb7280c`) |
| whole project | `go test ./...`, `go vet ./...` | 79 tests, all pass (the transcoder — with ffmpeg too); vet without findings |
| live server | `serve -ffmpeg <Krita>`, a 1280×720 30 s source (7.7 MB), uploaded with `curl -F` as the administrator | video: 5 qualities 144–720p + sound in 28.2 s (≈0.94 of real time), 18 MB on disk; codecs `avc1.42c00c`…`avc1.42c01f`; dub 3.5 s; subtitles 3 ms; progress in "Uploads" 45 → 69 → 83 % → done |
| `-lazy -j -k` live | the same source into episode 2 | first pass 15.3 s: 144p, sound and `video.mp4` (9.7 MB, served as `video/mp4`), status "qualities 240–720p — on the first view", the source in place; the first request of `master.m3u8` → filling 23.0 s, `master.m3u8` gained 2, 3, 4, 5 qualities one by one; the source removed |
| `serve` flags | `-j -webm` with this ffmpeg; `-k` without `-j`; `-ffmpeg nowhere.exe` | "-webm: this ffmpeg build has no VP9 / VP8 or Opus encoder"; "-k and -webm go with -j"; "ffmpeg not found…" — the server does not start |
| player (the application pane's Chromium) | an episode with `?t=7`, checked through JS | MSE (`blob:`), start at 0:07, buffer 6–30 s; auto went from 144p to 720p after the first segment; playback runs; "Russian" subtitles at 7.5 s — "the second line" in the mockup's box; switching the dub to "GREEN TEA · voice-over" without a pause; manual 240p — from the next segment (`videoHeight` 240 at 14.4 s), seeking to 0 — 240p too |
| player (LibreWolf 150, the Firefox engine, 28.11.2026) | a temporary base, a 1280×720 30 s source, a dub and subtitles; a windowless browser over WebDriver BiDi, the episode from the start | MSE (`blob:`), `avc1` and `mp4a.40.2` supported, no native HLS; `play()` — playback runs; auto 144p → 720p; "Русские" subtitles at 7.5 s — "the second line"; the "GREEN TEA · dub" dub without a pause; manual 240p — `videoHeight` 240; the end — `ended`; no console errors |
| width | an episode with the player, upload, "Uploads", "Premoderation" in a frame at 1024 and 375 px | no horizontal scrolling; the player's control bar is 949 and 332 px — it fits |

Found and fixed: on Windows ffmpeg did not put `init.mp4` next to the playlist when the path had backslashes (`6b75bc8`); subtitles did not rebuild `master.m3u8` (same commit); links to an episode in notifications and the upload list led to 404 (`1d684d2`); a manual quality choice did not apply to the first segment after a seek — a race in `setVariant` (fixed before the player commit).

Accepted limitations: one worker per process; a job cut off by a restart starts over; a dub goes only onto finished video; `-webm` is unavailable with this ffmpeg.

Found 28.11.2026, the same in Firefox and Chromium: after a manual quality choice what is already buffered behind stays in the old quality — seeking to 0 after 240p showed the first segment's 144p. On 27.11 it was not visible: the episode was opened with `?t=7`, and the start was loaded anew. **Fixed** (`be782b7`): a manual choice also drops what is buffered behind the current segment; after the fix seeking to 0 gives 240p in LibreWolf and Chromium.

Not checked: Safari (native HLS — a code branch without a check); with screenshots (the application pane is hidden); video longer than 30 s and with a real scene; timed achievements — epic 8.

## 9. Finding ffmpeg and `-ffmpeg bypass` (an addition, 27.11.2026)

Before, without ffmpeg `serve` quietly started with uploads off — this was found out only in the admin panel. Now video is required by default: ffmpeg not found — `serve` does not start and explains what to do.

```mermaid
flowchart TB
    F{"-ffmpeg / ffmpeg ="} -->|"bypass"| B["uploads off,<br/>one line in the log"]
    F -->|"a path"| D["this file"]
    F -->|"not set"| S["PATH → package manager places<br/>(winget, Chocolatey, Scoop / apt, brew, snap…)"]
    D & S -->|"ffmpeg and ffprobe present,<br/>H.264 and AAC"| OK["uploads on"]
    D & S -->|"missing or unusable"| E["an error: where we looked,<br/>the install command for the manager found,<br/>-ffmpeg PATH, -ffmpeg bypass"]
```

| decision | why |
|---|---|
| without ffmpeg `serve` exits with an error; `-ffmpeg bypass` (or `ffmpeg = bypass` in `.kujojotaro`) — knowingly without video | a clear error at start is better than uploads that quietly do not work; a site without uploads (a demo, a node behind `proxy`) — one word |
| only `serve` needs ffmpeg; `user`, `compact`, `proxy`, `cache`, `merge`, `watch` do not look for it | they do not need video |
| search order: `-ffmpeg`, `.kujojotaro`, `PATH`, then known places | the first one found and usable |
| Windows: `%LOCALAPPDATA%\Microsoft\WinGet\Links`, winget packages `…\WinGet\Packages\*FFmpeg*\…\bin`, Chocolatey `%ChocolateyInstall%\bin`, Scoop `%SCOOP%\shims` (or `~\scoop\shims`), `C:\ffmpeg\bin`, `%ProgramFiles%\ffmpeg\bin` | after `winget install` ffmpeg is not on the `PATH` of an already open console — without these places the error would stay after installing |
| Linux and macOS: `/usr/bin`, `/usr/local/bin`, `/snap/bin`, `/opt/homebrew/bin`, `/home/linuxbrew/.linuxbrew/bin`, `~/.linuxbrew/bin`, `/opt/local/bin` | packages, snap, Homebrew, MacPorts |
| ffprobe — next to the ffmpeg found, else from `PATH`; a build without H.264 or AAC is an error too | found ≠ usable |
| the install command follows the first manager found: `winget install Gyan.FFmpeg`, `choco install ffmpeg`, `scoop install ffmpeg`; `sudo apt install ffmpeg`, `sudo dnf install ffmpeg-free`, `sudo pacman -S ffmpeg`, `sudo zypper install ffmpeg`, `sudo apk add ffmpeg`, `brew install ffmpeg`, `sudo port install ffmpeg`; no manager — a link to ffmpeg.org | the user copies one line |
| ffmpeg inside other programs (`%ProgramFiles%\*\bin\ffmpeg.exe`, e.g. Krita) is not taken by itself but named in the error with a ready `-ffmpeg "…"` | another program's build is unpredictable — a human decides |
| the search is a function with the OS, variables, `LookPath` and the file system replaceable | every branch is tested on one machine |

## 10. Checks of finding ffmpeg (27.11.2026)

Commits `99838a8` … `26d2328`.

| what | how | result |
|---|---|---|
| search | `go test ./internal/media -run FindFFmpeg` on a replaced machine | `PATH`; the winget link with a stale `PATH`; the winget package `Gyan.FFmpeg…\bin`; Chocolatey; Scoop; Homebrew on macOS; snap; an explicit path wins over the found one, a wrong explicit path is not replaced by the search |
| advice | `-run FFmpegAdvice` | winget before Chocolatey; Chocolatey, Scoop, apt, dnf (`ffmpeg-free`), pacman, apk, brew — by the manager found; no manager — ffmpeg.org; every error has where we looked and `-ffmpeg bypass`; ffmpeg inside Krita is not taken but named with a ready `-ffmpeg "…"` |
| mutations | without the winget place; any `ffmpeg.exe` in `Program Files` counted as bundled | the first is caught; the second is harmless — the "inside programs" list is only a hint |
| whole project | `go test ./...`, `go vet ./...` | 85 tests, all pass; test sites run with `-ffmpeg bypass` and put in a fake transcoder where needed |
| live (Windows, ffmpeg only in Krita) | `serve` without `-ffmpeg`; with a wrong path; `-ffmpeg bypass`; with the Krita path | the error below (in Russian, as the site), exit code 1, no database folder created — the search runs before the database is opened; a wrong path — "ffmpeg not found at …" with the same advice; `bypass` — "video uploads are off", the site runs; the Krita path — the site runs with uploads |

```
ошибка: ffmpeg не найден
  искали: PATH, C:\Users\…\AppData\Local\Microsoft\WinGet\Links, C:\ProgramData\chocolatey\bin, C:\Users\…\scoop\shims, C:\ffmpeg\bin, C:\Program Files\ffmpeg\bin
  установите: winget install Gyan.FFmpeg
  или укажите путь: bunshinjutsu serve -ffmpeg "C:\ffmpeg\bin\ffmpeg.exe"  (или ffmpeg = … в .kujojotaro)
  есть ffmpeg в составе другой программы: -ffmpeg "C:\Program Files\Krita (x64)\bin\ffmpeg.exe"
  или без загрузки видео: bunshinjutsu serve -ffmpeg bypass
```

Found and fixed before committing: the check first sat in `web.New`, and the error was printed after the database was opened and seeded and after the administrator warnings — now `serve` looks for ffmpeg first of all.
