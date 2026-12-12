package app

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func postImportFile(t *testing.T, env *httpEnv, name string, content []byte) (int, string) {
	t.Helper()
	body := new(bytes.Buffer)
	writer := multipart.NewWriter(body)
	if err := writer.WriteField("csrf", env.csrf); err != nil {
		t.Fatalf("write csrf: %v", err)
	}
	part, err := writer.CreateFormFile("file", name)
	if err != nil {
		t.Fatalf("create file part: %v", err)
	}
	if _, err := part.Write(content); err != nil {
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
	response, err := env.client.Do(request)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	defer response.Body.Close()
	page, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read import page: %v", err)
	}
	return response.StatusCode, string(page)
}

func pendingImportToken(t *testing.T, page string) string {
	t.Helper()
	match := regexp.MustCompile(`name="pending" value="([^"]+)"`).FindStringSubmatch(page)
	if len(match) != 2 {
		t.Fatalf("no pending import token in page:\n%s", page)
	}
	return match[1]
}

func confirmImport(t *testing.T, env *httpEnv, token, choice string) (int, string) {
	t.Helper()
	return env.post(t, "/en/trips/import", url.Values{
		"csrf":    {env.csrf},
		"pending": {token},
		"choice":  {choice},
	})
}

// addVersionRow inserts a version row after the header of an audit CSV.
func addVersionRow(t *testing.T, content []byte, appVersion string, format int) []byte {
	t.Helper()
	rows, err := csv.NewReader(bytes.NewReader(content)).ReadAll()
	if err != nil {
		t.Fatalf("parse audit csv: %v", err)
	}
	after, err := json.Marshal(map[string]any{"app": appVersion, "format": format})
	if err != nil {
		t.Fatalf("marshal version: %v", err)
	}
	row := []string{"", "0", "update", "version", "0", "system", "", string(after)}
	rows = append(rows[:1], append([][]string{row}, rows[1:]...)...)
	var buffer bytes.Buffer
	writer := csv.NewWriter(&buffer)
	if err := writer.WriteAll(rows); err != nil {
		t.Fatalf("write audit csv: %v", err)
	}
	return buffer.Bytes()
}

// setManifestFormat rewrites the manifest of a backup zip.
func setManifestFormat(t *testing.T, content []byte, format int, appVersion string) []byte {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, file := range reader.File {
		if file.Name == "manifest.json" {
			continue
		}
		source, err := file.Open()
		if err != nil {
			t.Fatalf("open %s: %v", file.Name, err)
		}
		target, err := writer.Create(file.Name)
		if err != nil {
			t.Fatalf("create %s: %v", file.Name, err)
		}
		if _, err := io.Copy(target, source); err != nil {
			t.Fatalf("copy %s: %v", file.Name, err)
		}
		source.Close()
	}
	manifest, err := json.Marshal(map[string]any{"format": format, "app": appVersion})
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	entry, err := writer.Create("manifest.json")
	if err != nil {
		t.Fatalf("create manifest: %v", err)
	}
	if _, err := entry.Write(manifest); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buffer.Bytes()
}

func exportFile(t *testing.T, env *httpEnv, path string) []byte {
	t.Helper()
	response, err := env.client.Get(env.server.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer response.Body.Close()
	content, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: status = %d", path, response.StatusCode)
	}
	return content
}

func TestBackupExportCarriesManifest(t *testing.T) {
	env := newHTTPEnv(t, Build{Version: "v0.0.4"})
	a := seedFixture(t, env.store, "A")

	content := exportFile(t, env, a.path("/backup"))
	reader, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatalf("open backup: %v", err)
	}
	var manifest struct {
		Format int    `json:"format"`
		App    string `json:"app"`
	}
	found := false
	for _, file := range reader.File {
		if file.Name != "manifest.json" {
			continue
		}
		source, err := file.Open()
		if err != nil {
			t.Fatalf("open manifest: %v", err)
		}
		if err := json.NewDecoder(source).Decode(&manifest); err != nil {
			t.Fatalf("decode manifest: %v", err)
		}
		source.Close()
		found = true
	}
	if !found {
		t.Fatal("backup has no manifest.json")
	}
	if manifest.Format != 1 || manifest.App != "v0.0.4" {
		t.Fatalf("manifest = %+v", manifest)
	}
}

