# Command-line modes: proxy, cache, merge, watch

How the single `bunshinjutsu` binary, besides `serve`, becomes a relay for the site, a lazy mirror of its files,
a mover of what was accumulated between mirrors and sites, and a watcher of what is new on the site. The author's source notes are not published ([MOCKUP_RND.md](MOCKUP_RND.md) §5).

Русская версия: [CLI_RU_RND.md](CLI_RU_RND.md). Backlog: [BACKLOG.md](BACKLOG.md), epic 6, §3, §10, §11.

## 1. Scope

| in the epic | outside the epic | why |
|---|---|---|
| `proxy` — a relay for one or more sites: round robin, skipping dead ones, with a "sticky" node for sessions | balancing over a shared store | the database is one folder per process (§1); nodes have their own accounts, so a member is pinned to a node |
| `-s SECRET` for `proxy` and `proxy_secret` for `serve`: the site trusts the signed client address | an unsigned `X-Forwarded-For` header | without a signature anyone could put in someone else's address and get around the sign-in limits (§3) |
| `cache` — a `proxy` that lazily keeps public files (`/media`, `/poster`, `/static`) and serves them from disk, with Range | keeping pages | pages depend on who is signed in; only what the site itself marked `public` may be kept |
| `merge` — moving accumulated `media/` files between a mirror and a site's folder in either direction | merging databases | the database is the event journal of one process; merging members and edits is a separate topic |
| `watch` — polling `/changes.json` and printing what is new to stdout as lines | push notifications, signing in as a member | a public stream is enough to "watch if something new happens on the site" |
| | `-webm`, `-j`, `-k`, `-min/-max/-lazy` | that is the transcoder — epic VIDEO |
| | `-pwd -phc -l`, "git-like" | undescribed in the notes; we do not invent them |

## 2. How it fits together

```mermaid
flowchart LR
    U["viewer"] --> C["bunshinjutsu cache<br/>-w ./mirror"]
    C -->|"file present"| D[("./mirror/media …")]
    C -->|"missing: anonymous GET,<br/>Cache-Control: public"| O1["serve A"]
    C -->|"pages, forms, private"| O1
    U2["viewer"] --> P["bunshinjutsu proxy<br/>A B -s SECRET"]
    P -->|"sticky node bj_node"| O1
    P --> O2["serve B"]
    W["bunshinjutsu watch A"] -->|"/changes.json?after="| O1
    D -->|"merge ./mirror ./var"| V[("the site's var/media")]
```

## 3. proxy

`bunshinjutsu proxy ORIGIN… [-addr :8081] [-s SECRET]`

