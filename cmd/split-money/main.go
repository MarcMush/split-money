package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/MarcMush/split-money/internal/app"
	"github.com/MarcMush/split-money/internal/store"
	"github.com/MarcMush/split-money/internal/update"
)

// version and commit are stamped into the binary at build time (see Dockerfile).
var (
	version = "dev"
	commit  = ""
)

func main() {
	dbPath := env("DB_PATH", "data/split-money.db")
	address := ":" + env("PORT", "8080")

	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		log.Fatalf("create database directory: %v", err)
	}

	database, err := store.Open(dbPath)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer database.Close()

	application, err := app.New(database, app.Build{Version: version, Commit: commit})
	if err != nil {
		log.Fatalf("initialize application: %v", err)
	}
	application.Update = update.New(update.Config{
		Version:  version,
		Commit:   commit,
		Disabled: strings.EqualFold(strings.TrimSpace(os.Getenv("UPDATE_CHECK")), "off"),
	})

	server := &http.Server{
		Addr:              address,
		Handler:           application.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			log.Printf("shut down: %v", err)
		}
	}()

	log.Printf("Split Money listening on %s", address)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
