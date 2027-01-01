// Command api runs the Kipu HTTP API server.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/alexedwards/scs/pgxstore"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/config"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/httpapi"
)

const shutdownTimeout = 10 * time.Second

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	// Packages without a logger of their own write through the same handler.
	slog.SetDefault(logger)

	if err := run(context.Background(), logger); err != nil {
		logger.Error("api stopped with error", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}

	// The pool is opened at startup so a bad DATABASE_URL fails fast. Domain
	// modules receive it as they are added.
	pool, err := database.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	// Refuse to serve with a role that would skip row-level security.
	if err := database.RequireRLSRole(ctx, pool); err != nil {
		return err
	}

	sessionStore := pgxstore.New(pool)
	defer sessionStore.StopCleanup()
	sessions := auth.NewSessionManager(sessionStore, cfg.CookieSecure)

	srv := &http.Server{
		Addr: cfg.HTTPAddr,
		Handler: httpapi.New(pool, sessions,
			httpapi.WithTrustedProxies(cfg.TrustedProxies),
			httpapi.WithPrivacyPolicyRequired(cfg.PrivacyPolicyRequired),
		),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		ErrorLog:          httpapi.NewErrorLog(logger),
	}

	serveErr := make(chan error, 1)
	go func() {
		logger.Info("api listening", "addr", cfg.HTTPAddr)
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		return fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
	}

	logger.Info("shutting down")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("http server shutdown: %w", err)
	}

	return nil
}
