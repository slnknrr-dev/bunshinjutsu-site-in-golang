# BunshinJutsu

[![test](https://github.com/slnknrr-dev/bunshinjutsu-site-in-golang/actions/workflows/test.yml/badge.svg)](https://github.com/slnknrr-dev/bunshinjutsu-site-in-golang/actions/workflows/test.yml)
[![release](https://github.com/slnknrr-dev/bunshinjutsu-site-in-golang/actions/workflows/release.yml/badge.svg)](https://github.com/slnknrr-dev/bunshinjutsu-site-in-golang/releases)
[![код: AGPL-3.0](https://img.shields.io/badge/код-AGPL--3.0-blue.svg)](LICENSE)
[![Go 1.27](https://img.shields.io/badge/Go-1.27-00add8.svg)](https://go.dev/dl/)
[![только стандартная библиотека](https://img.shields.io/badge/зависимости-0-brightgreen.svg)](go.mod)
[![Ko-fi](https://img.shields.io/badge/Ko--fi-slnknrr-FF5E5B?logo=ko-fi&logoColor=white)](https://ko-fi.com/slnknrr)
[![PayPal](https://img.shields.io/badge/PayPal-slnknrrdev-00457C?logo=paypal&logoColor=white)](https://paypal.me/slnknrrdev)

**Онлайн-библиотека фильмов, сериалов, аниме и дорам с сообществом — одним исполняемым файлом на Go.**
Каталог и плеер, личности и студии, правки с премодерацией, отзывы, подборки, форум, лента и ачивки.
Видео режет ffmpeg в HLS с лестницей качеств, озвучками и субтитрами; играет его свой MSE-плеер.
Только стандартная библиотека Go: без фреймворков, ORM, базы данных и сборщика фронтенда.

<table>
<tr>
<td><img src="docs/img/catalog.jpg" alt="каталог" width="400"></td>
<td><img src="docs/img/setting.jpg" alt="сеттинг" width="400"></td>
</tr>
<tr>
<td align="center">каталог</td>
<td align="center">страница фильма: постер, данные, кадры</td>
</tr>
<tr>
<td><img src="docs/img/player.jpg" alt="плеер" width="400"></td>
<td><img src="docs/img/person.jpg" alt="личность" width="400"></td>
</tr>
<tr>
<td align="center">плеер: HLS, качества, скорость</td>
<td align="center">личность: роли и фильмография</td>
</tr>
<tr>
<td><img src="docs/img/retro-light.jpg" alt="ретро, светлая тема" width="400"></td>
<td><img src="docs/img/search.jpg" alt="поиск" width="400"></td>
</tr>
<tr>
<td align="center">стиль «ретро», светлая тема</td>
<td align="center">поиск <code>режиссёр:"Акира Куросава"</code></td>
</tr>
</table>

<p align="center">
<img src="docs/img/mobile-home.jpg" alt="телефон: главная" width="200">
<img src="docs/img/mobile-setting.jpg" alt="телефон: сериал" width="200">
</p>

Два стиля (строгий и ретро), тёмная и светлая темы, мобильная версия с нижней панелью и шторками.
На скриншотах — демо из фильмов в общественном достоянии с кадрами Wikimedia Commons ([ниже](#демо-из-общественного-достояния)).

English version: [README.md](README.md). Бэклог и устройство: [BACKLOG_RU.md](BACKLOG_RU.md).

| | |
|---|---|
| язык | Go 1.27, только стандартная библиотека, около 22 000 строк |
| хранилище | своё: состояние в памяти, журнал событий с fsync и снимок |
| страницы | `html/template`, CSS и JS без сборки, CSP без inline-скриптов |
| видео | ffmpeg → HLS fMP4 144–1080p, отдельные дорожки озвучек, WebVTT; MSE-плеер |
| сеть | свой HTTP-сервер стандартной библиотеки, TLS, ретранслятор и зеркало (`proxy`, `cache`) |
| лицензия | [AGPL-3.0-only](LICENSE) |

---

## Для кого

- **Клуб любителей кино, аниме или дорам.** Каталог с личностями и студиями, отзывы, подборки, форум и лента — всё на своём сервере, без чужой платформы.
- **Архив и фильмотека.** Своё видео, своя озвучка и субтитры: загрузка с премодерацией, транскодер, плеер с выбором качества и дорожки.
- **Сообщество, которое ведёт каталог.** Правки сеттингов и справочника — с историей, слиянием, откатом и премодерацией; у сеттинга есть ведущие.
- **Разработчики и студенты.** Сайт среднего размера на чистом Go: своё хранилище с журналом, права с подуровнями, HLS-транскодер, MSE-плеер без библиотек. Каждое решение описано в документах `*_RU_RND.md` — с отвергнутыми путями и замерами.

```mermaid
flowchart LR
    U1[браузер] & U2[телефон] --> N["NGINX или --tls-cert<br/>:443"]
    N --> S["bunshinjutsu serve<br/>:8080"]
    S --> V[("var/:<br/>db · media · pics")]
    S --> F["ffmpeg<br/>очередь загрузок"]
    F --> V
```

## Быстрый старт

### Готовая сборка

Скачайте архив для своей системы со страницы [Releases](https://github.com/slnknrr-dev/bunshinjutsu-site-in-golang/releases), распакуйте и запустите:

| архив | система |
|---|---|
| `bunshinjutsu-<версия>-linux-amd64.tar.gz` | Linux x86_64, любой дистрибутив (статический файл) |
| `bunshinjutsu-<версия>-linux-arm64.tar.gz` | Linux ARM64: Raspberry Pi 4/5, серверы ARM |
| `bunshinjutsu-<версия>-windows-amd64.zip` | Windows 10+ x86_64 |
| `bunshinjutsu-<версия>-windows-arm64.zip` | Windows 11 ARM64 |

```bash
./bunshinjutsu user add -login admin -email admin@example.org   # первый администратор, печатает временный пароль
./bunshinjutsu serve                                             # http://localhost:8080, данные в ./var
./bunshinjutsu version
```

ffmpeg в архив не входит: `serve` найдёт установленный или подскажет команду установки; `-ffmpeg bypass` — без видео.
Контрольные суммы — `SHA256SUMS.txt` рядом с архивами. Как делаются релизы — [DEVOPS_RU_RND.md](DEVOPS_RU_RND.md).

### Из исходников

Нужен [Go 1.27](https://go.dev/dl/) и ffmpeg с H.264 и AAC (`-ffmpeg bypass` — сайт без загрузки видео).

```bash
git clone https://github.com/slnknrr-dev/bunshinjutsu-site-in-golang
cd bunshinjutsu-site-in-golang
go build -o bin/bunshinjutsu ./cmd/bunshinjutsu
bin/bunshinjutsu user add -login admin -email admin@example.org   # первый администратор, печатает временный пароль
bin/bunshinjutsu serve                                             # http://localhost:8080, данные в ./var
```

Пустая база заполняется выдуманным каталогом (сид) — чтобы было что посмотреть. Регистрация на сайте роли не раздаёт:
администратора назначает командная строка (при остановленном `serve` — база занята, пока он работает).
Пока активного администратора нет, `serve` при старте пишет предупреждение с командами.

```bash
bin/bunshinjutsu user role -login owner -role admin   # уже зарегистрированный на сайте
go test ./... && go vet ./...
```

Пока `smtp.host` не задан, письма (подтверждение, сброс пароля) сохраняются в `var/outbox/*.eml` — ссылку берите оттуда.

## Демо из общественного достояния

Вместо выдуманного каталога можно собрать базу из настоящих фильмов, чьи права истекли: немое кино, киносериалы
1910-х, первые мультфильмы и аниме, японское кино 1940-х. Постеры, кадры и фото — с Wikimedia Commons.

```bash
go run ./tools/demo -r ./var-demo -cache ./demo-cache                 # ~1,5 мин, 20 тайтлов, 31 личность, 103 картинки
bin/bunshinjutsu user add -r ./var-demo -login admin -email admin@example.org
bin/bunshinjutsu serve -r ./var-demo
```

| вид | в демо |
|---|---|
| фильмы | «Путешествие на Луну», «Кабинет доктора Калигари», «Носферату», «Малыш», «Метрополис», «Генерал», «Шерлок-младший», «Призрак оперы», «Его девушка Пятница», «Ночь живых мертвецов», «Расёмон», «Поздняя весна», «Пьяный ангел» … |
| сериалы | «Вампиры» (1915), «Злоключения Полины» (1914) |
| мультфильмы | «Динозавр Герти», «Кот Феликс» |
| аниме | «Намакура гатана» (1917), «Момотаро — божественные морские воины» (1945) |

Список с источниками — [tools/demo/demo.json](tools/demo/demo.json); как выбирались файлы — [PICTURES_RU_RND.md](PICTURES_RU_RND.md) §5.
Видео в демо не скачивается: для проверки плеера загрузите любой ролик кнопкой «▲ Выложить видео» — на скриншотах это
«Намакура гатана» с Commons.

## Возможности

| область | что есть |
|---|---|
| каталог | три вида (плитка, карточки, алфавитный), фильтры и сортировка, превью при наведении; сеттинг → сезон → серия |
| аккаунты | регистрация с подтверждением почты, вход, сброс и смена пароля, активные сеансы |
| права | роли, права с подуровнями, уровень допуска к видео, пресеты правки |
| правки | сеттинги и справочник — с премодерацией, историей, трёхсторонним слиянием и откатом; ведущие сеттингов |
| люди | личности, персонажи, студии, озвучки; поиск `ключ:"значение"`: `режиссёр:`, `актёр:`, `сэйю:`, `студия:`, `озвучка:` … |
| картинки | постер и кадры сеттинга, фото личности и персонажа, логотип студии; сервер уменьшает и пересохраняет |
| сообщество | оценки и рейтинг сайта, отзывы и рецензии, подборки, форум, комментарии |
| лента | подписки на участников, личности, студии, подборки, сеттинги; уведомления на сайте и почтой |
| посты | посты и цитаты на страницах личностей и студий с кадрами, снятыми в плеере («📸»); лендинг студии по эпохам |
| видео | загрузка с премодерацией → ffmpeg → HLS 144–1080p, озвучки, субтитры; плеер с меню озвучки, субтитров, качества и скорости |
| ачивки | ачивки, значки у имени, «продолжить с …», ачивки за момент, досмотренный без перемотки |
| облик | название, логотип, значок вкладки, OpenGraph, акцентные цвета, стиль и тема по умолчанию — из админки |
| командная строка | `proxy` — ретранслятор, `cache` — ленивое зеркало файлов, `merge` — перенос файлов, `watch` — новое на сайте строкой |

Подробности — Часть II [BACKLOG_RU.md](BACKLOG_RU.md).

## Конфигурация

Флаги `serve`: `-c файл`, `-addr :8080`, `-r ./var`, `-base-url https://…`, `--tls-cert`, `--tls-key`, `-no-seed`.
Файл `.kujojotaro` (ищется в текущей папке):

```ini
addr      = :8080
root      = ./var
base_url  = https://example.org
smtp.host = smtp.example.org
smtp.port = 587
smtp.user = robot@example.org
smtp.from = BunshinJutsu <robot@example.org>
smtp.tls  = starttls      # starttls | tls | none
# пароль лучше через переменную BUNSHIN_SMTP_PASS
```

Резервная копия — папка данных (`var/`): журнал, снимок, видео, картинки.

## Видео

Загрузка — кнопка «▲ Выложить видео» на странице сеттинга (право `upload`). Обработку делает ffmpeg, без него `serve` не стартует.
Он ищется в `PATH` и в местах менеджеров пакетов (winget, Chocolatey, Scoop, apt и другие, snap, Homebrew); ffprobe — рядом.
Если не найден, `serve` пишет, где искал, и команду установки для вашей системы. Путь можно задать `-ffmpeg` или `ffmpeg = …`
в `.kujojotaro`; `-ffmpeg bypass` — сайт без загрузок видео:

```bash
bin/bunshinjutsu serve -ffmpeg /usr/bin/ffmpeg                 # HLS 144…1080p
bin/bunshinjutsu serve -ffmpeg ffmpeg -min 360 -max 720 -lazy  # сначала 360p, остальное — при первом просмотре
bin/bunshinjutsu serve -ffmpeg ffmpeg -j -k                    # плюс один файл video.mp4
```

```
var/media/<slug>/s1e2/master.m3u8              1 сезон 2 серия (film/ — фильм)
var/media/<slug>/s1e2/video/720p/…             H.264, сегменты fMP4 по 6 с
var/media/<slug>/s1e2/audio/orig|dub-<id>/…    звук и озвучки
var/media/<slug>/s1e2/subs/ru/subs.vtt         субтитры
var/media/<slug>/s1e2/video.mp4                с -j
```

Плеер играет HLS через Media Source Extensions (проверено в Chrome и Firefox), в Safari — нативно, иначе — `video.mp4`.
Состояние очереди — «Админка → Загрузки».

## Ретранслятор, зеркало, наблюдатель

```bash
bunshinjutsu proxy site-a:8080 site-b:8080 -addr :8081 -s SECRET   # по кругу, липкий узел, подписанный адрес
bunshinjutsu cache https://example.org -w ./mirror -addr :8081    # хранит общедоступные файлы, отдаёт с Range
bunshinjutsu merge ./mirror ./var                                   # файлы media/ из зеркала на свой сайт (-n — только отчёт)
bunshinjutsu watch https://example.org -every 60s                    # новое на сайте — строкой в stdout
```

Сайту за `proxy -s` нужен тот же секрет: `proxy_secret` в `.kujojotaro` или `BUNSHIN_PROXY_SECRET` — иначе адрес из заголовков не принимается.

## Как устроено

```mermaid
flowchart LR
    R[запрос] --> M["middleware:<br/>участник, CSRF, ачивки"]
    M --> H["обработчик<br/>internal/web"]
    H --> P{"perm:<br/>роль × право"}
    P --> S[("store: состояние в памяти")]
    S -->|"событие"| J[("журнал JSON lines<br/>fsync")]
    J -.->|"compact"| N[("снимок")]
    H --> T["html/template"]
    U[загрузка] --> Q["очередь → ffmpeg → HLS"]
```

Всё состояние — в памяти; каждое изменение — событие в журнале, записанное до ответа. При старте снимок и хвост журнала
собирают состояние заново. Справочник для поиска и каталога кэшируется и пересобирается только после правок.

## Документация и исследования

Каждый эпик сначала описан (замысел и схемы), потом сделан, потом проверен — с командами, числами и найденными ошибками.

| документ | о чём |
|---|---|
| [MOCKUP_RU_RND.md](MOCKUP_RU_RND.md) | прототип для проверки UX/UI: что из него перешло в Go |
| [AUTH_RU_RND.md](AUTH_RU_RND.md) | первый администратор из командной строки, защита последнего админа |
| [PEOPLE_RU_RND.md](PEOPLE_RU_RND.md) | личности, персонажи, студии, поиск `ключ:"значение"`, большие данные |
| [REFEDIT_RU_RND.md](REFEDIT_RU_RND.md) | правка справочника: история, слияние, откат, премодерация |
| [COMMUNITY_RU_RND.md](COMMUNITY_RU_RND.md) | оценки, отзывы, подборки, форум |
| [FEED_RU_RND.md](FEED_RU_RND.md) | подписки, лента, уведомления |
| [PERSONA_RU_RND.md](PERSONA_RU_RND.md) | посты, цитаты, кадры из плеера, лендинг студии |
| [VIDEO_RU_RND.md](VIDEO_RU_RND.md) | транскодер, HLS, MSE-плеер; проверка в Chrome и Firefox |
| [ACHIEVEMENTS_RU_RND.md](ACHIEVEMENTS_RU_RND.md) | ачивки, значки, ачивки по таймингу просмотра |
| [CLI_RU_RND.md](CLI_RU_RND.md) | `proxy`, `cache`, `merge`, `watch` |
| [SITE_RU_RND.md](SITE_RU_RND.md) | облик сайта из админки |
| [PICTURES_RU_RND.md](PICTURES_RU_RND.md) | постеры, кадры, фото; демо из общественного достояния |
| [DEVOPS_RU_RND.md](DEVOPS_RU_RND.md) | сборка, CI в GitHub Actions, релизы под Linux и Windows |
| [BACKLOG_RU.md](BACKLOG_RU.md) | бэклог и инженерный журнал: что не сделано и не проверено, справочник по разделам |

## Поддержать проект

BunshinJutsu — проект одного автора. Сайт уже работает целиком: каталог, плеер, правки, сообщество. Но у него есть
список «не сделано и не проверено»: Safari и iPhone, списки «Смотрю / Буду / Брошено», календарь серий, совместный
просмотр, вход через внешние сервисы.

Если идея близка — свой кинотеатр и клуб без чужой платформы, каталог, который ведёт сообщество, — помогите ему расти:

- ⭐ поставьте звезду — так проект найдут те, кому он нужен;
- 🧭 расскажите, как вы его используете: issue с вашим случаем ценнее любого плана;
- 🛠 возьмите пункт из «Не проверено» в [BACKLOG_RU.md](BACKLOG_RU.md) или из того, что осталось только в мокапе ([MOCKUP_RU_RND.md](MOCKUP_RU_RND.md) §4), — и сделайте его;
- ☕ поддержите донатом — каждый донат превращается в часы работы над этим списком.

**[☕ Ko-fi](https://ko-fi.com/slnknrr) · [PayPal](https://paypal.me/slnknrrdev)**

## Лицензия

- Код — [GNU AGPL-3.0-only](LICENSE), © 2026 Yury Slinkin. Кто запускает изменённую версию как сервис, обязан дать её пользователям исходный код.
- Картинки демо и кадры на скриншотах (`docs/img/`) — фильмы и фотографии в общественном достоянии с Wikimedia Commons; список файлов — [tools/demo/demo.json](tools/demo/demo.json). Сами картинки в репозиторий не входят и скачиваются `tools/demo`.
