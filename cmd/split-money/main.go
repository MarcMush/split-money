package main

import (
	"log"
	"net/http"
	"os"
	"path/filepath"

	"github.com/MarcMush/split-money/internal/app"
	"github.com/MarcMush/split-money/internal/store"
)

func main() {
	dbPath := env("DB_PATH", "data/split-money.db")
	address := env("ADDRESS", ":8080")

	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		log.Fatalf("create database directory: %v", err)
	}

	database, err := store.Open(dbPath)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer database.Close()

	application, err := app.New(database)
	if err != nil {
		log.Fatalf("initialize application: %v", err)
	}

	log.Printf("Split Money listening on %s", address)
	if err := http.ListenAndServe(address, application.Handler()); err != nil {
		log.Fatal(err)
	}
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
