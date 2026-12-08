package backup

import (
	"bytes"
	"encoding/csv"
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
