// Package backup reads and writes trip backups as a zip archive holding one
// CSV file per table.
package backup

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/MarcMush/split-money/internal/store"
)

// ErrInvalid marks an archive that cannot be restored.
var ErrInvalid = errors.New("error.invalid_backup")

// Format is the backup file format written by this app. Bump it when an older
// app cannot read a new backup without losing data.
const Format = 1

// Manifest records which app version and file format wrote a backup.
type Manifest struct {
	Format int    `json:"format"`
	App    string `json:"app"`
}

const (
	manifestFile           = "manifest.json"
	tripFile               = "trip.csv"
	familiesFile           = "families.csv"
	peopleFile             = "people.csv"
	eventsFile             = "events.csv"
	participationsFile     = "participations.csv"
	attendanceDefaultsFile = "attendance_defaults.csv"
	billsFile              = "bills.csv"
	billEventsFile         = "bill_events.csv"
	transfersFile          = "transfers.csv"

	maxFileSize = 8 << 20
)

// Write encodes a trip backup as a zip archive with one CSV file per table.
func Write(data store.BackupData, appVersion string) ([]byte, error) {
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)

	manifest, err := json.Marshal(Manifest{Format: Format, App: strings.TrimSpace(appVersion)})
	if err != nil {
		return nil, err
	}
	entry, err := archive.Create(manifestFile)
	if err != nil {
		return nil, err
	}
	if _, err := entry.Write(manifest); err != nil {
		return nil, err
	}

	if err := writeCSV(archive, tripFile,
		[]string{"name", "start_date", "end_date", "currency"},
		[][]string{{data.Trip.Name, data.Trip.StartDate, data.Trip.EndDate, data.Trip.Currency}},
	); err != nil {
		return nil, err
	}

	families := make([][]string, 0, len(data.Families))
	for _, family := range data.Families {
		families = append(families, []string{
			intString(family.ID), family.Name, family.PaymentMode, intString(family.DefaultPayerID),
			intString(family.MemberCount), family.ArrivalDate, family.DepartureDate, intString(family.DeletedAt),
		})
	}
	if err := writeCSV(archive, familiesFile,
		[]string{"id", "name", "payment_mode", "default_payer_id", "member_count", "arrival_date", "departure_date", "deleted_at"},
		families,
	); err != nil {
		return nil, err
	}

	people := make([][]string, 0, len(data.People))
	for _, person := range data.People {
		people = append(people, []string{
			intString(person.ID), intString(person.FamilyID), person.Name, boolString(person.IsHouseholdPayer),
			intString(person.DefaultWeightMicro), person.ArrivalDate, person.DepartureDate, intString(person.DeletedAt),
		})
	}
	if err := writeCSV(archive, peopleFile,
		[]string{"id", "family_id", "name", "is_household_payer", "default_weight_micro", "arrival_date", "departure_date", "deleted_at"},
		people,
	); err != nil {
		return nil, err
	}

	events := make([][]string, 0, len(data.Events))
	for _, event := range data.Events {
		events = append(events, []string{
			intString(event.ID), event.Name, event.Date, event.Type, event.SeriesID, intString(event.DeletedAt),
		})
	}
	if err := writeCSV(archive, eventsFile,
		[]string{"id", "name", "event_date", "event_type", "series_id", "deleted_at"},
		events,
	); err != nil {
		return nil, err
	}

	participations := make([][]string, 0, len(data.Participations))
	for _, participation := range data.Participations {
		participations = append(participations, []string{
			intString(participation.EventID), intString(participation.FamilyID), intString(participation.PersonID),
			intString(participation.WeightMicro), intString(participation.DeletedAt),
		})
	}
	if err := writeCSV(archive, participationsFile,
		[]string{"event_id", "family_id", "person_id", "weight_micro", "deleted_at"},
		participations,
	); err != nil {
		return nil, err
	}

	attendance := make([][]string, 0, len(data.AttendanceDefaults))
	for _, value := range data.AttendanceDefaults {
		attendance = append(attendance, []string{
			intString(value.FamilyID), intString(value.PersonID), value.Date,
			boolString(value.Selected), intString(value.WeightMicro),
		})
	}
	if err := writeCSV(archive, attendanceDefaultsFile,
		[]string{"family_id", "person_id", "event_date", "selected", "weight_micro"},
		attendance,
	); err != nil {
		return nil, err
	}

	bills := make([][]string, 0, len(data.Bills))
	for _, bill := range data.Bills {
		bills = append(bills, []string{
			intString(bill.ID), bill.Description, bill.BillDate, intString(bill.PayerPersonID),
			bill.AmountMode, intString(bill.UnitAmountCents), intString(bill.AmountCents),
			bill.Note, intString(bill.DeletedAt),
		})
	}
	if err := writeCSV(archive, billsFile,
		[]string{"id", "description", "bill_date", "payer_person_id", "amount_mode", "unit_amount_cents", "amount_cents", "note", "deleted_at"},
		bills,
	); err != nil {
		return nil, err
	}

	billEvents := make([][]string, 0, len(data.BillEvents))
	for _, link := range data.BillEvents {
		billEvents = append(billEvents, []string{intString(link.BillID), intString(link.EventID)})
	}
	if err := writeCSV(archive, billEventsFile,
		[]string{"bill_id", "event_id"},
		billEvents,
	); err != nil {
		return nil, err
	}

	transfers := make([][]string, 0, len(data.Transfers))
	for _, transfer := range data.Transfers {
		transfers = append(transfers, []string{
			intString(transfer.ID), intString(transfer.FromPersonID), intString(transfer.ToPersonID),
			intString(transfer.AmountCents), transfer.Note, intString(transfer.DeletedAt), intString(transfer.CreatedAt),
		})
	}
	if err := writeCSV(archive, transfersFile,
		[]string{"id", "from_person_id", "to_person_id", "amount_cents", "note", "deleted_at", "created_at"},
		transfers,
	); err != nil {
		return nil, err
	}

	if err := archive.Close(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func readZipFile(file *zip.File) ([]byte, error) {
	if file.UncompressedSize64 > maxFileSize {
		return nil, ErrInvalid
	}
	reader, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return io.ReadAll(io.LimitReader(reader, maxFileSize))
}

// Read decodes a backup archive and the manifest it carries. Files it does
// not know are ignored, a missing optional file means an empty table, and a
// backup without a manifest is treated as format 1.
func Read(content []byte) (store.BackupData, Manifest, error) {
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return store.BackupData{}, Manifest{}, ErrInvalid
	}
	var data store.BackupData
	manifest := Manifest{Format: Format}
	hasTrip := false
	for _, file := range archive.File {
		if file.Name == manifestFile {
			raw, err := readZipFile(file)
			if err != nil {
				return store.BackupData{}, Manifest{}, ErrInvalid
			}
			if err := json.Unmarshal(raw, &manifest); err != nil {
				return store.BackupData{}, Manifest{}, ErrInvalid
			}
			manifest.App = strings.TrimSpace(manifest.App)
			if manifest.Format <= 0 {
				manifest.Format = Format
			}
			continue
		}
		rows, err := readCSV(file)
		if err != nil {
			return store.BackupData{}, Manifest{}, ErrInvalid
		}
		switch file.Name {
		case tripFile:
			if len(rows) != 1 || len(rows[0]) < 4 {
				return store.BackupData{}, Manifest{}, ErrInvalid
			}
			data.Trip = store.Trip{
				Name:      rows[0][0],
				StartDate: rows[0][1],
				EndDate:   rows[0][2],
				Currency:  rows[0][3],
			}
			hasTrip = true
		case familiesFile:
			for _, row := range rows {
				family, err := parseFamily(row)
				if err != nil {
					return store.BackupData{}, Manifest{}, ErrInvalid
				}
				data.Families = append(data.Families, family)
			}
		case peopleFile:
			for _, row := range rows {
				person, err := parsePerson(row)
				if err != nil {
					return store.BackupData{}, Manifest{}, ErrInvalid
				}
				data.People = append(data.People, person)
			}
		case eventsFile:
			for _, row := range rows {
				event, err := parseEvent(row)
				if err != nil {
					return store.BackupData{}, Manifest{}, ErrInvalid
				}
				data.Events = append(data.Events, event)
			}
		case participationsFile:
			for _, row := range rows {
				participation, err := parseParticipation(row)
				if err != nil {
					return store.BackupData{}, Manifest{}, ErrInvalid
				}
				data.Participations = append(data.Participations, participation)
			}
		case attendanceDefaultsFile:
			for _, row := range rows {
				value, err := parseAttendance(row)
				if err != nil {
					return store.BackupData{}, Manifest{}, ErrInvalid
				}
				data.AttendanceDefaults = append(data.AttendanceDefaults, value)
			}
		case billsFile:
			for _, row := range rows {
				bill, err := parseBill(row)
				if err != nil {
					return store.BackupData{}, Manifest{}, ErrInvalid
				}
				data.Bills = append(data.Bills, bill)
			}
		case billEventsFile:
			for _, row := range rows {
				if len(row) < 2 {
					return store.BackupData{}, Manifest{}, ErrInvalid
				}
				billID, err := parseInt(row[0])
				if err != nil {
					return store.BackupData{}, Manifest{}, ErrInvalid
				}
				eventID, err := parseInt(row[1])
				if err != nil {
					return store.BackupData{}, Manifest{}, ErrInvalid
				}
				data.BillEvents = append(data.BillEvents, store.BillEvent{BillID: billID, EventID: eventID})
			}
		case transfersFile:
			for _, row := range rows {
				transfer, err := parseTransfer(row)
				if err != nil {
					return store.BackupData{}, Manifest{}, ErrInvalid
				}
				data.Transfers = append(data.Transfers, transfer)
			}
		}
	}
	if !hasTrip {
		return store.BackupData{}, Manifest{}, ErrInvalid
	}
	return data, manifest, nil
}

