package app

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
)

func TestAuditExportAndImport(t *testing.T) {
	env := newHTTPEnv(t)
	a := seedFixture(t, env.store, "A")

	status, _ := env.get(t, "/en/t/"+a.trip.ReadToken+"/audit/export")
	if status != http.StatusNotFound {
		t.Fatalf("read-only audit export: status = %d, want 404", status)
	}

	response, err := env.client.Get(env.server.URL + a.path("/audit/export"))
	if err != nil {
		t.Fatalf("audit export: %v", err)
	}
	content, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("read audit export: %v", err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("audit export: status = %d", response.StatusCode)
	}
	if got := response.Header.Get("Content-Type"); !strings.HasPrefix(got, "text/csv") {
		t.Fatalf("audit export content type = %q", got)
	}
	if !strings.HasPrefix(string(content), "id,created_at,action,entity_type,entity_id,actor,before_json,after_json") {
		t.Fatalf("audit export header:\n%s", content)
	}

	body := new(bytes.Buffer)
	writer := multipart.NewWriter(body)
	if err := writer.WriteField("csrf", env.csrf); err != nil {
		t.Fatalf("write csrf: %v", err)
	}
	part, err := writer.CreateFormFile("audit", "audit.csv")
	if err != nil {
		t.Fatalf("create file part: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("write file part: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}

	request, err := http.NewRequest(http.MethodPost, env.server.URL+"/en/trips/import-audit", body)
	if err != nil {
		t.Fatalf("import request: %v", err)
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	imported, err := env.client.Do(request)
	if err != nil {
		t.Fatalf("import audit: %v", err)
	}
	defer imported.Body.Close()
	if imported.StatusCode != http.StatusSeeOther {
		t.Fatalf("import audit: status = %d, want 303", imported.StatusCode)
	}
	location := imported.Header.Get("Location")
	if !strings.HasPrefix(location, "/en/t/") || location == a.path("") {
		t.Fatalf("import audit location = %q", location)
	}
	status, page := env.get(t, location)
	if status != http.StatusOK {
		t.Fatalf("imported dashboard: status = %d", status)
	}
	if !strings.Contains(page, "A trip") {
		t.Fatal("imported dashboard does not show the trip name")
	}
}
