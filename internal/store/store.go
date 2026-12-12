package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	DB   *sql.DB
	path string
}

type Trip struct {
	ID        int64
	Token     string
	ReadToken string
	Name      string
	StartDate string
	EndDate   string
	Currency  string
	DeletedAt int64
}

type Family struct {
	ID             int64
	TripID         int64
	Name           string
	PaymentMode    string
	DefaultPayerID int64
	MemberCount    int64
	ArrivalDate    string
	DepartureDate  string
	DeletedAt      int64
}

type Person struct {
	ID                 int64
	TripID             int64
	FamilyID           int64
	Name               string
	IsHouseholdPayer   bool
	DefaultWeightMicro int64
	ArrivalDate        string
	DepartureDate      string
	DeletedAt          int64
}

type FamilyMember struct {
	Name               string
	DefaultWeightMicro int64
}

type Event struct {
	ID        int64
	TripID    int64
	Name      string
	Date      string
	Type      string
	SeriesID  string
	DeletedAt int64
}

type Participation struct {
	ID          int64
	TripID      int64
	EventID     int64
	FamilyID    int64
	PersonID    int64
	WeightMicro int64
	DeletedAt   int64
}

type AttendanceDefault struct {
	TripID      int64
	FamilyID    int64
	PersonID    int64
	Date        string
	Selected    bool
	WeightMicro int64
}

type Bill struct {
	ID              int64
	TripID          int64
	Description     string
	BillDate        string
	PayerPersonID   int64
	AmountMode      string
	UnitAmountCents int64
	AmountCents     int64
	Note            string
	DeletedAt       int64
}

type BillEvent struct {
	BillID  int64
	EventID int64
}

type Transfer struct {
	ID           int64
	TripID       int64
	FromPersonID int64
	ToPersonID   int64
	AmountCents  int64
	Note         string
	DeletedAt    int64
	CreatedAt    int64
}

type AuditRecord struct {
	ID         int64
	TripID     int64
	Action     string
	EntityType string
	EntityID   int64
	Actor      string
	BeforeJSON string
	AfterJSON  string
	CreatedAt  int64
}

type DeletedEntity struct {
	EntityType string
	EntityID   int64
	Name       string
	DeletedAt  int64
}

type rowScanner interface {
	Scan(...any) error
}

func scanFamily(scanner rowScanner) (Family, error) {
	var family Family
	err := scanner.Scan(
		&family.ID,
		&family.TripID,
		&family.Name,
		&family.PaymentMode,
		&family.DefaultPayerID,
		&family.MemberCount,
		&family.ArrivalDate,
		&family.DepartureDate,
		&family.DeletedAt,
	)
	return family, err
}

func scanPerson(scanner rowScanner) (Person, error) {
	var person Person
	var householdPayer int
	err := scanner.Scan(
		&person.ID,
		&person.TripID,
		&person.FamilyID,
		&person.Name,
		&householdPayer,
		&person.DefaultWeightMicro,
		&person.ArrivalDate,
		&person.DepartureDate,
		&person.DeletedAt,
	)
	person.IsHouseholdPayer = householdPayer == 1
	return person, err
}

func scanEvent(scanner rowScanner) (Event, error) {
	var event Event
	err := scanner.Scan(
		&event.ID,
		&event.TripID,
		&event.Name,
		&event.Date,
		&event.Type,
		&event.SeriesID,
		&event.DeletedAt,
	)
	return event, err
}

func scanParticipation(scanner rowScanner) (Participation, error) {
	var participation Participation
	err := scanner.Scan(
		&participation.ID,
		&participation.TripID,
		&participation.EventID,
		&participation.FamilyID,
		&participation.PersonID,
		&participation.WeightMicro,
		&participation.DeletedAt,
	)
	return participation, err
}

func scanTrip(scanner rowScanner) (Trip, error) {
	var trip Trip
	err := scanner.Scan(
		&trip.ID,
		&trip.Token,
		&trip.ReadToken,
		&trip.Name,
		&trip.StartDate,
		&trip.EndDate,
		&trip.Currency,
		&trip.DeletedAt,
	)
	return trip, err
}

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(`PRAGMA journal_mode = WAL`); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		db.Close()
		return nil, err
	}

	store := &Store{DB: db, path: path}
	if err := store.initializeSchema(); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() error {
	return s.DB.Close()
}

// CheckWritable reports whether the data directory accepts new files. SQLite
// writes its journal beside the database, so a read-only mount would otherwise
// keep answering pings while every change fails.
func (s *Store) CheckWritable() error {
	probe, err := os.CreateTemp(filepath.Dir(s.path), ".write-check-*")
	if err != nil {
		return err
	}
	name := probe.Name()
	if err := probe.Close(); err != nil {
		return err
	}
	return os.Remove(name)
}

