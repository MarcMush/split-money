package app

import (
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MarcMush/ardoise/internal/update"
)

const (
	aboutRunningCommit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	aboutMasterCommit  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func TestAboutPage(t *testing.T) {
	commit := "0123456789abcdef0123456789abcdef01234567"
	env := newHTTPEnv(t, Build{Version: "edge", Commit: commit})

	status, body := env.get(t, "/en/about")
	if status != http.StatusOK {
		t.Fatalf("about: status = %d", status)
	}
	for _, want := range []string{
		"edge",
		commit,
		"https://github.com/MarcMush/ardoise",
		"https://github.com/MarcMush/ardoise/commit/" + commit,
		"https://github.com/MarcMush/ardoise/commits/master",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("about page does not contain %q", want)
		}
	}

	status, body = env.get(t, "/fr/about")
	if status != http.StatusOK {
		t.Fatalf("french about: status = %d", status)
	}
	if !strings.Contains(html.UnescapeString(body), "À propos de L'Ardoise") {
		t.Fatal("french about page is not translated")
	}

	status, _ = env.get(t, "/de/about")
	if status != http.StatusNotFound {
		t.Fatalf("unknown language about: status = %d, want 404", status)
	}
}

func TestAboutPageShowsUpdateStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"sha":"` + aboutMasterCommit + `"}`))
	}))
	defer server.Close()

	env := newHTTPEnv(t, Build{Version: "edge", Commit: aboutRunningCommit})
	env.app.Update = update.New(update.Config{Version: "edge", Commit: aboutRunningCommit, BaseURL: server.URL})

	status, body := env.get(t, "/en/about")
	if status != http.StatusOK {
		t.Fatalf("about: status = %d", status)
	}
	for _, want := range []string{
		"This build is behind master",
		aboutMasterCommit[:7],
		"update-status-outdated",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("about page does not contain %q", want)
		}
	}

	_, body = env.get(t, "/fr/about")
	if !strings.Contains(body, "Cette version est derrière master") {
		t.Fatal("french about page does not translate the update status")
	}
}

func TestAboutPageShowsCurrentRelease(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"v0.0.1"}`))
	}))
	defer server.Close()

	env := newHTTPEnv(t, Build{Version: "v0.0.1", Commit: "0123456789abcdef0123456789abcdef01234567"})
	env.app.Update = update.New(update.Config{Version: "v0.0.1", BaseURL: server.URL})

	status, body := env.get(t, "/en/about")
	if status != http.StatusOK {
		t.Fatalf("about: status = %d", status)
	}
	if !strings.Contains(body, "You are running the latest release.") {
		t.Fatal("about page does not report the current release")
	}
}

func TestAboutPageWithDisabledUpdateCheck(t *testing.T) {
	env := newHTTPEnv(t, Build{Version: "edge", Commit: aboutRunningCommit})
	env.app.Update = update.New(update.Config{Version: "edge", Disabled: true})

	status, body := env.get(t, "/en/about")
	if status != http.StatusOK {
		t.Fatalf("about: status = %d", status)
	}
	if !strings.Contains(body, "Update checks are disabled.") {
		t.Fatal("about page does not report the disabled update check")
	}
}

func TestLegacyTripLinkStillRedirects(t *testing.T) {
	env := newHTTPEnv(t)

	status, _ := env.get(t, "/t/sometoken")
	if status != http.StatusPermanentRedirect {
		t.Fatalf("legacy trip link: status = %d, want 308", status)
	}
}

func TestAboutPageWithoutBuildInfo(t *testing.T) {
	env := newHTTPEnv(t)

	status, body := env.get(t, "/en/about")
	if status != http.StatusOK {
		t.Fatalf("about: status = %d", status)
	}
	if !strings.Contains(body, "unknown") {
		t.Fatal("about page does not mark missing build information")
	}
}
