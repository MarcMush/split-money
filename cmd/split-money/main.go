package main

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/MarcMush/split-money/internal/app"
	"github.com/MarcMush/split-money/internal/store"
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

	log.Printf("Split Money listening on %s", address)
	server := &http.Server{
		Addr:              address,
		Handler:           application.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	if err := server.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
