package backup

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/MarcMush/split-money/internal/store"
)

var auditHeader = []string{
	"id", "created_at", "action", "entity_type", "entity_id", "actor", "before_json", "after_json",
}

// WriteAudit encodes audit records as one editable CSV file. Rows are written
// in the order they are given, and ReadAudit keeps that order, so the file can
// be replayed as-is.
func WriteAudit(records []store.AuditRecord) ([]byte, error) {
	var buffer bytes.Buffer
	writer := csv.NewWriter(&buffer)
	if err := writer.Write(auditHeader); err != nil {
		return nil, err
	}
	for _, record := range records {
		if err := writer.Write([]string{
			intString(record.ID),
			intString(record.CreatedAt),
			record.Action,
			record.EntityType,
			intString(record.EntityID),
			record.Actor,
			record.BeforeJSON,
			record.AfterJSON,
		}); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

// ReadAudit decodes an audit CSV. The header may be reordered, and blank rows
// are ignored, so the export stays convenient to edit by hand.
func ReadAudit(content []byte) ([]store.AuditRecord, error) {
	content = bytes.TrimPrefix(content, []byte("\xef\xbb\xbf"))
	reader := csv.NewReader(bytes.NewReader(content))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	rows, err := reader.ReadAll()
	if err != nil || len(rows) < 2 {
		return nil, ErrInvalid
	}
	columns, err := auditColumns(rows[0])
	if err != nil {
		return nil, ErrInvalid
	}
	records := make([]store.AuditRecord, 0, len(rows)-1)
	for _, row := range rows[1:] {
		if blankCSVRow(row) {
			continue
		}
		if len(row) < len(auditHeader) {
			return nil, ErrInvalid
		}
		record := store.AuditRecord{
			Action:     strings.ToLower(strings.TrimSpace(row[columns["action"]])),
			EntityType: strings.ToLower(strings.TrimSpace(row[columns["entity_type"]])),
			Actor:      strings.TrimSpace(row[columns["actor"]]),
			BeforeJSON: strings.TrimSpace(row[columns["before_json"]]),
			AfterJSON:  strings.TrimSpace(row[columns["after_json"]]),
		}
		if record.Action == "" || record.EntityType == "" {
			return nil, ErrInvalid
		}
		if record.Actor == "" {
			record.Actor = "shared-link"
		}
		if record.ID, err = parseOptionalInt(row[columns["id"]]); err != nil {
			return nil, ErrInvalid
		}
		if record.CreatedAt, err = parseOptionalInt(row[columns["created_at"]]); err != nil {
			return nil, ErrInvalid
		}
		if record.EntityID, err = parseInt(row[columns["entity_id"]]); err != nil {
			return nil, ErrInvalid
		}
		records = append(records, record)
	}
	if len(records) == 0 {
		return nil, ErrInvalid
	}
	return records, nil
}

func auditColumns(header []string) (map[string]int, error) {
	columns := make(map[string]int, len(header))
	for index, name := range header {
		columns[strings.ToLower(strings.TrimSpace(name))] = index
	}
	for _, name := range auditHeader {
		if _, ok := columns[name]; !ok {
			return nil, ErrInvalid
		}
	}
	return columns, nil
}

func blankCSVRow(row []string) bool {
	for _, cell := range row {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}

func parseOptionalInt(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, nil
	}
	return strconv.ParseInt(value, 10, 64)
}

// Warning describes a file that a newer app wrote. The import asks before it
// loads such a file.
type Warning struct {
	App         string
	Format      int
	NewerFormat bool
}

// CheckManifest reports whether a backup needs a warning before import.
func CheckManifest(manifest Manifest, appVersion string, format int) (Warning, bool) {
	return checkVersion(manifest.App, manifest.Format, format, appVersion)
}

// CheckAuditVersions walks an audit log in order and reports the first version
// row that is newer than this app. Version rows are skipped while rebuilding.
func CheckAuditVersions(records []store.AuditRecord, appVersion string, format int) (Warning, bool) {
	var appWarning Warning
	foundAppWarning := false
	for _, record := range records {
		if !strings.EqualFold(strings.TrimSpace(record.EntityType), "version") {
			continue
		}
		var snapshot store.AppVersion
		if err := json.Unmarshal([]byte(record.AfterJSON), &snapshot); err != nil {
			continue
		}
		warning, newer := checkVersion(snapshot.App, snapshot.Format, format, appVersion)
		if !newer {
			continue
		}
		if warning.NewerFormat {
			return warning, true
		}
		if !foundAppWarning {
			appWarning = warning
			foundAppWarning = true
		}
	}
	return appWarning, foundAppWarning
}

func checkVersion(app string, fileFormat, format int, appVersion string) (Warning, bool) {
	warning := Warning{App: strings.TrimSpace(app), Format: fileFormat}
	if fileFormat > format {
		warning.NewerFormat = true
		return warning, true
	}
	if fileFormat == format && newerApp(warning.App, appVersion) {
		return warning, true
	}
	return Warning{}, false
}

func newerApp(fileApp, currentVersion string) bool {
	fileParts, ok := parseVersion(fileApp)
	if !ok {
		return false
	}
	currentParts, ok := parseVersion(currentVersion)
	if !ok {
		return false
	}
	for index := range fileParts {
		switch {
		case fileParts[index] > currentParts[index]:
			return true
		case fileParts[index] < currentParts[index]:
			return false
		}
	}
	return false
}

func parseVersion(value string) ([3]int, bool) {
	value = strings.TrimPrefix(strings.TrimSpace(value), "v")
	parts := strings.Split(value, ".")
	if len(parts) != 3 {
		return [3]int{}, false
	}
	var parsed [3]int
	for index, part := range parts {
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 {
			return [3]int{}, false
		}
		parsed[index] = number
	}
	return parsed, true
}