func writeCSV(archive *zip.Writer, name string, header []string, rows [][]string) error {
	file, err := archive.Create(name)
	if err != nil {
		return err
	}
	writer := csv.NewWriter(file)
	if err := writer.Write(header); err != nil {
		return err
	}
	return writer.WriteAll(rows)
}

func readCSV(file *zip.File) ([][]string, error) {
	if file.UncompressedSize64 > maxFileSize {
		return nil, ErrInvalid
	}
	reader, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	rows, err := csv.NewReader(io.LimitReader(reader, maxFileSize)).ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return rows[1:], nil
}

func parseInt(value string) (int64, error) {
	return strconv.ParseInt(strings.TrimSpace(value), 10, 64)
}

func intString(value int64) string {
	return strconv.FormatInt(value, 10)
}

func boolString(value bool) string {
	if value {
		return "1"
	}
	return "0"
}

func parseBool(value string) (bool, error) {
	switch strings.TrimSpace(value) {
	case "1", "true":
		return true, nil
	case "0", "false", "":
		return false, nil
	default:
		return false, ErrInvalid
	}
}

func parseFamily(row []string) (store.Family, error) {
	if len(row) < 8 {
		return store.Family{}, ErrInvalid
	}
	id, err := parseInt(row[0])
	if err != nil {
		return store.Family{}, err
	}
	payerID, err := parseInt(row[3])
	if err != nil {
		return store.Family{}, err
	}
	memberCount, err := parseInt(row[4])
	if err != nil {
		return store.Family{}, err
	}
	deletedAt, err := parseInt(row[7])
	if err != nil {
		return store.Family{}, err
	}
	return store.Family{
		ID: id, Name: row[1], PaymentMode: row[2], DefaultPayerID: payerID,
		MemberCount: memberCount, ArrivalDate: row[5], DepartureDate: row[6], DeletedAt: deletedAt,
	}, nil
}

