// Package mail sends transactional e-mail: over SMTP (STARTTLS or implicit TLS)
// or, when no SMTP host is configured, into an "outbox" directory as .eml files
// so local development needs no mail server.
package mail

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"log/slog"
	"mime"
	"net"
	"net/smtp"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Message struct {
	To      string
	Subject string
	Text    string
}

type Mailer interface {
	Send(m Message) error
}

type SMTPConfig struct {
	Host     string
	Port     int
	User     string
	Password string
	From     string
	// TLS: "starttls" (default, port 587), "tls" (implicit, port 465), "none" (local relay only)
	TLS string
}

// Build renders an RFC 5322 message with a UTF-8 subject and body.
func Build(from string, m Message, now time.Time) []byte {
	id := make([]byte, 12)
	rand.Read(id)
	host := "localhost"
	if i := strings.LastIndex(from, "@"); i >= 0 {
		host = strings.Trim(from[i+1:], "> ")
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\n", from)
	fmt.Fprintf(&b, "To: %s\r\n", m.To)
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", m.Subject))
	fmt.Fprintf(&b, "Date: %s\r\n", now.Format(time.RFC1123Z))
	fmt.Fprintf(&b, "Message-ID: <%s@%s>\r\n", hex.EncodeToString(id), host)
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(strings.ReplaceAll(m.Text, "\n", "\r\n"))
	return b.Bytes()
}

// ---------- SMTP ----------

type SMTP struct{ C SMTPConfig }

func (s SMTP) Send(m Message) error {
	if strings.ContainsAny(m.To, "\r\n") || strings.ContainsAny(m.Subject, "\r\n") {
		return fmt.Errorf("mail: header injection")
	}
	addr := net.JoinHostPort(s.C.Host, fmt.Sprint(s.C.Port))
	d := net.Dialer{Timeout: 15 * time.Second}
	var conn net.Conn
	var err error
	if s.C.TLS == "tls" {
		conn, err = tls.DialWithDialer(&d, "tcp", addr, &tls.Config{ServerName: s.C.Host})
	} else {
		conn, err = d.Dial("tcp", addr)
	}
	if err != nil {
		return err
	}
	conn.SetDeadline(time.Now().Add(60 * time.Second))
	c, err := smtp.NewClient(conn, s.C.Host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if s.C.TLS == "" || s.C.TLS == "starttls" {
		if err := c.StartTLS(&tls.Config{ServerName: s.C.Host}); err != nil {
			return fmt.Errorf("mail: starttls: %w", err)
		}
	}
	if s.C.User != "" {
		if err := c.Auth(smtp.PlainAuth("", s.C.User, s.C.Password, s.C.Host)); err != nil {
			return err
		}
	}
	if err := c.Mail(envelope(s.C.From)); err != nil {
		return err
	}
	if err := c.Rcpt(m.To); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(Build(s.C.From, m, time.Now())); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// envelope extracts "a@b" from "Name <a@b>".
func envelope(from string) string {
	if i, j := strings.Index(from, "<"), strings.Index(from, ">"); i >= 0 && j > i {
		return from[i+1 : j]
	}
	return from
}

// ---------- outbox (development) ----------

type Outbox struct {
	Dir  string
	From string
}

func (o Outbox) Send(m Message) error {
	if err := os.MkdirAll(o.Dir, 0o755); err != nil {
		return err
	}
	now := time.Now()
	name := fmt.Sprintf("%s-%s.eml", now.Format("20060102-150405.000"), sanitize(m.To))
	p := filepath.Join(o.Dir, name)
	if err := os.WriteFile(p, Build(o.From, m, now), 0o600); err != nil {
		return err
	}
	slog.Info("mail written to outbox", "to", m.To, "subject", m.Subject, "file", p)
	return nil
}

func sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' {
			return r
		}
		return '_'
	}, s)
}

// Memory collects messages (tests).
type Memory struct{ Sent []Message }

func (m *Memory) Send(x Message) error { m.Sent = append(m.Sent, x); return nil }
