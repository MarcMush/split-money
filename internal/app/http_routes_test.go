package app

import (
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/MarcMush/split-money/internal/store"
)

// fixture is one seeded trip: a separate family with two people, one event
// with one participant, one bill and one transfer.
type fixture struct {
	trip     store.Trip
	family   store.Family
	people   []store.Person
	event    store.Event
	bill     store.Bill
	transfer store.Transfer
}

func (f fixture) path(suffix string) string {
	return "/en/t/" + f.trip.Token + suffix
}

func (f fixture) person() store.Person {
	return f.people[0]
}

func seedFixture(t *testing.T, database *store.Store, prefix string) fixture {
	t.Helper()

	trip, err := database.CreateTrip(prefix+" trip", "2026-07-10", "2026-07-12", "EUR")
	if err != nil {
		t.Fatalf("create trip: %v", err)
	}
	family, err := database.CreateFamily(trip.ID, prefix+" family", "separate", 0)
	if err != nil {
		t.Fatalf("create family: %v", err)
	}
	person, err := database.CreatePerson(trip.ID, family.ID, prefix+" Alice")
	if err != nil {
		t.Fatalf("create person: %v", err)
	}
	partner, err := database.CreatePerson(trip.ID, family.ID, prefix+" Bob")
	if err != nil {
		t.Fatalf("create partner: %v", err)
	}
	event, err := database.CreateEvent(trip.ID, prefix+" dinner", "2026-07-10", "meal")
	if err != nil {
		t.Fatalf("create event: %v", err)
	}
	if err := database.SetFamilyEventAttendance(trip.ID, family.ID, event.ID, 0, []int64{person.ID}); err != nil {
		t.Fatalf("set attendance: %v", err)
	}
	bill, err := database.CreateBill(
		trip.ID, prefix+" bill", "2026-07-10", person.ID, 1000, "total", 0, "", []int64{event.ID},
	)
	if err != nil {
		t.Fatalf("create bill: %v", err)
	}
	transfer, err := database.CreateTransfer(trip.ID, partner.ID, person.ID, 250, "")
	if err != nil {
		t.Fatalf("create transfer: %v", err)
	}

	return fixture{
		trip:     trip,
		family:   family,
		people:   []store.Person{person, partner},
		event:    event,
		bill:     bill,
		transfer: transfer,
	}
}

// assertFixtureUntouched fails when any part of the seeded trip changed.
func assertFixtureUntouched(t *testing.T, database *store.Store, f fixture) {
	t.Helper()

	trip, err := database.GetTripByToken(f.trip.Token)
	if err != nil {
		t.Fatalf("trip: %v", err)
	}
	if trip.Name != f.trip.Name {
		t.Fatalf("trip renamed to %q", trip.Name)
	}

	family, err := database.GetFamily(f.family.ID)
	if err != nil {
		t.Fatalf("family: %v", err)
	}
	if family.Name != f.family.Name {
		t.Fatalf("family renamed to %q", family.Name)
	}
	if family.DeletedAt != 0 {
		t.Fatal("family was deleted")
	}

	for _, person := range f.people {
		current, err := database.GetPerson(f.trip.ID, person.ID)
		if err != nil {
			t.Fatalf("person %d: %v", person.ID, err)
		}
		if current.Name != person.Name {
			t.Fatalf("person %d renamed to %q", person.ID, current.Name)
		}
		if current.DeletedAt != 0 {
			t.Fatalf("person %d was deleted", person.ID)
		}
	}

	event, err := database.GetEvent(f.trip.ID, f.event.ID)
	if err != nil {
		t.Fatalf("event: %v", err)
	}
	if event.Name != f.event.Name || event.DeletedAt != 0 {
		t.Fatalf("event changed: %#v", event)
	}
	participations, err := database.ListParticipations(f.trip.ID, f.event.ID)
	if err != nil {
		t.Fatalf("participations: %v", err)
	}
	if len(participations) != 1 || participations[0].PersonID != f.person().ID {
		t.Fatalf("participations changed: %#v", participations)
	}

	bill, err := database.GetBill(f.trip.ID, f.bill.ID)
	if err != nil {
		t.Fatalf("bill: %v", err)
	}
	if bill.AmountCents != f.bill.AmountCents || bill.DeletedAt != 0 {
		t.Fatalf("bill changed: %#v", bill)
	}

	transfers, err := database.ListTransfers(f.trip.ID)
	if err != nil {
		t.Fatalf("transfers: %v", err)
	}
	foundTransfer := false
	for _, transfer := range transfers {
		if transfer.ID == f.transfer.ID {
			foundTransfer = true
		}
	}
	if !foundTransfer {
		t.Fatal("transfer was deleted")
	}

	people, err := database.ListNamedPeople(f.trip.ID)
	if err != nil {
		t.Fatalf("people: %v", err)
	}
	if len(people) != len(f.people) {
		t.Fatalf("people count = %d, want %d", len(people), len(f.people))
	}
	families, err := database.ListFamilies(f.trip.ID)
	if err != nil {
		t.Fatalf("families: %v", err)
	}
	if len(families) != 1 {
		t.Fatalf("family count = %d, want 1", len(families))
	}
	bills, err := database.ListBills(f.trip.ID)
	if err != nil {
		t.Fatalf("bills: %v", err)
	}
	if len(bills) != 1 {
		t.Fatalf("bill count = %d, want 1", len(bills))
	}
}