func parsePerson(row []string) (store.Person, error) {
	if len(row) < 8 {
		return store.Person{}, ErrInvalid
	}
	id, err := parseInt(row[0])
	if err != nil {
		return store.Person{}, err
	}
	familyID, err := parseInt(row[1])
	if err != nil {
		return store.Person{}, err
	}
	householdPayer, err := parseBool(row[3])
	if err != nil {
		return store.Person{}, err
	}
	weight, err := parseInt(row[4])
	if err != nil {
		return store.Person{}, err
	}
	deletedAt, err := parseInt(row[7])
	if err != nil {
		return store.Person{}, err
	}
	return store.Person{
		ID: id, FamilyID: familyID, Name: row[2], IsHouseholdPayer: householdPayer,
		DefaultWeightMicro: weight, ArrivalDate: row[5], DepartureDate: row[6], DeletedAt: deletedAt,
	}, nil
}

func parseEvent(row []string) (store.Event, error) {
	if len(row) < 6 {
		return store.Event{}, ErrInvalid
	}
	id, err := parseInt(row[0])
	if err != nil {
		return store.Event{}, err
	}
	deletedAt, err := parseInt(row[5])
	if err != nil {
		return store.Event{}, err
	}
	return store.Event{
		ID: id, Name: row[1], Date: row[2], Type: row[3], SeriesID: row[4], DeletedAt: deletedAt,
	}, nil
}

