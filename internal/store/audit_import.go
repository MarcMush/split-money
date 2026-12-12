package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// billAuditSnapshot records a bill together with the events it was split over.
// Older audit rows carried only the Bill fields, which still decode.
type billAuditSnapshot struct {
	Bill
	EventIDs []int64 `json:"event_ids"`
}

type participationSeed struct {
	FamilyID    int64
	PersonID    int64
	WeightMicro int64
	DeletedAt   int64
}

type attendanceKey struct {
	FamilyID int64
	PersonID int64
	Date     string
}

type familyAttendancePayload struct {
	Date           string  `json:"date"`
	TogetherCount  int64   `json:"together_count"`
	TogetherWeight int64   `json:"together_weight,omitempty"`
	PersonIDs      []int64 `json:"person_ids"`
}

type eventParticipationPayload struct {
	FamilyID       int64   `json:"family_id"`
	TogetherWeight int64   `json:"together_weight"`
	PersonIDs      []int64 `json:"person_ids"`
}

type billRecalculatePayload struct {
	AmountCents int64 `json:"amount_cents"`
}

func invalidAudit() error {
	return errors.New("error.invalid_audit")
}

func decodeAuditJSON(value string, target any) error {
	if strings.TrimSpace(value) == "" {
		return invalidAudit()
	}
	if err := json.Unmarshal([]byte(value), target); err != nil {
		return invalidAudit()
	}
	return nil
}

