package update

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const (
	runningCommit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	masterCommit  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func serveJSON(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func writeJSON(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, body)
}

func TestReleaseCheck(t *testing.T) {
	t.Parallel()

	server := serveJSON(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != apiPath+"/releases/latest" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		writeJSON(w, `{"tag_name":"v0.0.2"}`)
	})

	status := New(Config{Version: "v0.0.1", BaseURL: server.URL}).Status(context.Background())
	want := Status{
		State:  "outdated",
		Hint:   "about.update_new_release",
		Latest: "v0.0.2",
		URL:    "https://github.com/MarcMush/split-money/releases/tag/v0.0.2",
	}
	if status != want {
		t.Fatalf("status = %+v, want %+v", status, want)
	}
}

func TestReleaseCheckFallsBackToTags(t *testing.T) {
	t.Parallel()

	server := serveJSON(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case apiPath + "/releases/latest":
			http.NotFound(w, r)
		case apiPath + "/tags":
			if r.URL.Query().Get("per_page") != "1" {
				t.Errorf("per_page = %q, want 1", r.URL.Query().Get("per_page"))
			}
			writeJSON(w, `[{"name":"v0.0.2"},{"name":"v0.0.1"}]`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	})

	status := New(Config{Version: "v0.0.1", BaseURL: server.URL}).Status(context.Background())
	if status.State != "outdated" || status.Latest != "v0.0.2" {
		t.Fatalf("status = %+v, want an outdated tag from the tags", status)
	}
}

func TestReleaseCheckCurrent(t *testing.T) {
	t.Parallel()

	server := serveJSON(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, `{"tag_name":"v0.0.1"}`)
	})

	status := New(Config{Version: "0.0.1", BaseURL: server.URL}).Status(context.Background())
	if status.State != "current" || status.Hint != "about.update_latest_release" || status.Latest != "v0.0.1" {
		t.Fatalf("status = %+v, want the current release", status)
	}
}

func TestEdgeCheckBehind(t *testing.T) {
	t.Parallel()

	server := serveJSON(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != apiPath+"/commits/master" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		writeJSON(w, `{"sha":"`+masterCommit+`"}`)
	})

	status := New(Config{Version: "edge", Commit: runningCommit, BaseURL: server.URL}).Status(context.Background())
	want := Status{
		State:  "outdated",
		Hint:   "about.update_behind",
		Latest: masterCommit[:7],
		URL:    "https://github.com/MarcMush/split-money/commit/" + masterCommit,
	}
	if status != want {
		t.Fatalf("status = %+v, want %+v", status, want)
	}
}

func TestEdgeCheckCurrent(t *testing.T) {
	t.Parallel()

	server := serveJSON(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, `{"sha":"`+runningCommit+`"}`)
	})

	status := New(Config{Version: "edge", Commit: runningCommit, BaseURL: server.URL}).Status(context.Background())
	if status.State != "current" || status.Hint != "about.update_latest_commit" || status.Latest != runningCommit[:7] {
		t.Fatalf("status = %+v, want the current commit", status)
	}
}

func TestBuildWithoutCommit(t *testing.T) {
	t.Parallel()

	var requests atomic.Int32
	server := serveJSON(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.NotFound(w, r)
	})

	status := New(Config{Version: "dev", BaseURL: server.URL}).Status(context.Background())
	if status.State != "unknown" || status.Hint != "about.update_no_commit" {
		t.Fatalf("status = %+v, want a build without commit information", status)
	}
	if requests.Load() != 0 {
		t.Fatalf("requested %d times, want none without a commit", requests.Load())
	}
}

func TestStatusIsCached(t *testing.T) {
	t.Parallel()

	var requests atomic.Int32
	server := serveJSON(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		writeJSON(w, `{"tag_name":"v0.0.1"}`)
	})

	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	checker := New(Config{Version: "v0.0.1", BaseURL: server.URL, Now: func() time.Time { return now }})
	checker.Status(context.Background())
	checker.Status(context.Background())
	if requests.Load() != 1 {
		t.Fatalf("requested %d times, want 1", requests.Load())
	}
}

func TestFailedCheckIsRetriedSooner(t *testing.T) {
	t.Parallel()

	var requests atomic.Int32
	server := serveJSON(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Error(w, "boom", http.StatusInternalServerError)
	})

	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	checker := New(Config{Version: "v0.0.1", BaseURL: server.URL, Now: func() time.Time { return now }})
	status := checker.Status(context.Background())
	if status != failedStatus {
		t.Fatalf("status = %+v, want a failed check", status)
	}
	if requests.Load() != 2 {
		t.Fatalf("requested %d times, want the release and the tag fallback", requests.Load())
	}

	now = now.Add(failedTTL + time.Minute)
	checker.Status(context.Background())
	if requests.Load() != 4 {
		t.Fatalf("requested %d times, want a retry", requests.Load())
	}
}

func TestDisabledCheck(t *testing.T) {
	t.Parallel()

	status := New(Config{Version: "v0.0.1", Disabled: true}).Status(context.Background())
	if status != disabledStatus {
		t.Fatalf("status = %+v, want a disabled check", status)
	}
}
