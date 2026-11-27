# The first administrator

How a site gets an administrator once registration no longer hands out the role.

Русская версия: [AUTH_RU_RND.md](AUTH_RU_RND.md). Backlog: [BACKLOG.md](BACKLOG.md), epic 7, §2, §3.

## 1. What is wrong now

`web/account.go`: on registration, if `UserCount() == 0`, the new account gets the `admin` role.

| problem | why it is dangerous |
|---|---|
| a fresh public server | whoever opens `/register` first becomes the administrator — before the owner does |
| a race | the `UserCount()` check and `CreateUser` run under separate locks: two concurrent registrations on an empty base give two administrators |
| unconfirmed e-mail | an account with an unconfirmed address becomes the administrator |
| the last admin | you cannot demote yourself, and two admins cannot do it in turns either: the demoted one loses the right. But the rights check and the write run under separate locks — two administrators pressing "demote" on each other at the same moment leave the site unmanaged |
| an unlocked base | `user add` (and the new `user role`) open the same base as a running `serve`. Both processes append to the journal, and the server does not see the other's events: record IDs clash, and after a restart later events overwrite earlier ones |

## 2. Design

```mermaid
flowchart LR
    R["/register"] --> U["role user,<br/>always"]
    CLI1["user add -role admin"] --> A["administrator<br/>(e-mail confirmed)"]
    CLI2["user role -login X -role admin"] --> A
    U -.->|"the owner registered<br/>on the site first"| CLI2
    S["serve: start"] --> C{"an active<br/>admin exists?"}
    C -->|"no"| W["a warning in the log<br/>with the user role / user add command"]
    C -->|"yes"| OK["as usual"]
    P["admin panel: role / ban"] --> L{"is this the last<br/>active admin?"}
    L -->|"yes"| X["409, refused"]
    L -->|"no"| OK2["save"]
```

| decision | why |
|---|---|
| registration always gives `user` | the role is granted only by someone with access to the server and the base; the web form hands out no roles |
| the admin is created from the command line: `user add` (a new account) and the new `user role` (an existing one) | `user add` already exists; `user role` is needed when the owner registered on the site the ordinary way first |
| no one-time token in the log and no environment variable with a password | a token in the server log is read by everyone who reads the log; a password in a variable stays in the process environment. The command works with the same base and needs the same access to the machine |
| the site works without an admin | the catalogue, registration and edits by presets are available; the admin panel is closed (403) until the role is granted. On start `serve` logs a warning with a ready command |
| the last active admin is protected | the check and the write share one store lock (`PutUserKeepAdmin`): of two simultaneous changes one gets 409. From the command line it is allowed: a deliberate action of the owner |
| `user role` leaves the password and sessions alone, a downgrade ends the sessions | rights are recomputed on every request; ending the sessions on a downgrade is the same measure as on a ban (§3) |

"Active admin" means the `admin` role and not banned.

### One process per base

```mermaid
sequenceDiagram
    participant S as serve
    participant L as var/db/lock
    participant C as user role
    S->>L: Open: OS lock (no waiting)
    L-->>S: taken
    C->>L: Open: OS lock
    L-->>C: busy → ErrLocked
    C-->>C: "the base is busy: stop serve and retry"
    S->>L: Close or process exit — the OS releases the lock
```

| decision | why |
|---|---|
| an OS lock on the `lock` file in the base folder: `flock` (Unix), `LockFileEx` (Windows, via `kernel32` from `syscall`) | the OS releases it by itself if the process crashes: there is no "stuck" file to delete by hand, as with a plain flag file |
| no waiting: `ErrLocked` at once | a command must not hang silently while the server runs; the server must not start as a second instance |
| a command with the message "stop serve" | changing a role is a rare action of the owner; restarting the server is cheaper than a control channel between processes |

## 3. Changes

| where | what |
|---|---|
| `web/account.go` | remove the `UserCount() == 0` branch |
| `store/queries.go` | `ActiveAdmins() int`; `PutUserKeepAdmin` — the "is this the last admin" check and the write under one lock, `ErrLastAdmin` |
| `store/lock_*.go` | lock the base folder on `Open`, release on `Close`; `ErrLocked` |
| `web/admin.go` | refuse with 409 if a role change or a ban leaves zero active admins |
| `cmd/bunshinjutsu` | `user role -login X -role R [-r ./var]`; on `serve` start — a warning if there are no active admins |
| `web` tests | the `e.admin(login)` helper: registration + granting the role through the store, as the command does; a "the first registered account is an ordinary user" test and a last-admin protection test |
| `cmd` test | `user add` and `user role` on a temporary base |
| `store` test | a second `Open` of the same folder — `ErrLocked`; after `Close` it opens |
| README, BACKLOG §3 | the commands instead of "the first registered account is admin" |

## 4. Order

| step | what | commit |
|---|---|---|
| 1 | registration without the admin role, the `e.admin` helper in tests | `[fix] auth: registration never grants admin` |
| 1a | base lock: one process per folder | `[fix] store: one process per base` + `[test]` |
| 2 | `user role`, the warning on start | `[feat] cli: user role and a no-admin warning` + `[test]` |
| 3 | last-admin protection in the admin panel | `[feat] admin: keep the last active administrator` + `[test]` |
| 4 | browser check, measurements, BACKLOG, README, English versions | `[docs]` |

## 5. Checks and measurements (27.11.2026)

All steps of §4 are done; commits `24bacc1` … `7e95266`.

| what | how | result |
|---|---|---|
| registration | `go test ./internal/web -run FirstAccountIsNotAdmin` | the first account on an empty base is `user`, the admin panel — 403, active admins 0 |
| the last admin | `go test ./internal/store -run KeepLastAdmin` | two admins demote each other at the same time: one change passes, the other gets `ErrLastAdmin`; banning the last one is refused too; `PutUser` (command line) does not guard; appointing on an empty base is not hindered |
| a downgrade in the panel | `go test ./internal/web -run AdminDemotesAdmin` | the demoted admin leaves all sessions at once and does not reach the admin panel |
| commands | `go test ./cmd/bunshinjutsu` | `user role`: an unknown login and the `guest` role — an error; a promotion keeps the session, a downgrade ends it; `user add` creates an admin with a confirmed e-mail; with the base open — "the base is busy" |
| base lock | `go test ./internal/store -run OneProcessPerBase`; a live `serve` + `user role` and `compact` from a second process | a second `Open` — `ErrLocked`, after `Close` it opens; between Windows processes the commands refuse with "the base … is busy with another process (is serve running?)", exit code 1 |
| mutations | no "is it the last" check, no ending of sessions (in the command and in the panel), a lock that is "always free" | each is caught by its own test |
| the whole project | `go test ./...`, `go vet ./...`, `GOOS=linux/darwin/freebsd go vet ./internal/store` | 38 tests, all pass; vet clean on every OS |
| live server, fresh base | `serve` on an empty folder | on start — WARN "no active administrator" with ready `user role` and `user add` commands; registering owner → `user`, `/admin/` — 403 |
| appointing | stop `serve`, `user role -login owner -role admin`, start | no warning; after the downgrades in the series the session is over — sign in again, then `/admin/users` — 200 in 5 ms |
| command time | 5 runs of `user role` in a row on a base with the demo catalogue (48 titles) | 73–80 ms per run: opening the base, a write with fsync, closing |
| a base with an admin | `serve` on `main/var` | no warning, the site as before |

Not verified: live on Linux and macOS (`flock` is checked only by building and `vet`); the 409 screen in the admin panel — only a simultaneous change produces it, it cannot be reproduced by hand, it is covered by the store test.
