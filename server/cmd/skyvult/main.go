// Command skyvult runs the Skyvult backend: JSON API under /api, live sockets under /ws.
//
// Settings come from the environment:
//
//	SKYVULT_ADDR             listen address (default ":8080")
//	SKYVULT_DB               SQLite file (default "skyvult.db")
//	SKYVULT_DEV=1            plain-http dev: session cookie without Secure
//	SKYVULT_ADMIN_EMAILS     comma-separated emails that get the admin role
//	SKYVULT_TRUSTED_ORIGINS  comma-separated origins allowed to call cross-origin
//	SKYVULT_PUBLIC_URL       where players open the app, for invite links (default: the request's host)
//	SKYVULT_TRUST_PROXY=1    read the client IP from the last X-Forwarded-For entry (only behind exactly one proxy you run, e.g. Caddy)
//	SKYVULT_SECRET           signs unsubscribe links and phone codes (default: generated once, kept in the database)
//
// Email and SMS (see .env.example; a channel without its keys is skipped and noted in the outbox):
//
//	EMAILIT_API_KEY, EMAIL_FROM, EMAIL_REPLY_TO, EMAILIT_WEBHOOK_SECRET, BMS_API_KEY, BMS_SENDER_ID
//	APP_URL                  same as SKYVULT_PUBLIC_URL (links in emails)
//
// Google sign-in: GOOGLE_CLIENT_ID (the OAuth web client ID; the front end needs the same value
// in VITE_GOOGLE_CLIENT_ID). Unset, the Google endpoint answers 503.
//
// A .env file in the working directory is read at start; real environment variables win.
//
// `skyvult backup <file>` writes a consistent copy of SKYVULT_DB, safe while the server runs.
package main

import (
	"bufio"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/elly0012/skyvult2/server/internal/api"
	"github.com/elly0012/skyvult2/server/internal/game"
	"github.com/elly0012/skyvult2/server/internal/google"
	"github.com/elly0012/skyvult2/server/internal/notify"
	"github.com/elly0012/skyvult2/server/internal/store"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if len(os.Args) == 3 && os.Args[1] == "backup" {
		// skyvult backup <file>: a consistent copy of SKYVULT_DB, safe while the server runs.
		if err := backup(os.Args[2]); err != nil {
			log.Error("backup failed", "err", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "alert-test" {
		// skyvult alert-test: sends one message to the Telegram alerts chat.
		if err := alertTest(); err != nil {
			log.Error("alert test failed", "err", err)
			os.Exit(1)
		}
		log.Info("alert sent: check Telegram")
		return
	}
	if err := run(log); err != nil {
		log.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	if err := loadEnvFiles(); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	addr := env("SKYVULT_ADDR", ":8080")
	dbPath := env("SKYVULT_DB", "skyvult.db")
	dev := os.Getenv("SKYVULT_DEV") == "1"

	st, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	eng := game.New(st, log)
	if err := eng.Load(ctx, time.Now()); err != nil {
		return err
	}

	secret := os.Getenv("SKYVULT_SECRET")
	if secret == "" {
		if secret, err = st.Secret(ctx); err != nil {
			return err
		}
	}
	nc := api.NotifyConfig{Secret: secret, WebhookSecret: os.Getenv("EMAILIT_WEBHOOK_SECRET"), Dev: dev}
	nc.SkipTestAddresses = true
	switch {
	case os.Getenv("EMAILIT_API_KEY") != "":
		nc.Email = &notify.EmailConfig{Provider: "emailit", APIKey: os.Getenv("EMAILIT_API_KEY"), From: os.Getenv("EMAIL_FROM"), ReplyTo: os.Getenv("EMAIL_REPLY_TO")}
		if nc.Email.From == "" {
			return errors.New("EMAIL_FROM is required when EMAILIT_API_KEY is set")
		}
	case os.Getenv("RESEND_API_KEY") != "":
		nc.Email = &notify.EmailConfig{Provider: "resend", APIKey: os.Getenv("RESEND_API_KEY"),
			From: env("RESEND_FROM", os.Getenv("EMAIL_FROM")), ReplyTo: env("RESEND_REPLY_TO", os.Getenv("EMAIL_REPLY_TO"))}
		if nc.Email.From == "" {
			return errors.New("RESEND_FROM (or EMAIL_FROM) is required when RESEND_API_KEY is set")
		}
	}
	if key := os.Getenv("BMS_API_KEY"); key != "" {
		nc.SMS = &notify.BMSConfig{APIKey: key, Sender: env("BMS_SENDER_ID", "Skyvult")}
	}
	tg := telegramConfig()
	if dev && os.Getenv("SKYVULT_DEV_SEND") != "1" && (nc.Email != nil || nc.SMS != nil || tg != nil) {
		// A dev server stays quiet unless asked: test sign-ups would otherwise get real welcome
		// emails, phone codes would cost real SMS, and testing would buzz the team's Telegram.
		log.Info("dev: email, SMS and Telegram keys found but not used (set SKYVULT_DEV_SEND=1 to send for real)")
		nc.Email, nc.SMS, tg = nil, nil, nil
	}
	publicURL := env("SKYVULT_PUBLIC_URL", os.Getenv("APP_URL"))
	if publicURL == "" && !dev {
		log.Warn("SKYVULT_PUBLIC_URL (or APP_URL) is not set: links in emails will point at http://localhost:5173")
	}
	var gv *google.Verifier
	if id := os.Getenv("GOOGLE_CLIENT_ID"); id != "" {
		gv = &google.Verifier{ClientID: id}
	}
	log.Info("google sign-in", "on", gv != nil)
	emailVia := "off"
	if nc.Email != nil {
		emailVia = nc.Email.ProviderName()
	}
	log.Info("notifications", "email", emailVia, "sms", nc.SMS != nil, "webhook", nc.WebhookSecret != "", "telegram alerts", tg != nil)

	admins := map[string]bool{}
	for _, e := range list("SKYVULT_ADMIN_EMAILS") {
		admins[strings.ToLower(e)] = true
	}
	srv := api.New(api.Config{
		SecureCookies:  !dev,
		AdminEmails:    admins,
		TrustedOrigins: list("SKYVULT_TRUSTED_ORIGINS"),
		TrustProxy:     os.Getenv("SKYVULT_TRUST_PROXY") == "1",
		PublicURL:      publicURL,
		Notify:         nc,
		Google:         gv,
		LeaderboardTTL: 10 * time.Second,
		Alerts:         tg,
		DBPath:         dbPath,
	}, st, eng, log)

	engineDone := make(chan struct{})
	go func() { eng.Run(ctx); close(engineDone) }()
	go srv.RunAwards(ctx)
	go srv.RunLeagues(ctx)
	go srv.RunAlerts(ctx)
	go srv.RunWatchdog(ctx)
	visitsDone := make(chan struct{})
	go func() { srv.RunVisits(ctx); close(visitsDone) }()
	go srv.RunNotifications(ctx)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Hour):
				if err := st.DeleteExpiredSessions(ctx, time.Now().UnixMilli()); err != nil {
					log.Error("clean sessions", "err", err)
				}
				if err := st.PruneScores(ctx, time.Now().UnixMilli()); err != nil {
					log.Error("prune scores", "err", err)
				}
			}
		}
	}()

	hs := &http.Server{Addr: addr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second, MaxHeaderBytes: 32 << 10}
	errc := make(chan error, 1)
	go func() { errc <- hs.ListenAndServe() }()
	log.Info("skyvult server listening", "addr", addr, "db", dbPath, "dev", dev)
	srv.Started()

	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("shutting down")
		shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		hs.Shutdown(shut)
		<-engineDone // results being saved finish before the database closes
		<-visitsDone // and open visits are written
	}
	return nil
}

