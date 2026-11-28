// Command bunshinjutsu runs the film-library site.
//
//	bunshinjutsu serve [-c .kujojotaro] [-addr :8080] [-r ./var] [--tls-cert f --tls-key f]
//	                   [-ffmpeg PATH|bypass] [-min 144] [-max 1080] [-lazy] [-j [-k] [-webm]]
//	bunshinjutsu user add -login NAME -email ADDR [-role admin] [-r ./var]
//	bunshinjutsu user role -login NAME -role ROLE [-r ./var]
//	bunshinjutsu compact [-r ./var]
//	bunshinjutsu proxy ORIGIN… [-addr :8081] [-s SECRET]
//	bunshinjutsu cache ORIGIN… -w DIR [-addr :8081] [-s SECRET]
//	bunshinjutsu merge FROM TO [-n] [-force]
//	bunshinjutsu watch ORIGIN [-every 60s] [-once]
//	bunshinjutsu version
//
// The modes besides serve are described in CLI_RND.
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"bunshinjutsu/internal/auth"
	"bunshinjutsu/internal/config"
	"bunshinjutsu/internal/mail"
	"bunshinjutsu/internal/media"
	"bunshinjutsu/internal/perm"
	"bunshinjutsu/internal/seed"
	"bunshinjutsu/internal/store"
	"bunshinjutsu/internal/web"
)

const usage = `bunshinjutsu — библиотека фильмов

команды:
  serve     запустить сайт
  user add  создать пользователя (например, первого администратора)
  user role сменить роль существующего пользователя
  compact   свернуть журнал базы в снимок
  proxy     ретранслятор одного или нескольких сайтов
  cache     proxy, который лениво сохраняет общедоступные файлы в папку -w
  merge     перенести файлы media/ между зеркалом и сайтом (FROM → TO)
  watch     следить за новым на сайте и печатать его строками
  version   версия, ревизия и система сборки

bunshinjutsu <команда> -h — флаги команды
`

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	switch cmd, args := os.Args[1], os.Args[2:]; cmd {
	case "serve":
		err = serve(args)
	case "user":
		err = userCmd(args)
	case "compact":
		err = compact(args)
	case "proxy":
		err = proxyCmd(args)
	case "cache":
		err = cacheCmd(args)
	case "merge":
		err = mergeCmd(args)
	case "watch":
		err = watchCmd(args)
	case "version", "-v", "--version":
		fmt.Println(versionLine())
	case "-h", "--help", "help":
		fmt.Print(usage)
	default:
		err = fmt.Errorf("неизвестная команда %q\n\n%s", cmd, usage)
	}
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "ошибка:", err)
		os.Exit(1)
	}
}

func serve(args []string) error {
	cfg, err := config.Load(args)
	if err != nil {
		return err
	}
	// before the database is touched: a missing ffmpeg is the first and only message (VIDEO_RND §9)
	if cfg.FFmpeg != media.Bypass {
		if _, err := media.Locate(cfg.FFmpeg); err != nil {
			return err
		}
	}
	st, err := openBase(cfg.Root)
	if err != nil {
		return err
	}
	defer st.Close()
	if cfg.Seed {
		if n, err := seed.Load(st); err != nil {
			return err
		} else if n > 0 {
			slog.Info("demo catalogue loaded", "titles", n)
		}
	}
	var m mail.Mailer = mail.Outbox{Dir: cfg.OutboxDir(), From: cfg.SMTP.From}
	if cfg.SMTP.Host != "" {
		m = mail.SMTP{C: cfg.SMTP}
		slog.Info("mail via SMTP", "host", cfg.SMTP.Host, "port", cfg.SMTP.Port, "tls", cfg.SMTP.TLS)
	} else {
		slog.Info("no smtp.host: e-mails go to the outbox", "dir", cfg.OutboxDir())
	}
	if st.ActiveAdmins() == 0 {
		slog.Warn("no active administrator: the admin panel is closed until one is appointed",
			"existing_account", "bunshinjutsu user role -r "+cfg.Root+" -login NAME -role admin",
			"new_account", "bunshinjutsu user add -r "+cfg.Root+" -login NAME -email ADDR")
	}
	srv, err := web.New(cfg, st, m)
	if err != nil {
		return err
	}
	hs := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if srv.VideoOn() {
		go srv.RunWorker(ctx)
	} else {
		slog.Info("video uploads are off", "ffmpeg", "bypass")
	}
	errc := make(chan error, 1)
	go func() {
		slog.Info("listening", "version", version, "addr", cfg.Addr, "root", cfg.Root, "base_url", cfg.BaseURL)
		if cfg.TLSCert != "" {
			errc <- hs.ListenAndServeTLS(cfg.TLSCert, cfg.TLSKey)
		} else {
			errc <- hs.ListenAndServe()
		}
	}()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	slog.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return hs.Shutdown(sctx)
}

