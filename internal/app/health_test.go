package app

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestHealthz(t *testing.T) {
	env := newHTTPEnv(t)

	status, body := env.get(t, "/healthz")
	if status != http.StatusOK {
		t.Fatalf("healthz: status = %d", status)
	}
	if body != "ok\n" {
		t.Fatalf("healthz: body = %q", body)
	}
}

func TestHealthzWhenDatabaseIsClosed(t *testing.T) {
	env := newHTTPEnv(t)
	if err := env.store.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	status, _ := env.get(t, "/healthz")
	if status != http.StatusServiceUnavailable {
		t.Fatalf("healthz: status = %d, want 503", status)
	}
}

func TestHealthzWhenDataDirectoryIsReadOnly(t *testing.T) {
	env := newHTTPEnv(t)

	if err := os.Chmod(env.dataDir, 0o500); err != nil {
		t.Fatalf("chmod data directory: %v", err)
	}
	t.Cleanup(func() { os.Chmod(env.dataDir, 0o700) })

	status, body := env.get(t, "/healthz")
	if status != http.StatusServiceUnavailable {
		t.Fatalf("healthz: status = %d, want 503", status)
	}
	if !strings.Contains(body, "not writable") {
		t.Fatalf("healthz: body = %q", body)
	}
}