func (s *Store) initializeSchema() error {
	schemaStatements := []string{
		`CREATE TABLE IF NOT EXISTS trips (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			token TEXT NOT NULL UNIQUE,
			read_token TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL,
			start_date TEXT NOT NULL,
			end_date TEXT NOT NULL,
			currency TEXT NOT NULL,
			deleted_at INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS families (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			trip_id INTEGER NOT NULL,
			name TEXT NOT NULL,
			payment_mode TEXT NOT NULL CHECK(payment_mode IN ('together','separate')),
			default_payer_id INTEGER,
			member_count INTEGER NOT NULL DEFAULT 1,
			arrival_date TEXT NOT NULL DEFAULT '',
			departure_date TEXT NOT NULL DEFAULT '',
			deleted_at INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL,
			FOREIGN KEY(trip_id) REFERENCES trips(id) ON DELETE RESTRICT
		)`,
		`CREATE TABLE IF NOT EXISTS people (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			trip_id INTEGER NOT NULL,
			family_id INTEGER NOT NULL,
			name TEXT NOT NULL,
			is_household_payer INTEGER NOT NULL DEFAULT 0,
			default_weight_micro INTEGER NOT NULL DEFAULT 1000000,
			arrival_date TEXT NOT NULL DEFAULT '',
			departure_date TEXT NOT NULL DEFAULT '',
			deleted_at INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL,
			FOREIGN KEY(trip_id) REFERENCES trips(id) ON DELETE RESTRICT,
			FOREIGN KEY(family_id) REFERENCES families(id) ON DELETE RESTRICT
		)`,
		`CREATE TABLE IF NOT EXISTS events (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			trip_id INTEGER NOT NULL,
			name TEXT NOT NULL,
			event_date TEXT NOT NULL,
			event_type TEXT NOT NULL CHECK(event_type IN ('meal','activity')),
			series_id TEXT NOT NULL DEFAULT '',
			deleted_at INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL,
			FOREIGN KEY(trip_id) REFERENCES trips(id) ON DELETE RESTRICT
		)`,
		`CREATE TABLE IF NOT EXISTS participations (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			trip_id INTEGER NOT NULL,
			event_id INTEGER NOT NULL,
			family_id INTEGER NOT NULL,
			person_id INTEGER,
			weight_micro INTEGER NOT NULL CHECK(weight_micro > 0),
			deleted_at INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL,
			FOREIGN KEY(trip_id) REFERENCES trips(id) ON DELETE RESTRICT,
			FOREIGN KEY(event_id) REFERENCES events(id) ON DELETE RESTRICT,
			FOREIGN KEY(family_id) REFERENCES families(id) ON DELETE RESTRICT,
			FOREIGN KEY(person_id) REFERENCES people(id) ON DELETE RESTRICT
		)`,
		`CREATE TABLE IF NOT EXISTS attendance_defaults (
			trip_id INTEGER NOT NULL,
			family_id INTEGER NOT NULL,
			person_id INTEGER NOT NULL DEFAULT 0,
			event_date TEXT NOT NULL,
			selected INTEGER NOT NULL CHECK(selected IN (0, 1)),
			weight_micro INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY(trip_id, family_id, person_id, event_date),
			FOREIGN KEY(trip_id) REFERENCES trips(id) ON DELETE RESTRICT,
			FOREIGN KEY(family_id) REFERENCES families(id) ON DELETE RESTRICT
		)`,
		`CREATE TABLE IF NOT EXISTS bills (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			trip_id INTEGER NOT NULL,
			description TEXT NOT NULL,
			bill_date TEXT NOT NULL,
			payer_person_id INTEGER NOT NULL,
			amount_mode TEXT NOT NULL DEFAULT 'total' CHECK(amount_mode IN ('total','per_part')),
			unit_amount_cents INTEGER NOT NULL DEFAULT 0,
			amount_cents INTEGER NOT NULL CHECK(amount_cents >= 0),
			note TEXT NOT NULL DEFAULT '',
			deleted_at INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL,
			FOREIGN KEY(trip_id) REFERENCES trips(id) ON DELETE RESTRICT,
			FOREIGN KEY(payer_person_id) REFERENCES people(id) ON DELETE RESTRICT
		)`,
		`CREATE TABLE IF NOT EXISTS bill_events (
			bill_id INTEGER NOT NULL,
			event_id INTEGER NOT NULL,
			PRIMARY KEY(bill_id, event_id),
			FOREIGN KEY(bill_id) REFERENCES bills(id) ON DELETE RESTRICT,
			FOREIGN KEY(event_id) REFERENCES events(id) ON DELETE RESTRICT
		)`,
		`CREATE TABLE IF NOT EXISTS transfers (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			trip_id INTEGER NOT NULL,
			from_person_id INTEGER NOT NULL,
			to_person_id INTEGER NOT NULL,
			amount_cents INTEGER NOT NULL CHECK(amount_cents >= 0),
			note TEXT NOT NULL DEFAULT '',
			deleted_at INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL,
			FOREIGN KEY(trip_id) REFERENCES trips(id) ON DELETE RESTRICT,
			FOREIGN KEY(from_person_id) REFERENCES people(id) ON DELETE RESTRICT,
			FOREIGN KEY(to_person_id) REFERENCES people(id) ON DELETE RESTRICT
		)`,
		`CREATE TABLE IF NOT EXISTS audit_records (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			trip_id INTEGER NOT NULL,
			action TEXT NOT NULL,
			entity_type TEXT NOT NULL,
			entity_id INTEGER NOT NULL,
			actor TEXT NOT NULL,
			before_json TEXT NOT NULL DEFAULT '',
			after_json TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			FOREIGN KEY(trip_id) REFERENCES trips(id) ON DELETE RESTRICT
		)`,
		`CREATE TABLE IF NOT EXISTS app_meta (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_families_trip ON families(trip_id)`,
		`CREATE INDEX IF NOT EXISTS idx_people_family ON people(family_id)`,
		`CREATE INDEX IF NOT EXISTS idx_events_trip ON events(trip_id)`,
		`CREATE INDEX IF NOT EXISTS idx_participations_event ON participations(event_id)`,
		`CREATE INDEX IF NOT EXISTS idx_bills_trip ON bills(trip_id)`,
		`CREATE INDEX IF NOT EXISTS idx_transfers_trip ON transfers(trip_id)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_trip ON audit_records(trip_id, created_at)`,
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	for _, statement := range schemaStatements {
		if _, err := tx.Exec(statement); err != nil {
			tx.Rollback()
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.migrate()
}

// migrate upgrades databases created before a column existed.
func (s *Store) migrate() error {
	if err := s.ensureColumn("trips", "read_token", `ALTER TABLE trips ADD COLUMN read_token TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	rows, err := s.DB.Query(`SELECT id FROM trips WHERE read_token = ''`)
	if err != nil {
		return err
	}
	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		token, err := randomToken()
		if err != nil {
			return err
		}
		if _, err := s.DB.Exec(`UPDATE trips SET read_token = ? WHERE id = ?`, token, id); err != nil {
			return err
		}
	}
	return nil
}

// ensureColumn adds a column to an existing table. statement is always a
// literal used by this package.
func (s *Store) ensureColumn(table, column, statement string) error {
	rows, err := s.DB.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, columnType string
		var notNull, primaryKey int
		var defaultValue any
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return err
		}
		if name == column {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = s.DB.Exec(statement)
	return err
}

func randomToken() (string, error) {
	bytes := make([]byte, 24)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(bytes), nil
}

func nowUnix() int64 {
	return time.Now().Unix()
}

func jsonString(value any) string {
	if value == nil {
		return ""
	}
	data, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(data)
}

// requireTripRecordTx returns invalid when table has no row for the trip.
// table is always one of the literals used by this package.
func requireTripRecordTx(tx *sql.Tx, table string, tripID, id int64, invalid error) error {
	var count int
	if err := tx.QueryRow(
		fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE trip_id = ? AND id = ?`, table),
		tripID, id,
	).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		return invalid
	}
	return nil
}

func (s *Store) auditTx(tx *sql.Tx, tripID int64, action, entityType string, entityID int64, before, after any) error {
	_, err := tx.Exec(
		`INSERT INTO audit_records(trip_id, action, entity_type, entity_id, actor, before_json, after_json, created_at)
		 VALUES (?, ?, ?, ?, 'shared-link', ?, ?, ?)`,
		tripID, action, entityType, entityID, jsonString(before), jsonString(after), nowUnix(),
	)
	return err
}

func (s *Store) CreateTrip(name, startDate, endDate, currency string) (Trip, error) {
	token, err := randomToken()
	if err != nil {
		return Trip{}, err
	}
	readToken, err := randomToken()
	if err != nil {
		return Trip{}, err
	}
	name = strings.TrimSpace(name)
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if name == "" || currency == "" {
		return Trip{}, errors.New("error.trip_name_currency_required")
	}
	if err := validDateRange(startDate, endDate); err != nil {
		return Trip{}, err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return Trip{}, err
	}
	result, err := tx.Exec(
		`INSERT INTO trips(token, read_token, name, start_date, end_date, currency, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		token, readToken, name, startDate, endDate, currency, nowUnix(),
	)
	if err != nil {
		tx.Rollback()
		return Trip{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		tx.Rollback()
		return Trip{}, err
	}
	trip := Trip{ID: id, Token: token, ReadToken: readToken, Name: name, StartDate: startDate, EndDate: endDate, Currency: currency}
	if err := s.auditTx(tx, id, "create", "trip", id, nil, trip); err != nil {
		tx.Rollback()
		return Trip{}, err
	}
	if err := tx.Commit(); err != nil {
		return Trip{}, err
	}
	return trip, nil
}

func (s *Store) GetTripByToken(token string) (Trip, error) {
	row := s.DB.QueryRow(
		`SELECT id, token, read_token, name, start_date, end_date, currency, deleted_at
		 FROM trips WHERE token = ? AND deleted_at = 0`,
		token,
	)
	return scanTrip(row)
}

func (s *Store) GetTripByReadToken(token string) (Trip, error) {
	row := s.DB.QueryRow(
		`SELECT id, token, read_token, name, start_date, end_date, currency, deleted_at
		 FROM trips WHERE read_token = ? AND read_token <> '' AND deleted_at = 0`,
		token,
	)
	return scanTrip(row)
}

// IsReadToken reports whether token is a read-only token of a live trip.
func (s *Store) IsReadToken(token string) (bool, error) {
	if token == "" {
		return false, nil
	}
	var count int
	err := s.DB.QueryRow(
		`SELECT COUNT(*) FROM trips WHERE read_token = ? AND read_token <> '' AND deleted_at = 0`,
		token,
	).Scan(&count)
	return count > 0, err
}

func (s *Store) UpdateTrip(tripID int64, name, startDate, endDate, currency string) error {
	before, err := s.getTripByID(tripID)
	if err != nil {
		return err
	}
	after := before
	after.Name = strings.TrimSpace(name)
	after.StartDate = startDate
	after.EndDate = endDate
	after.Currency = strings.ToUpper(strings.TrimSpace(currency))
	if after.Name == "" || after.Currency == "" {
		return errors.New("error.trip_name_currency_required")
	}
	if err := validDateRange(after.StartDate, after.EndDate); err != nil {
		return err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(
		`UPDATE trips SET name = ?, start_date = ?, end_date = ?, currency = ? WHERE id = ?`,
		after.Name, after.StartDate, after.EndDate, after.Currency, tripID,
	); err != nil {
		tx.Rollback()
		return err
	}
	if err := s.auditTx(tx, tripID, "update", "trip", tripID, before, after); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (s *Store) getTripByID(tripID int64) (Trip, error) {
	row := s.DB.QueryRow(
		`SELECT id, token, read_token, name, start_date, end_date, currency, deleted_at
		 FROM trips WHERE id = ?`,
		tripID,
	)
	return scanTrip(row)
}

func validDateRange(startDate, endDate string) error {
	var start, end time.Time
	var err error
	if startDate != "" {
		if start, err = time.Parse("2006-01-02", startDate); err != nil {
			return errors.New("error.invalid_date")
		}
	}
	if endDate != "" {
		if end, err = time.Parse("2006-01-02", endDate); err != nil {
			return errors.New("error.invalid_date")
		}
	}
	if !start.IsZero() && !end.IsZero() && end.Before(start) {
		return errors.New("error.invalid_date")
	}
	return nil
}

func (s *Store) CreateFamily(tripID int64, name, paymentMode string, memberCount int64) (Family, error) {
	return s.CreateFamilyWithMembers(tripID, name, paymentMode, memberCount, "", "", nil)
}

func (s *Store) CreateFamilyWithMembers(tripID int64, name, paymentMode string, memberCount int64, arrivalDate, departureDate string, members []FamilyMember) (Family, error) {
	name = strings.TrimSpace(name)
	paymentMode = strings.TrimSpace(paymentMode)
	if name == "" {
		return Family{}, errors.New("error.family_name_required")
	}
	if paymentMode != "together" && paymentMode != "separate" {
		return Family{}, errors.New("error.payment_mode_invalid")
	}
	if paymentMode == "together" && (memberCount < 1 || memberCount > 1000) {
		return Family{}, errors.New("error.member_count_invalid")
	}
	if paymentMode == "separate" {
		memberCount = 0
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return Family{}, err
	}
	result, err := tx.Exec(
		`INSERT INTO families(trip_id, name, payment_mode, member_count, arrival_date, departure_date, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		tripID, name, paymentMode, memberCount, strings.TrimSpace(arrivalDate), strings.TrimSpace(departureDate), nowUnix(),
	)
	if err != nil {
		tx.Rollback()
		return Family{}, err
	}
	familyID, err := result.LastInsertId()
	if err != nil {
		tx.Rollback()
		return Family{}, err
	}

	var defaultPayerID int64
	if paymentMode == "together" {
		personResult, err := tx.Exec(
			`INSERT INTO people(trip_id, family_id, name, is_household_payer, default_weight_micro, created_at) VALUES (?, ?, ?, 1, 1000000, ?)`,
			tripID, familyID, name, nowUnix(),
		)
		if err != nil {
			tx.Rollback()
			return Family{}, err
		}
		defaultPayerID, err = personResult.LastInsertId()
		if err != nil {
			tx.Rollback()
			return Family{}, err
		}
		if _, err := tx.Exec(`UPDATE families SET default_payer_id = ? WHERE id = ?`, defaultPayerID, familyID); err != nil {
			tx.Rollback()
			return Family{}, err
		}
	}
	if paymentMode == "separate" {
		for _, member := range cleanFamilyMembers(members) {
			if _, err := s.insertFamilyMemberTx(tx, tripID, familyID, member); err != nil {
				tx.Rollback()
				return Family{}, err
			}
		}
	}

	family := Family{
		ID: familyID, TripID: tripID, Name: name, PaymentMode: paymentMode,
		DefaultPayerID: defaultPayerID, MemberCount: memberCount,
		ArrivalDate: strings.TrimSpace(arrivalDate), DepartureDate: strings.TrimSpace(departureDate),
	}
	if err := s.auditTx(tx, tripID, "create", "family", familyID, nil, family); err != nil {
		tx.Rollback()
		return Family{}, err
	}
	if defaultPayerID != 0 {
		person := Person{ID: defaultPayerID, TripID: tripID, FamilyID: familyID, Name: name, IsHouseholdPayer: true, DefaultWeightMicro: 1000000}
		if err := s.auditTx(tx, tripID, "create", "person", defaultPayerID, nil, person); err != nil {
			tx.Rollback()
			return Family{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Family{}, err
	}
	return family, nil
}

// insertFamilyMemberTx creates one person of a separate family and its audit row.
func (s *Store) insertFamilyMemberTx(tx *sql.Tx, tripID, familyID int64, member FamilyMember) (Person, error) {
	name := strings.TrimSpace(member.Name)
	weight := member.DefaultWeightMicro
	if weight <= 0 {
		weight = 1000000
	}
	result, err := tx.Exec(
		`INSERT INTO people(trip_id, family_id, name, is_household_payer, default_weight_micro, created_at)
		 VALUES (?, ?, ?, 0, ?, ?)`,
		tripID, familyID, name, weight, nowUnix(),
	)
	if err != nil {
		return Person{}, err
	}
	personID, err := result.LastInsertId()
	if err != nil {
		return Person{}, err
	}
	person := Person{ID: personID, TripID: tripID, FamilyID: familyID, Name: name, DefaultWeightMicro: weight}
	if err := s.auditTx(tx, tripID, "create", "person", personID, nil, person); err != nil {
		return Person{}, err
	}
	return person, nil
}

func (s *Store) UpdateFamily(tripID, familyID int64, name string, memberCount int64, arrivalDate, departureDate string) error {
	before, err := s.GetFamily(familyID)
	if err != nil {
		return err
	}
	if before.TripID != tripID {
		return errors.New("error.invalid_family")
	}
	after := before
	after.Name = strings.TrimSpace(name)
	after.MemberCount = memberCount
	after.ArrivalDate = strings.TrimSpace(arrivalDate)
	after.DepartureDate = strings.TrimSpace(departureDate)
	if after.Name == "" {
		return errors.New("error.family_name_required")
	}
	if after.PaymentMode == "together" && (memberCount < 1 || memberCount > 1000) {
		return errors.New("error.member_count_invalid")
	}
	if after.PaymentMode == "separate" {
		after.DefaultPayerID = 0
		after.MemberCount = 0
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	if after.PaymentMode == "together" {
		if before.DefaultPayerID == 0 {
			personResult, err := tx.Exec(
				`INSERT INTO people(trip_id, family_id, name, is_household_payer, default_weight_micro, created_at) VALUES (?, ?, ?, 1, 1000000, ?)`,
				tripID, familyID, after.Name, nowUnix(),
			)
			if err != nil {
				tx.Rollback()
				return err
			}
			after.DefaultPayerID, err = personResult.LastInsertId()
			if err != nil {
				tx.Rollback()
				return err
			}
			payer := Person{
				ID: after.DefaultPayerID, TripID: tripID, FamilyID: familyID,
				Name: after.Name, IsHouseholdPayer: true, DefaultWeightMicro: 1000000,
			}
			if err := s.auditTx(tx, tripID, "create", "person", payer.ID, nil, payer); err != nil {
				tx.Rollback()
				return err
			}
		} else {
			payerBefore, err := scanPerson(tx.QueryRow(
				`SELECT id, trip_id, family_id, name, is_household_payer, default_weight_micro,
				        arrival_date, departure_date, deleted_at
				 FROM people WHERE id = ? AND trip_id = ?`,
				before.DefaultPayerID, tripID,
			))
			if err != nil {
				tx.Rollback()
				return err
			}
			if _, err := tx.Exec(
				`UPDATE people SET name = ?, is_household_payer = 1 WHERE id = ? AND family_id = ?`,
				after.Name, before.DefaultPayerID, familyID,
			); err != nil {
				tx.Rollback()
				return err
			}
			payerAfter := payerBefore
			payerAfter.Name = after.Name
			payerAfter.IsHouseholdPayer = true
			if err := s.auditTx(tx, tripID, "update", "person", payerBefore.ID, payerBefore, payerAfter); err != nil {
				tx.Rollback()
				return err
			}
		}
	}
	if _, err := tx.Exec(
		`UPDATE families
		 SET name = ?, payment_mode = ?, default_payer_id = ?, member_count = ?, arrival_date = ?, departure_date = ?
		 WHERE id = ?`,
		after.Name, after.PaymentMode, nullableInt(after.DefaultPayerID), after.MemberCount,
		after.ArrivalDate, after.DepartureDate, familyID,
	); err != nil {
		tx.Rollback()
		return err
	}
	if err := s.auditTx(tx, tripID, "update", "family", familyID, before, after); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func nullableInt(value int64) any {
	if value == 0 {
		return nil
	}
	return value
}

func (s *Store) GetFamily(familyID int64) (Family, error) {
	row := s.DB.QueryRow(
		`SELECT id, trip_id, name, payment_mode, COALESCE(default_payer_id, 0),
		        member_count, arrival_date, departure_date, deleted_at
		 FROM families WHERE id = ?`,
		familyID,
	)
	return scanFamily(row)
}

func (s *Store) ListFamilies(tripID int64) ([]Family, error) {
	rows, err := s.DB.Query(
		`SELECT id, trip_id, name, payment_mode, COALESCE(default_payer_id, 0),
		        member_count, arrival_date, departure_date, deleted_at
		 FROM families WHERE trip_id = ? AND deleted_at = 0 ORDER BY name COLLATE NOCASE`,
		tripID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	families := make([]Family, 0)
	for rows.Next() {
		family, err := scanFamily(rows)
		if err != nil {
			return nil, err
		}
		families = append(families, family)
	}
	return families, rows.Err()
}

func (s *Store) CreatePerson(tripID, familyID int64, name string) (Person, error) {
	return s.CreatePersonWithWeight(tripID, familyID, name, 1000000)
}

func (s *Store) CreatePersonWithWeight(tripID, familyID int64, name string, defaultWeightMicro int64) (Person, error) {
	return s.CreatePersonWithAttendance(tripID, familyID, name, defaultWeightMicro, "", "")
}

func (s *Store) CreatePersonWithAttendance(tripID, familyID int64, name string, defaultWeightMicro int64, arrivalDate, departureDate string) (Person, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Person{}, errors.New("error.person_name_required")
	}
	if defaultWeightMicro <= 0 {
		defaultWeightMicro = 1000000
	}
	family, err := s.GetFamily(familyID)
	if err != nil {
		return Person{}, err
	}
	if family.TripID != tripID || family.PaymentMode != "separate" {
		return Person{}, errors.New("error.family_not_separate")
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return Person{}, err
	}
	result, err := tx.Exec(
		`INSERT INTO people(trip_id, family_id, name, default_weight_micro, arrival_date, departure_date, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		tripID, familyID, name, defaultWeightMicro, strings.TrimSpace(arrivalDate),
		strings.TrimSpace(departureDate), nowUnix(),
	)
	if err != nil {
		tx.Rollback()
		return Person{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		tx.Rollback()
		return Person{}, err
	}
	person := Person{
		ID: id, TripID: tripID, FamilyID: familyID, Name: name,
		DefaultWeightMicro: defaultWeightMicro,
		ArrivalDate:        strings.TrimSpace(arrivalDate), DepartureDate: strings.TrimSpace(departureDate),
	}
	if err := s.auditTx(tx, tripID, "create", "person", id, nil, person); err != nil {
		tx.Rollback()
		return Person{}, err
	}
	if err := tx.Commit(); err != nil {
		return Person{}, err
	}
	return person, nil
}

func (s *Store) GetPerson(tripID, personID int64) (Person, error) {
	row := s.DB.QueryRow(
		`SELECT id, trip_id, family_id, name, is_household_payer, default_weight_micro,
		        arrival_date, departure_date, deleted_at
		 FROM people WHERE trip_id = ? AND id = ?`,
		tripID, personID,
	)
	return scanPerson(row)
}

func (s *Store) UpdatePerson(tripID, personID int64, name string, defaultWeightMicro int64, arrivalDate, departureDate string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("error.person_name_required")
	}
	if defaultWeightMicro <= 0 {
		defaultWeightMicro = 1000000
	}
	before, err := s.GetPerson(tripID, personID)
	if err != nil {
		return err
	}
	after := before
	after.Name = name
	after.DefaultWeightMicro = defaultWeightMicro
	after.ArrivalDate = strings.TrimSpace(arrivalDate)
	after.DepartureDate = strings.TrimSpace(departureDate)

	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(
		`UPDATE people SET name = ?, default_weight_micro = ?, arrival_date = ?, departure_date = ?
		 WHERE id = ? AND trip_id = ?`,
		name, defaultWeightMicro, after.ArrivalDate, after.DepartureDate, personID, tripID,
	); err != nil {
		tx.Rollback()
		return err
	}
	if err := s.auditTx(tx, tripID, "update", "person", personID, before, after); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (s *Store) ListPeople(tripID int64) ([]Person, error) {
	rows, err := s.DB.Query(
		`SELECT id, trip_id, family_id, name, is_household_payer, default_weight_micro,
		        arrival_date, departure_date, deleted_at
		 FROM people WHERE trip_id = ? AND deleted_at = 0 ORDER BY name COLLATE NOCASE`,
		tripID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	people := make([]Person, 0)
	for rows.Next() {
		person, err := scanPerson(rows)
		if err != nil {
			return nil, err
		}
		people = append(people, person)
	}
	return people, rows.Err()
}

func (s *Store) ListNamedPeople(tripID int64) ([]Person, error) {
	rows, err := s.DB.Query(
		`SELECT p.id, p.trip_id, p.family_id, p.name, p.is_household_payer, p.default_weight_micro,
		        p.arrival_date, p.departure_date, p.deleted_at
		 FROM people p
		 JOIN families f ON f.id = p.family_id
		 WHERE p.trip_id = ? AND p.deleted_at = 0
		   AND f.deleted_at = 0 AND f.payment_mode = 'separate'
		   AND p.is_household_payer = 0
		 ORDER BY p.name COLLATE NOCASE`,
		tripID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	people := make([]Person, 0)
	for rows.Next() {
		person, err := scanPerson(rows)
		if err != nil {
			return nil, err
		}
		people = append(people, person)
	}
	return people, rows.Err()
}

func (s *Store) ListBillPayers(tripID int64) ([]Person, error) {
	rows, err := s.DB.Query(
		`SELECT p.id, p.trip_id, p.family_id, p.name, p.is_household_payer, p.default_weight_micro,
		        p.arrival_date, p.departure_date, p.deleted_at
		 FROM people p
		 JOIN families f ON f.id = p.family_id
		 WHERE p.trip_id = ? AND p.deleted_at = 0
		   AND f.deleted_at = 0
		   AND ((f.payment_mode = 'separate' AND p.is_household_payer = 0)
		     OR (f.payment_mode = 'together' AND p.is_household_payer = 1))
		 ORDER BY f.name COLLATE NOCASE, p.name COLLATE NOCASE`,
		tripID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	people := make([]Person, 0)
	for rows.Next() {
		person, err := scanPerson(rows)
		if err != nil {
			return nil, err
		}
		people = append(people, person)
	}
	return people, rows.Err()
}

func (s *Store) CreateEvent(tripID int64, name, date, eventType string) (Event, error) {
	return s.CreateEventInSeries(tripID, name, date, eventType, "")
}

func (s *Store) CreateDailyEvents(tripID int64, name, eventType, startDate, endDate string) ([]Event, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("error.event_name_required")
	}
	start, err := time.Parse("2006-01-02", startDate)
	if err != nil || endDate == "" {
		return nil, errors.New("error.event_dates_required")
	}
	end, err := time.Parse("2006-01-02", endDate)
	if err != nil || end.Before(start) {
		return nil, errors.New("error.event_dates_required")
	}
	if end.Sub(start) > 366*24*time.Hour {
		return nil, errors.New("error.date_range_too_long")
	}
	seriesID, err := randomToken()
	if err != nil {
		return nil, err
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	events := make([]Event, 0)
	for date := start; !date.After(end); date = date.AddDate(0, 0, 1) {
		event, err := s.createEventInSeriesTx(
			tx,
			tripID,
			name,
			date.Format("2006-01-02"),
			eventType,
			seriesID,
		)
		if err != nil {
			tx.Rollback()
			return nil, err
		}
		events = append(events, event)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return events, nil
}

func (s *Store) CreateEventInSeries(tripID int64, name, date, eventType, seriesID string) (Event, error) {
	name = strings.TrimSpace(name)
	eventType = strings.TrimSpace(eventType)
	if name == "" {
		return Event{}, errors.New("error.event_name_required")
	}
	if eventType != "meal" && eventType != "activity" {
		return Event{}, errors.New("error.event_type_invalid")
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return Event{}, err
	}
	event, err := s.createEventInSeriesTx(tx, tripID, name, date, eventType, seriesID)
	if err != nil {
		tx.Rollback()
		return Event{}, err
	}
	if err := tx.Commit(); err != nil {
		return Event{}, err
	}
	return event, nil
}

func (s *Store) createEventInSeriesTx(tx *sql.Tx, tripID int64, name, date, eventType, seriesID string) (Event, error) {
	result, err := tx.Exec(
		`INSERT INTO events(trip_id, name, event_date, event_type, series_id, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		tripID, name, date, eventType, seriesID, nowUnix(),
	)
	if err != nil {
		return Event{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Event{}, err
	}
	event := Event{ID: id, TripID: tripID, Name: name, Date: date, Type: eventType, SeriesID: seriesID}
	if err := s.auditTx(tx, tripID, "create", "event", id, nil, event); err != nil {
		return Event{}, err
	}
	if err := s.addDefaultParticipationsTx(tx, tripID, id, date); err != nil {
		return Event{}, err
	}
	if err := s.auditEventParticipationsTx(tx, tripID, id); err != nil {
		return Event{}, err
	}
	return event, nil
}

func datePresent(date, arrival, departure string) bool {
	if date == "" || (arrival == "" && departure == "") {
		return false
	}
	return (arrival == "" || arrival <= date) && (departure == "" || date <= departure)
}

func (s *Store) addDefaultParticipationsTx(tx *sql.Tx, tripID, eventID int64, date string) error {
	defaultRows, err := tx.Query(
		`SELECT family_id, person_id, selected, weight_micro
		 FROM attendance_defaults
		 WHERE trip_id = ? AND event_date = ?`,
		tripID, date,
	)
	if err != nil {
		return err
	}
	type attendanceValue struct {
		selected bool
		weight   int64
	}
	defaults := make(map[[2]int64]attendanceValue)
	for defaultRows.Next() {
		var familyID, personID, selected, weight int64
		if err := defaultRows.Scan(&familyID, &personID, &selected, &weight); err != nil {
			defaultRows.Close()
			return err
		}
		defaults[[2]int64{familyID, personID}] = attendanceValue{
			selected: selected == 1,
			weight:   weight,
		}
	}
	defaultRows.Close()
	if err := defaultRows.Err(); err != nil {
		return err
	}

	familyRows, err := tx.Query(
		`SELECT id, trip_id, name, payment_mode, COALESCE(default_payer_id, 0),
		        member_count, arrival_date, departure_date, deleted_at
		 FROM families
		 WHERE trip_id = ? AND deleted_at = 0`,
		tripID,
	)
	if err != nil {
		return err
	}
	families := make([]Family, 0)
	for familyRows.Next() {
		family, err := scanFamily(familyRows)
		if err != nil {
			familyRows.Close()
			return err
		}
		families = append(families, family)
	}
	familyRows.Close()
	if err := familyRows.Err(); err != nil {
		return err
	}

	for _, family := range families {
		if family.PaymentMode == "together" {
			value, overridden := defaults[[2]int64{family.ID, 0}]
			weight := family.MemberCount * 1000000
			present := datePresent(date, family.ArrivalDate, family.DepartureDate)
			if overridden {
				present = value.selected
				weight = value.weight
			}
			if present {
				if _, err := tx.Exec(
					`INSERT INTO participations(trip_id, event_id, family_id, person_id, weight_micro, created_at)
					 VALUES (?, ?, ?, NULL, ?, ?)`,
					tripID, eventID, family.ID, weight, nowUnix(),
				); err != nil {
					return err
				}
			}
			continue
		}

		personRows, err := tx.Query(
			`SELECT id, trip_id, family_id, name, is_household_payer, default_weight_micro,
			        arrival_date, departure_date, deleted_at
			 FROM people
			 WHERE trip_id = ? AND family_id = ? AND deleted_at = 0`,
			tripID, family.ID,
		)
		if err != nil {
			return err
		}
		for personRows.Next() {
			person, err := scanPerson(personRows)
			if err != nil {
				personRows.Close()
				return err
			}
			personPresent := datePresent(date, person.ArrivalDate, person.DepartureDate)
			if person.ArrivalDate == "" && person.DepartureDate == "" {
				personPresent = datePresent(date, family.ArrivalDate, family.DepartureDate)
			}
			weight := person.DefaultWeightMicro
			if value, overridden := defaults[[2]int64{family.ID, person.ID}]; overridden {
				personPresent = value.selected
				weight = value.weight
			}
			if personPresent {
				if _, err := tx.Exec(
					`INSERT INTO participations(trip_id, event_id, family_id, person_id, weight_micro, created_at)
					 VALUES (?, ?, ?, ?, ?, ?)`,
					tripID, eventID, family.ID, person.ID, weight, nowUnix(),
				); err != nil {
					personRows.Close()
					return err
				}
			}
		}
		personRows.Close()
		if err := personRows.Err(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ListEvents(tripID int64) ([]Event, error) {
	rows, err := s.DB.Query(
		`SELECT id, trip_id, name, event_date, event_type, series_id, deleted_at
		 FROM events WHERE trip_id = ? AND deleted_at = 0 ORDER BY event_date, id`,
		tripID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]Event, 0)
	for rows.Next() {
		event, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (s *Store) GetEvent(tripID, eventID int64) (Event, error) {
	row := s.DB.QueryRow(
		`SELECT id, trip_id, name, event_date, event_type, series_id, deleted_at
		 FROM events WHERE trip_id = ? AND id = ?`,
		tripID, eventID,
	)
	return scanEvent(row)
}

func (s *Store) SetFamilyDateAttendance(tripID, familyID int64, date string, togetherCount int64, personIDs []int64) error {
	family, err := s.GetFamily(familyID)
	if err != nil {
		return err
	}
	if family.TripID != tripID {
		return errors.New("error.invalid_family")
	}
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return errors.New("error.invalid_date")
	}
	if togetherCount < 0 || togetherCount > 1000 {
		return errors.New("error.member_count_invalid")
	}

	eventRows, err := s.DB.Query(
		`SELECT id FROM events WHERE trip_id = ? AND event_date = ? AND deleted_at = 0`,
		tripID, date,
	)
	if err != nil {
		return err
	}
	eventIDs := make([]int64, 0)
	for eventRows.Next() {
		var eventID int64
		if err := eventRows.Scan(&eventID); err != nil {
			eventRows.Close()
			return err
		}
		eventIDs = append(eventIDs, eventID)
	}
	eventRows.Close()
	if err := eventRows.Err(); err != nil {
		return err
	}
	people, err := s.ListPeople(tripID)
	if err != nil {
		return err
	}
	personWeights := make(map[int64]int64)
	familyPeople := make([]Person, 0)
	for _, person := range people {
		if person.FamilyID == familyID {
			personWeights[person.ID] = person.DefaultWeightMicro
			familyPeople = append(familyPeople, person)
		}
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	personSet := make(map[int64]bool)
	for _, personID := range personIDs {
		personSet[personID] = true
	}
	if family.PaymentMode == "together" {
		if _, err := tx.Exec(
			`INSERT INTO attendance_defaults(trip_id, family_id, person_id, event_date, selected, weight_micro)
			 VALUES (?, ?, 0, ?, ?, ?)
			 ON CONFLICT(trip_id, family_id, person_id, event_date)
			 DO UPDATE SET selected = excluded.selected, weight_micro = excluded.weight_micro`,
			tripID, familyID, date, boolToInt(togetherCount > 0), togetherCount*1000000,
		); err != nil {
			tx.Rollback()
			return err
		}
	} else {
		for _, person := range familyPeople {
			if _, err := tx.Exec(
				`INSERT INTO attendance_defaults(trip_id, family_id, person_id, event_date, selected, weight_micro)
				 VALUES (?, ?, ?, ?, ?, ?)
				 ON CONFLICT(trip_id, family_id, person_id, event_date)
				 DO UPDATE SET selected = excluded.selected, weight_micro = excluded.weight_micro`,
				tripID, familyID, person.ID, date, boolToInt(personSet[person.ID]), person.DefaultWeightMicro,
			); err != nil {
				tx.Rollback()
				return err
			}
		}
	}
	for _, eventID := range eventIDs {
		if _, err := tx.Exec(
			`DELETE FROM participations WHERE trip_id = ? AND event_id = ? AND family_id = ?`,
			tripID, eventID, familyID,
		); err != nil {
			tx.Rollback()
			return err
		}
		if family.PaymentMode == "together" {
			if togetherCount > 0 {
				if _, err := tx.Exec(
					`INSERT INTO participations(trip_id, event_id, family_id, person_id, weight_micro, created_at)
					 VALUES (?, ?, ?, NULL, ?, ?)`,
					tripID, eventID, familyID, togetherCount*1000000, nowUnix(),
				); err != nil {
					tx.Rollback()
					return err
				}
			}
		} else {
			for personID := range personSet {
				weight, ok := personWeights[personID]
				if !ok {
					continue
				}
				if _, err := tx.Exec(
					`INSERT INTO participations(trip_id, event_id, family_id, person_id, weight_micro, created_at)
					 VALUES (?, ?, ?, ?, ?, ?)`,
					tripID, eventID, familyID, personID, weight, nowUnix(),
				); err != nil {
					tx.Rollback()
					return err
				}
			}
		}
	}
	for _, eventID := range eventIDs {
		if err := s.auditEventParticipationsTx(tx, tripID, eventID); err != nil {
			tx.Rollback()
			return err
		}
	}
	if err := s.auditTx(
		tx,
		tripID,
		"update",
		"family_attendance",
		familyID,
		nil,
		map[string]any{"date": date, "together_count": togetherCount, "person_ids": personIDs},
	); err != nil {
		tx.Rollback()
		return err
	}
	if err := s.recalculatePerPartBillsTx(tx, tripID, eventIDs); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (s *Store) SetFamilyEventAttendance(tripID, familyID, eventID, togetherWeight int64, personIDs []int64) error {
	family, err := s.GetFamily(familyID)
	if err != nil {
		return err
	}
	event, err := s.GetEvent(tripID, eventID)
	if err != nil {
		return err
	}
	if family.TripID != tripID || event.TripID != tripID {
		return errors.New("error.invalid_family")
	}

	people, err := s.ListPeople(tripID)
	if err != nil {
		return err
	}
	weights := make(map[int64]int64)
	for _, person := range people {
		if person.FamilyID == familyID {
			weights[person.ID] = person.DefaultWeightMicro
		}
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(
		`DELETE FROM participations WHERE trip_id = ? AND event_id = ? AND family_id = ?`,
		tripID, eventID, familyID,
	); err != nil {
		tx.Rollback()
		return err
	}
	if family.PaymentMode == "together" {
		if togetherWeight > 0 {
			if _, err := tx.Exec(
				`INSERT INTO participations(trip_id, event_id, family_id, person_id, weight_micro, created_at)
				 VALUES (?, ?, ?, NULL, ?, ?)`,
				tripID, eventID, familyID, togetherWeight, nowUnix(),
			); err != nil {
				tx.Rollback()
				return err
			}
		}
	} else {
		for _, personID := range personIDs {
			weight, ok := weights[personID]
			if !ok {
				continue
			}
			if _, err := tx.Exec(
				`INSERT INTO participations(trip_id, event_id, family_id, person_id, weight_micro, created_at)
				 VALUES (?, ?, ?, ?, ?, ?)`,
				tripID, eventID, familyID, personID, weight, nowUnix(),
			); err != nil {
				tx.Rollback()
				return err
			}
		}
	}
	if err := s.auditEventParticipationsTx(tx, tripID, eventID); err != nil {
		tx.Rollback()
		return err
	}
	if err := s.auditTx(
		tx,
		tripID,
		"update",
		"event_participation",
		eventID,
		nil,
		map[string]any{"family_id": familyID, "together_weight": togetherWeight, "person_ids": personIDs},
	); err != nil {
		tx.Rollback()
		return err
	}
	if err := s.recalculatePerPartBillsTx(tx, tripID, []int64{eventID}); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func (s *Store) ListAttendanceDefaults(tripID, familyID int64) ([]AttendanceDefault, error) {
	rows, err := s.DB.Query(
		`SELECT trip_id, family_id, person_id, event_date, selected, weight_micro
		 FROM attendance_defaults
		 WHERE trip_id = ? AND family_id = ?`,
		tripID, familyID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	defaults := make([]AttendanceDefault, 0)
	for rows.Next() {
		var value AttendanceDefault
		var selected int
		if err := rows.Scan(
			&value.TripID,
			&value.FamilyID,
			&value.PersonID,
			&value.Date,
			&selected,
			&value.WeightMicro,
		); err != nil {
			return nil, err
		}
		value.Selected = selected == 1
		defaults = append(defaults, value)
	}
	return defaults, rows.Err()
}

func (s *Store) SetParticipation(tripID, eventID int64, participations []Participation) error {
	if _, err := s.GetEvent(tripID, eventID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("error.invalid_event")
		}
		return err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	beforeRows, err := tx.Query(
		`SELECT id, trip_id, event_id, family_id, COALESCE(person_id, 0), weight_micro, deleted_at
		 FROM participations WHERE trip_id = ? AND event_id = ? AND deleted_at = 0`,
		tripID, eventID,
	)
	if err != nil {
		tx.Rollback()
		return err
	}
	before := make([]Participation, 0)
	for beforeRows.Next() {
		participation, err := scanParticipation(beforeRows)
		if err != nil {
			beforeRows.Close()
			tx.Rollback()
			return err
		}
		before = append(before, participation)
	}
	beforeRows.Close()
	if err := beforeRows.Err(); err != nil {
		tx.Rollback()
		return err
	}

	if _, err := tx.Exec(`DELETE FROM participations WHERE trip_id = ? AND event_id = ?`, tripID, eventID); err != nil {
		tx.Rollback()
		return err
	}
	for _, participation := range participations {
		if participation.WeightMicro <= 0 {
			continue
		}
		var personID any
		if participation.PersonID > 0 {
			personID = participation.PersonID
		}
		if _, err := tx.Exec(
			`INSERT INTO participations(trip_id, event_id, family_id, person_id, weight_micro, created_at)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			tripID, eventID, participation.FamilyID, personID, participation.WeightMicro, nowUnix(),
		); err != nil {
			tx.Rollback()
			return err
		}
	}
	if err := s.auditTx(tx, tripID, "update", "participation", eventID, before, participations); err != nil {
		tx.Rollback()
		return err
	}
	if err := s.recalculatePerPartBillsTx(tx, tripID, []int64{eventID}); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (s *Store) recalculatePerPartBillsTx(tx *sql.Tx, tripID int64, eventIDs []int64) error {
	if len(eventIDs) == 0 {
		return nil
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(eventIDs)), ",")
	args := make([]any, 0, len(eventIDs)+1)
	args = append(args, tripID)
	for _, eventID := range eventIDs {
		args = append(args, eventID)
	}
	rows, err := tx.Query(fmt.Sprintf(
		`SELECT DISTINCT b.id, b.unit_amount_cents, b.amount_cents
		 FROM bills b
		 JOIN bill_events be ON be.bill_id = b.id
		 WHERE b.trip_id = ?
		   AND b.deleted_at = 0
		   AND b.amount_mode = 'per_part'
		   AND be.event_id IN (%s)`,
		placeholders,
	), args...)
	if err != nil {
		return err
	}
	type billTotal struct {
		id        int64
		unitCents int64
		oldCents  int64
	}
	bills := make([]billTotal, 0)
	for rows.Next() {
		var bill billTotal
		if err := rows.Scan(&bill.id, &bill.unitCents, &bill.oldCents); err != nil {
			rows.Close()
			return err
		}
		bills = append(bills, bill)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, bill := range bills {
		var totalPartsMicro int64
		if err := tx.QueryRow(
			`SELECT COALESCE(SUM(p.weight_micro), 0)
			 FROM bill_events be
			 JOIN participations p ON p.event_id = be.event_id
			 WHERE be.bill_id = ?
			   AND p.trip_id = ?
			   AND p.deleted_at = 0`,
			bill.id, tripID,
		).Scan(&totalPartsMicro); err != nil {
			return err
		}
		newCents := (bill.unitCents*totalPartsMicro + 500000) / 1000000
		if newCents == bill.oldCents {
			continue
		}
		if _, err := tx.Exec(`UPDATE bills SET amount_cents = ? WHERE id = ?`, newCents, bill.id); err != nil {
			return err
		}
		if err := s.auditTx(
			tx,
			tripID,
			"recalculate",
			"bill",
			bill.id,
			map[string]any{"amount_cents": bill.oldCents},
			map[string]any{"amount_cents": newCents},
		); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ListParticipations(tripID, eventID int64) ([]Participation, error) {
	rows, err := s.DB.Query(
		`SELECT id, trip_id, event_id, family_id, COALESCE(person_id, 0), weight_micro, deleted_at
		 FROM participations
		 WHERE trip_id = ? AND event_id = ? AND deleted_at = 0`,
		tripID, eventID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	participations := make([]Participation, 0)
	for rows.Next() {
		participation, err := scanParticipation(rows)
		if err != nil {
			return nil, err
		}
		participations = append(participations, participation)
	}
	return participations, rows.Err()
}

func (s *Store) ListParticipationsForEvents(tripID int64, eventIDs []int64) ([]Participation, error) {
	if len(eventIDs) == 0 {
		return []Participation{}, nil
	}
	placeholders := make([]string, len(eventIDs))
	args := make([]any, 0, len(eventIDs)+1)
	args = append(args, tripID)
	for i, eventID := range eventIDs {
		placeholders[i] = "?"
		args = append(args, eventID)
	}
	query := fmt.Sprintf(
		`SELECT id, trip_id, event_id, family_id, COALESCE(person_id, 0), weight_micro, deleted_at
		 FROM participations
		 WHERE trip_id = ? AND deleted_at = 0 AND event_id IN (%s)`,
		strings.Join(placeholders, ","),
	)
	rows, err := s.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	participations := make([]Participation, 0)
	for rows.Next() {
		participation, err := scanParticipation(rows)
		if err != nil {
			return nil, err
		}
		participations = append(participations, participation)
	}
	return participations, rows.Err()
}

// scanBill reads the columns that every bill query selects, in the same order.
func scanBill(scanner rowScanner) (Bill, error) {
	var bill Bill
	err := scanner.Scan(
		&bill.ID,
		&bill.TripID,
		&bill.Description,
		&bill.BillDate,
		&bill.PayerPersonID,
		&bill.AmountMode,
		&bill.UnitAmountCents,
		&bill.AmountCents,
		&bill.Note,
		&bill.DeletedAt,
	)
	return bill, err
}

// validateBillFields checks the fields the add and edit bill forms share.
// Callers trim the text fields first.
func validateBillFields(description string, payerPersonID, amountCents int64, amountMode string, eventIDs []int64) error {
	if description == "" {
		return errors.New("error.bill_description_required")
	}
	if payerPersonID <= 0 {
		return errors.New("error.payer_required")
	}
	if amountCents < 0 {
		return errors.New("error.amount_must_be_positive")
	}
	if amountMode != "total" && amountMode != "per_part" {
		return errors.New("error.bill_amount_mode_invalid")
	}
	if len(eventIDs) == 0 {
		return errors.New("error.select_event")
	}
	return nil
}

// requireBillRefsTx checks that the payer and the events belong to the trip.
func requireBillRefsTx(tx *sql.Tx, tripID, payerPersonID int64, eventIDs []int64) error {
	if err := requireTripRecordTx(tx, "people", tripID, payerPersonID, errors.New("error.invalid_payer")); err != nil {
		return err
	}
	for _, eventID := range eventIDs {
		if err := requireTripRecordTx(tx, "events", tripID, eventID, errors.New("error.invalid_event")); err != nil {
			return err
		}
	}
	return nil
}

func insertBillEventsTx(tx *sql.Tx, billID int64, eventIDs []int64) error {
	for _, eventID := range eventIDs {
		if _, err := tx.Exec(`INSERT INTO bill_events(bill_id, event_id) VALUES (?, ?)`, billID, eventID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) CreateBill(
	tripID int64,
	description, billDate string,
	payerPersonID, amountCents int64,
	amountMode string,
	unitAmountCents int64,
	note string,
	eventIDs []int64,
) (Bill, error) {
	description = strings.TrimSpace(description)
	note = strings.TrimSpace(note)
	if err := validateBillFields(description, payerPersonID, amountCents, amountMode, eventIDs); err != nil {
		return Bill{}, err
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return Bill{}, err
	}
	if err := requireBillRefsTx(tx, tripID, payerPersonID, eventIDs); err != nil {
		tx.Rollback()
		return Bill{}, err
	}
	result, err := tx.Exec(
		`INSERT INTO bills(
			trip_id, description, bill_date, payer_person_id,
			amount_mode, unit_amount_cents, amount_cents, note, created_at
		 ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tripID, description, billDate, payerPersonID,
		amountMode, unitAmountCents, amountCents, note, nowUnix(),
	)
	if err != nil {
		tx.Rollback()
		return Bill{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		tx.Rollback()
		return Bill{}, err
	}
	if err := insertBillEventsTx(tx, id, eventIDs); err != nil {
		tx.Rollback()
		return Bill{}, err
	}
	bill := Bill{
		ID:              id,
		TripID:          tripID,
		Description:     description,
		BillDate:        billDate,
		PayerPersonID:   payerPersonID,
		AmountMode:      amountMode,
		UnitAmountCents: unitAmountCents,
		AmountCents:     amountCents,
		Note:            note,
	}
	if err := s.auditTx(tx, tripID, "create", "bill", id, nil, billAuditSnapshot{Bill: bill, EventIDs: eventIDs}); err != nil {
		tx.Rollback()
		return Bill{}, err
	}
	if err := tx.Commit(); err != nil {
		return Bill{}, err
	}
	return bill, nil
}

// UpdateBill replaces the editable fields of a bill together with the events it
// splits over. The caller supplies both amounts: per-part bills derive their
// total from the current participations, so the store does not guess it.
func (s *Store) UpdateBill(
	tripID, billID int64,
	description, billDate string,
	payerPersonID, amountCents int64,
	amountMode string,
	unitAmountCents int64,
	note string,
	eventIDs []int64,
) (Bill, error) {
	description = strings.TrimSpace(description)
	note = strings.TrimSpace(note)
	if err := validateBillFields(description, payerPersonID, amountCents, amountMode, eventIDs); err != nil {
		return Bill{}, err
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return Bill{}, err
	}
	before, err := billSnapshotTx(tx, tripID, billID)
	if errors.Is(err, sql.ErrNoRows) {
		tx.Rollback()
		return Bill{}, errors.New("error.not_found")
	}
	if err != nil {
		tx.Rollback()
		return Bill{}, err
	}
	if err := requireBillRefsTx(tx, tripID, payerPersonID, eventIDs); err != nil {
		tx.Rollback()
		return Bill{}, err
	}
	if _, err := tx.Exec(
		`UPDATE bills
		 SET description = ?, bill_date = ?, payer_person_id = ?,
		     amount_mode = ?, unit_amount_cents = ?, amount_cents = ?, note = ?
		 WHERE id = ? AND trip_id = ?`,
		description, billDate, payerPersonID,
		amountMode, unitAmountCents, amountCents, note,
		billID, tripID,
	); err != nil {
		tx.Rollback()
		return Bill{}, err
	}
	if _, err := tx.Exec(`DELETE FROM bill_events WHERE bill_id = ?`, billID); err != nil {
		tx.Rollback()
		return Bill{}, err
	}
	if err := insertBillEventsTx(tx, billID, eventIDs); err != nil {
		tx.Rollback()
		return Bill{}, err
	}
	after := billAuditSnapshot{Bill: Bill{
		ID:              billID,
		TripID:          tripID,
		Description:     description,
		BillDate:        billDate,
		PayerPersonID:   payerPersonID,
		AmountMode:      amountMode,
		UnitAmountCents: unitAmountCents,
		AmountCents:     amountCents,
		Note:            note,
	}, EventIDs: eventIDs}
	if err := s.auditTx(tx, tripID, "update", "bill", billID, before, after); err != nil {
		tx.Rollback()
		return Bill{}, err
	}
	if err := tx.Commit(); err != nil {
		return Bill{}, err
	}
	return after.Bill, nil
}

// billSnapshotTx reads a live bill and its event links inside the caller's
// transaction. A deleted bill is not editable, so it counts as missing.
func billSnapshotTx(tx *sql.Tx, tripID, billID int64) (billAuditSnapshot, error) {
	row := tx.QueryRow(
		`SELECT id, trip_id, description, bill_date, payer_person_id,
		        amount_mode, unit_amount_cents, amount_cents, note, deleted_at
		 FROM bills WHERE id = ? AND trip_id = ? AND deleted_at = 0`,
		billID, tripID,
	)
	bill, err := scanBill(row)
	if err != nil {
		return billAuditSnapshot{}, err
	}
	snapshot := billAuditSnapshot{Bill: bill}
	rows, err := tx.Query(`SELECT event_id FROM bill_events WHERE bill_id = ? ORDER BY event_id`, billID)
	if err != nil {
		return snapshot, err
	}
	defer rows.Close()
	for rows.Next() {
		var eventID int64
		if err := rows.Scan(&eventID); err != nil {
			return snapshot, err
		}
		snapshot.EventIDs = append(snapshot.EventIDs, eventID)
	}
	return snapshot, rows.Err()
}

func (s *Store) ListBills(tripID int64) ([]Bill, error) {
	rows, err := s.DB.Query(
		`SELECT id, trip_id, description, bill_date, payer_person_id,
		        amount_mode, unit_amount_cents, amount_cents, note, deleted_at
		 FROM bills WHERE trip_id = ? AND deleted_at = 0 ORDER BY bill_date DESC, id DESC`,
		tripID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bills := make([]Bill, 0)
	for rows.Next() {
		bill, err := scanBill(rows)
		if err != nil {
			return nil, err
		}
		bills = append(bills, bill)
	}
	return bills, rows.Err()
}

func (s *Store) GetBill(tripID, billID int64) (Bill, error) {
	row := s.DB.QueryRow(
		`SELECT id, trip_id, description, bill_date, payer_person_id,
		        amount_mode, unit_amount_cents, amount_cents, note, deleted_at
		 FROM bills WHERE trip_id = ? AND id = ?`,
		tripID, billID,
	)
	return scanBill(row)
}

func (s *Store) ListBillEvents(tripID, billID int64) ([]int64, error) {
	rows, err := s.DB.Query(
		`SELECT be.event_id
		 FROM bill_events be
		 JOIN bills b ON b.id = be.bill_id
		 WHERE b.trip_id = ? AND be.bill_id = ?`,
		tripID, billID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	eventIDs := make([]int64, 0)
	for rows.Next() {
		var eventID int64
		if err := rows.Scan(&eventID); err != nil {
			return nil, err
		}
		eventIDs = append(eventIDs, eventID)
	}
	return eventIDs, rows.Err()
}

func (s *Store) CreateTransfer(tripID, fromPersonID, toPersonID, amountCents int64, note string) (Transfer, error) {
	if fromPersonID <= 0 || toPersonID <= 0 || fromPersonID == toPersonID {
		return Transfer{}, errors.New("error.invalid_transfer_people")
	}
	if amountCents < 0 {
		return Transfer{}, errors.New("error.amount_must_be_positive")
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return Transfer{}, err
	}
	for _, personID := range []int64{fromPersonID, toPersonID} {
		if err := requireTripRecordTx(tx, "people", tripID, personID, errors.New("error.invalid_transfer_people")); err != nil {
			tx.Rollback()
			return Transfer{}, err
		}
	}
	createdAt := nowUnix()
	result, err := tx.Exec(
		`INSERT INTO transfers(trip_id, from_person_id, to_person_id, amount_cents, note, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		tripID, fromPersonID, toPersonID, amountCents, strings.TrimSpace(note), createdAt,
	)
	if err != nil {
		tx.Rollback()
		return Transfer{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		tx.Rollback()
		return Transfer{}, err
	}
	transfer := Transfer{
		ID: id, TripID: tripID, FromPersonID: fromPersonID, ToPersonID: toPersonID,
		AmountCents: amountCents, Note: strings.TrimSpace(note), CreatedAt: createdAt,
	}
	if err := s.auditTx(tx, tripID, "create", "transfer", id, nil, transfer); err != nil {
		tx.Rollback()
		return Transfer{}, err
	}
	if err := tx.Commit(); err != nil {
		return Transfer{}, err
	}
	return transfer, nil
}

func (s *Store) ListTransfers(tripID int64) ([]Transfer, error) {
	rows, err := s.DB.Query(
		`SELECT id, trip_id, from_person_id, to_person_id, amount_cents, note, deleted_at, created_at
		 FROM transfers WHERE trip_id = ? AND deleted_at = 0 ORDER BY created_at DESC, id DESC`,
		tripID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	transfers := make([]Transfer, 0)
	for rows.Next() {
		var transfer Transfer
		if err := rows.Scan(
			&transfer.ID, &transfer.TripID, &transfer.FromPersonID, &transfer.ToPersonID,
			&transfer.AmountCents, &transfer.Note, &transfer.DeletedAt, &transfer.CreatedAt,
		); err != nil {
			return nil, err
		}
		transfers = append(transfers, transfer)
	}
	return transfers, rows.Err()
}

func (s *Store) SoftDelete(tripID int64, entityType string, entityID int64) error {
	table, validEntity := entityTable(entityType)
	if !validEntity {
		return errors.New("error.entity_type_invalid")
	}
	before, err := s.entitySnapshot(tripID, entityType, entityID)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("error.not_found")
	}
	if err != nil {
		return err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	var after any
	if _, err := tx.Exec(
		fmt.Sprintf(`UPDATE %s SET deleted_at = ? WHERE id = ? AND trip_id = ?`, table),
		nowUnix(), entityID, tripID,
	); err != nil {
		tx.Rollback()
		return err
	}
	after = entityDeleteSnapshot{EntityType: entityType, EntityID: entityID, Deleted: true}
	if err := s.auditTx(tx, tripID, "delete", entityType, entityID, before, after); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

type entityDeleteSnapshot struct {
	EntityType string `json:"entity_type"`
	EntityID   int64  `json:"entity_id"`
	Deleted    bool   `json:"deleted"`
}

func entityTable(entityType string) (string, bool) {
	switch entityType {
	case "family":
		return "families", true
	case "person":
		return "people", true
	case "event":
		return "events", true
	case "bill":
		return "bills", true
	case "transfer":
		return "transfers", true
	case "trip":
		return "trips", true
	default:
		return "", false
	}
}

func (s *Store) entitySnapshot(tripID int64, entityType string, entityID int64) (any, error) {
	switch entityType {
	case "family":
		row := s.DB.QueryRow(
			`SELECT id, trip_id, name, payment_mode, COALESCE(default_payer_id, 0),
			        member_count, arrival_date, departure_date, deleted_at
			 FROM families WHERE id = ? AND trip_id = ?`,
			entityID, tripID,
		)
		return scanFamily(row)
	case "person":
		row := s.DB.QueryRow(
			`SELECT id, trip_id, family_id, name, is_household_payer, default_weight_micro,
			        arrival_date, departure_date, deleted_at FROM people WHERE id = ? AND trip_id = ?`,
			entityID, tripID,
		)
		return scanPerson(row)
	case "event":
		row := s.DB.QueryRow(
			`SELECT id, trip_id, name, event_date, event_type, series_id, deleted_at
			 FROM events WHERE id = ? AND trip_id = ?`,
			entityID, tripID,
		)
		return scanEvent(row)
	case "bill":
		row := s.DB.QueryRow(
			`SELECT id, trip_id, description, bill_date, payer_person_id,
			        amount_mode, unit_amount_cents, amount_cents, note, deleted_at
			 FROM bills WHERE id = ? AND trip_id = ?`,
			entityID, tripID,
		)
		return scanBill(row)
	case "transfer":
		row := s.DB.QueryRow(
			`SELECT id, trip_id, from_person_id, to_person_id, amount_cents, note, deleted_at, created_at
			 FROM transfers WHERE id = ? AND trip_id = ?`,
			entityID, tripID,
		)
		var transfer Transfer
		err := row.Scan(
			&transfer.ID, &transfer.TripID, &transfer.FromPersonID, &transfer.ToPersonID,
			&transfer.AmountCents, &transfer.Note, &transfer.DeletedAt, &transfer.CreatedAt,
		)
		return transfer, err
	case "trip":
		if entityID != tripID {
			return nil, sql.ErrNoRows
		}
		return s.getTripByID(entityID)
	default:
		return nil, errors.New("error.entity_type_invalid")
	}
}

func (s *Store) Restore(tripID int64, entityType string, entityID int64) error {
	table, validEntity := entityTable(entityType)
	if !validEntity {
		return errors.New("error.entity_type_invalid")
	}
	before, err := s.entitySnapshot(tripID, entityType, entityID)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("error.not_found")
	}
	if err != nil {
		return err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	var after any
	if _, err := tx.Exec(
		fmt.Sprintf(`UPDATE %s SET deleted_at = 0 WHERE id = ? AND trip_id = ?`, table),
		entityID, tripID,
	); err != nil {
		tx.Rollback()
		return err
	}
	after = entityDeleteSnapshot{EntityType: entityType, EntityID: entityID, Deleted: false}
	if err := s.auditTx(tx, tripID, "restore", entityType, entityID, before, after); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (s *Store) ListDeletedEntities(tripID int64) ([]DeletedEntity, error) {
	deleted := make([]DeletedEntity, 0)
	queries := []struct {
		entityType string
		query      string
	}{
		{"family", `SELECT id, name, deleted_at FROM families WHERE trip_id = ? AND deleted_at <> 0`},
		{"person", `SELECT id, name, deleted_at FROM people WHERE trip_id = ? AND deleted_at <> 0`},
		{"event", `SELECT id, name, deleted_at FROM events WHERE trip_id = ? AND deleted_at <> 0`},
		{"bill", `SELECT id, description, deleted_at FROM bills WHERE trip_id = ? AND deleted_at <> 0`},
		{"transfer", `SELECT id, note, deleted_at FROM transfers WHERE trip_id = ? AND deleted_at <> 0`},
	}
	for _, item := range queries {
		rows, err := s.DB.Query(item.query, tripID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var name string
			var deletedAt int64
			if err := rows.Scan(&id, &name, &deletedAt); err != nil {
				rows.Close()
				return nil, err
			}
			deleted = append(deleted, DeletedEntity{
				EntityType: item.entityType,
				EntityID:   id,
				Name:       name,
				DeletedAt:  deletedAt,
			})
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return deleted, nil
}

func (s *Store) ListAudit(tripID int64) ([]AuditRecord, error) {
	rows, err := s.DB.Query(
		`SELECT id, trip_id, action, entity_type, entity_id, actor, before_json, after_json, created_at
		 FROM audit_records WHERE trip_id = ? ORDER BY created_at DESC, id DESC`,
		tripID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := make([]AuditRecord, 0)
	for rows.Next() {
		var record AuditRecord
		if err := rows.Scan(
			&record.ID,
			&record.TripID,
			&record.Action,
			&record.EntityType,
			&record.EntityID,
			&record.Actor,
			&record.BeforeJSON,
			&record.AfterJSON,
			&record.CreatedAt,
		); err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

// BackupData is a complete copy of one trip. It backs the CSV export and
// import; identifiers refer to the exported trip and are remapped on import.
type BackupData struct {
	Trip               Trip
	Families           []Family
	People             []Person
	Events             []Event
	Participations     []Participation
	AttendanceDefaults []AttendanceDefault
	Bills              []Bill
	BillEvents         []BillEvent
	Transfers          []Transfer
}

// ExportBackup reads every row of a trip, including soft-deleted ones, so a
// restore keeps the recovery history.
func (s *Store) ExportBackup(tripID int64) (BackupData, error) {
	trip, err := s.getTripByID(tripID)
	if err != nil {
		return BackupData{}, err
	}
	data := BackupData{Trip: trip}

	familyRows, err := s.DB.Query(
		`SELECT id, trip_id, name, payment_mode, COALESCE(default_payer_id, 0),
		        member_count, arrival_date, departure_date, deleted_at
		 FROM families WHERE trip_id = ? ORDER BY id`,
		tripID,
	)
	if err != nil {
		return BackupData{}, err
	}
	for familyRows.Next() {
		family, err := scanFamily(familyRows)
		if err != nil {
			familyRows.Close()
			return BackupData{}, err
		}
		data.Families = append(data.Families, family)
	}
	familyRows.Close()
	if err := familyRows.Err(); err != nil {
		return BackupData{}, err
	}

	personRows, err := s.DB.Query(
		`SELECT id, trip_id, family_id, name, is_household_payer, default_weight_micro,
		        arrival_date, departure_date, deleted_at
		 FROM people WHERE trip_id = ? ORDER BY id`,
		tripID,
	)
	if err != nil {
		return BackupData{}, err
	}
	for personRows.Next() {
		person, err := scanPerson(personRows)
		if err != nil {
			personRows.Close()
			return BackupData{}, err
		}
		data.People = append(data.People, person)
	}
	personRows.Close()
	if err := personRows.Err(); err != nil {
		return BackupData{}, err
	}

	eventRows, err := s.DB.Query(
		`SELECT id, trip_id, name, event_date, event_type, series_id, deleted_at
		 FROM events WHERE trip_id = ? ORDER BY id`,
		tripID,
	)
	if err != nil {
		return BackupData{}, err
	}
	for eventRows.Next() {
		event, err := scanEvent(eventRows)
		if err != nil {
			eventRows.Close()
			return BackupData{}, err
		}
		data.Events = append(data.Events, event)
	}
	eventRows.Close()
	if err := eventRows.Err(); err != nil {
		return BackupData{}, err
	}

	participationRows, err := s.DB.Query(
		`SELECT id, trip_id, event_id, family_id, COALESCE(person_id, 0), weight_micro, deleted_at
		 FROM participations WHERE trip_id = ? ORDER BY id`,
		tripID,
	)
	if err != nil {
		return BackupData{}, err
	}
	for participationRows.Next() {
		participation, err := scanParticipation(participationRows)
		if err != nil {
			participationRows.Close()
			return BackupData{}, err
		}
		data.Participations = append(data.Participations, participation)
	}
	participationRows.Close()
	if err := participationRows.Err(); err != nil {
		return BackupData{}, err
	}

	attendanceRows, err := s.DB.Query(
		`SELECT trip_id, family_id, person_id, event_date, selected, weight_micro
		 FROM attendance_defaults WHERE trip_id = ? ORDER BY event_date, family_id, person_id`,
		tripID,
	)
	if err != nil {
		return BackupData{}, err
	}
	for attendanceRows.Next() {
		var value AttendanceDefault
		var selected int
		if err := attendanceRows.Scan(
			&value.TripID, &value.FamilyID, &value.PersonID,
			&value.Date, &selected, &value.WeightMicro,
		); err != nil {
			attendanceRows.Close()
			return BackupData{}, err
		}
		value.Selected = selected == 1
		data.AttendanceDefaults = append(data.AttendanceDefaults, value)
	}
	attendanceRows.Close()
	if err := attendanceRows.Err(); err != nil {
		return BackupData{}, err
	}

	billRows, err := s.DB.Query(
		`SELECT id, trip_id, description, bill_date, payer_person_id,
		        amount_mode, unit_amount_cents, amount_cents, note, deleted_at
		 FROM bills WHERE trip_id = ? ORDER BY id`,
		tripID,
	)
	if err != nil {
		return BackupData{}, err
	}
	for billRows.Next() {
		var bill Bill
		if err := billRows.Scan(
			&bill.ID, &bill.TripID, &bill.Description, &bill.BillDate,
			&bill.PayerPersonID, &bill.AmountMode, &bill.UnitAmountCents,
			&bill.AmountCents, &bill.Note, &bill.DeletedAt,
		); err != nil {
			billRows.Close()
			return BackupData{}, err
		}
		data.Bills = append(data.Bills, bill)
	}
	billRows.Close()
	if err := billRows.Err(); err != nil {
		return BackupData{}, err
	}

	billEventRows, err := s.DB.Query(
		`SELECT be.bill_id, be.event_id
		 FROM bill_events be
		 JOIN bills b ON b.id = be.bill_id
		 WHERE b.trip_id = ? ORDER BY be.bill_id, be.event_id`,
		tripID,
	)
	if err != nil {
		return BackupData{}, err
	}
	for billEventRows.Next() {
		var link BillEvent
		if err := billEventRows.Scan(&link.BillID, &link.EventID); err != nil {
			billEventRows.Close()
			return BackupData{}, err
		}
		data.BillEvents = append(data.BillEvents, link)
	}
	billEventRows.Close()
	if err := billEventRows.Err(); err != nil {
		return BackupData{}, err
	}

	transferRows, err := s.DB.Query(
		`SELECT id, trip_id, from_person_id, to_person_id, amount_cents, note, deleted_at, created_at
		 FROM transfers WHERE trip_id = ? ORDER BY id`,
		tripID,
	)
	if err != nil {
		return BackupData{}, err
	}
	for transferRows.Next() {
		var transfer Transfer
		if err := transferRows.Scan(
			&transfer.ID, &transfer.TripID, &transfer.FromPersonID, &transfer.ToPersonID,
			&transfer.AmountCents, &transfer.Note, &transfer.DeletedAt, &transfer.CreatedAt,
		); err != nil {
			transferRows.Close()
			return BackupData{}, err
		}
		data.Transfers = append(data.Transfers, transfer)
	}
	transferRows.Close()
	if err := transferRows.Err(); err != nil {
		return BackupData{}, err
	}

	return data, nil
}

// ImportBackup creates a new trip from exported data, remapping every
// identifier. Nothing in the source trip is touched.
func (s *Store) ImportBackup(data BackupData) (Trip, error) {
	name := strings.TrimSpace(data.Trip.Name)
	currency := strings.ToUpper(strings.TrimSpace(data.Trip.Currency))
	if name == "" || currency == "" {
		return Trip{}, errors.New("error.invalid_backup")
	}
	if err := validDateRange(data.Trip.StartDate, data.Trip.EndDate); err != nil {
		return Trip{}, errors.New("error.invalid_backup")
	}
	token, err := randomToken()
	if err != nil {
		return Trip{}, err
	}
	readToken, err := randomToken()
	if err != nil {
		return Trip{}, err
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return Trip{}, err
	}
	result, err := tx.Exec(
		`INSERT INTO trips(token, read_token, name, start_date, end_date, currency, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		token, readToken, name, data.Trip.StartDate, data.Trip.EndDate, currency, nowUnix(),
	)
	if err != nil {
		tx.Rollback()
		return Trip{}, err
	}
	tripID, err := result.LastInsertId()
	if err != nil {
		tx.Rollback()
		return Trip{}, err
	}
	trip := Trip{
		ID: tripID, Token: token, ReadToken: readToken, Name: name,
		StartDate: data.Trip.StartDate, EndDate: data.Trip.EndDate, Currency: currency,
	}

	familyIDs := make(map[int64]int64, len(data.Families))
	for _, family := range data.Families {
		familyName := strings.TrimSpace(family.Name)
		if familyName == "" || (family.PaymentMode != "together" && family.PaymentMode != "separate") {
			return rollbackBackup(tx)
		}
		memberCount := family.MemberCount
		if memberCount < 0 {
			memberCount = 0
		}
		inserted, err := tx.Exec(
			`INSERT INTO families(trip_id, name, payment_mode, member_count, arrival_date, departure_date, deleted_at, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			tripID, familyName, family.PaymentMode, memberCount,
			family.ArrivalDate, family.DepartureDate, family.DeletedAt, nowUnix(),
		)
		if err != nil {
			tx.Rollback()
			return Trip{}, err
		}
		id, err := inserted.LastInsertId()
		if err != nil {
			tx.Rollback()
			return Trip{}, err
		}
		familyIDs[family.ID] = id
	}

	personIDs := make(map[int64]int64, len(data.People))
	for _, person := range data.People {
		familyID, ok := familyIDs[person.FamilyID]
		if !ok {
			return rollbackBackup(tx)
		}
		personName := strings.TrimSpace(person.Name)
		if personName == "" {
			return rollbackBackup(tx)
		}
		weight := person.DefaultWeightMicro
		if weight <= 0 {
			weight = 1000000
		}
		inserted, err := tx.Exec(
			`INSERT INTO people(trip_id, family_id, name, is_household_payer, default_weight_micro,
			                    arrival_date, departure_date, deleted_at, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			tripID, familyID, personName, boolToInt(person.IsHouseholdPayer), weight,
			person.ArrivalDate, person.DepartureDate, person.DeletedAt, nowUnix(),
		)
		if err != nil {
			tx.Rollback()
			return Trip{}, err
		}
		id, err := inserted.LastInsertId()
		if err != nil {
			tx.Rollback()
			return Trip{}, err
		}
		personIDs[person.ID] = id
	}

	for _, family := range data.Families {
		if family.DefaultPayerID == 0 {
			continue
		}
		payerID, ok := personIDs[family.DefaultPayerID]
		if !ok {
			return rollbackBackup(tx)
		}
		if _, err := tx.Exec(
			`UPDATE families SET default_payer_id = ? WHERE id = ?`,
			payerID, familyIDs[family.ID],
		); err != nil {
			tx.Rollback()
			return Trip{}, err
		}
	}

	eventIDs := make(map[int64]int64, len(data.Events))
	for _, event := range data.Events {
		eventName := strings.TrimSpace(event.Name)
		if eventName == "" || (event.Type != "meal" && event.Type != "activity") {
			return rollbackBackup(tx)
		}
		inserted, err := tx.Exec(
			`INSERT INTO events(trip_id, name, event_date, event_type, series_id, deleted_at, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			tripID, eventName, event.Date, event.Type, event.SeriesID, event.DeletedAt, nowUnix(),
		)
		if err != nil {
			tx.Rollback()
			return Trip{}, err
		}
		id, err := inserted.LastInsertId()
		if err != nil {
			tx.Rollback()
			return Trip{}, err
		}
		eventIDs[event.ID] = id
	}

	for _, participation := range data.Participations {
		eventID, ok := eventIDs[participation.EventID]
		if !ok {
			return rollbackBackup(tx)
		}
		familyID, ok := familyIDs[participation.FamilyID]
		if !ok || participation.WeightMicro <= 0 {
			return rollbackBackup(tx)
		}
		var personID any
		if participation.PersonID != 0 {
			mapped, ok := personIDs[participation.PersonID]
			if !ok {
				return rollbackBackup(tx)
			}
			personID = mapped
		}
		if _, err := tx.Exec(
			`INSERT INTO participations(trip_id, event_id, family_id, person_id, weight_micro, deleted_at, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			tripID, eventID, familyID, personID, participation.WeightMicro, participation.DeletedAt, nowUnix(),
		); err != nil {
			tx.Rollback()
			return Trip{}, err
		}
	}

	for _, value := range data.AttendanceDefaults {
		familyID, ok := familyIDs[value.FamilyID]
		if !ok {
			return rollbackBackup(tx)
		}
		var personID int64
		if value.PersonID != 0 {
			mapped, ok := personIDs[value.PersonID]
			if !ok {
				return rollbackBackup(tx)
			}
			personID = mapped
		}
		if _, err := tx.Exec(
			`INSERT OR REPLACE INTO attendance_defaults(trip_id, family_id, person_id, event_date, selected, weight_micro)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			tripID, familyID, personID, value.Date, boolToInt(value.Selected), value.WeightMicro,
		); err != nil {
			tx.Rollback()
			return Trip{}, err
		}
	}

	billIDs := make(map[int64]int64, len(data.Bills))
	for _, bill := range data.Bills {
		payerID, ok := personIDs[bill.PayerPersonID]
		if !ok {
			return rollbackBackup(tx)
		}
		description := strings.TrimSpace(bill.Description)
		if description == "" || (bill.AmountMode != "total" && bill.AmountMode != "per_part") {
			return rollbackBackup(tx)
		}
		inserted, err := tx.Exec(
			`INSERT INTO bills(trip_id, description, bill_date, payer_person_id,
			                   amount_mode, unit_amount_cents, amount_cents, note, deleted_at, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			tripID, description, bill.BillDate, payerID, bill.AmountMode,
			bill.UnitAmountCents, bill.AmountCents, bill.Note, bill.DeletedAt, nowUnix(),
		)
		if err != nil {
			tx.Rollback()
			return Trip{}, err
		}
		id, err := inserted.LastInsertId()
		if err != nil {
			tx.Rollback()
			return Trip{}, err
		}
		billIDs[bill.ID] = id
	}

	for _, link := range data.BillEvents {
		billID, ok := billIDs[link.BillID]
		if !ok {
			return rollbackBackup(tx)
		}
		eventID, ok := eventIDs[link.EventID]
		if !ok {
			return rollbackBackup(tx)
		}
		if _, err := tx.Exec(
			`INSERT OR IGNORE INTO bill_events(bill_id, event_id) VALUES (?, ?)`,
			billID, eventID,
		); err != nil {
			tx.Rollback()
			return Trip{}, err
		}
	}

	for _, transfer := range data.Transfers {
		fromID, ok := personIDs[transfer.FromPersonID]
		if !ok {
			return rollbackBackup(tx)
		}
		toID, ok := personIDs[transfer.ToPersonID]
		if !ok {
			return rollbackBackup(tx)
		}
		createdAt := transfer.CreatedAt
		if createdAt == 0 {
			createdAt = nowUnix()
		}
		if _, err := tx.Exec(
			`INSERT INTO transfers(trip_id, from_person_id, to_person_id, amount_cents, note, deleted_at, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			tripID, fromID, toID, transfer.AmountCents, transfer.Note, transfer.DeletedAt, createdAt,
		); err != nil {
			tx.Rollback()
			return Trip{}, err
		}
	}

	if err := s.auditTx(tx, tripID, "create", "trip", tripID, nil, trip); err != nil {
		tx.Rollback()
		return Trip{}, err
	}
	if err := tx.Commit(); err != nil {
		return Trip{}, err
	}
	return trip, nil
}

func rollbackBackup(tx *sql.Tx) (Trip, error) {
	tx.Rollback()
	return Trip{}, errors.New("error.invalid_backup")
}