| decision | why |
|---|---|
| `ORIGIN` is `http(s)://host:port` or `host:port`; several go in a round | "several sites can be given" |
| a node that answered with a connection error is skipped for 30 s; if all are down — 502 | the viewer does not wait for a dead node |
| the first answer sets the cookie `bj_node=<number>`; after that the member goes to the same node while it is alive | sign-in and CSRF are bound to the node's database |
| the `Host` of a request to a node is the node's own; `X-Forwarded-Host` / `-Proto` come from the viewer | links in e-mails are built from `base_url`, not headers |
| with `-s` the request gets `X-Bunshin-Client` (the viewer's address), `X-Bunshin-Time`, `X-Bunshin-Sig` = HMAC-SHA256(SECRET, address + time) | a site with the same `proxy_secret` takes the address from the header if the signature is valid and no older than 60 s; otherwise — the connection's address |
| `X-Bunshin-*` coming from the viewer are removed | the signature cannot be forged through the proxy |

## 4. cache

`bunshinjutsu cache ORIGIN… -w DIR [-addr :8081] [-s SECRET]` — everything `proxy` does, plus:

| decision | why |
|---|---|
| only GETs to `/media/`, `/poster/`, `/static/` are kept | these are files; pages — never |
| on a miss the mirror makes an anonymous GET itself, without cookies and Range; keeps it if 200, `Cache-Control: public` and no `Set-Cookie` | private things (access level, drafts) cannot reach the disk: an anonymous request will not get them, and the site marks them `private` |
| the site's `/media` of a setting with no access level and not a draft is `public`, otherwise `private` | before, all files were `private`: the mirror would have had nothing to keep |
| if it cannot be kept, the viewer's request goes to a node as in `proxy`, with its cookies | a viewer with access still watches |
| layout: `DIR/media/<slug>/<part>/<file>`, the rest — `DIR/x/<sha256 of the address with the query>` | `media/` matches the site's folder (§10) — `merge` moves it |
| writing goes to a temporary file and a rename; simultaneous misses of one address wait for one download | a broken download leaves no half file; the node does not get ten identical requests |
| serving from disk is `http.ServeContent` (Range, If-Modified-Since) and `X-Bunshin-Cache: hit` | video seeks from the mirror |

## 5. merge

`bunshinjutsu merge FROM TO [-n] [-force]`

```mermaid
flowchart LR
    A["FROM/media/…"] -->|"not in TO"| C["copy<br/>(temporary file → name)"]
    A -->|"present, same size and SHA-256"| S["skip"]
    A -->|"present, different"| K{"-force?"}
    K -->|"no"| R["conflict: to the report"]
    K -->|"yes"| C
```

| decision | why |
|---|---|
| `FROM` and `TO` are folders that have `media/` (or will, for `TO`): a `cache -w` mirror or a site root `-r` | "to oneself, from oneself, between each other" is the order of the arguments |
| only `media/` files move; `db/`, `outbox/`, `x/` — never | a single process's database, e-mails are private, `x/` is an internal cache |
| `-n` only reports; the result is lines `+ copied`, `= same`, `! conflict` and a summary | it is visible what will happen |
| the path is checked: no `..`, `\`, `:` and no links outside `media/` | moving must not write outside `TO` |
| `TO` may be the root of a site whose `serve` is running | `media/` files are read on every request (§10), the database lock does not touch them |

## 6. watch

`bunshinjutsu watch ORIGIN [-every 60s] [-once]`

| decision | why |
|---|---|
| the site answers `GET /changes.json?after=<Unix ns>`: up to the last 100 events a guest may see — new episodes, accepted edits, reviews, collections, topics, reference edits, posts and quotes | the same collector as the feed (§15), but "following everything" and looking as a guest |
| output is one line per event: `time  kind  who  text  address`, oldest first | readable by eye and by `grep` |
| the first poll prints the last 20, then only what is new (`after` = the time of the last one) | "just watches and gives stdio" |
| a network error is a message to stderr and the next poll; `-once` — one poll and exit | the watcher does not die when the site restarts |

## 7. Configuration

`.kujojotaro`: `proxy_secret = …` (or `BUNSHIN_PROXY_SECRET`) — for `serve`. For `proxy` / `cache` the secret is `-s` or `BUNSHIN_PROXY_SECRET`.

## 8. Order

| step | what | commits |
|---|---|---|
| 1 | `internal/relay`: proxy with the round, skipping and the sticky node; the address signature; `serve` trusts the signature | `[feat] cli: proxy` + `[test]` |
| 2 | cache: keeping the public, `public` on `/media`, the layout, one download per address | `[feat] cli: cache` + `[test]` |
| 3 | merge | `[feat] cli: merge` + `[test]` |
| 4 | `/changes.json` and watch | `[feat] cli: watch` + `[test]` |
| 5 | live check (site + cache + watch), measurements, BACKLOG §, README, English versions | `[docs]` |

## 9. Checks and measurements (27.11.2026)

All steps of §8 are done; commits `30d2f51` … `84091d6`.

| what | how | result |
|---|---|---|
| signature | `go test ./internal/relay -run Sign`, `./internal/web -run Relayed` | a signature holds only with the same secret and address and no older than 60 s; a site without `proxy_secret`, with another secret, a stale signature or a non-address takes the connection's address; IPv6 is accepted |
| proxy | `./internal/relay -run Proxy` | four viewers — two per node, each stays on its own; a node sees its own `Host`; a dead node is skipped, a POST body reaches the live one, the viewer is re-pinned; all down — 502; forged `X-Bunshin-*` from a viewer do not pass |
| cache | `./internal/relay -run 'Cache\|Public'` against a real site with the seed | a public file: `miss`, then `hit` with Range 206, lies in `media/<slug>/…`, the site got one request; the file of a setting with an access level and of a draft is not on disk, neither for a guest nor for staff (staff see it through the node); pages are not kept; 12 simultaneous misses of a 4 MB file — one request to the site; the download is anonymous (no cookies or Range); `public` refuses `private`, `no-store`, `Set-Cookie`, 206 and 403 |
| merge | `./internal/merge` | a new file is copied, an equal one skipped, a different one is a conflict until `-force`; `-n` changes nothing; `x/`, `db/`, `.part-*` are not moved; backwards (site → empty mirror) — 3 files; FROM without `media/` and FROM = TO — an error |
| watch | `./internal/web -run Changes`, `./internal/watch` | `/changes.json` — an open review, a public collection, an open topic; no review of a draft, no private collection, no members-only topic; newest first, `after` cuts; watch prints the last 20 oldest first, then only what is new; after a network error — a message to stderr and it carries on |
| mutations | download with the viewer's cookies; `public` always "yes"; `X-Bunshin-Client` from the viewer not removed; `/changes.json` through an admin's eyes; merge without conflicts | all are caught; the first two were not caught at first (each guard covered for the other) — `TestPublic` and `TestCacheFetchIsAnonymous` added (`84091d6`) |
| whole project | `go test ./...`, `go vet ./...` | 72 tests, all pass; vet without findings |
| live server | `serve` :8091 with a fresh database + `cache localhost:8091 -w mirror` :8092, an 8 MB file | 1st request `miss` 51 ms, the following `hit` 9–34 ms (directly from the site 11–30 ms); Range 206; the file in the mirror is byte-for-byte equal to the source (`cmp`); a page through the mirror — `bj_node=0` and `X-Bunshin-Node`, signing in through the mirror leads to the feed; 20 pages through the mirror — median 12 ms |
| merge, watch live | `merge mirror m2`, `merge mirror pdb -n`, `watch localhost:8091 -every 2s` | "+ 1-first-frost/s1e1/video.mp4", then "same 1"; watch printed 6 events, and ~2 s after a new post — a seventh line |

Found and fixed: the site set a CSRF cookie for a guest on every answer, including `/static`, `/poster`, `/media` — the mirror could not keep a single file (`d93de85`).

Accepted limitations: the mirror does not evict files and does not know when a file is replaced on the site (bringing in the fresh one — `merge -force` or deleting it from the mirror); watch and the feed will not show an event whose time is older than one already printed (for example, a review approved from premoderation later); `proxy` nodes are independent sites with their own accounts.

Not checked: `proxy` with two live `serve` on different databases live (only by the test); TLS for `proxy` and `cache` (no flags — put behind an external TLS).
