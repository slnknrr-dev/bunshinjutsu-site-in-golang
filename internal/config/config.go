// Package config reads settings from a ".kujojotaro" file (key = value, # comments)
// and command-line flags; flags win over the file, the file wins over defaults.
//
//	# .kujojotaro
//	addr      = :8080
//	root      = ./var
//	base_url  = https://example.org
//	smtp.host = smtp.example.org
//	smtp.port = 587
//	smtp.user = robot@example.org
//	smtp.pass = secret            # or env BUNSHIN_SMTP_PASS
//	smtp.from = BunshinJutsu <robot@example.org>
//	smtp.tls  = starttls          # starttls | tls | none
//	proxy_secret = …              # or env BUNSHIN_PROXY_SECRET: trust relays signed with it
package config

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"bunshinjutsu/internal/mail"
)

const FileName = ".kujojotaro"

type Config struct {
	Addr        string
	Root        string // data root: <root>/db, <root>/media, <root>/outbox
	BaseURL     string // absolute URL used in e-mail links
	SessionDays int
	TLSCert     string
	TLSKey      string
	Seed        bool // load demo titles into an empty database
	ProxySecret string // trust the client address signed by a relay (CLI_RND §3)
	SMTP        mail.SMTPConfig
}

func Default() Config {
	return Config{
		Addr:        ":8080",
		Root:        "var",
		BaseURL:     "http://localhost:8080",
		SessionDays: 30,
		Seed:        true,
		SMTP:        mail.SMTPConfig{Port: 587, TLS: "starttls", From: "BunshinJutsu <noreply@localhost>"},
	}
}

func (c Config) DBDir() string     { return filepath.Join(c.Root, "db") }
func (c Config) MediaDir() string  { return filepath.Join(c.Root, "media") }
func (c Config) OutboxDir() string { return filepath.Join(c.Root, "outbox") }

// Load parses args (without the sub-command name). The config file is looked up
// with -c, else ./.kujojotaro if present.
func Load(args []string) (Config, error) {
	c := Default()
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	file := fs.String("c", "", "config file (default ./"+FileName+" if present)")
	addr := fs.String("addr", "", "listen address, e.g. :8080")
	root := fs.String("r", "", "data root directory (db, media, outbox)")
	base := fs.String("base-url", "", "public base URL for links in e-mails")
	cert := fs.String("tls-cert", "", "TLS certificate file")
	key := fs.String("tls-key", "", "TLS key file")
	noSeed := fs.Bool("no-seed", false, "do not load demo titles into an empty database")
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	path := *file
	if path == "" {
		if _, err := os.Stat(FileName); err == nil {
			path = FileName
		}
	}
	if path != "" {
		if err := c.readFile(path); err != nil {
			return c, err
		}
	}
	set := func(dst *string, v string) {
		if v != "" {
			*dst = v
		}
	}
	set(&c.Addr, *addr)
	set(&c.Root, *root)
	set(&c.BaseURL, *base)
	set(&c.TLSCert, *cert)
	set(&c.TLSKey, *key)
	if *noSeed {
		c.Seed = false
	}
	if v := os.Getenv("BUNSHIN_PROXY_SECRET"); v != "" {
		c.ProxySecret = v
	}
	if v := os.Getenv("BUNSHIN_SMTP_PASS"); v != "" {
		c.SMTP.Password = v
	}
	c.BaseURL = strings.TrimRight(c.BaseURL, "/")
	if (c.TLSCert == "") != (c.TLSKey == "") {
		return c, fmt.Errorf("config: --tls-cert and --tls-key go together")
	}
	return c, nil
}

func (c *Config) readFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if i := strings.Index(line, " #"); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return fmt.Errorf("%s:%d: expected key = value", path, n)
		}
		if err := c.set(strings.TrimSpace(k), strings.TrimSpace(v)); err != nil {
			return fmt.Errorf("%s:%d: %w", path, n, err)
		}
	}
	return sc.Err()
}

func (c *Config) set(k, v string) error {
	num := func(dst *int) error {
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("%s: not a number", k)
		}
		*dst = n
		return nil
	}
	switch k {
	case "addr":
		c.Addr = v
	case "root":
		c.Root = v
	case "base_url":
		c.BaseURL = v
	case "session_days":
		return num(&c.SessionDays)
	case "tls_cert":
		c.TLSCert = v
	case "tls_key":
		c.TLSKey = v
	case "seed":
		c.Seed = v == "true" || v == "1" || v == "yes"
	case "proxy_secret":
		c.ProxySecret = v
	case "smtp.host":
		c.SMTP.Host = v
	case "smtp.port":
		return num(&c.SMTP.Port)
	case "smtp.user":
		c.SMTP.User = v
	case "smtp.pass":
		c.SMTP.Password = v
	case "smtp.from":
		c.SMTP.From = v
	case "smtp.tls":
		if v != "starttls" && v != "tls" && v != "none" {
			return fmt.Errorf("smtp.tls: starttls | tls | none")
		}
		c.SMTP.TLS = v
	default:
		return fmt.Errorf("unknown key %q", k)
	}
	return nil
}