// telegramConfig is the team alerts chat, or nil when it isn't set up.
func telegramConfig() *notify.TelegramConfig {
	token, chat := os.Getenv("TELEGRAM_BOT_TOKEN"), os.Getenv("TELEGRAM_CHAT_ID")
	if token == "" || chat == "" {
		return nil
	}
	return &notify.TelegramConfig{Token: token, ChatID: chat}
}

func alertTest() error {
	if err := loadEnvFiles(); err != nil {
		return err
	}
	tg := telegramConfig()
	if tg == nil {
		return errors.New("set TELEGRAM_BOT_TOKEN and TELEGRAM_CHAT_ID first")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	host, _ := os.Hostname()
	return notify.SendTelegram(ctx, *tg, "✅ Skyvult alerts are connected ("+host+").\n"+
		"You'll get: support messages, investor enquiries, reported community messages, server errors, and a summary at 07:00 GMT.")
}

func backup(dest string) error {
	if err := loadEnvFiles(); err != nil {
		return err
	}
	st, err := store.Open(env("SKYVULT_DB", "skyvult.db"))
	if err != nil {
		return err
	}
	defer st.Close()
	return st.Backup(context.Background(), dest)
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func list(key string) []string {
	var out []string
	for _, v := range strings.Split(os.Getenv(key), ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// loadEnvFiles reads .env.local, then .env. A setting already made wins, so the real
// environment beats .env.local, which beats .env. Settings the server doesn't use are ignored.
func loadEnvFiles() error {
	for _, f := range []string{".env.local", ".env"} {
		if err := loadDotEnv(f); err != nil {
			return err
		}
	}
	return nil
}

// loadDotEnv sets KEY=VALUE lines from path (if it exists) without overriding the real environment.
// Values are never logged.
func loadDotEnv(path string) error {
	f, err := os.Open(path) // #nosec G304 -- path is the constant ".env" or ".env.local"
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(strings.TrimPrefix(line, "export "), "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
			v = v[1 : len(v)-1]
		}
		if _, set := os.LookupEnv(k); !set {
			os.Setenv(k, v)
		}
	}
	return sc.Err()
}
