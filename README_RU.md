# BunshinJutsu — сайт на Go

Библиотека фильмов, сериалов и дорам. Дизайн и адреса повторяют мокап — прототип для проверки UX/UI ([MOCKUP_RU_RND.md](MOCKUP_RU_RND.md)).
Только стандартная библиотека Go: без фреймворков, ORM и внешних модулей.

English version: [README.md](README.md). Бэклог и устройство: [BACKLOG_RU.md](BACKLOG_RU.md).

```bash
go run ./cmd/bunshinjutsu serve            # http://localhost:8080, данные в ./var; нужен ffmpeg (ниже)
go run ./cmd/bunshinjutsu serve -ffmpeg bypass   # без загрузки видео
go test ./...
```

Регистрация на сайте роли не раздаёт. Администратора назначает командная строка (при остановленном `serve`: база занята, пока он работает):

```bash
go run ./cmd/bunshinjutsu user add -login admin -email admin@example.org       # новый аккаунт, печатает временный пароль
go run ./cmd/bunshinjutsu user role -login owner -role admin                   # уже зарегистрированный на сайте
```

Пока активного администратора нет, `serve` при старте пишет предупреждение с этими командами.

Название, логотип, значок вкладки, картинку для ссылок в мессенджерах и цвета администратор меняет в «Админке → Сайт» — без пересборки.

Пока `smtp.host` не задан, письма (подтверждение, сброс пароля) сохраняются в `var/outbox/*.eml`, ссылку берите оттуда.

## Что есть

- Каталог в трёх видах с фильтрами и превью; сеттинг → сезон → серия.
- Аккаунты: регистрация с подтверждением почты, вход, сброс и смена пароля, активные сеансы.
- Роли и права, уровень допуска к видео, пресеты правки.
- Правка сеттингов с премодерацией, историей, слиянием и откатом; ведущие сеттингов.
- Личности, персонажи, студии, озвучки; поиск `ключ:"значение"`; их правка с историей, премодерацией и откатом.
- Оценки и рейтинг сайта, отзывы и рецензии, подборки, форум.
- Подписки, лента, уведомления на сайте и почтой.
- Посты и цитаты на страницах личностей и студий с кадрами, захваченными из плеера; лендинг студии по эпохам.
- Комментарии, админка, премодерация.
- Своё хранилище: журнал событий с fsync и снимок.
- Видео: загрузка с премодерацией, ffmpeg → HLS с качествами 144–1080p, озвучками и субтитрами, плеер с меню как в мокапе.
- Облик сайта из админки: название, логотип, значок вкладки, описание и картинка для ссылок (OpenGraph), акцентные цвета, стиль и тема по умолчанию.
- Ачивки, значки у имени, «продолжить с …» и ачивки по таймингу — за момент, досмотренный без перемотки.
- Режимы командной строки: ретранслятор `proxy`, ленивое зеркало файлов `cache`, перенос файлов `merge`, наблюдатель `watch`.

Подробности — Часть II [BACKLOG_RU.md](BACKLOG_RU.md); исследования — `*_RU_RND.md`.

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

## Ретранслятор, зеркало, наблюдатель

```bash
bunshinjutsu proxy site-a:8080 site-b:8080 -addr :8081 -s SECRET   # по кругу, липкий узел, подписанный адрес
bunshinjutsu cache https://example.org -w ./mirror -addr :8081    # хранит общедоступные файлы, отдаёт с Range
bunshinjutsu merge ./mirror ./var                                   # файлы media/ из зеркала на свой сайт (-n — только отчёт)
bunshinjutsu watch https://example.org -every 60s                    # новое на сайте — строкой в stdout
```

Сайту за `proxy -s` нужен тот же секрет: `proxy_secret` в `.kujojotaro` или `BUNSHIN_PROXY_SECRET` — иначе адрес из заголовков не принимается.

## Видео

Загрузка — кнопка «▲ Выложить видео» на странице сеттинга (право `upload`). Обработку делает ffmpeg, без него `serve` не стартует. Он ищется в `PATH` и в местах менеджеров пакетов (winget, Chocolatey, Scoop, apt и другие, snap, Homebrew); ffprobe — рядом. Если не найден, `serve` пишет, где искал, и команду установки для вашей системы. Путь можно задать `-ffmpeg` или `ffmpeg = …` в `.kujojotaro`; `-ffmpeg bypass` — сайт без загрузок видео:

```bash
go run ./cmd/bunshinjutsu serve -ffmpeg /usr/bin/ffmpeg                 # HLS 144…1080p
go run ./cmd/bunshinjutsu serve -ffmpeg ffmpeg -min 360 -max 720 -lazy  # сначала 360p, остальное — при первом просмотре
go run ./cmd/bunshinjutsu serve -ffmpeg ffmpeg -j -k                    # плюс один файл video.mp4
```

```
var/media/<slug>/s1e2/master.m3u8              1 сезон 2 серия (film/ — фильм)
var/media/<slug>/s1e2/video/720p/…             H.264, сегменты fMP4 по 6 с
var/media/<slug>/s1e2/audio/orig|dub-<id>/…    звук и озвучки
var/media/<slug>/s1e2/subs/ru/subs.vtt         субтитры
var/media/<slug>/s1e2/video.mp4                с -j
```

Плеер играет HLS через Media Source Extensions (Chrome, Firefox, Edge), в Safari — нативно, иначе — `video.mp4`. Состояние очереди — «Админка → Загрузки».

## Лицензия

[GNU AGPL-3.0-only](LICENSE), © 2026 Yury Slinkin. Кто запускает изменённую версию как сервис, обязан дать её пользователям исходный код.
