package app

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestReadOnlyLink(t *testing.T) {
	env := newHTTPEnv(t)
	a := seedFixture(t, env.store, "A")
	if a.trip.ReadToken == "" || a.trip.ReadToken == a.trip.Token {
		t.Fatalf("unexpected read token %q", a.trip.ReadToken)
	}

	status, body := env.get(t, "/en/t/"+a.trip.ReadToken)
	if status != http.StatusOK {
		t.Fatalf("read-only dashboard: status = %d", status)
	}
	if !strings.Contains(body, "Read-only view") {
		t.Fatal("read-only dashboard has no banner")
	}
	if strings.Contains(body, "Trip settings") {
		t.Fatal("read-only dashboard offers the settings page")
	}

	status, body = env.get(t, "/en/t/"+a.trip.ReadToken+"/families")
	if status != http.StatusOK {
		t.Fatalf("read-only families: status = %d", status)
	}
	if strings.Contains(body, "/families/new") {
		t.Fatal("read-only families page offers adding a family")
	}

	status, _ = env.get(t, "/en/t/"+a.trip.ReadToken+"/settings")
	if status != http.StatusNotFound {
		t.Fatalf("read-only settings: status = %d, want 404", status)
	}

	status, _ = env.post(t, "/en/t/"+a.trip.ReadToken+fmt.Sprintf("/families/%d/update", a.family.ID), url.Values{
		"csrf": {env.csrf},
		"name": {"Hijacked"},
	})
	if status != http.StatusForbidden {
		t.Fatalf("read-only POST: status = %d, want 403", status)
	}
	family, err := env.store.GetFamily(a.family.ID)
	if err != nil {
		t.Fatalf("get family: %v", err)
	}
	if family.Name != a.family.Name {
		t.Fatalf("family renamed through read-only link: %q", family.Name)
	}

	status, body = env.get(t, "/en/t/"+a.trip.Token)
	if status != http.StatusOK {
		t.Fatalf("editing dashboard: status = %d", status)
	}
	if strings.Contains(body, "Read-only view") {
		t.Fatal("editing dashboard shows the read-only banner")
	}

	readOnlyPages := []string{
		"", "/families", "/events", fmt.Sprintf("/events/%d", a.event.ID),
		"/bills", fmt.Sprintf("/bills/%d", a.bill.ID), "/settlements", "/audit",
	}
	for _, suffix := range readOnlyPages {
		status, _ := env.get(t, "/en/t/"+a.trip.ReadToken+suffix)
		if status != http.StatusOK {
			t.Fatalf("read-only %q: status = %d", suffix, status)
		}
	}
	blockedPages := []string{
		"/settings", "/recovery", "/families/new",
		fmt.Sprintf("/families/%d/edit", a.family.ID),
		fmt.Sprintf("/families/%d/attendance/edit", a.family.ID),
		fmt.Sprintf("/families/%d/members/edit", a.family.ID),
		"/events/new", "/bills/new",
	}
	for _, suffix := range blockedPages {
		status, _ := env.get(t, "/en/t/"+a.trip.ReadToken+suffix)
		if status != http.StatusNotFound {
			t.Fatalf("read-only %q: status = %d, want 404", suffix, status)
		}
	}

	editingPages := []string{
		"", "/families", "/families/new",
		fmt.Sprintf("/families/%d/edit", a.family.ID),
		fmt.Sprintf("/families/%d/attendance/edit", a.family.ID),
		fmt.Sprintf("/families/%d/members/edit", a.family.ID),
		"/events", "/events/new", fmt.Sprintf("/events/%d", a.event.ID),
		"/bills", "/bills/new", fmt.Sprintf("/bills/%d", a.bill.ID),
		"/settlements", "/audit", "/recovery", "/settings",
	}
	for _, suffix := range editingPages {
		status, _ := env.get(t, "/en/t/"+a.trip.Token+suffix)
		if status != http.StatusOK {
			t.Fatalf("editing %q: status = %d", suffix, status)
		}
	}
}

