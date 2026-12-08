package app

import (
	"net/http"
	"strings"
	"testing"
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
		"https://github.com/MarcMush/split-money",
		"https://github.com/MarcMush/split-money/commit/" + commit,
		"https://github.com/MarcMush/split-money/commits/master",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("about page does not contain %q", want)
		}
	}

	status, body = env.get(t, "/fr/about")
	if status != http.StatusOK {
		t.Fatalf("french about: status = %d", status)
	}
	if !strings.Contains(body, "À propos de Split Money") {
		t.Fatal("french about page is not translated")
	}

	status, _ = env.get(t, "/de/about")
	if status != http.StatusNotFound {
		t.Fatalf("unknown language about: status = %d, want 404", status)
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
