// Command server runs the API and background workers, and provides maintenance subcommands.
//
//	server serve                 start HTTP API (+ workers unless APP_RUN_WORKERS=false)
//	server migrate up|down|version
//	server seed                  load demo data (refuses to run when APP_ENV=production)
//	server create-admin -email E -name N   (password read from ADMIN_PASSWORD)
//	server recalc                rebuild cached progress for all projects
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/company/projectsystem/internal/app"
	"github.com/company/projectsystem/internal/config"
	"github.com/company/projectsystem/internal/database"
	"github.com/company/projectsystem/internal/mailer"
	"github.com/company/projectsystem/internal/models"
	"github.com/company/projectsystem/internal/security"
	"github.com/company/projectsystem/internal/seed"
	"github.com/company/projectsystem/internal/service"
	"github.com/company/projectsystem/internal/storage"
	"github.com/company/projectsystem/internal/worker"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	switch cmd {
	case "migrate":
		dir := "up"
		if len(os.Args) > 2 {
			dir = os.Args[2]
		}
		v, err := database.Migrate(cfg.DatabaseURL, dir)
		exitOn(err)
		fmt.Println("migrations:", v)
		return
	case "serve", "seed", "create-admin", "recalc":
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", cmd)
		os.Exit(2)
	}

	if cfg.MigrateOnStart || cmd == "seed" {
		v, err := database.Migrate(cfg.DatabaseURL, "up")
		exitOn(err)
		log.Info("migrations applied", "version", v)
	}
	pool, err := database.Connect(ctx, cfg.DatabaseURL)
	exitOn(err)
	defer pool.Close()

	store, err := newStore(ctx, cfg, log)
	exitOn(err)
	svc := service.New(&service.Deps{DB: pool, Cfg: cfg, Store: store, Log: log, Hasher: security.NewHasher(cfg.SessionSecret), Clock: time.Now})

	switch cmd {
	case "seed":
		exitOn(seed.Run(ctx, svc, log))
		return
	case "create-admin":
		fs := flag.NewFlagSet("create-admin", flag.ExitOnError)
		email := fs.String("email", "", "administrator email")
		name := fs.String("name", "Administrator", "full name")
		_ = fs.Parse(os.Args[2:])
		pw := os.Getenv("ADMIN_PASSWORD")
		exitOn(seed.CreateAdmin(ctx, svc, *email, *name, pw))
		fmt.Println("administrator created:", *email)
		return
	case "recalc":
		n, err := svc.Progress.RecalculateAll(ctx)
		exitOn(err)
		fmt.Printf("recalculated %d projects\n", n)
		return
	}

	if cfg.BootstrapAdminEmail != "" {
		created, err := seed.BootstrapAdmin(ctx, svc, cfg.BootstrapAdminEmail, cfg.BootstrapAdminName, cfg.BootstrapAdminPassword)
		exitOn(err)
		if created {
			log.Info("bootstrap administrator created; remove BOOTSTRAP_ADMIN_PASSWORD from the environment", "email", cfg.BootstrapAdminEmail)
		}
	}

	var m mailer.Mailer = &mailer.Log{L: log}
	if cfg.SMTPHost != "" {
		m = &mailer.SMTP{Host: cfg.SMTPHost, Port: cfg.SMTPPort, Username: cfg.SMTPUsername, Password: cfg.SMTPPassword, From: cfg.SMTPFrom}
	} else {
		log.Info("email is not configured (SMTP_HOST unset): no emails will be sent; in-app notifications and the client portal are unaffected")
	}
	if cfg.RunWorkers {
		w := &worker.Worker{DB: pool, Svc: svc, Mailer: m, Log: log}
		go w.Run(ctx)
	}

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           app.NewRouter(cfg, svc, log),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       5 * time.Minute, // large uploads
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	go func() {
		log.Info("http server listening", "addr", cfg.HTTPAddr, "env", cfg.Env)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("http server failed", "err", err)
			stop()
		}
	}()
	<-ctx.Done()
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}

func newStore(ctx context.Context, cfg *config.Config, log *slog.Logger) (storage.ObjectStore, error) {
	if cfg.S3AccessKey == "" {
		if cfg.IsProduction() {
			return nil, errors.New("S3_ACCESS_KEY / S3_SECRET_KEY are required in production")
		}
		log.Warn("S3 credentials not set: using in-memory object storage (files are lost on restart)")
		return storage.NewMemory(), nil
	}
	var store storage.ObjectStore
	var err error
	for attempt := 1; attempt <= 10; attempt++ {
		store, err = storage.NewS3(ctx, storage.S3Config{Endpoint: cfg.S3Endpoint, PublicEndpoint: cfg.S3PublicEndpoint, AccessKey: cfg.S3AccessKey,
			SecretKey: cfg.S3SecretKey, Bucket: cfg.S3Bucket, Region: cfg.S3Region, UseSSL: cfg.S3UseSSL, PublicUseSSL: cfg.S3PublicUseSSL, CreateBucket: cfg.S3CreateBucket})
		if err == nil {
			return store, nil
		}
		log.Warn("object storage not ready, retrying", "attempt", attempt, "err", err)
		time.Sleep(3 * time.Second)
	}
	return nil, err
}

func exitOn(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

var _ = models.RoleSuperAdmin
