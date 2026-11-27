// relay.go: the proxy and cache modes of the command line (CLI_RND §3–§4).
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"bunshinjutsu/internal/relay"
)

// parseMixed lets flags and positional arguments come in any order.
func parseMixed(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func secretFlag(fs *flag.FlagSet) *string {
	return fs.String("s", os.Getenv("BUNSHIN_PROXY_SECRET"), "sign the client address for serve's proxy_secret (or env BUNSHIN_PROXY_SECRET)")
}

func proxyCmd(args []string) error {
	fs := flag.NewFlagSet("proxy", flag.ContinueOnError)
	addr := fs.String("addr", ":8081", "listen address")
	secret := secretFlag(fs)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "использование: bunshinjutsu proxy ORIGIN… [-addr :8081] [-s SECRET]")
		fs.PrintDefaults()
	}
	origins, err := parseMixed(fs, args)
	if err != nil {
		return err
	}
	p, err := relay.NewProxy(origins, *secret)
	if err != nil {
		fs.Usage()
		return err
	}
	return listen(*addr, p, "proxy", origins)
}

func cacheCmd(args []string) error {
	fs := flag.NewFlagSet("cache", flag.ContinueOnError)
	addr := fs.String("addr", ":8081", "listen address")
	dir := fs.String("w", "", "directory for the kept files (required)")
	secret := secretFlag(fs)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "использование: bunshinjutsu cache ORIGIN… -w DIR [-addr :8081] [-s SECRET]")
		fs.PrintDefaults()
	}
	origins, err := parseMixed(fs, args)
	if err != nil {
		return err
	}
	if *dir == "" {
		fs.Usage()
		return fmt.Errorf("нужна папка -w")
	}
	p, err := relay.NewProxy(origins, *secret)
	if err != nil {
		fs.Usage()
		return err
	}
	if _, err := relay.NewCache(p, *dir); err != nil {
		return err
	}
	return listen(*addr, p, "cache", origins)
}

// listen serves h until SIGINT / SIGTERM.
func listen(addr string, h http.Handler, mode string, origins []string) error {
	hs := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errc := make(chan error, 1)
	go func() {
		slog.Info("listening", "mode", mode, "addr", addr, "origins", origins)
		errc <- hs.ListenAndServe()
	}()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return hs.Shutdown(sctx)
}