func parseParticipation(row []string) (store.Participation, error) {
	if len(row) < 5 {
		return store.Participation{}, ErrInvalid
	}
	eventID, err := parseInt(row[0])
	if err != nil {
		return store.Participation{}, err
	}
	familyID, err := parseInt(row[1])
	if err != nil {
		return store.Participation{}, err
	}
	personID, err := parseInt(row[2])
	if err != nil {
		return store.Participation{}, err
	}
	weight, err := parseInt(row[3])
	if err != nil {
		return store.Participation{}, err
	}
	deletedAt, err := parseInt(row[4])
	if err != nil {
		return store.Participation{}, err
	}
	return store.Participation{
		EventID: eventID, FamilyID: familyID, PersonID: personID,
		WeightMicro: weight, DeletedAt: deletedAt,
	}, nil
}

func parseAttendance(row []string) (store.AttendanceDefault, error) {
	if len(row) < 5 {
		return store.AttendanceDefault{}, ErrInvalid
	}
	familyID, err := parseInt(row[0])
	if err != nil {
		return store.AttendanceDefault{}, err
	}
	personID, err := parseInt(row[1])
	if err != nil {
		return store.AttendanceDefault{}, err
	}
	selected, err := parseBool(row[3])
	if err != nil {
		return store.AttendanceDefault{}, err
	}
	weight, err := parseInt(row[4])
	if err != nil {
		return store.AttendanceDefault{}, err
	}
	return store.AttendanceDefault{
		FamilyID: familyID, PersonID: personID, Date: row[2],
		Selected: selected, WeightMicro: weight,
	}, nil
}

func parseBill(row []string) (store.Bill, error) {
	if len(row) < 9 {
		return store.Bill{}, ErrInvalid
	}
	id, err := parseInt(row[0])
	if err != nil {
		return store.Bill{}, err
	}
	payerID, err := parseInt(row[3])
	if err != nil {
		return store.Bill{}, err
	}
	unitAmount, err := parseInt(row[5])
	if err != nil {
		return store.Bill{}, err
	}
	amount, err := parseInt(row[6])
	if err != nil {
		return store.Bill{}, err
	}
	deletedAt, err := parseInt(row[8])
	if err != nil {
		return store.Bill{}, err
	}
	return store.Bill{
		ID: id, Description: row[1], BillDate: row[2], PayerPersonID: payerID,
		AmountMode: row[4], UnitAmountCents: unitAmount, AmountCents: amount,
		Note: row[7], DeletedAt: deletedAt,
	}, nil
}

func parseTransfer(row []string) (store.Transfer, error) {
	if len(row) < 7 {
		return store.Transfer{}, ErrInvalid
	}
	id, err := parseInt(row[0])
	if err != nil {
		return store.Transfer{}, err
	}
	fromID, err := parseInt(row[1])
	if err != nil {
		return store.Transfer{}, err
	}
	toID, err := parseInt(row[2])
	if err != nil {
		return store.Transfer{}, err
	}
	amount, err := parseInt(row[3])
	if err != nil {
		return store.Transfer{}, err
	}
	deletedAt, err := parseInt(row[5])
	if err != nil {
		return store.Transfer{}, err
	}
	createdAt, err := parseInt(row[6])
	if err != nil {
		return store.Transfer{}, err
	}
	return store.Transfer{
		ID: id, FromPersonID: fromID, ToPersonID: toID, AmountCents: amount,
		Note: row[4], DeletedAt: deletedAt, CreatedAt: createdAt,
	}, nil
}