type mutationRoute struct {
	name string
	// path and form target trip A.
	path func(fixture) string
	form func(fixture) url.Values
	// foreign targets trip A but carries an id from trip B. It is nil for
	// routes that take no trip-scoped id.
	foreign func(a, b fixture) (string, url.Values)
}

func id(name string, value int64) url.Values {
	return url.Values{name: {strconv.FormatInt(value, 10)}}
}

func merge(values ...url.Values) url.Values {
	merged := url.Values{}
	for _, value := range values {
		for key, items := range value {
			merged[key] = items
		}
	}
	return merged
}

func billForm(payerID, eventID int64) url.Values {
	return url.Values{
		"description":     {"Dinner"},
		"bill_date":       {"2026-07-10"},
		"payer_person_id": {strconv.FormatInt(payerID, 10)},
		"amount":          {"12.50"},
		"amount_mode":     {"total"},
		"events":          {strconv.FormatInt(eventID, 10)},
	}
}

func transferForm(fromID, toID int64) url.Values {
	return url.Values{
		"from_person_id": {strconv.FormatInt(fromID, 10)},
		"to_person_id":   {strconv.FormatInt(toID, 10)},
		"amount":         {"5.00"},
	}
}

var mutationRoutes = []mutationRoute{
	{
		name: "trip-settings",
		path: func(f fixture) string { return f.path("/settings") },
		form: func(f fixture) url.Values {
			return url.Values{
				"name":       {"Renamed trip"},
				"currency":   {"EUR"},
				"start_date": {"2026-07-10"},
				"end_date":   {"2026-07-12"},
			}
		},
	},
	{
		name: "family-create",
		path: func(f fixture) string { return f.path("/families") },
		form: func(f fixture) url.Values {
			return url.Values{
				"name":             {"Extra family"},
				"separate_members": {"on"},
				"member_name":      {"Zoe"},
				"member_weight":    {"1"},
			}
		},
	},
	{
		name: "family-update",
		path: func(f fixture) string {
			return f.path(fmt.Sprintf("/families/%d/update", f.family.ID))
		},
		form: func(f fixture) url.Values {
			return merge(url.Values{"name": {"Hijacked family"}}, id("member_count", 3))
		},
		foreign: func(a, b fixture) (string, url.Values) {
			return a.path(fmt.Sprintf("/families/%d/update", b.family.ID)),
				merge(url.Values{"name": {"Hijacked B family"}}, id("member_count", 3))
		},
	},
	{
		name: "family-attendance",
		path: func(f fixture) string {
			return f.path(fmt.Sprintf("/families/%d/attendance", f.family.ID))
		},
		form: func(f fixture) url.Values {
			return url.Values{
				fmt.Sprintf("person_%d_event_%d", f.person().ID, f.event.ID): {"on"},
			}
		},
		foreign: func(a, b fixture) (string, url.Values) {
			return a.path(fmt.Sprintf("/families/%d/attendance", b.family.ID)),
				url.Values{
					fmt.Sprintf("person_%d_event_%d", b.person().ID, b.event.ID): {"on"},
				}
		},
	},
	{
		name: "family-delete",
		path: func(f fixture) string {
			return f.path(fmt.Sprintf("/families/%d/delete", f.family.ID))
		},
		form: func(f fixture) url.Values { return url.Values{} },
		foreign: func(a, b fixture) (string, url.Values) {
			return a.path(fmt.Sprintf("/families/%d/delete", b.family.ID)), url.Values{}
		},
	},
	{
		name: "person-create",
		path: func(f fixture) string { return f.path("/people") },
		form: func(f fixture) url.Values {
			return merge(id("family_id", f.family.ID), url.Values{
				"name":           {"New person"},
				"default_weight": {"1"},
			})
		},
		foreign: func(a, b fixture) (string, url.Values) {
			return a.path("/people"), merge(id("family_id", b.family.ID), url.Values{
				"name":           {"New person"},
				"default_weight": {"1"},
			})
		},
	},
	{
		name: "person-update",
		path: func(f fixture) string {
			return f.path(fmt.Sprintf("/people/%d/update", f.person().ID))
		},
		form: func(f fixture) url.Values {
			return url.Values{"name": {"Renamed person"}, "default_weight": {"2"}}
		},
		foreign: func(a, b fixture) (string, url.Values) {
			return a.path(fmt.Sprintf("/people/%d/update", b.person().ID)),
				url.Values{"name": {"Renamed B person"}, "default_weight": {"2"}}
		},
	},
	{
		name: "person-delete",
		path: func(f fixture) string {
			return f.path(fmt.Sprintf("/people/%d/delete", f.person().ID))
		},
		form: func(f fixture) url.Values { return url.Values{} },
		foreign: func(a, b fixture) (string, url.Values) {
			return a.path(fmt.Sprintf("/people/%d/delete", b.person().ID)), url.Values{}
		},
	},
	{
		name: "event-create",
		path: func(f fixture) string { return f.path("/events") },
		form: func(f fixture) url.Values {
			return url.Values{
				"event_type": {"meal"},
				"name":       {"Extra event"},
				"event_date": {"2026-07-11"},
			}
		},
	},
	{
		name: "event-participation",
		path: func(f fixture) string {
			return f.path(fmt.Sprintf("/events/%d/participation", f.event.ID))
		},
		form: func(f fixture) url.Values {
			return url.Values{
				fmt.Sprintf("family_%d", f.family.ID):            {"on"},
				fmt.Sprintf("person_selected_%d", f.person().ID): {"on"},
				fmt.Sprintf("person_%d", f.person().ID):          {"1"},
			}
		},
		foreign: func(a, b fixture) (string, url.Values) {
			return a.path(fmt.Sprintf("/events/%d/participation", b.event.ID)),
				merge(
					url.Values{fmt.Sprintf("family_%d", a.family.ID): {"on"}},
					url.Values{
						fmt.Sprintf("person_selected_%d", a.person().ID): {"on"},
						fmt.Sprintf("person_%d", a.person().ID):          {"1"},
					},
				)
		},
	},
	{
		name: "event-delete",
		path: func(f fixture) string {
			return f.path(fmt.Sprintf("/events/%d/delete", f.event.ID))
		},
		form: func(f fixture) url.Values { return url.Values{} },
		foreign: func(a, b fixture) (string, url.Values) {
			return a.path(fmt.Sprintf("/events/%d/delete", b.event.ID)), url.Values{}
		},
	},
	{
		name: "bill-create-foreign-payer",
		path: func(f fixture) string { return f.path("/bills") },
		form: func(f fixture) url.Values {
			return billForm(f.person().ID, f.event.ID)
		},
		foreign: func(a, b fixture) (string, url.Values) {
			return a.path("/bills"), billForm(b.person().ID, a.event.ID)
		},
	},
	{
		name: "bill-create-foreign-event",
		path: func(f fixture) string { return f.path("/bills") },
		form: func(f fixture) url.Values {
			return billForm(f.person().ID, f.event.ID)
		},
		foreign: func(a, b fixture) (string, url.Values) {
			return a.path("/bills"), billForm(a.person().ID, b.event.ID)
		},
	},
	{
		name: "bill-update",
		path: func(f fixture) string {
			return f.path(fmt.Sprintf("/bills/%d/update", f.bill.ID))
		},
		form: func(f fixture) url.Values {
			return billForm(f.person().ID, f.event.ID)
		},
		foreign: func(a, b fixture) (string, url.Values) {
			return a.path(fmt.Sprintf("/bills/%d/update", b.bill.ID)), billForm(a.person().ID, a.event.ID)
		},
	},
	{
		name: "bill-delete",
		path: func(f fixture) string {
			return f.path(fmt.Sprintf("/bills/%d/delete", f.bill.ID))
		},
		form: func(f fixture) url.Values { return url.Values{} },
		foreign: func(a, b fixture) (string, url.Values) {
			return a.path(fmt.Sprintf("/bills/%d/delete", b.bill.ID)), url.Values{}
		},
	},
	{
		name: "transfer-create",
		path: func(f fixture) string { return f.path("/settlements") },
		form: func(f fixture) url.Values {
			return transferForm(f.people[1].ID, f.person().ID)
		},
		foreign: func(a, b fixture) (string, url.Values) {
			return a.path("/settlements"), transferForm(b.person().ID, a.person().ID)
		},
	},
	{
		name: "transfer-delete",
		path: func(f fixture) string {
			return f.path(fmt.Sprintf("/settlements/%d/delete", f.transfer.ID))
		},
		form: func(f fixture) url.Values { return url.Values{} },
		foreign: func(a, b fixture) (string, url.Values) {
			return a.path(fmt.Sprintf("/settlements/%d/delete", b.transfer.ID)), url.Values{}
		},
	},
	{
		name: "family-members-save",
		path: func(f fixture) string {
			return f.path(fmt.Sprintf("/families/%d/members", f.family.ID))
		},
		form: func(f fixture) url.Values {
			return url.Values{
				"person_id":      {strconv.FormatInt(f.person().ID, 10)},
				"name":           {"Renamed person"},
				"default_weight": {"2"},
			}
		},
		foreign: func(a, b fixture) (string, url.Values) {
			return a.path(fmt.Sprintf("/families/%d/members", b.family.ID)),
				url.Values{
					"person_id":      {strconv.FormatInt(b.person().ID, 10)},
					"name":           {"Renamed B person"},
					"default_weight": {"2"},
				}
		},
	},
	{
		name: "family-type",
		path: func(f fixture) string {
			return f.path(fmt.Sprintf("/families/%d/type", f.family.ID))
		},
		form: func(f fixture) url.Values { return url.Values{} },
		foreign: func(a, b fixture) (string, url.Values) {
			return a.path(fmt.Sprintf("/families/%d/type", b.family.ID)), url.Values{}
		},
	},
	{
		name: "entity-restore",
		path: func(f fixture) string {
			return f.path(fmt.Sprintf("/restore/family/%d", f.family.ID))
		},
		form: func(f fixture) url.Values { return url.Values{} },
		foreign: func(a, b fixture) (string, url.Values) {
			return a.path(fmt.Sprintf("/restore/family/%d", b.family.ID)), url.Values{}
		},
	},
}