const userUsage = "использование: bunshinjutsu user add -login NAME -email ADDR [-role admin]\n" +
	"              bunshinjutsu user role -login NAME -role ROLE"

func userCmd(args []string) error {
	if len(args) == 0 {
		return errors.New(userUsage)
	}
	switch args[0] {
	case "add":
		return userAdd(args[1:])
	case "role":
		return userRole(args[1:])
	}
	return errors.New(userUsage)
}

// userRole changes the role of an existing account, e.g. the owner who
// registered on the site first. A downgrade ends the account's sessions.
func userRole(args []string) error {
	fs := flag.NewFlagSet("user role", flag.ContinueOnError)
	root := fs.String("r", config.Default().Root, "data root directory")
	login := fs.String("login", "", "login")
	role := fs.String("role", "", "role: user | verified | trusted | moderator | admin")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *login == "" || !perm.Role(*role).Valid() || *role == string(perm.Guest) {
		fs.Usage()
		return fmt.Errorf("нужны -login и корректная -role")
	}
	st, err := openBase(*root)
	if err != nil {
		return err
	}
	defer st.Close()
	u, ok := st.UserByLogin(*login)
	if !ok {
		return fmt.Errorf("пользователь %q не найден", *login)
	}
	was := u.Role
	u.Role = *role
	if err := st.PutUser(u); err != nil {
		return err
	}
	if perm.Rank(perm.Role(*role)) < perm.Rank(perm.Role(was)) {
		st.DeleteSessionsOf(u.ID, "")
	}
	fmt.Printf("пользователь #%d %s: %s → %s\n", u.ID, u.Login, was, u.Role)
	if st.ActiveAdmins() == 0 {
		fmt.Println("внимание: активных администраторов не осталось")
	}
	return nil
}

func userAdd(args []string) error {
	fs := flag.NewFlagSet("user add", flag.ContinueOnError)
	root := fs.String("r", config.Default().Root, "data root directory")
	login := fs.String("login", "", "login")
	email := fs.String("email", "", "e-mail")
	role := fs.String("role", string(perm.Admin), "role: user | verified | trusted | moderator | admin")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *login == "" || *email == "" || !perm.Role(*role).Valid() || *role == string(perm.Guest) {
		fs.Usage()
		return fmt.Errorf("нужны -login, -email и корректная -role")
	}
	st, err := openBase(*root)
	if err != nil {
		return err
	}
	defer st.Close()
	b := make([]byte, 12)
	rand.Read(b)
	pw := base64.RawURLEncoding.EncodeToString(b)
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	u, err := st.CreateUser(store.User{Login: *login, Email: *email, PassHash: hash, Role: *role, Verified: true})
	if err != nil {
		return err
	}
	fmt.Printf("создан пользователь #%d %s (%s)\nвременный пароль: %s\nсмените его в /account после входа\n", u.ID, u.Login, u.Role, pw)
	return nil
}

// openBase opens the store under root; only one process may hold it (AUTH_RND §2).
func openBase(root string) (*store.Store, error) {
	dir := config.Config{Root: root}.DBDir()
	st, err := store.Open(dir, store.Options{})
	if errors.Is(err, store.ErrLocked) {
		return nil, fmt.Errorf("база %s занята другим процессом (запущен serve?): остановите его и повторите", dir)
	}
	return st, err
}

func compact(args []string) error {
	fs := flag.NewFlagSet("compact", flag.ContinueOnError)
	root := fs.String("r", config.Default().Root, "data root directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	st, err := openBase(*root)
	if err != nil {
		return err
	}
	defer st.Close()
	return st.Compact()
}
