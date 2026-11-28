# DevOps: сборка, тесты и релизы в GitHub Actions

Как BunshinJutsu собирается на своей машине и в GitHub Actions и как из тега получается релиз с готовыми
архивами под Linux и Windows.

English version: [DEVOPS_RND.md](DEVOPS_RND.md). Бэклог: [BACKLOG_RU.md](BACKLOG_RU.md), эпик 13, §22.

## 1. Сборка в двух словах

BunshinJutsu — один исполняемый файл: шаблоны, стили и скрипты встроены (`embed`), внешних модулей нет, cgo не нужен.
Компилятор Go сам собирает под другую систему: `GOOS` и `GOARCH` — и с одной машины выходят файлы под все цели.

```mermaid
flowchart LR
    S["исходники<br/>+ templates, static (embed)"] --> B["go build<br/>CGO_ENABLED=0 -trimpath"]
    B --> L1["linux-amd64/bunshinjutsu"]
    B --> L2["linux-arm64/bunshinjutsu"]
    B --> W1["windows-amd64/bunshinjutsu.exe"]
    B --> W2["windows-arm64/bunshinjutsu.exe"]
```

| решение | почему |
|---|---|
| `CGO_ENABLED=0` | статический файл: на Linux работает на любом дистрибутиве, без glibc нужной версии |
| `-trimpath` | в файле нет путей машины сборки |
| `-ldflags "-s -w -X main.version=…"` | без таблицы символов и отладки — файл меньше; версия — из тега |
| ffmpeg в архив не кладётся | его лицензия и размер; `serve` сам ищет ffmpeg и подсказывает команду установки (VIDEO_RND §9) |

## 2. Версия

`bunshinjutsu version` печатает версию, ревизию и цель: `bunshinjutsu v0.1.0 (a3a8655, go1.27, linux/amd64)`.
Версия задаётся при сборке (`-X main.version`); без неё — `dev`, а ревизия берётся из данных сборки Go (`vcs.revision`).

## 3. Цели

| архив | система | архитектура |
|---|---|---|
| `bunshinjutsu-<версия>-linux-amd64.tar.gz` | Linux | x86_64 |
| `bunshinjutsu-<версия>-linux-arm64.tar.gz` | Linux | ARM64 (Raspberry Pi 4/5, серверы ARM) |
| `bunshinjutsu-<версия>-windows-amd64.zip` | Windows 10+ | x86_64 |
| `bunshinjutsu-<версия>-windows-arm64.zip` | Windows 11 | ARM64 |

Linux — `tar.gz` (сохраняет бит запуска и привычен там), Windows — `zip`. В каждом архиве — папка с исполняемым файлом,
`LICENSE`, `README.md`, `README_RU.md`. Рядом — `SHA256SUMS.txt`.

## 4. CI и релизы

```mermaid
flowchart TB
    P["push в main,<br/>pull request"] --> T["test.yml"]
    T --> U["ubuntu: go vet, go test<br/>+ ffmpeg → тест транскодера"]
    T --> W["windows: go vet, go test"]
    G["тег v*"] --> R["release.yml"]
    R --> C["go test"]
    C --> X["4 цели → архивы,<br/>SHA256SUMS.txt"]
    X --> GH["GitHub Release<br/>+ заметки из коммитов"]
    M["запуск вручную"] --> R
    R -.->|"без тега"| A["архивы — артефакты прогона,<br/>без релиза"]
```

| файл | когда | что делает |
|---|---|---|
| `test.yml` | пуш в `main`, pull request, вручную | `go vet ./...` и `go test ./...` на `ubuntu-latest` и `windows-latest`; на Ubuntu ставится ffmpeg — так идёт и настоящий тест транскодера (`internal/media`) |
| `release.yml` | тег `v*`, вручную | тесты, затем 4 цели, архивы и `SHA256SUMS.txt`; по тегу — GitHub Release с заметками из коммитов, вручную — только артефакты прогона |

| решение | почему |
|---|---|
| версия Go — из `go.mod` (`go-version-file`) | одна точка правды: поднял `go` в `go.mod` — CI следует |
| тесты на двух системах | разработка идёт на Windows, а сервер чаще всего живёт на Linux: пути, блокировки файла базы, ffmpeg |
| релиз сначала прогоняет тесты | тег на сломанном коммите не даёт архивов |
| сборка всех целей на Ubuntu | кросс-компиляция Go не требует Windows-раннера |
| действия — официальные `actions/*` и `softprops/action-gh-release` | как у Clipper; `permissions: contents: write` — только у релиза |

## 5. Как выпустить релиз

```bash
git tag -a v0.1.0 -m "v0.1.0"
git push origin v0.1.0
```

Через несколько минут на странице Releases — четыре архива и `SHA256SUMS.txt`. Проверка скачанного:

```bash
sha256sum -c SHA256SUMS.txt --ignore-missing
```

## 6. Проверки

| что | как |
|---|---|
| версия | `go build -ldflags "-X main.version=v0.0.0-test"` → `version` печатает её; без флага — `dev` и ревизия |
| цели | тот же цикл, что в `release.yml`, локально: 4 файла, `file` — статические ELF и PE нужной архитектуры |
| архивы | распаковка, запуск `version` из Linux-архива в WSL или на раннере, `sha256sum -c` |
| CI | зелёный `test` после пуша; ручной запуск `release` — архивы в артефактах; первый тег — релиз |

## 7. Проверки (28.11.2026)

Коммиты `0a6beab` … `01a6296`.

| что | как | результат |
|---|---|---|
| версия | `go test ./cmd/... -run VersionLine`; `go build -ldflags "-X main.version=v0.0.0-test"` | `bunshinjutsu v0.0.0-test (0a6beab+, go1.27.4, windows/amd64)`; без флага — `dev`; `go run` ревизии не знает — `?` |
| цели | `sh tools/dist.sh v0.0.0-test dist` на Windows | 4 цели за ~4 мин; архивы 4,7–5,4 МБ, файл Linux — 13,6 МБ; `file`: ELF x86-64 и ARM64, PE32+ x86-64 и ARM64; `sha256sum -c` — все OK |
| Linux-сборка | распаковка и запуск в WSL (NixOS) | `version` печатает тег; `serve -ffmpeg bypass` — главная 200, в журнале `version=v0.0.0-test`. NixOS без стандартного загрузчика glibc — значит, файл статический |
| тесты на Linux | `GOOS=linux go test -c` по пакетам, запуск в WSL | 10 пакетов из 11 прошли; `internal/media` упал — см. ниже; после исправления — все |
| CI | — | проверяется после пуша: `test` на Ubuntu и Windows, ручной запуск `release`, первый тег |

Найдено и исправлено: тест поиска ffmpeg на Linux падал на случае «пакет winget». Поиск склеивал пути разделителем
системы, которую ищет, а резал — `filepath.Dir`, разделителем машины, где запущен: Windows-путь на Linux превращался в `.`.
Теперь и склейка, и разрез — по системе поиска (`44df8bd`). На настоящих машинах это не проявлялось — там системы совпадают;
нашлось только потому, что тесты впервые пошли на Linux.

Бит запуска: локально архивы собирал `tar` Windows с NTFS — в `tar.gz` файл без `x`. На Ubuntu-раннере `chmod +x` перед упаковкой его сохраняет.