type httpEnv struct {
	store   *store.Store
	server  *httptest.Server
	client  *http.Client
	csrf    string
	app     *App
	dataDir string
}

func newHTTPEnv(t *testing.T, builds ...Build) *httpEnv {
	t.Helper()

	dataDir := t.TempDir()
	database, err := store.Open(filepath.Join(dataDir, "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	build := Build{}
	if len(builds) > 0 {
		build = builds[0]
	}
	application, err := New(database, build)
	if err != nil {
		t.Fatalf("new app: %v", err)
	}
	server := httptest.NewServer(application.Handler())
	t.Cleanup(server.Close)

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookie jar: %v", err)
	}
	env := &httpEnv{
		store:   database,
		server:  server,
		app:     application,
		dataDir: dataDir,
		client: &http.Client{
			Jar: jar,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}

	if status, _ := env.get(t, "/en"); status != http.StatusOK {
		t.Fatalf("home status = %d", status)
	}
	serverURL, err := url.Parse(server.URL + "/")
	if err != nil {
		t.Fatalf("parse server URL: %v", err)
	}
	for _, cookie := range jar.Cookies(serverURL) {
		if cookie.Name == "splitmoney_csrf" {
			env.csrf = cookie.Value
		}
	}
	if env.csrf == "" {
		t.Fatal("no CSRF cookie issued")
	}
	return env
}

func (e *httpEnv) get(t *testing.T, path string) (int, string) {
	t.Helper()
	response, err := e.client.Get(e.server.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read GET %s: %v", path, err)
	}
	return response.StatusCode, string(body)
}

func (e *httpEnv) post(t *testing.T, path string, form url.Values) (status int, location string) {
	t.Helper()
	response, err := e.client.PostForm(e.server.URL+path, form)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer response.Body.Close()
	io.Copy(io.Discard, response.Body)
	return response.StatusCode, response.Header.Get("Location")
}

func TestMutatingRoutesRequireCSRF(t *testing.T) {
	env := newHTTPEnv(t)
	a := seedFixture(t, env.store, "A")

	for _, route := range mutationRoutes {
		t.Run(route.name, func(t *testing.T) {
			status, _ := env.post(t, route.path(a), route.form(a))
			if status != http.StatusForbidden {
				t.Fatalf("missing CSRF: status = %d, want 403", status)
			}
			assertFixtureUntouched(t, env.store, a)
		})
	}
}

func TestMutatingRoutesRejectUnknownTrip(t *testing.T) {
	env := newHTTPEnv(t)
	a := seedFixture(t, env.store, "A")
	unknown := a
	unknown.trip.Token = "unknown-trip-token"

	for _, route := range mutationRoutes {
		t.Run(route.name, func(t *testing.T) {
			form := route.form(unknown)
			form.Set("csrf", env.csrf)
			status, _ := env.post(t, route.path(unknown), form)
			if status != http.StatusNotFound {
				t.Fatalf("unknown trip: status = %d, want 404", status)
			}
			assertFixtureUntouched(t, env.store, a)
		})
	}
}

func TestMutatingRoutesRejectForeignKey(t *testing.T) {
	env := newHTTPEnv(t)
	a := seedFixture(t, env.store, "A")
	b := seedFixture(t, env.store, "B")

	for _, route := range mutationRoutes {
		if route.foreign == nil {
			t.Run(route.name, func(t *testing.T) {
				t.Skip("route takes no trip-scoped id")
			})
			continue
		}
		t.Run(route.name, func(t *testing.T) {
			path, form := route.foreign(a, b)
			form.Set("csrf", env.csrf)
			status, _ := env.post(t, path, form)
			if status < 400 || status >= 500 {
				t.Fatalf("cross-trip %s: status = %d, want 4xx", path, status)
			}
			assertFixtureUntouched(t, env.store, a)
			assertFixtureUntouched(t, env.store, b)
		})
	}
}

func TestMutationSucceedsWithValidCSRF(t *testing.T) {
	env := newHTTPEnv(t)
	a := seedFixture(t, env.store, "A")

	status, location := env.post(
		t,
		a.path(fmt.Sprintf("/families/%d/update", a.family.ID)),
		merge(url.Values{"name": {"Renamed family"}}, url.Values{"csrf": {env.csrf}}),
	)
	if status != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", status)
	}
	if !strings.HasSuffix(location, "/families") {
		t.Fatalf("location = %q", location)
	}
	family, err := env.store.GetFamily(a.family.ID)
	if err != nil {
		t.Fatalf("get family: %v", err)
	}
	if family.Name != "Renamed family" {
		t.Fatalf("family name = %q, want Renamed family", family.Name)
	}
}

func TestCreateTripRoute(t *testing.T) {
	env := newHTTPEnv(t)

	status, _ := env.post(t, "/en/trips", url.Values{"name": {"No token"}, "currency": {"EUR"}})
	if status != http.StatusForbidden {
		t.Fatalf("missing CSRF: status = %d, want 403", status)
	}

	status, location := env.post(t, "/en/trips", url.Values{
		"name":       {"Summer"},
		"currency":   {"eur"},
		"start_date": {"2026-07-10"},
		"end_date":   {"2026-07-12"},
		"csrf":       {env.csrf},
	})
	if status != http.StatusSeeOther {
		t.Fatalf("create trip: status = %d, want 303", status)
	}
	if !strings.HasPrefix(location, "/en/t/") {
		t.Fatalf("location = %q", location)
	}
	status, body := env.get(t, location)
	if status != http.StatusOK {
		t.Fatalf("dashboard status = %d", status)
	}
	if !strings.Contains(body, "Summer") {
		t.Fatal("dashboard does not show the trip name")
	}

	status, _ = env.post(t, "/xx/trips", url.Values{
		"name": {"Wrong language"}, "currency": {"EUR"}, "csrf": {env.csrf},
	})
	if status != http.StatusNotFound {
		t.Fatalf("unsupported language: status = %d, want 404", status)
	}
}