func TestShareLinksUseForwardedHost(t *testing.T) {
	env := newHTTPEnv(t)
	a := seedFixture(t, env.store, "A")

	request, err := http.NewRequest(http.MethodGet, env.server.URL+a.path("/settings"), nil)
	if err != nil {
		t.Fatalf("settings request: %v", err)
	}
	request.Header.Set("X-Forwarded-Host", "trips.example.com")
	request.Header.Set("X-Forwarded-Proto", "https")
	response, err := env.client.Do(request)
	if err != nil {
		t.Fatalf("settings: %v", err)
	}
	defer response.Body.Close()
	page := new(bytes.Buffer)
	if _, err := page.ReadFrom(response.Body); err != nil {
		t.Fatalf("read settings: %v", err)
	}
	body := page.String()
	for _, want := range []string{
		"https://trips.example.com/en/t/" + a.trip.Token,
		"https://trips.example.com/en/t/" + a.trip.ReadToken,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("settings page does not contain %q", want)
		}
	}
}

func TestShareLinksUsePublicURL(t *testing.T) {
	t.Setenv("PUBLIC_URL", "https://trips.example.com/")
	env := newHTTPEnv(t)
	a := seedFixture(t, env.store, "A")

	status, body := env.get(t, a.path("/settings"))
	if status != http.StatusOK {
		t.Fatalf("settings: status = %d", status)
	}
	for _, want := range []string{
		"https://trips.example.com/en/t/" + a.trip.Token,
		"https://trips.example.com/en/t/" + a.trip.ReadToken,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("settings page does not contain %q", want)
		}
	}
}

func TestBackupExportAndImport(t *testing.T) {
	env := newHTTPEnv(t)
	a := seedFixture(t, env.store, "A")

	status, _ := env.get(t, "/en/t/"+a.trip.ReadToken+"/backup")
	if status != http.StatusNotFound {
		t.Fatalf("read-only export: status = %d, want 404", status)
	}

	response, err := env.client.Get(env.server.URL + a.path("/backup"))
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	archive := new(bytes.Buffer)
	if _, err := archive.ReadFrom(response.Body); err != nil {
		t.Fatalf("read export: %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("export: status = %d", response.StatusCode)
	}
	if got := response.Header.Get("Content-Type"); got != "application/zip" {
		t.Fatalf("export content type = %q", got)
	}
	if archive.Len() == 0 || !bytes.HasPrefix(archive.Bytes(), []byte("PK")) {
		t.Fatal("export is not a zip archive")
	}

	body := new(bytes.Buffer)
	writer := multipart.NewWriter(body)
	if err := writer.WriteField("csrf", env.csrf); err != nil {
		t.Fatalf("write csrf: %v", err)
	}
	part, err := writer.CreateFormFile("backup", "backup.zip")
	if err != nil {
		t.Fatalf("create file part: %v", err)
	}
	if _, err := part.Write(archive.Bytes()); err != nil {
		t.Fatalf("write file part: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}

	request, err := http.NewRequest(http.MethodPost, env.server.URL+"/en/trips/import", body)
	if err != nil {
		t.Fatalf("import request: %v", err)
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	imported, err := env.client.Do(request)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	defer imported.Body.Close()
	if imported.StatusCode != http.StatusSeeOther {
		t.Fatalf("import: status = %d, want 303", imported.StatusCode)
	}
	location := imported.Header.Get("Location")
	if !strings.HasPrefix(location, "/en/t/") || location == a.path("") {
		t.Fatalf("import location = %q", location)
	}
	status, page := env.get(t, location)
	if status != http.StatusOK {
		t.Fatalf("imported dashboard: status = %d", status)
	}
	if !strings.Contains(page, "A trip") {
		t.Fatal("imported dashboard does not show the trip name")
	}
}