func TestImportAuditFromNewerFormatAsksFirst(t *testing.T) {
	env := newHTTPEnv(t)
	a := seedFixture(t, env.store, "A")
	content := addVersionRow(t, exportFile(t, env, a.path("/audit/export")), "0.0.4", 2)

	status, page := postImportFile(t, env, "audit.csv", content)
	if status != http.StatusOK {
		t.Fatalf("import status = %d, want 200 with warning", status)
	}
	if !strings.Contains(page, "newer data format") {
		t.Fatalf("warning page does not explain the newer format:\n%s", page)
	}
	if !strings.Contains(page, "Import anyway") || !strings.Contains(page, "Cancel") {
		t.Fatalf("warning page does not offer both choices:\n%s", page)
	}

	status, location := confirmImport(t, env, pendingImportToken(t, page), "continue")
	if status != http.StatusSeeOther {
		t.Fatalf("continue status = %d, want 303", status)
	}
	status, dashboard := env.get(t, location)
	if status != http.StatusOK || !strings.Contains(dashboard, "A trip") {
		t.Fatalf("imported dashboard: status = %d", status)
	}
}

func TestImportBackupFromNewerFormatAsksFirst(t *testing.T) {
	env := newHTTPEnv(t)
	a := seedFixture(t, env.store, "A")
	content := setManifestFormat(t, exportFile(t, env, a.path("/backup")), 2, "v9.0.0")

	status, page := postImportFile(t, env, "backup.zip", content)
	if status != http.StatusOK || !strings.Contains(page, "newer data format") {
		t.Fatalf("import status = %d, want warning page", status)
	}
	status, location := confirmImport(t, env, pendingImportToken(t, page), "continue")
	if status != http.StatusSeeOther {
		t.Fatalf("continue status = %d, want 303", status)
	}
	status, dashboard := env.get(t, location)
	if status != http.StatusOK || !strings.Contains(dashboard, "A trip") {
		t.Fatalf("imported dashboard: status = %d", status)
	}
}

func TestImportFromNewerAppAsksFirst(t *testing.T) {
	env := newHTTPEnv(t, Build{Version: "v0.0.4"})
	a := seedFixture(t, env.store, "A")
	content := addVersionRow(t, exportFile(t, env, a.path("/audit/export")), "v0.0.5", 1)

	status, page := postImportFile(t, env, "audit.csv", content)
	if status != http.StatusOK || !strings.Contains(page, "made by a newer app") {
		t.Fatalf("import status = %d, want app warning page", status)
	}
	status, _ = confirmImport(t, env, pendingImportToken(t, page), "continue")
	if status != http.StatusSeeOther {
		t.Fatalf("continue status = %d, want 303", status)
	}
}

func TestImportFromNewerVersionCanBeCancelled(t *testing.T) {
	env := newHTTPEnv(t)
	a := seedFixture(t, env.store, "A")
	content := addVersionRow(t, exportFile(t, env, a.path("/audit/export")), "0.0.4", 2)

	status, page := postImportFile(t, env, "audit.csv", content)
	if status != http.StatusOK {
		t.Fatalf("import status = %d, want warning page", status)
	}
	token := pendingImportToken(t, page)
	status, location := confirmImport(t, env, token, "cancel")
	if status != http.StatusSeeOther || location != "/en" {
		t.Fatalf("cancel: status = %d, location = %q", status, location)
	}
	status, _ = confirmImport(t, env, token, "continue")
	if status != http.StatusOK {
		t.Fatalf("cancelled token still imports: status = %d", status)
	}
}
