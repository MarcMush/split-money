package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// AppVersion is the before and after value of an audit version row.
type AppVersion struct {
	App    string `json:"app"`
	Format int    `json:"format"`
}

// SyncAppVersion writes one version row per trip when the app version or the
// file format changes. The rows keep their place in time, so a log shows when
// the app changed and which rows came after the change.
func (s *Store) SyncAppVersion(appVersion string, format int) error {
	appVersion = strings.TrimSpace(appVersion)
	if appVersion == "" {
		return nil
	}
	encoded, err := json.Marshal(AppVersion{App: appVersion, Format: format})
	if err != nil {
		return err
	}
	previous, err := s.metaValue("app_version")
	if err != nil {
		return err
	}
	if previous == string(encoded) {
		return nil
	}
	if previous == "" {
		previous = "{}"
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(
		`INSERT INTO audit_records(trip_id, action, entity_type, entity_id, actor, before_json, after_json, created_at)
		 SELECT id, 'update', 'version', 0, 'system', ?, ?, ? FROM trips`,
		previous, string(encoded), nowUnix(),
	); err != nil {
		tx.Rollback()
		return err
	}
	if err := setMetaTx(tx, "app_version", string(encoded)); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (s *Store) metaValue(key string) (string, error) {
	var value string
	err := s.DB.QueryRow(`SELECT value FROM app_meta WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return value, err
}

func setMetaTx(tx *sql.Tx, key, value string) error {
	_, err := tx.Exec(
		`INSERT INTO app_meta(key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		key, value,
	)
	return err
}