// ImportAudit rebuilds a trip by replaying exported audit rows in file order.
// A row for every create, update, delete, restore and participation change is
// folded into the final state, so trimming or editing the CSV restores the
// state described by the remaining rows. The rebuilt trip gets fresh tokens
// and never touches the trip the log came from.
func (s *Store) ImportAudit(records []AuditRecord) (Trip, error) {
	if len(records) == 0 {
		return Trip{}, invalidAudit()
	}

	var trip Trip
	haveTrip := false
	families := make(map[int64]Family)
	people := make(map[int64]Person)
	events := make(map[int64]Event)
	bills := make(map[int64]billAuditSnapshot)
	transfers := make(map[int64]Transfer)
	participations := make(map[int64][]participationSeed)
	attendance := make(map[attendanceKey]AttendanceDefault)

	for _, record := range records {
		action := strings.ToLower(strings.TrimSpace(record.Action))
		entityType := strings.ToLower(strings.TrimSpace(record.EntityType))
		entityID := record.EntityID

		switch entityType {
		case "version":
			// Version rows record app changes. They carry no trip data.
			continue
		case "trip":
			if action != "create" && action != "update" {
				return Trip{}, invalidAudit()
			}
			var snapshot Trip
			if err := decodeAuditJSON(record.AfterJSON, &snapshot); err != nil {
				return Trip{}, err
			}
			trip = snapshot
			haveTrip = true
		case "family":
			if entityID <= 0 {
				return Trip{}, invalidAudit()
			}
			switch action {
			case "create", "update":
				var snapshot Family
				if err := decodeAuditJSON(record.AfterJSON, &snapshot); err != nil {
					return Trip{}, err
				}
				snapshot.ID = entityID
				families[entityID] = snapshot
			case "delete", "restore":
				snapshot, ok := families[entityID]
				if !ok {
					return Trip{}, invalidAudit()
				}
				if action == "delete" {
					snapshot.DeletedAt = 1
				} else {
					snapshot.DeletedAt = 0
				}
				families[entityID] = snapshot
			default:
				return Trip{}, invalidAudit()
			}
		case "person":
			if entityID <= 0 {
				return Trip{}, invalidAudit()
			}
			switch action {
			case "create", "update":
				var snapshot Person
				if err := decodeAuditJSON(record.AfterJSON, &snapshot); err != nil {
					return Trip{}, err
				}
				snapshot.ID = entityID
				people[entityID] = snapshot
			case "delete", "restore":
				snapshot, ok := people[entityID]
				if !ok {
					return Trip{}, invalidAudit()
				}
				if action == "delete" {
					snapshot.DeletedAt = 1
				} else {
					snapshot.DeletedAt = 0
				}
				people[entityID] = snapshot
			default:
				return Trip{}, invalidAudit()
			}
		case "event":
			if entityID <= 0 {
				return Trip{}, invalidAudit()
			}
			switch action {
			case "create", "update":
				var snapshot Event
				if err := decodeAuditJSON(record.AfterJSON, &snapshot); err != nil {
					return Trip{}, err
				}
				snapshot.ID = entityID
				events[entityID] = snapshot
			case "delete", "restore":
				snapshot, ok := events[entityID]
				if !ok {
					return Trip{}, invalidAudit()
				}
				if action == "delete" {
					snapshot.DeletedAt = 1
				} else {
					snapshot.DeletedAt = 0
				}
				events[entityID] = snapshot
			default:
				return Trip{}, invalidAudit()
			}
		case "bill":
			if entityID <= 0 {
				return Trip{}, invalidAudit()
			}
			switch action {
			case "create", "update":
				var snapshot billAuditSnapshot
				if err := decodeAuditJSON(record.AfterJSON, &snapshot); err != nil {
					return Trip{}, err
				}
				snapshot.ID = entityID
				bills[entityID] = snapshot
			case "recalculate":
				var payload billRecalculatePayload
				if err := decodeAuditJSON(record.AfterJSON, &payload); err != nil {
					return Trip{}, err
				}
				snapshot, ok := bills[entityID]
				if !ok {
					return Trip{}, invalidAudit()
				}
				snapshot.AmountCents = payload.AmountCents
				bills[entityID] = snapshot
			case "delete", "restore":
				snapshot, ok := bills[entityID]
				if !ok {
					return Trip{}, invalidAudit()
				}
				if action == "delete" {
					snapshot.DeletedAt = 1
				} else {
					snapshot.DeletedAt = 0
				}
				bills[entityID] = snapshot
			default:
				return Trip{}, invalidAudit()
			}
		case "transfer":
			if entityID <= 0 {
				return Trip{}, invalidAudit()
			}
			switch action {
			case "create", "update":
				var snapshot Transfer
				if err := decodeAuditJSON(record.AfterJSON, &snapshot); err != nil {
					return Trip{}, err
				}
				snapshot.ID = entityID
				transfers[entityID] = snapshot
			case "delete", "restore":
				snapshot, ok := transfers[entityID]
				if !ok {
					return Trip{}, invalidAudit()
				}
				if action == "delete" {
					snapshot.DeletedAt = 1
				} else {
					snapshot.DeletedAt = 0
				}
				transfers[entityID] = snapshot
			default:
				return Trip{}, invalidAudit()
			}
		case "participation":
			if action != "create" && action != "update" {
				return Trip{}, invalidAudit()
			}
			var snapshot []Participation
			if err := decodeAuditJSON(record.AfterJSON, &snapshot); err != nil {
				return Trip{}, err
			}
			seeds := make([]participationSeed, 0, len(snapshot))
			for _, value := range snapshot {
				seeds = append(seeds, participationSeed{
					FamilyID:    value.FamilyID,
					PersonID:    value.PersonID,
					WeightMicro: value.WeightMicro,
					DeletedAt:   value.DeletedAt,
				})
			}
			participations[entityID] = seeds
		case "event_participation":
			if action != "update" {
				return Trip{}, invalidAudit()
			}
			var payload eventParticipationPayload
			if err := decodeAuditJSON(record.AfterJSON, &payload); err != nil {
				return Trip{}, err
			}
			if payload.FamilyID <= 0 {
				return Trip{}, invalidAudit()
			}
			seeds := withoutFamily(participations[entityID], payload.FamilyID)
			if payload.TogetherWeight > 0 {
				seeds = append(seeds, participationSeed{
					FamilyID: payload.FamilyID, WeightMicro: payload.TogetherWeight,
				})
			}
			for _, personID := range payload.PersonIDs {
				seeds = append(seeds, participationSeed{
					FamilyID: payload.FamilyID, PersonID: personID, WeightMicro: 1000000,
				})
			}
			participations[entityID] = seeds
		case "family_attendance":
			if action != "update" {
				return Trip{}, invalidAudit()
			}
			var payload familyAttendancePayload
			if err := decodeAuditJSON(record.AfterJSON, &payload); err != nil {
				return Trip{}, err
			}
			if entityID <= 0 || payload.Date == "" {
				return Trip{}, invalidAudit()
			}
			for key := range attendance {
				if key.FamilyID == entityID && key.Date == payload.Date {
					delete(attendance, key)
				}
			}
			if payload.TogetherCount > 0 {
				weight := payload.TogetherCount * 1000000
				if payload.TogetherWeight > 0 {
					weight = payload.TogetherWeight
				}
				attendance[attendanceKey{FamilyID: entityID, Date: payload.Date}] = AttendanceDefault{
					FamilyID: entityID, Date: payload.Date, Selected: true,
					WeightMicro: weight,
				}
			}
			for _, personID := range payload.PersonIDs {
				attendance[attendanceKey{FamilyID: entityID, PersonID: personID, Date: payload.Date}] = AttendanceDefault{
					FamilyID: entityID, PersonID: personID, Date: payload.Date, Selected: true,
				}
			}
		default:
			return Trip{}, invalidAudit()
		}
	}

	if !haveTrip {
		return Trip{}, invalidAudit()
	}
	trip.Name = strings.TrimSpace(trip.Name)
	trip.Currency = strings.ToUpper(strings.TrimSpace(trip.Currency))
	if trip.Name == "" || trip.Currency == "" {
		return Trip{}, invalidAudit()
	}
	if err := validDateRange(trip.StartDate, trip.EndDate); err != nil {
		return Trip{}, invalidAudit()
	}

	if err := validateAuditState(families, people, events, bills, transfers, participations, attendance); err != nil {
		return Trip{}, err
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
		token, readToken, trip.Name, trip.StartDate, trip.EndDate, trip.Currency, nowUnix(),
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
	imported := Trip{
		ID: tripID, Token: token, ReadToken: readToken, Name: trip.Name,
		StartDate: trip.StartDate, EndDate: trip.EndDate, Currency: trip.Currency,
	}

	familyIDs := make(map[int64]int64, len(families))
	for oldID, family := range families {
		inserted, err := tx.Exec(
			`INSERT INTO families(trip_id, name, payment_mode, member_count, arrival_date, departure_date, deleted_at, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			tripID, family.Name, family.PaymentMode, family.MemberCount,
			family.ArrivalDate, family.DepartureDate, family.DeletedAt, nowUnix(),
		)
		if err != nil {
			tx.Rollback()
			return Trip{}, err
		}
		familyIDs[oldID], err = inserted.LastInsertId()
		if err != nil {
			tx.Rollback()
			return Trip{}, err
		}
	}

	personIDs := make(map[int64]int64, len(people))
	for oldID, person := range people {
		familyID, ok := familyIDs[person.FamilyID]
		if !ok {
			tx.Rollback()
			return Trip{}, invalidAudit()
		}
		inserted, err := tx.Exec(
			`INSERT INTO people(trip_id, family_id, name, is_household_payer, default_weight_micro,
			                    arrival_date, departure_date, deleted_at, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			tripID, familyID, person.Name, boolToInt(person.IsHouseholdPayer), person.DefaultWeightMicro,
			person.ArrivalDate, person.DepartureDate, person.DeletedAt, nowUnix(),
		)
		if err != nil {
			tx.Rollback()
			return Trip{}, err
		}
		personIDs[oldID], err = inserted.LastInsertId()
		if err != nil {
			tx.Rollback()
			return Trip{}, err
		}
	}

	for _, family := range families {
		if family.DefaultPayerID == 0 {
			continue
		}
		payerID, ok := personIDs[family.DefaultPayerID]
		if !ok {
			tx.Rollback()
			return Trip{}, invalidAudit()
		}
		if _, err := tx.Exec(
			`UPDATE families SET default_payer_id = ? WHERE id = ?`,
			payerID, familyIDs[family.ID],
		); err != nil {
			tx.Rollback()
			return Trip{}, err
		}
	}

	eventIDs := make(map[int64]int64, len(events))
	for oldID, event := range events {
		inserted, err := tx.Exec(
			`INSERT INTO events(trip_id, name, event_date, event_type, series_id, deleted_at, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			tripID, event.Name, event.Date, event.Type, event.SeriesID, event.DeletedAt, nowUnix(),
		)
		if err != nil {
			tx.Rollback()
			return Trip{}, err
		}
		eventIDs[oldID], err = inserted.LastInsertId()
		if err != nil {
			tx.Rollback()
			return Trip{}, err
		}
	}

	billIDs := make(map[int64]int64, len(bills))
	for oldID, bill := range bills {
		payerID, ok := personIDs[bill.PayerPersonID]
		if !ok {
			tx.Rollback()
			return Trip{}, invalidAudit()
		}
		inserted, err := tx.Exec(
			`INSERT INTO bills(trip_id, description, bill_date, payer_person_id,
			                   amount_mode, unit_amount_cents, amount_cents, note, deleted_at, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			tripID, bill.Description, bill.BillDate, payerID, bill.AmountMode,
			bill.UnitAmountCents, bill.AmountCents, bill.Note, bill.DeletedAt, nowUnix(),
		)
		if err != nil {
			tx.Rollback()
			return Trip{}, err
		}
		billIDs[oldID], err = inserted.LastInsertId()
		if err != nil {
			tx.Rollback()
			return Trip{}, err
		}
	}
	for _, bill := range bills {
		for _, oldEventID := range bill.EventIDs {
			eventID, ok := eventIDs[oldEventID]
			if !ok {
				tx.Rollback()
				return Trip{}, invalidAudit()
			}
			if _, err := tx.Exec(
				`INSERT OR IGNORE INTO bill_events(bill_id, event_id) VALUES (?, ?)`,
				billIDs[bill.ID], eventID,
			); err != nil {
				tx.Rollback()
				return Trip{}, err
			}
		}
	}

	for _, transfer := range transfers {
		fromID, ok := personIDs[transfer.FromPersonID]
		if !ok {
			tx.Rollback()
			return Trip{}, invalidAudit()
		}
		toID, ok := personIDs[transfer.ToPersonID]
		if !ok {
			tx.Rollback()
			return Trip{}, invalidAudit()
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

	for oldEventID, seeds := range participations {
		eventID, ok := eventIDs[oldEventID]
		if !ok {
			tx.Rollback()
			return Trip{}, invalidAudit()
		}
		for _, seed := range seeds {
			familyID, ok := familyIDs[seed.FamilyID]
			if !ok {
				tx.Rollback()
				return Trip{}, invalidAudit()
			}
			var personID any
			if seed.PersonID != 0 {
				mapped, ok := personIDs[seed.PersonID]
				if !ok {
					tx.Rollback()
					return Trip{}, invalidAudit()
				}
				personID = mapped
			}
			if _, err := tx.Exec(
				`INSERT INTO participations(trip_id, event_id, family_id, person_id, weight_micro, deleted_at, created_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?)`,
				tripID, eventID, familyID, personID, seed.WeightMicro, seed.DeletedAt, nowUnix(),
			); err != nil {
				tx.Rollback()
				return Trip{}, err
			}
		}
	}

	for key, value := range attendance {
		familyID, ok := familyIDs[key.FamilyID]
		if !ok {
			tx.Rollback()
			return Trip{}, invalidAudit()
		}
		var personID int64
		if key.PersonID != 0 {
			mapped, ok := personIDs[key.PersonID]
			if !ok {
				tx.Rollback()
				return Trip{}, invalidAudit()
			}
			personID = mapped
		}
		weight := value.WeightMicro
		if weight <= 0 && personID != 0 {
			person := people[key.PersonID]
			weight = person.DefaultWeightMicro
		}
		if weight <= 0 && personID == 0 {
			weight = families[key.FamilyID].MemberCount * 1000000
		}
		if _, err := tx.Exec(
			`INSERT OR REPLACE INTO attendance_defaults(trip_id, family_id, person_id, event_date, selected, weight_micro)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			tripID, familyID, personID, key.Date, boolToInt(value.Selected), weight,
		); err != nil {
			tx.Rollback()
			return Trip{}, err
		}
	}

	if err := s.auditTx(tx, tripID, "create", "trip", tripID, nil, imported); err != nil {
		tx.Rollback()
		return Trip{}, err
	}
	if err := tx.Commit(); err != nil {
		return Trip{}, err
	}
	return imported, nil
}

func validateAuditState(
	families map[int64]Family,
	people map[int64]Person,
	events map[int64]Event,
	bills map[int64]billAuditSnapshot,
	transfers map[int64]Transfer,
	participations map[int64][]participationSeed,
	attendance map[attendanceKey]AttendanceDefault,
) error {
	for id, family := range families {
		family.Name = strings.TrimSpace(family.Name)
		family.PaymentMode = strings.TrimSpace(family.PaymentMode)
		if family.Name == "" || (family.PaymentMode != "together" && family.PaymentMode != "separate") {
			return invalidAudit()
		}
		if family.PaymentMode == "together" && (family.MemberCount < 1 || family.MemberCount > 1000) {
			return invalidAudit()
		}
		if family.PaymentMode == "separate" {
			family.MemberCount = 0
			family.DefaultPayerID = 0
		}
		families[id] = family
	}
	for id, person := range people {
		person.Name = strings.TrimSpace(person.Name)
		if person.Name == "" {
			return invalidAudit()
		}
		if _, ok := families[person.FamilyID]; !ok {
			return invalidAudit()
		}
		if person.DefaultWeightMicro <= 0 {
			person.DefaultWeightMicro = 1000000
		}
		people[id] = person
	}
	for _, family := range families {
		if family.DefaultPayerID == 0 {
			continue
		}
		person, ok := people[family.DefaultPayerID]
		if !ok || person.FamilyID != family.ID {
			return invalidAudit()
		}
	}
	for id, event := range events {
		event.Name = strings.TrimSpace(event.Name)
		event.Type = strings.TrimSpace(event.Type)
		if event.Name == "" || (event.Type != "meal" && event.Type != "activity") {
			return invalidAudit()
		}
		events[id] = event
	}
	for _, bill := range bills {
		bill.Description = strings.TrimSpace(bill.Description)
		if bill.Description == "" || (bill.AmountMode != "total" && bill.AmountMode != "per_part") || bill.AmountCents < 0 {
			return invalidAudit()
		}
		if _, ok := people[bill.PayerPersonID]; !ok {
			return invalidAudit()
		}
		for _, eventID := range bill.EventIDs {
			if _, ok := events[eventID]; !ok {
				return invalidAudit()
			}
		}
	}
	for _, transfer := range transfers {
		if transfer.AmountCents < 0 {
			return invalidAudit()
		}
		if _, ok := people[transfer.FromPersonID]; !ok {
			return invalidAudit()
		}
		if _, ok := people[transfer.ToPersonID]; !ok {
			return invalidAudit()
		}
	}
	for eventID, seeds := range participations {
		if _, ok := events[eventID]; !ok {
			return invalidAudit()
		}
		for _, seed := range seeds {
			if seed.WeightMicro <= 0 {
				return invalidAudit()
			}
			if _, ok := families[seed.FamilyID]; !ok {
				return invalidAudit()
			}
			if seed.PersonID != 0 {
				person, ok := people[seed.PersonID]
				if !ok || person.FamilyID != seed.FamilyID {
					return invalidAudit()
				}
			}
		}
	}
	for key := range attendance {
		if key.Date == "" {
			return invalidAudit()
		}
		if _, ok := families[key.FamilyID]; !ok {
			return invalidAudit()
		}
		if key.PersonID != 0 {
			person, ok := people[key.PersonID]
			if !ok || person.FamilyID != key.FamilyID {
				return invalidAudit()
			}
		}
	}
	return nil
}

func withoutFamily(seeds []participationSeed, familyID int64) []participationSeed {
	filtered := make([]participationSeed, 0, len(seeds))
	for _, seed := range seeds {
		if seed.FamilyID != familyID {
			filtered = append(filtered, seed)
		}
	}
	return filtered
}

// auditEventParticipationsTx appends the current participations of one event
// to the audit log, so replaying the log can rebuild participation state after
// attendance or default-seeded changes.
func (s *Store) auditEventParticipationsTx(tx *sql.Tx, tripID, eventID int64) error {
	rows, err := tx.Query(
		`SELECT id, trip_id, event_id, family_id, COALESCE(person_id, 0), weight_micro, deleted_at
		 FROM participations
		 WHERE trip_id = ? AND event_id = ? AND deleted_at = 0
		 ORDER BY id`,
		tripID, eventID,
	)
	if err != nil {
		return err
	}
	participations := make([]Participation, 0)
	for rows.Next() {
		participation, err := scanParticipation(rows)
		if err != nil {
			rows.Close()
			return err
		}
		participations = append(participations, participation)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	return s.auditTx(tx, tripID, "update", "participation", eventID, nil, participations)
}
