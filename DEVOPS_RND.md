# DevOps: builds, tests and releases in GitHub Actions

How BunshinJutsu is built on your own machine and in GitHub Actions, and how a tag becomes a release with ready-made
archives for Linux and Windows.

Русская версия: [DEVOPS_RU_RND.md](DEVOPS_RU_RND.md). Backlog: [BACKLOG.md](BACKLOG.md), epic 13, §22.

## 1. The build in brief

BunshinJutsu is one executable: templates, styles and scripts are built in (`embed`), there are no outside modules, cgo is not needed.
The Go compiler builds for another system by itself: `GOOS` and `GOARCH` — and one machine produces files for every target.

```mermaid
flowchart LR
    S["sources<br/>+ templates, static (embed)"] --> B["go build<br/>CGO_ENABLED=0 -trimpath"]
    B --> L1["linux-amd64/bunshinjutsu"]
    B --> L2["linux-arm64/bunshinjutsu"]
    B --> W1["windows-amd64/bunshinjutsu.exe"]
    B --> W2["windows-arm64/bunshinjutsu.exe"]
```

| decision | why |
|---|---|
| `CGO_ENABLED=0` | a static file: on Linux it runs on any distribution, with no particular glibc version |
| `-trimpath` | the file holds no paths of the build machine |
| `-ldflags "-s -w -X main.version=…"` | no symbol table or debug info — a smaller file; the version comes from the tag |
| ffmpeg is not put into the archive | its license and size; `serve` looks for ffmpeg itself and suggests the install command (VIDEO_RND §9) |

## 2. The version

`bunshinjutsu version` prints the version, the revision and the target: `bunshinjutsu v0.1.0 (a3a8655, go1.27, linux/amd64)`.
The version is set at build time (`-X main.version`); without it — `dev`, and the revision comes from the Go build info (`vcs.revision`).

## 3. Targets

| archive | system | architecture |
|---|---|---|
| `bunshinjutsu-<version>-linux-amd64.tar.gz` | Linux | x86_64 |
| `bunshinjutsu-<version>-linux-arm64.tar.gz` | Linux | ARM64 (Raspberry Pi 4/5, ARM servers) |
| `bunshinjutsu-<version>-windows-amd64.zip` | Windows 10+ | x86_64 |
| `bunshinjutsu-<version>-windows-arm64.zip` | Windows 11 | ARM64 |

Linux — `tar.gz` (keeps the executable bit and is the usual thing there), Windows — `zip`. Every archive holds a folder with the executable,
`LICENSE`, `README.md`, `README_RU.md`. Next to them — `SHA256SUMS.txt`.

## 4. CI and releases

```mermaid
flowchart TB
    P["push to main,<br/>pull request"] --> T["test.yml"]
    T --> U["ubuntu: go vet, go test<br/>+ ffmpeg → the transcoder test"]
    T --> W["windows: go vet, go test"]
    G["tag v*"] --> R["release.yml"]
    R --> C["go test"]
    C --> X["4 targets → archives,<br/>SHA256SUMS.txt"]
    X --> GH["GitHub Release<br/>+ notes from the commits"]
    M["run by hand"] --> R
    R -.->|"no tag"| A["archives — run artifacts,<br/>no release"]
```

| file | when | what it does |
|---|---|---|
| `test.yml` | push to `main`, pull request, by hand | `go vet ./...` and `go test ./...` on `ubuntu-latest` and `windows-latest`; ffmpeg is installed on Ubuntu — so the real transcoder test (`internal/media`) runs too |
| `release.yml` | tag `v*`, by hand | tests, then 4 targets, archives and `SHA256SUMS.txt`; on a tag — a GitHub Release with notes from the commits, by hand — run artifacts only |

| decision | why |
|---|---|
| the Go version — from `go.mod` (`go-version-file`) | one source of truth: raise `go` in `go.mod` — CI follows |
| tests on two systems | development happens on Windows, while the server most often lives on Linux: paths, the base file lock, ffmpeg |
| the release runs the tests first | a tag on a broken commit gives no archives |
| all targets are built on Ubuntu | Go cross-compilation needs no Windows runner |
| actions — the official `actions/*` and `softprops/action-gh-release` | as in Clipper; `permissions: contents: write` — only for the release |

## 5. How to make a release

```bash
git tag -a v0.1.0 -m "v0.1.0"
git push origin v0.1.0
```

A few minutes later the Releases page holds four archives and `SHA256SUMS.txt`. Checking a download:

```bash
sha256sum -c SHA256SUMS.txt --ignore-missing
```

## 6. Checks

| what | how |
|---|---|
| version | `go build -ldflags "-X main.version=v0.0.0-test"` → `version` prints it; without the flag — `dev` and the revision |
| targets | the same loop as in `release.yml`, locally: 4 files, `file` — static ELF and PE of the right architecture |
| archives | unpacking, running `version` from the Linux archive in WSL or on a runner, `sha256sum -c` |
| CI | a green `test` after the push; a manual `release` run — archives in the artifacts; the first tag — a release |

## 7. Checks (28.11.2026)

Commits `0a6beab` … `01a6296`.

| what | how | result |
|---|---|---|
| version | `go test ./cmd/... -run VersionLine`; `go build -ldflags "-X main.version=v0.0.0-test"` | `bunshinjutsu v0.0.0-test (0a6beab+, go1.27.4, windows/amd64)`; without the flag — `dev`; `go run` does not know the revision — `?` |
| targets | `sh tools/dist.sh v0.0.0-test dist` on Windows | 4 targets in ~4 min; archives 4.7–5.4 MB, the Linux file — 13.6 MB; `file`: ELF x86-64 and ARM64, PE32+ x86-64 and ARM64; `sha256sum -c` — all OK |
| the Linux build | unpacking and running in WSL (NixOS) | `version` prints the tag; `serve -ffmpeg bypass` — the home page 200, `version=v0.0.0-test` in the log. NixOS has no standard glibc loader — so the file is static |
| tests on Linux | `GOOS=linux go test -c` per package, run in WSL | 10 packages of 11 passed; `internal/media` failed — see below; after the fix — all |
| CI | — | checked after the push: `test` on Ubuntu and Windows, a manual `release` run, the first tag |

Found and fixed: the ffmpeg search test failed on Linux on the "winget package" case. The search joined paths with the separator
of the system it searches, but cut them with `filepath.Dir`, the separator of the machine it runs on: a Windows path on Linux turned into `.`.
Now both joining and cutting follow the searched system (`44df8bd`). On real machines it did not show — there the systems match;
it was found only because the tests ran on Linux for the first time.

The executable bit: locally the archives were packed by the Windows `tar` on NTFS — the file in the `tar.gz` has no `x`. On the Ubuntu runner `chmod +x` before packing keeps it.
