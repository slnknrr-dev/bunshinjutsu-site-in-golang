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
//	ffmpeg    = C:/tools/ffmpeg.exe  # or bypass (no video); unset = searched (VIDEO_RND §9)
//	video.min = 144                # -min / -max / -lazy / -j / -k / -webm (VIDEO_RND §4)
//	upload_max_mb = 4096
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
	Seed        bool   // load demo titles into an empty database
	ProxySecret string // trust the client address signed by a relay (CLI_RND §3)
	FFmpeg      string // path to ffmpeg; empty = look in PATH (VIDEO_RND)
	Video       VideoConfig
	UploadMaxMB int
	SMTP        mail.SMTPConfig
}

// VideoConfig: the transcoder flags of ../a-lot-of.txt (VIDEO_RND §4).
type VideoConfig struct {
	Min, Max                int
	Lazy, Juice, Keep, WebM bool
}

func Default() Config {
	return Config{
		Video:       VideoConfig{Min: 144, Max: 1080},
		UploadMaxMB: 4096,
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
func (c Config) UploadDir() string { return filepath.Join(c.Root, "uploads") }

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
	ffmpeg := fs.String("ffmpeg", "", "path to ffmpeg for video uploads (default: PATH and package manager places); bypass = no video")
	vmin := fs.Int("min", 0, "lowest video quality, e.g. 144")
	vmax := fs.Int("max", 0, "highest video quality, e.g. 1080")
	lazy := fs.Bool("lazy", false, "make qualities above -min on the first view")
	juice := fs.Bool("j", false, "also make one file video.mp4 (a direct link)")
	keep := fs.Bool("k", false, "with -j: keep HLS too")
	webm := fs.Bool("webm", false, "with -j: video.webm instead of video.mp4")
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
	set(&c.FFmpeg, *ffmpeg)
	if *vmin > 0 {
		c.Video.Min = *vmin
	}
	if *vmax > 0 {
		c.Video.Max = *vmax
	}
	c.Video.Lazy = c.Video.Lazy || *lazy
	c.Video.Juice = c.Video.Juice || *juice
	c.Video.Keep = c.Video.Keep || *keep
	c.Video.WebM = c.Video.WebM || *webm
	if c.Video.Min > c.Video.Max {
		return c, fmt.Errorf("config: -min %d is above -max %d", c.Video.Min, c.Video.Max)
	}
	if (c.Video.Keep || c.Video.WebM) && !c.Video.Juice {
		return c, fmt.Errorf("config: -k and -webm go with -j")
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
	case "ffmpeg":
		c.FFmpeg = v
	case "video.min":
		return num(&c.Video.Min)
	case "video.max":
		return num(&c.Video.Max)
	case "video.lazy", "video.j", "video.k", "video.webm":
		b := v == "true" || v == "1" || v == "yes"
		*map[string]*bool{"video.lazy": &c.Video.Lazy, "video.j": &c.Video.Juice, "video.k": &c.Video.Keep, "video.webm": &c.Video.WebM}[k] = b
	case "upload_max_mb":
		return num(&c.UploadMaxMB)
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
