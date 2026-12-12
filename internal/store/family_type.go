package store

import (
	"errors"
	"strings"
)

// SplitFamily turns a together family into a separate family. The first member
// takes over the household payer person, so bills keep their payer. Every
// event where the family took part uses the default weights of the new
// members, and the per-day family defaults are dropped.
func (s *Store) SplitFamily(tripID, familyID int64, members []FamilyMember) error {
	family, err := s.GetFamily(familyID)
	if err != nil {
		return err
	}
	if family.TripID != tripID {
		return errors.New("error.invalid_family")
	}
	if family.PaymentMode != "together" {
		return errors.New("error.family_type_same")
	}
	members = cleanFamilyMembers(members)
	if len(members) == 0 {
		return errors.New("error.family_members_required")
	}
	payer, err := s.GetPerson(tripID, family.DefaultPayerID)
	if err != nil {
		return errors.New("error.invalid_family")
	}
	eventIDs, err := s.familyEventIDs(tripID, familyID)
	if err != nil {
		return err
	}
	attendanceDates, err := s.familyAttendanceDates(tripID, familyID)
	if err != nil {
		return err
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	memberIDs := []int64{payer.ID}
	payerAfter := payer
	payerAfter.Name = members[0].Name
	payerAfter.IsHouseholdPayer = false
	payerAfter.DefaultWeightMicro = members[0].DefaultWeightMicro
	if _, err := tx.Exec(
		`UPDATE people SET name = ?, is_household_payer = 0, default_weight_micro = ?
		 WHERE id = ? AND trip_id = ?`,
		payerAfter.Name, payerAfter.DefaultWeightMicro, payer.ID, tripID,
	); err != nil {
		tx.Rollback()
		return err
	}
	if err := s.auditTx(tx, tripID, "update", "person", payer.ID, payer, payerAfter); err != nil {
		tx.Rollback()
		return err
	}
	for _, member := range members[1:] {
		person, err := s.insertFamilyMemberTx(tx, tripID, familyID, member)
		if err != nil {
			tx.Rollback()
			return err
		}
		memberIDs = append(memberIDs, person.ID)
	}

	familyAfter := family
	familyAfter.PaymentMode = "separate"
	familyAfter.DefaultPayerID = 0
	familyAfter.MemberCount = 0
	if _, err := tx.Exec(
		`UPDATE families SET payment_mode = 'separate', default_payer_id = NULL, member_count = 0
		 WHERE id = ? AND trip_id = ?`,
		familyID, tripID,
	); err != nil {
		tx.Rollback()
		return err
	}
	if err := s.auditTx(tx, tripID, "update", "family", familyID, family, familyAfter); err != nil {
		tx.Rollback()
		return err
	}

	for _, eventID := range eventIDs {
		if _, err := tx.Exec(
			`DELETE FROM participations WHERE trip_id = ? AND event_id = ? AND family_id = ?`,
			tripID, eventID, familyID,
		); err != nil {
			tx.Rollback()
			return err
		}
		for index, memberID := range memberIDs {
			if _, err := tx.Exec(
				`INSERT INTO participations(trip_id, event_id, family_id, person_id, weight_micro, created_at)
				 VALUES (?, ?, ?, ?, ?, ?)`,
				tripID, eventID, familyID, memberID, members[index].DefaultWeightMicro, nowUnix(),
			); err != nil {
				tx.Rollback()
				return err
			}
		}
		if err := s.auditEventParticipationsTx(tx, tripID, eventID); err != nil {
			tx.Rollback()
			return err
		}
	}

	if _, err := tx.Exec(
		`DELETE FROM attendance_defaults WHERE trip_id = ? AND family_id = ?`,
		tripID, familyID,
	); err != nil {
		tx.Rollback()
		return err
	}
	for _, date := range attendanceDates {
		payload := familyAttendancePayload{Date: date, PersonIDs: []int64{}}
		if err := s.auditTx(tx, tripID, "update", "family_attendance", familyID, nil, payload); err != nil {
			tx.Rollback()
			return err
		}
	}

	if err := s.recalculatePerPartBillsTx(tx, tripID, eventIDs); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// JoinFamily turns a separate family into a together family. Each event keeps
// the sum of the member parts, bills paid by a member move to the new family
// payer, and the members are deleted.
func (s *Store) JoinFamily(tripID, familyID int64) error {
	family, err := s.GetFamily(familyID)
	if err != nil {
		return err
	}
	if family.TripID != tripID {
		return errors.New("error.invalid_family")
	}
	if family.PaymentMode != "separate" {
		return errors.New("error.family_type_same")
	}
	members, err := s.familyPeople(tripID, familyID)
	if err != nil {
		return err
	}
	eventIDs, err := s.familyEventIDs(tripID, familyID)
	if err != nil {
		return err
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	memberCount := int64(len(members))
	if memberCount == 0 {
		memberCount = 1
	}
	result, err := tx.Exec(
		`INSERT INTO people(trip_id, family_id, name, is_household_payer, default_weight_micro, created_at)
		 VALUES (?, ?, ?, 1, 1000000, ?)`,
		tripID, familyID, family.Name, nowUnix(),
	)
	if err != nil {
		tx.Rollback()
		return err
	}
	payerID, err := result.LastInsertId()
	if err != nil {
		tx.Rollback()
		return err
	}
	payer := Person{
		ID: payerID, TripID: tripID, FamilyID: familyID, Name: family.Name,
		IsHouseholdPayer: true, DefaultWeightMicro: 1000000,
	}
	if err := s.auditTx(tx, tripID, "create", "person", payerID, nil, payer); err != nil {
		tx.Rollback()
		return err
	}

	familyAfter := family
	familyAfter.PaymentMode = "together"
	familyAfter.DefaultPayerID = payerID
	familyAfter.MemberCount = memberCount
	if _, err := tx.Exec(
		`UPDATE families SET payment_mode = 'together', default_payer_id = ?, member_count = ?
		 WHERE id = ? AND trip_id = ?`,
		payerID, memberCount, familyID, tripID,
	); err != nil {
		tx.Rollback()
		return err
	}
	if err := s.auditTx(tx, tripID, "update", "family", familyID, family, familyAfter); err != nil {
		tx.Rollback()
		return err
	}

	for _, eventID := range eventIDs {
		var weight int64
		if err := tx.QueryRow(
			`SELECT COALESCE(SUM(weight_micro), 0) FROM participations
			 WHERE trip_id = ? AND event_id = ? AND family_id = ? AND deleted_at = 0`,
			tripID, eventID, familyID,
		).Scan(&weight); err != nil {
			tx.Rollback()
			return err
		}
		if _, err := tx.Exec(
			`DELETE FROM participations WHERE trip_id = ? AND event_id = ? AND family_id = ?`,
			tripID, eventID, familyID,
		); err != nil {
			tx.Rollback()
			return err
		}
		if weight > 0 {
			if _, err := tx.Exec(
				`INSERT INTO participations(trip_id, event_id, family_id, person_id, weight_micro, created_at)
				 VALUES (?, ?, ?, NULL, ?, ?)`,
				tripID, eventID, familyID, weight, nowUnix(),
			); err != nil {
				tx.Rollback()
				return err
			}
		}
		if err := s.auditEventParticipationsTx(tx, tripID, eventID); err != nil {
			tx.Rollback()
			return err
		}
	}

	type dateAttendance struct {
		date     string
		selected int
		weight   int64
	}
	days := make([]dateAttendance, 0)
	rows, err := tx.Query(
		`SELECT event_date, MAX(selected), COALESCE(SUM(CASE WHEN selected = 1 THEN weight_micro ELSE 0 END), 0)
		 FROM attendance_defaults
		 WHERE trip_id = ? AND family_id = ?
		 GROUP BY event_date
		 ORDER BY event_date`,
		tripID, familyID,
	)
	if err != nil {
		tx.Rollback()
		return err
	}
	for rows.Next() {
		var day dateAttendance
		if err := rows.Scan(&day.date, &day.selected, &day.weight); err != nil {
			rows.Close()
			tx.Rollback()
			return err
		}
		days = append(days, day)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		tx.Rollback()
		return err
	}
	if _, err := tx.Exec(
		`DELETE FROM attendance_defaults WHERE trip_id = ? AND family_id = ?`,
		tripID, familyID,
	); err != nil {
		tx.Rollback()
		return err
	}
	for _, day := range days {
		payload := familyAttendancePayload{Date: day.date, PersonIDs: []int64{}}
		if day.selected == 1 {
			weight := day.weight
			if weight <= 0 {
				weight = memberCount * 1000000
			}
			payload.TogetherCount = memberCount
			payload.TogetherWeight = weight
			if _, err := tx.Exec(
				`INSERT INTO attendance_defaults(trip_id, family_id, person_id, event_date, selected, weight_micro)
				 VALUES (?, ?, 0, ?, 1, ?)`,
				tripID, familyID, day.date, weight,
			); err != nil {
				tx.Rollback()
				return err
			}
		}
		if err := s.auditTx(tx, tripID, "update", "family_attendance", familyID, nil, payload); err != nil {
			tx.Rollback()
			return err
		}
	}

	rows, err = tx.Query(
		`SELECT id FROM bills
		 WHERE trip_id = ? AND deleted_at = 0
		   AND payer_person_id IN (
		     SELECT id FROM people
		     WHERE trip_id = ? AND family_id = ? AND deleted_at = 0 AND is_household_payer = 0
		   )`,
		tripID, tripID, familyID,
	)
	if err != nil {
		tx.Rollback()
		return err
	}
	billIDs := make([]int64, 0)
	for rows.Next() {
		var billID int64
		if err := rows.Scan(&billID); err != nil {
			rows.Close()
			tx.Rollback()
			return err
		}
		billIDs = append(billIDs, billID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		tx.Rollback()
		return err
	}
	for _, billID := range billIDs {
		billBefore, err := billSnapshotTx(tx, tripID, billID)
		if err != nil {
			tx.Rollback()
			return err
		}
		if _, err := tx.Exec(`UPDATE bills SET payer_person_id = ? WHERE id = ?`, payerID, billID); err != nil {
			tx.Rollback()
			return err
		}
		billAfter := billBefore
		billAfter.PayerPersonID = payerID
		if err := s.auditTx(tx, tripID, "update", "bill", billID, billBefore, billAfter); err != nil {
			tx.Rollback()
			return err
		}
	}

	for _, member := range members {
		if _, err := tx.Exec(
			`UPDATE people SET deleted_at = ? WHERE id = ? AND trip_id = ?`,
			nowUnix(), member.ID, tripID,
		); err != nil {
			tx.Rollback()
			return err
		}
		after := entityDeleteSnapshot{EntityType: "person", EntityID: member.ID, Deleted: true}
		if err := s.auditTx(tx, tripID, "delete", "person", member.ID, member, after); err != nil {
			tx.Rollback()
			return err
		}
	}

	if err := s.recalculatePerPartBillsTx(tx, tripID, eventIDs); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func cleanFamilyMembers(members []FamilyMember) []FamilyMember {
	cleaned := make([]FamilyMember, 0, len(members))
	for _, member := range members {
		name := strings.TrimSpace(member.Name)
		if name == "" {
			continue
		}
		weight := member.DefaultWeightMicro
		if weight <= 0 {
			weight = 1000000
		}
		cleaned = append(cleaned, FamilyMember{Name: name, DefaultWeightMicro: weight})
	}
	return cleaned
}

func (s *Store) familyPeople(tripID, familyID int64) ([]Person, error) {
	rows, err := s.DB.Query(
		`SELECT id, trip_id, family_id, name, is_household_payer, default_weight_micro,
		        arrival_date, departure_date, deleted_at
		 FROM people
		 WHERE trip_id = ? AND family_id = ? AND deleted_at = 0 AND is_household_payer = 0
		 ORDER BY id`,
		tripID, familyID,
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

func (s *Store) familyAttendanceDates(tripID, familyID int64) ([]string, error) {
	rows, err := s.DB.Query(
		`SELECT DISTINCT event_date FROM attendance_defaults
		 WHERE trip_id = ? AND family_id = ?
		 ORDER BY event_date`,
		tripID, familyID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	dates := make([]string, 0)
	for rows.Next() {
		var date string
		if err := rows.Scan(&date); err != nil {
			return nil, err
		}
		dates = append(dates, date)
	}
	return dates, rows.Err()
}

func (s *Store) familyEventIDs(tripID, familyID int64) ([]int64, error) {
	rows, err := s.DB.Query(
		`SELECT DISTINCT event_id FROM participations
		 WHERE trip_id = ? AND family_id = ? AND deleted_at = 0
		 ORDER BY event_id`,
		tripID, familyID,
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
