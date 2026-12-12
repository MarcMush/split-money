package app

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/MarcMush/split-money/internal/backup"
	"github.com/MarcMush/split-money/internal/i18n"
	"github.com/MarcMush/split-money/internal/split"
	"github.com/MarcMush/split-money/internal/store"
	"github.com/MarcMush/split-money/internal/update"
	"github.com/MarcMush/split-money/web"
)

// Build carries the version information stamped into the binary at build time.
type Build struct {
	Version string
	Commit  string
}

const (
	sourceURL   = "https://github.com/MarcMush/split-money"
	commitsURL  = sourceURL + "/commits/master"
	releasesURL = sourceURL + "/releases/latest"
)

type App struct {
	store     *store.Store
	templates *template.Template
	baseURL   string
	build     Build

	// Update checks the latest release and commit; nil skips the check.
	Update *update.Checker

	// pending keeps uploads that wait for the import warning answer.
	pending pendingImports
}

type pageData struct {
	CSRF             string
	Page             string
	Language         string
	CurrentPath      string
	Trip             store.Trip
	Families         []store.Family
	FamilyCards      []familyCard
	Family           store.Family
	FamilyTypeTarget string
	MemberInputs     []store.FamilyMember
	People           []store.Person
	Events           []store.Event
	EventPickers     []eventPicker
	EventKind        string
	DayGroups        []dayEventGroup
	AttendanceGroups []attendanceGroup
	Bills            []store.Bill
	Bill             store.Bill
	CheckedEvents    map[int64]bool
	BillEventNames   []string
	BillShares       []billShareView
	BillPartsMicro   int64
	AuditRecords     []store.AuditRecord
	ImportWarning    *importWarningView
	Deleted          []store.DeletedEntity
	Event            store.Event
	EventSummary     eventSummary
	PersonWeights    map[int64]int64
	FamilyWeights    map[int64]int64
	FamilyChecked    map[int64]bool
	FamilyMixed      map[int64]bool
	EventBills       []eventBillView
	PayerNames       map[int64]string
	Balances         []balanceView
	Settlements      []settlementView
	Transfers        []transferView
	Error            string
	ReadOnly         bool
	EditURL          string
	ReadOnlyURL      string
	Version          string
	Commit           string
	CommitURL        string
	SourceURL        string
	LatestURL        string
	Update           *update.Status
}

type importWarningView struct {
	Token         string
	App           string
	Format        int
	NewerFormat   bool
	CurrentApp    string
	CurrentFormat int
}

type balanceView struct {
	Person store.Person
	Paid   int64
	Owed   int64
	Net    int64
}

type familyCard struct {
	Family      store.Family
	MemberCount int
	MemberNames string
}

type attendanceGroup struct {
	Date              string
	Events            []eventAttendance
	FamilyChecked     bool
	FamilyMixed       bool
	InitiallyExpanded bool
	Summaries         []string
}

type eventAttendance struct {
	Event            store.Event
	FamilyChecked    bool
	FamilyMixed      bool
	TogetherWeight   int64
	PersonAttendance []personAttendance
}

type personAttendance struct {
	Person  store.Person
	Checked bool
}

type dayEventGroup struct {
	Date   string
	Events []eventSummary
}

type eventSummary struct {
	Event        store.Event
	AmountCents  int64
	PartsMicro   int64
	PerPartCents int64
}

type eventBillView struct {
	Bill        store.Bill
	AmountCents int64
}

// billShareView is the part of a bill that one person pays.
type billShareView struct {
	Person      store.Person
	FamilyName  string
	WeightMicro int64
	Cents       int64
}

// billInput holds the fields the add and edit bill forms share.
type billInput struct {
	Description     string
	BillDate        string
	PayerPersonID   int64
	AmountCents     int64
	AmountMode      string
	UnitAmountCents int64
	Note            string
	EventIDs        []int64
}

type eventPicker struct {
	Name   string
	Series bool
	Events []store.Event
}

type settlementView struct {
	From  store.Person
	To    store.Person
	Cents int64
}

type transferView struct {
	Transfer store.Transfer
	From     store.Person
	To       store.Person
}

func New(store *store.Store, builds ...Build) (*App, error) {
	funcMap := template.FuncMap{
		"t":   i18n.T,
		"add": func(a, b int) int { return a + b },
		"languageURL": func(path, language string) string {
			return localizedPath(path, language)
		},
		"money": func(language, currency string, cents int64) string {
			return formatCurrency(language, currency, cents)
		},
		"weight": formatWeight,
		"decimal": func(cents int64) string {
			return fmt.Sprintf("%d.%02d", cents/100, cents%100)
		},
		"unixDate": func(language string, value int64) string {
			if value == 0 {
				return ""
			}
			if i18n.Normalize(language) == "fr" {
				return time.Unix(value, 0).Format("02/01/2006 15:04")
			}
			return time.Unix(value, 0).Format("2006-01-02 15:04")
		},
		"eventType": func(language, value string) string {
			return i18n.T(language, "event."+value)
		},
		"familyMode": func(language, value string) string {
			return i18n.T(language, "family."+value)
		},
		"auditAction": func(language, value string) string {
			return i18n.T(language, "action."+value)
		},
		"auditEntity": func(language, value string) string {
			return i18n.T(language, "entity."+value)
		},
	}
	templates, err := template.New("app").Funcs(funcMap).ParseFS(web.Files, "templates/*.html")
	if err != nil {
		return nil, err
	}
	application := &App{
		store:     store,
		templates: templates,
		baseURL:   strings.TrimRight(os.Getenv("PUBLIC_URL"), "/"),
	}
	if len(builds) > 0 {
		application.build = builds[0]
	}
	// Record the app and format version when they change, so audit logs show
	// where a file was written by another version.
	if err := application.store.SyncAppVersion(application.build.Version, backup.Format); err != nil {
		return nil, err
	}
	return application, nil
}

func formatCurrency(language, currency string, cents int64) string {
	sign := ""
	if cents < 0 {
		sign = "-"
		cents = -cents
	}

	code := strings.ToUpper(strings.TrimSpace(currency))
	symbol, useCode := currencySymbol(code)
	whole := cents / 100
	fraction := cents % 100

	if i18n.Normalize(language) == "fr" {
		if useCode {
			return fmt.Sprintf("%s%d,%02d %s", sign, whole, fraction, code)
		}
		return fmt.Sprintf("%s%d,%02d %s", sign, whole, fraction, symbol)
	}

	if useCode {
		return fmt.Sprintf("%s%s %d.%02d", sign, code, whole, fraction)
	}
	return fmt.Sprintf("%s%s%d.%02d", sign, symbol, whole, fraction)
}

func currencySymbol(code string) (symbol string, useCode bool) {
	switch code {
	case "EUR":
		return "€", false
	case "USD":
		return "$", false
	case "GBP":
		return "£", false
	case "CAD":
		return "CA$", false
	case "AUD":
		return "A$", false
	case "JPY":
		return "¥", false
	case "CHF":
		return "CHF", true
	default:
		if code == "" {
			return "", true
		}
		return code, true
	}
}

func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", a.root)
	mux.HandleFunc("GET /healthz", a.health)
	mux.HandleFunc("GET /{lang}", a.home)
	mux.HandleFunc("GET /{lang}/about", a.aboutPage)
	mux.HandleFunc("POST /{lang}/trips", a.createTrip)
	mux.HandleFunc("POST /{lang}/trips/import", a.importTrip)

	mux.HandleFunc("GET /{lang}/t/{token}", a.dashboard)
	mux.HandleFunc("GET /{lang}/t/{token}/settlements", a.settlementsPage)
	mux.HandleFunc("POST /{lang}/t/{token}/settlements", a.createTransfer)
	mux.HandleFunc("POST /{lang}/t/{token}/settlements/{id}/delete", a.deleteTransfer)
	mux.HandleFunc("GET /{lang}/t/{token}/settings", a.tripSettingsPage)
	mux.HandleFunc("POST /{lang}/t/{token}/settings", a.updateTrip)
	mux.HandleFunc("GET /{lang}/t/{token}/families", a.familiesPage)
	mux.HandleFunc("GET /{lang}/t/{token}/families/new", a.familyNewPage)
	mux.HandleFunc("GET /{lang}/t/{token}/families/{id}/edit", a.familyEditPage)
	mux.HandleFunc("GET /{lang}/t/{token}/families/{id}/attendance/edit", a.familyAttendanceEditPage)
	mux.HandleFunc("GET /{lang}/t/{token}/families/{id}/members/edit", a.familyMembersEditPage)
	mux.HandleFunc("GET /{lang}/t/{token}/families/{id}/type/edit", a.familyTypePage)
	mux.HandleFunc("POST /{lang}/t/{token}/families/{id}/type", a.changeFamilyType)
	mux.HandleFunc("POST /{lang}/t/{token}/families", a.createFamily)
	mux.HandleFunc("POST /{lang}/t/{token}/families/{id}/update", a.updateFamily)
	mux.HandleFunc("POST /{lang}/t/{token}/families/{id}/attendance", a.updateFamilyAttendance)
	mux.HandleFunc("POST /{lang}/t/{token}/families/{id}/members", a.saveFamilyMembers)
	mux.HandleFunc("POST /{lang}/t/{token}/families/{id}/delete", a.deleteFamily)
	mux.HandleFunc("POST /{lang}/t/{token}/people", a.createPerson)
	mux.HandleFunc("POST /{lang}/t/{token}/people/{id}/update", a.updatePerson)
	mux.HandleFunc("POST /{lang}/t/{token}/people/{id}/delete", a.deletePerson)
	mux.HandleFunc("GET /{lang}/t/{token}/events", a.eventsPage)
	mux.HandleFunc("GET /{lang}/t/{token}/events/new", a.eventNewPage)
	mux.HandleFunc("POST /{lang}/t/{token}/events", a.createEvent)
	mux.HandleFunc("GET /{lang}/t/{token}/events/{id}", a.eventPage)
	mux.HandleFunc("POST /{lang}/t/{token}/events/{id}/participation", a.updateParticipation)
	mux.HandleFunc("POST /{lang}/t/{token}/events/{id}/delete", a.deleteEvent)
	mux.HandleFunc("GET /{lang}/t/{token}/bills", a.billsPage)
	mux.HandleFunc("GET /{lang}/t/{token}/bills/new", a.billNewPage)
	mux.HandleFunc("POST /{lang}/t/{token}/bills", a.createBill)
	mux.HandleFunc("GET /{lang}/t/{token}/bills/{id}", a.billEditPage)
	mux.HandleFunc("POST /{lang}/t/{token}/bills/{id}/update", a.updateBill)
	mux.HandleFunc("POST /{lang}/t/{token}/bills/{id}/delete", a.deleteBill)
	mux.HandleFunc("GET /{lang}/t/{token}/audit", a.auditPage)
	mux.HandleFunc("GET /{lang}/t/{token}/recovery", a.recoveryPage)
	mux.HandleFunc("GET /{lang}/t/{token}/backup", a.exportBackup)
	mux.HandleFunc("GET /{lang}/t/{token}/audit/export", a.exportAudit)
	mux.HandleFunc("POST /{lang}/t/{token}/restore/{type}/{id}", a.restoreEntity)

	// web.Files always contains the embedded static directory.
	staticFiles, _ := fs.Sub(web.Files, "static")
	staticHandler := http.StripPrefix("/static/", http.FileServerFS(staticFiles))
	mux.Handle("GET /static/app.css", staticHandler)
	mux.Handle("GET /static/app.js", staticHandler)

	return a.middleware(mux)
}

func (a *App) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Frame-Options", "DENY")

		language := i18n.FromRequest(r)
		if pathLanguage := firstPathSegment(r.URL.Path); i18n.Supported(pathLanguage) {
			i18n.SetCookie(w, pathLanguage)
		}
		if r.URL.Query().Get("lang") != "" {
			i18n.SetCookie(w, language)
		}

		csrf, err := r.Cookie("splitmoney_csrf")
		if err != nil || csrf.Value == "" {
			csrf = &http.Cookie{
				Name:     "splitmoney_csrf",
				Value:    rand.Text(),
				Path:     "/",
				HttpOnly: true,
				SameSite: http.SameSiteStrictMode,
			}
			http.SetCookie(w, csrf)
			r.AddCookie(csrf)
		}

		if r.Method == http.MethodPost {
			if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
				r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
				if err := r.ParseMultipartForm(8 << 20); err != nil {
					http.Error(w, i18n.T(language, "error.invalid_form"), http.StatusBadRequest)
					return
				}
			} else {
				r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
				if err := r.ParseForm(); err != nil {
					http.Error(w, i18n.T(language, "error.invalid_form"), http.StatusBadRequest)
					return
				}
			}
			submitted := r.FormValue("csrf")
			if subtle.ConstantTimeCompare([]byte(submitted), []byte(csrf.Value)) != 1 {
				http.Error(w, i18n.T(language, "error.invalid_csrf"), http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func firstPathSegment(path string) string {
	path = strings.TrimPrefix(path, "/")
	if separator := strings.IndexByte(path, '/'); separator >= 0 {
		path = path[:separator]
	}
	return path
}

func localizedURL(r *http.Request, suffix string) string {
	language := r.PathValue("lang")
	if !i18n.Supported(language) {
		language = i18n.FromRequest(r)
	}
	return "/" + language + suffix
}

func localizedPath(path, language string) string {
	language = i18n.Normalize(language)
	path = strings.TrimSpace(path)
	if path == "" {
		path = "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	path = strings.TrimSpace(strings.Trim(path, "/"))
	if path == "" {
		return "/" + language
	}

	segments := strings.Split(path, "/")
	if len(segments) > 0 && i18n.Supported(segments[0]) {
		segments = append([]string{language}, segments[1:]...)
	} else {
		segments = append([]string{language}, segments...)
	}
	return "/" + strings.Join(segments, "/")
}

func (a *App) csrfFor(r *http.Request) string {
	cookie, err := r.Cookie("splitmoney_csrf")
	if err != nil {
		return ""
	}
	return cookie.Value
}

func (a *App) render(w http.ResponseWriter, r *http.Request, name string, data pageData) {
	data.CSRF = a.csrfFor(r)
	data.Page = strings.TrimSuffix(name, ".html") + "_content"
	data.Language = i18n.FromRequest(r)
	data.CurrentPath = r.URL.EscapedPath()
	if a.isReadOnly(r) {
		data.ReadOnly = true
	}

	var body bytes.Buffer
	if err := a.templates.ExecuteTemplate(&body, name, data); err != nil {
		log.Printf("render %s: %v", name, err)
		http.Error(w, i18n.T(data.Language, "error.template"), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	body.WriteTo(w)
}

func (a *App) home(w http.ResponseWriter, r *http.Request) {
	if language := r.PathValue("lang"); !i18n.Supported(language) {
		a.notFound(w, r)
		return
	}
	a.render(w, r, "home.html", pageData{})
}

func (a *App) aboutPage(w http.ResponseWriter, r *http.Request) {
	if language := r.PathValue("lang"); !i18n.Supported(language) {
		a.notFound(w, r)
		return
	}
	data := pageData{
		Version:   a.build.Version,
		Commit:    strings.TrimSpace(a.build.Commit),
		SourceURL: sourceURL,
		LatestURL: releasesURL,
	}
	if data.Version == "edge" {
		data.LatestURL = commitsURL
	}
	if data.Commit != "" {
		data.CommitURL = sourceURL + "/commit/" + data.Commit
	}
	if a.Update != nil {
		status := a.Update.Status(r.Context())
		data.Update = &status
	}
	a.render(w, r, "about.html", data)
}

// health reports whether the database is reachable and writable, for container
// health checks.
func (a *App) health(w http.ResponseWriter, r *http.Request) {
	if err := a.store.DB.PingContext(r.Context()); err != nil {
		log.Printf("health check: %v", err)
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	if err := a.store.CheckWritable(); err != nil {
		log.Printf("health check: data directory not writable: %v", err)
		http.Error(w, "data directory not writable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	io.WriteString(w, "ok\n")
}

func (a *App) root(w http.ResponseWriter, r *http.Request) {
	language := i18n.FromRequest(r)
	// Old links without a language prefix still work.
	if token, ok := legacyToken(r.URL.Path); ok {
		http.Redirect(w, r, "/"+language+"/t/"+token, http.StatusPermanentRedirect)
		return
	}
	http.Redirect(w, r, "/"+language, http.StatusTemporaryRedirect)
}

func legacyToken(path string) (string, bool) {
	rest, ok := strings.CutPrefix(path, "/t/")
	if !ok || rest == "" || strings.Contains(rest, "/") {
		return "", false
	}
	return rest, true
}

func (a *App) createTrip(w http.ResponseWriter, r *http.Request) {
	language := r.PathValue("lang")
	if !i18n.Supported(language) {
		a.notFound(w, r)
		return
	}
	trip, err := a.store.CreateTrip(
		r.FormValue("name"),
		r.FormValue("start_date"),
		r.FormValue("end_date"),
		r.FormValue("currency"),
	)
	if err != nil {
		a.render(w, r, "home.html", pageData{Error: translateError(r, err)})
		return
	}
	http.Redirect(w, r, "/"+language+"/t/"+trip.Token, http.StatusSeeOther)
}

// tripFromRequest resolves the trip behind a token. The editing token allows
// every method; the read-only token allows only reads.
func (a *App) tripFromRequest(w http.ResponseWriter, r *http.Request) (store.Trip, bool) {
	if language := r.PathValue("lang"); language != "" && !i18n.Supported(language) {
		a.notFound(w, r)
		return store.Trip{}, false
	}
	token := r.PathValue("token")
	trip, err := a.store.GetTripByToken(token)
	if err == nil {
		return trip, true
	}
	trip, err = a.store.GetTripByReadToken(token)
	if err != nil {
		a.notFound(w, r)
		return store.Trip{}, false
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, i18n.T(i18n.FromRequest(r), "error.read_only"), http.StatusForbidden)
		return store.Trip{}, false
	}
	return trip, true
}

// editableTripFromRequest is tripFromRequest for pages only editors may see.
func (a *App) editableTripFromRequest(w http.ResponseWriter, r *http.Request) (store.Trip, bool) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return store.Trip{}, false
	}
	if a.isReadOnly(r) {
		a.notFound(w, r)
		return store.Trip{}, false
	}
	return trip, true
}

// isReadOnly reports whether the request token is a trip's read-only token.
func (a *App) isReadOnly(r *http.Request) bool {
	readOnly, err := a.store.IsReadToken(r.PathValue("token"))
	return err == nil && readOnly
}

func (a *App) absoluteURL(r *http.Request, path string) string {
	if a.baseURL != "" {
		return a.baseURL + path
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := r.Host
	if forwarded := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0]); forwarded != "" {
		host = forwarded
	}
	return scheme + "://" + host + path
}

func fileSlug(name string) string {
	var builder strings.Builder
	for _, character := range strings.ToLower(name) {
		switch {
		case character >= 'a' && character <= 'z', character >= '0' && character <= '9':
			builder.WriteRune(character)
		case character == ' ' || character == '-' || character == '_':
			builder.WriteByte('-')
		}
	}
	slug := strings.Trim(builder.String(), "-")
	if slug == "" {
		slug = "trip"
	}
	return slug
}

func backupFilename(name string) string {
	return "split-money-" + fileSlug(name) + ".zip"
}

func auditFilename(name string) string {
	return "split-money-" + fileSlug(name) + "-audit.csv"
}

func (a *App) dashboard(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	families, err := a.store.ListFamilies(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	people, err := a.store.ListNamedPeople(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	events, err := a.store.ListEvents(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	bills, err := a.store.ListBills(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	balances, settlements, err := a.calculateBalances(trip)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	a.render(w, r, "dashboard.html", pageData{
		Trip:        trip,
		Families:    families,
		People:      people,
		Events:      events,
		Bills:       bills,
		Balances:    balances,
		Settlements: settlements,
	})
}

func (a *App) tripSettingsPage(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.editableTripFromRequest(w, r)
	if !ok {
		return
	}
	a.render(w, r, "trip_settings.html", pageData{
		Trip:        trip,
		EditURL:     a.absoluteURL(r, localizedURL(r, "/t/"+trip.Token)),
		ReadOnlyURL: a.absoluteURL(r, localizedURL(r, "/t/"+trip.ReadToken)),
	})
}

func (a *App) exportBackup(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.editableTripFromRequest(w, r)
	if !ok {
		return
	}
	data, err := a.store.ExportBackup(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	archive, err := backup.Write(data, a.build.Version)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+backupFilename(trip.Name)+`"`)
	w.Header().Set("Cache-Control", "no-store")
	if _, err := w.Write(archive); err != nil {
		log.Printf("write backup: %v", err)
	}
}

func (a *App) exportAudit(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.editableTripFromRequest(w, r)
	if !ok {
		return
	}
	records, err := a.store.ListAudit(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	// ListAudit returns newest first; the CSV is replayed top to bottom.
	for left, right := 0, len(records)-1; left < right; left, right = left+1, right-1 {
		records[left], records[right] = records[right], records[left]
	}
	content, err := backup.WriteAudit(records)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+auditFilename(trip.Name)+`"`)
	w.Header().Set("Cache-Control", "no-store")
	if _, err := w.Write(content); err != nil {
		log.Printf("write audit log: %v", err)
	}
}

// importTrip rebuilds a trip from a backup zip or an audit log CSV. The file
// content tells the two apart, so the home page needs one button only.
func (a *App) importTrip(w http.ResponseWriter, r *http.Request) {
	language := r.PathValue("lang")
	if !i18n.Supported(language) {
		a.notFound(w, r)
		return
	}
	if token := strings.TrimSpace(r.FormValue("pending")); token != "" {
		if r.FormValue("choice") == "cancel" {
			a.pending.discard(token)
			http.Redirect(w, r, "/"+language, http.StatusSeeOther)
			return
		}
		content, ok := a.pending.take(token)
		if !ok {
			a.render(w, r, "home.html", pageData{Error: i18n.T(language, "error.invalid_import")})
			return
		}
		a.finishImport(w, r, content, true)
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		a.render(w, r, "home.html", pageData{Error: i18n.T(language, "error.invalid_import")})
		return
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, 32<<20))
	if err != nil {
		a.render(w, r, "home.html", pageData{Error: i18n.T(language, "error.invalid_import")})
		return
	}
	a.finishImport(w, r, content, false)
}

// finishImport reads a backup archive or an audit log and imports it. A file
// from a newer version asks first, unless the user already confirmed.
func (a *App) finishImport(w http.ResponseWriter, r *http.Request, content []byte, confirmed bool) {
	language := i18n.FromRequest(r)
	if data, manifest, err := backup.Read(content); err == nil {
		if warning, newer := backup.CheckManifest(manifest, a.build.Version, backup.Format); newer && !confirmed {
			a.confirmImport(w, r, content, warning)
			return
		}
		trip, err := a.store.ImportBackup(data)
		if err != nil {
			a.render(w, r, "home.html", pageData{Error: translateError(r, err)})
			return
		}
		http.Redirect(w, r, "/"+language+"/t/"+trip.Token, http.StatusSeeOther)
		return
	}
	records, err := backup.ReadAudit(content)
	if err != nil {
		a.render(w, r, "home.html", pageData{Error: i18n.T(language, "error.invalid_import")})
		return
	}
	if warning, newer := backup.CheckAuditVersions(records, a.build.Version, backup.Format); newer && !confirmed {
		a.confirmImport(w, r, content, warning)
		return
	}
	trip, err := a.store.ImportAudit(records)
	if err != nil {
		a.render(w, r, "home.html", pageData{Error: translateError(r, err)})
		return
	}
	http.Redirect(w, r, "/"+language+"/t/"+trip.Token, http.StatusSeeOther)
}

// confirmImport keeps the file while the user reads the warning.
func (a *App) confirmImport(w http.ResponseWriter, r *http.Request, content []byte, warning backup.Warning) {
	token, err := a.pending.save(content)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	a.render(w, r, "import_warning.html", pageData{ImportWarning: &importWarningView{
		Token:         token,
		App:           warning.App,
		Format:        warning.Format,
		NewerFormat:   warning.NewerFormat,
		CurrentApp:    a.build.Version,
		CurrentFormat: backup.Format,
	}})
}

func (a *App) updateTrip(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	if err := a.store.UpdateTrip(
		trip.ID,
		r.FormValue("name"),
		r.FormValue("start_date"),
		r.FormValue("end_date"),
		r.FormValue("currency"),
	); err != nil {
		a.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, localizedURL(r, "/t/"+trip.Token), http.StatusSeeOther)
}

func (a *App) familiesPage(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	families, err := a.store.ListFamilies(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	people, err := a.store.ListNamedPeople(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	namesByFamily := make(map[int64][]string)
	for _, person := range people {
		namesByFamily[person.FamilyID] = append(namesByFamily[person.FamilyID], person.Name)
	}
	cards := make([]familyCard, 0, len(families))
	for _, family := range families {
		names := namesByFamily[family.ID]
		memberCount := len(names)
		if family.PaymentMode == "together" {
			memberCount = int(family.MemberCount)
		}
		cards = append(cards, familyCard{
			Family:      family,
			MemberCount: memberCount,
			MemberNames: strings.Join(names, ", "),
		})
	}
	a.render(w, r, "families.html", pageData{
		Trip:        trip,
		FamilyCards: cards,
	})
}

func (a *App) familyNewPage(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.editableTripFromRequest(w, r)
	if !ok {
		return
	}
	a.render(w, r, "family_new.html", pageData{Trip: trip})
}

func (a *App) familyEditPage(w http.ResponseWriter, r *http.Request) {
	trip, family, people, attendanceGroups, ok := a.familyEditData(w, r)
	if !ok {
		return
	}
	a.render(w, r, "family_edit.html", pageData{
		Trip:             trip,
		Family:           family,
		People:           people,
		AttendanceGroups: attendanceGroups,
	})
}

func (a *App) familyAttendanceEditPage(w http.ResponseWriter, r *http.Request) {
	trip, family, people, attendanceGroups, ok := a.familyEditData(w, r)
	if !ok {
		return
	}
	a.render(w, r, "family_attendance_edit.html", pageData{
		Trip:             trip,
		Family:           family,
		People:           people,
		AttendanceGroups: attendanceGroups,
	})
}

// familyTypePage shows what a family type change does before it is applied.
func (a *App) familyTypePage(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.editableTripFromRequest(w, r)
	if !ok {
		return
	}
	family, ok := a.familyFromPath(w, r, trip)
	if !ok {
		return
	}
	target := "separate"
	members := make([]store.FamilyMember, 0)
	if family.PaymentMode == "separate" {
		target = "together"
	} else {
		payerName := family.Name
		if payer, err := a.store.GetPerson(trip.ID, family.DefaultPayerID); err == nil {
			payerName = payer.Name
		}
		members = append(members, store.FamilyMember{Name: payerName, DefaultWeightMicro: 1000000})
	}
	a.render(w, r, "family_type.html", pageData{
		Trip:             trip,
		Family:           family,
		FamilyTypeTarget: target,
		MemberInputs:     members,
	})
}

// changeFamilyType applies the change the confirm page described.
func (a *App) changeFamilyType(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	family, ok := a.familyFromPath(w, r, trip)
	if !ok {
		return
	}
	var err error
	if family.PaymentMode == "together" {
		members, parseErr := familyMembersFromForm(r)
		if parseErr != nil {
			a.serverError(w, r, parseErr)
			return
		}
		err = a.store.SplitFamily(trip.ID, family.ID, members)
	} else {
		err = a.store.JoinFamily(trip.ID, family.ID)
	}
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, localizedURL(r, fmt.Sprintf("/t/%s/families/%d/edit", trip.Token, family.ID)), http.StatusSeeOther)
}

func (a *App) familyFromPath(w http.ResponseWriter, r *http.Request, trip store.Trip) (store.Family, bool) {
	familyID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		a.notFound(w, r)
		return store.Family{}, false
	}
	family, err := a.store.GetFamily(familyID)
	if err != nil || family.TripID != trip.ID {
		a.notFound(w, r)
		return store.Family{}, false
	}
	return family, true
}

func (a *App) familyMembersEditPage(w http.ResponseWriter, r *http.Request) {
	trip, family, people, _, ok := a.familyEditData(w, r)
	if !ok {
		return
	}
	a.render(w, r, "family_members_edit.html", pageData{
		Trip:   trip,
		Family: family,
		People: people,
	})
}

// saveFamilyMembers saves every row of the members page in one request.
// A row without a person id creates a member, and a current member that is
// not in the form is deleted.
func (a *App) saveFamilyMembers(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	family, ok := a.familyFromPath(w, r, trip)
	if !ok {
		return
	}
	if family.PaymentMode != "separate" {
		a.notFound(w, r)
		return
	}
	ids := r.PostForm["person_id"]
	names := r.PostForm["name"]
	weights := r.PostForm["default_weight"]
	arrivals := r.PostForm["arrival_date"]
	departures := r.PostForm["departure_date"]

	type memberRow struct {
		id        int64
		name      string
		weight    int64
		arrival   string
		departure string
	}
	rows := make([]memberRow, 0, len(names))
	kept := make(map[int64]bool, len(ids))
	for index, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		rawWeight := formValueAt(weights, index)
		if rawWeight == "" {
			rawWeight = "1"
		}
		weight, err := parseWeight(rawWeight)
		if err != nil {
			a.serverError(w, r, err)
			return
		}
		row := memberRow{
			name:      name,
			weight:    weight,
			arrival:   formValueAt(arrivals, index),
			departure: formValueAt(departures, index),
		}
		row.id, _ = strconv.ParseInt(formValueAt(ids, index), 10, 64)
		if row.id > 0 {
			person, err := a.store.GetPerson(trip.ID, row.id)
			if err != nil || person.FamilyID != family.ID || person.DeletedAt != 0 {
				a.notFound(w, r)
				return
			}
			kept[row.id] = true
		}
		rows = append(rows, row)
	}

	people, err := a.store.ListNamedPeople(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	for _, person := range people {
		if person.FamilyID != family.ID || kept[person.ID] {
			continue
		}
		if err := a.store.SoftDelete(trip.ID, "person", person.ID); err != nil {
			a.serverError(w, r, err)
			return
		}
	}

	for _, row := range rows {
		if row.id == 0 {
			if _, err := a.store.CreatePersonWithAttendance(
				trip.ID, family.ID, row.name, row.weight, row.arrival, row.departure,
			); err != nil {
				a.serverError(w, r, err)
				return
			}
			continue
		}
		if err := a.store.UpdatePerson(
			trip.ID, row.id, row.name, row.weight, row.arrival, row.departure,
		); err != nil {
			a.serverError(w, r, err)
			return
		}
	}
	http.Redirect(w, r, localizedURL(r, fmt.Sprintf("/t/%s/families/%d/members/edit", trip.Token, family.ID)), http.StatusSeeOther)
}

func (a *App) familyEditData(w http.ResponseWriter, r *http.Request) (store.Trip, store.Family, []store.Person, []attendanceGroup, bool) {
	trip, ok := a.editableTripFromRequest(w, r)
	if !ok {
		return store.Trip{}, store.Family{}, nil, nil, false
	}
	family, ok := a.familyFromPath(w, r, trip)
	if !ok {
		return store.Trip{}, store.Family{}, nil, nil, false
	}
	people, err := a.store.ListNamedPeople(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return store.Trip{}, store.Family{}, nil, nil, false
	}
	familyPeople := make([]store.Person, 0)
	for _, person := range people {
		if person.FamilyID == family.ID {
			familyPeople = append(familyPeople, person)
		}
	}
	events, err := a.store.ListEvents(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return store.Trip{}, store.Family{}, nil, nil, false
	}
	attendanceGroups, err := a.buildAttendanceGroups(trip.ID, family, familyPeople, events)
	if err != nil {
		a.serverError(w, r, err)
		return store.Trip{}, store.Family{}, nil, nil, false
	}
	return trip, family, familyPeople, attendanceGroups, true
}

func (a *App) buildAttendanceGroups(
	tripID int64,
	family store.Family,
	people []store.Person,
	events []store.Event,
) ([]attendanceGroup, error) {
	indexByDate := make(map[string]int)
	groups := make([]attendanceGroup, 0)
	for _, event := range events {
		participations, err := a.store.ListParticipations(tripID, event.ID)
		if err != nil {
			return nil, err
		}
		attendance := eventAttendance{
			Event:            event,
			PersonAttendance: make([]personAttendance, 0, len(people)),
		}
		if family.PaymentMode == "together" {
			attendance.TogetherWeight = int64(family.MemberCount) * 1000000
		}
		checked := make(map[int64]bool)
		for _, participation := range participations {
			if participation.FamilyID != family.ID {
				continue
			}
			if participation.PersonID == 0 {
				attendance.FamilyChecked = true
				attendance.TogetherWeight = participation.WeightMicro
			} else {
				checked[participation.PersonID] = true
				attendance.TogetherWeight += participation.WeightMicro
			}
		}
		selected := 0
		for _, person := range people {
			isChecked := checked[person.ID]
			if isChecked {
				selected++
			}
			attendance.PersonAttendance = append(attendance.PersonAttendance, personAttendance{
				Person: person, Checked: isChecked,
			})
		}
		attendance.FamilyChecked = attendance.FamilyChecked || selected > 0
		attendance.FamilyMixed = selected > 0 && selected < len(people)

		groupIndex, ok := indexByDate[event.Date]
		if !ok {
			groupIndex = len(groups)
			indexByDate[event.Date] = groupIndex
			groups = append(groups, attendanceGroup{Date: event.Date})
		}
		groups[groupIndex].Events = append(groups[groupIndex].Events, attendance)
	}
	for groupIndex := range groups {
		fullySelected := true
		anySelected := false
		for _, event := range groups[groupIndex].Events {
			anySelected = anySelected || event.FamilyChecked
			fullySelected = fullySelected && event.FamilyChecked
		}
		groups[groupIndex].FamilyChecked = fullySelected && anySelected
		groups[groupIndex].FamilyMixed = anySelected && !fullySelected
		groups[groupIndex].InitiallyExpanded = anySelected
		groups[groupIndex].Summaries = []string{summarizeAttendanceGroup(groups[groupIndex])}
	}
	return groups, nil
}

func summarizeAttendanceGroup(group attendanceGroup) string {
	names := make([]string, 0)
	for _, event := range group.Events {
		if event.FamilyChecked {
			names = append(names, event.Event.Name+" ("+formatWeight(event.TogetherWeight)+")")
		}
	}
	summary := strings.Join(names, ", ")
	if summary == "" {
		return "—"
	}
	return summary
}

func (a *App) createFamily(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	paymentMode := familyPaymentMode(r)
	memberCount := familyMemberCount(r)
	var members []store.FamilyMember
	if paymentMode == "separate" {
		parsed, err := familyMembersFromForm(r)
		if err != nil {
			a.serverError(w, r, err)
			return
		}
		members = parsed
	}
	_, err := a.store.CreateFamilyWithMembers(
		trip.ID,
		r.FormValue("name"),
		paymentMode,
		memberCount,
		r.FormValue("arrival_date"),
		r.FormValue("departure_date"),
		members,
	)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, localizedURL(r, "/t/"+trip.Token+"/families"), http.StatusSeeOther)
}

func (a *App) updateFamily(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	familyID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		a.notFound(w, r)
		return
	}
	if err := a.store.UpdateFamily(
		trip.ID,
		familyID,
		r.FormValue("name"),
		familyMemberCount(r),
		r.FormValue("arrival_date"),
		r.FormValue("departure_date"),
	); err != nil {
		a.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, localizedURL(r, "/t/"+trip.Token+"/families"), http.StatusSeeOther)
}

func (a *App) updateFamilyAttendance(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	familyID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		a.notFound(w, r)
		return
	}
	family, err := a.store.GetFamily(familyID)
	if err != nil || family.TripID != trip.ID {
		a.notFound(w, r)
		return
	}
	people, err := a.store.ListNamedPeople(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	events, err := a.store.ListEvents(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}

	for _, event := range events {
		togetherWeight := int64(0)
		personIDs := make([]int64, 0)
		if family.PaymentMode == "together" {
			if r.FormValue(fmt.Sprintf("family_event_%d", event.ID)) == "on" {
				weight, err := parseWeight(r.FormValue(fmt.Sprintf("family_weight_%d", event.ID)))
				if err != nil || weight <= 0 {
					a.serverError(w, r, errors.New("error.invalid_weight"))
					return
				}
				togetherWeight = weight
			}
		} else {
			for _, person := range people {
				if person.FamilyID != familyID {
					continue
				}
				if r.FormValue(fmt.Sprintf("person_%d_event_%d", person.ID, event.ID)) == "on" {
					personIDs = append(personIDs, person.ID)
				}
			}
		}
		if err := a.store.SetFamilyEventAttendance(
			trip.ID,
			familyID,
			event.ID,
			togetherWeight,
			personIDs,
		); err != nil {
			a.serverError(w, r, err)
			return
		}
	}
	http.Redirect(w, r, localizedURL(r, fmt.Sprintf("/t/%s/families/%d/edit", trip.Token, familyID)), http.StatusSeeOther)
}

func (a *App) deleteFamily(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	familyID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		a.notFound(w, r)
		return
	}
	if err := a.store.SoftDelete(trip.ID, "family", familyID); err != nil {
		a.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, localizedURL(r, "/t/"+trip.Token+"/families"), http.StatusSeeOther)
}

func (a *App) createPerson(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	familyID, err := strconv.ParseInt(r.FormValue("family_id"), 10, 64)
	if err != nil {
		a.serverError(w, r, errors.New("error.invalid_family"))
		return
	}
	defaultWeight, err := parseWeight(r.FormValue("default_weight"))
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	if _, err := a.store.CreatePersonWithAttendance(
		trip.ID,
		familyID,
		r.FormValue("name"),
		defaultWeight,
		r.FormValue("arrival_date"),
		r.FormValue("departure_date"),
	); err != nil {
		a.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, localizedURL(r, fmt.Sprintf("/t/%s/families/%d/members/edit", trip.Token, familyID)), http.StatusSeeOther)
}

func (a *App) updatePerson(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	personID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		a.notFound(w, r)
		return
	}
	person, err := a.store.GetPerson(trip.ID, personID)
	if err != nil {
		a.notFound(w, r)
		return
	}
	defaultWeight, err := parseWeight(r.FormValue("default_weight"))
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	if err := a.store.UpdatePerson(
		trip.ID,
		personID,
		r.FormValue("name"),
		defaultWeight,
		r.FormValue("arrival_date"),
		r.FormValue("departure_date"),
	); err != nil {
		a.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, localizedURL(r, fmt.Sprintf("/t/%s/families/%d/members/edit", trip.Token, person.FamilyID)), http.StatusSeeOther)
}

func (a *App) deletePerson(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	personID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		a.notFound(w, r)
		return
	}
	person, err := a.store.GetPerson(trip.ID, personID)
	if err != nil {
		a.notFound(w, r)
		return
	}
	if err := a.store.SoftDelete(trip.ID, "person", personID); err != nil {
		a.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, localizedURL(r, fmt.Sprintf("/t/%s/families/%d/members/edit", trip.Token, person.FamilyID)), http.StatusSeeOther)
}

func (a *App) eventsPage(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	events, err := a.store.ListEvents(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	summaries, err := a.buildEventSummaries(trip.ID, events)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	groupsByDate := make(map[string]int)
	groups := make([]dayEventGroup, 0)
	for _, summary := range summaries {
		groupIndex, ok := groupsByDate[summary.Event.Date]
		if !ok {
			groupIndex = len(groups)
			groupsByDate[summary.Event.Date] = groupIndex
			groups = append(groups, dayEventGroup{
				Date:   summary.Event.Date,
				Events: []eventSummary{},
			})
		}
		groups[groupIndex].Events = append(groups[groupIndex].Events, summary)
	}
	a.render(w, r, "events.html", pageData{Trip: trip, Events: events, DayGroups: groups})
}

func (a *App) buildEventSummaries(tripID int64, events []store.Event) ([]eventSummary, error) {
	partsByEvent := make(map[int64]int64, len(events))
	for _, event := range events {
		participations, err := a.store.ListParticipations(tripID, event.ID)
		if err != nil {
			return nil, err
		}
		for _, participation := range participations {
			partsByEvent[event.ID] += participation.WeightMicro
		}
	}

	amountByEvent := make(map[int64]int64)
	bills, err := a.store.ListBills(tripID)
	if err != nil {
		return nil, err
	}
	for _, bill := range bills {
		eventIDs, err := a.store.ListBillEvents(tripID, bill.ID)
		if err != nil {
			return nil, err
		}
		shares := make([]split.Share, 0, len(eventIDs))
		for _, eventID := range eventIDs {
			shares = append(shares, split.Share{ID: eventID, Weight: partsByEvent[eventID]})
		}
		for _, allocation := range split.AllocateCents(bill.AmountCents, shares) {
			amountByEvent[allocation.ID] += allocation.Cents
		}
	}

	summaries := make([]eventSummary, 0, len(events))
	for _, event := range events {
		parts := partsByEvent[event.ID]
		perPart := int64(0)
		if parts > 0 {
			perPart = (amountByEvent[event.ID]*1000000 + parts/2) / parts
		}
		summaries = append(summaries, eventSummary{
			Event:        event,
			AmountCents:  amountByEvent[event.ID],
			PartsMicro:   parts,
			PerPartCents: perPart,
		})
	}
	return summaries, nil
}

func (a *App) eventNewPage(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.editableTripFromRequest(w, r)
	if !ok {
		return
	}
	kind := r.URL.Query().Get("kind")
	if kind != "daily" {
		kind = "event"
	}
	a.render(w, r, "event_new.html", pageData{
		Trip:      trip,
		EventKind: kind,
	})
}

func (a *App) createEvent(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	eventType := r.FormValue("event_type")
	if eventType == "daily" {
		if _, err := a.store.CreateDailyEvents(
			trip.ID,
			r.FormValue("name"),
			r.FormValue("daily_event_type"),
			r.FormValue("start_date"),
			r.FormValue("end_date"),
		); err != nil {
			a.render(w, r, "event_new.html", pageData{
				Trip:      trip,
				EventKind: "daily",
				Error:     translateError(r, err),
			})
			return
		}
		http.Redirect(w, r, localizedURL(r, "/t/"+trip.Token+"/events"), http.StatusSeeOther)
		return
	}
	event, err := a.store.CreateEventInSeries(
		trip.ID,
		r.FormValue("name"),
		r.FormValue("event_date"),
		eventType,
		"",
	)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, localizedURL(r, fmt.Sprintf("/t/%s/events/%d", trip.Token, event.ID)), http.StatusSeeOther)
}

func (a *App) eventPage(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	eventID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		a.notFound(w, r)
		return
	}
	event, err := a.store.GetEvent(trip.ID, eventID)
	if err != nil {
		a.notFound(w, r)
		return
	}
	families, err := a.store.ListFamilies(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	people, err := a.store.ListNamedPeople(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	participations, err := a.store.ListParticipations(trip.ID, event.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	eventBills, err := a.buildEventBills(trip.ID, event.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	parts := int64(0)
	for _, participation := range participations {
		parts += participation.WeightMicro
	}
	amount := int64(0)
	for _, bill := range eventBills {
		amount += bill.AmountCents
	}
	perPart := int64(0)
	if parts > 0 {
		perPart = (amount*1000000 + parts/2) / parts
	}
	personWeights := make(map[int64]int64)
	familyWeights := make(map[int64]int64)
	familyChecked := make(map[int64]bool)
	familySelectedPeople := make(map[int64]int)
	for _, participation := range participations {
		if participation.PersonID != 0 {
			personWeights[participation.PersonID] = participation.WeightMicro
			familyChecked[participation.FamilyID] = true
			familySelectedPeople[participation.FamilyID]++
		} else {
			familyWeights[participation.FamilyID] = participation.WeightMicro
			familyChecked[participation.FamilyID] = true
		}
	}
	familyPeople := make(map[int64]int)
	for _, person := range people {
		familyPeople[person.FamilyID]++
	}
	familyMixed := make(map[int64]bool)
	for _, family := range families {
		if family.PaymentMode == "separate" {
			selected := familySelectedPeople[family.ID]
			total := familyPeople[family.ID]
			familyMixed[family.ID] = selected > 0 && selected < total
		}
	}
	a.render(w, r, "event.html", pageData{
		Trip:          trip,
		Event:         event,
		Events:        []store.Event{event},
		Families:      families,
		People:        people,
		PersonWeights: personWeights,
		FamilyWeights: familyWeights,
		FamilyChecked: familyChecked,
		FamilyMixed:   familyMixed,
		EventSummary: eventSummary{
			Event:        event,
			AmountCents:  amount,
			PartsMicro:   parts,
			PerPartCents: perPart,
		},
		EventBills: eventBills,
	})
}

func (a *App) buildEventBills(tripID, eventID int64) ([]eventBillView, error) {
	bills, err := a.store.ListBills(tripID)
	if err != nil {
		return nil, err
	}
	views := make([]eventBillView, 0)
	for _, bill := range bills {
		eventIDs, err := a.store.ListBillEvents(tripID, bill.ID)
		if err != nil {
			return nil, err
		}
		shares := make([]split.Share, 0, len(eventIDs))
		linked := false
		for _, linkedEventID := range eventIDs {
			linkedParts, err := a.store.ListParticipations(tripID, linkedEventID)
			if err != nil {
				return nil, err
			}
			weight := int64(0)
			for _, participation := range linkedParts {
				weight += participation.WeightMicro
			}
			shares = append(shares, split.Share{ID: linkedEventID, Weight: weight})
			if linkedEventID == eventID {
				linked = true
			}
		}
		if !linked {
			continue
		}
		amount := int64(0)
		for _, allocation := range split.AllocateCents(bill.AmountCents, shares) {
			if allocation.ID == eventID {
				amount = allocation.Cents
				break
			}
		}
		views = append(views, eventBillView{Bill: bill, AmountCents: amount})
	}
	return views, nil
}

func (a *App) updateParticipation(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	eventID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		a.notFound(w, r)
		return
	}
	families, err := a.store.ListFamilies(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	people, err := a.store.ListNamedPeople(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	participations := make([]store.Participation, 0)
	for _, family := range families {
		if r.FormValue(fmt.Sprintf("family_%d", family.ID)) != "on" {
			continue
		}
		if family.PaymentMode == "together" {
			rawCount := r.FormValue(fmt.Sprintf("family_count_%d", family.ID))
			count, err := strconv.ParseInt(strings.TrimSpace(rawCount), 10, 64)
			if err != nil {
				a.serverError(w, r, errors.New("error.member_count_invalid"))
				return
			}
			if count < 1 || count > 1000 {
				a.serverError(w, r, errors.New("error.member_count_invalid"))
				return
			}
			participations = append(participations, store.Participation{
				TripID:      trip.ID,
				EventID:     eventID,
				FamilyID:    family.ID,
				WeightMicro: count * 1000000,
			})
		}
	}
	for _, person := range people {
		if r.FormValue(fmt.Sprintf("person_selected_%d", person.ID)) != "on" {
			continue
		}
		rawWeight := r.FormValue(fmt.Sprintf("person_%d", person.ID))
		weight, err := parseWeight(rawWeight)
		if err != nil {
			a.serverError(w, r, err)
			return
		}
		if weight > 0 {
			participations = append(participations, store.Participation{
				TripID:      trip.ID,
				EventID:     eventID,
				FamilyID:    person.FamilyID,
				PersonID:    person.ID,
				WeightMicro: weight,
			})
		}
	}
	if err := a.store.SetParticipation(trip.ID, eventID, participations); err != nil {
		a.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, localizedURL(r, "/t/"+trip.Token+"/events"), http.StatusSeeOther)
}

func (a *App) deleteEvent(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	eventID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		a.notFound(w, r)
		return
	}
	if err := a.store.SoftDelete(trip.ID, "event", eventID); err != nil {
		a.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, localizedURL(r, "/t/"+trip.Token+"/events"), http.StatusSeeOther)
}

func (a *App) billsPage(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	people, err := a.store.ListBillPayers(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	bills, err := a.store.ListBills(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	payerNames := make(map[int64]string)
	for _, person := range people {
		payerNames[person.ID] = person.Name
	}
	a.render(w, r, "bills.html", pageData{
		Trip:       trip,
		People:     people,
		Bills:      bills,
		PayerNames: payerNames,
	})
}

func (a *App) billNewPage(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.editableTripFromRequest(w, r)
	if !ok {
		return
	}
	data, err := a.billPageData(trip)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	a.render(w, r, "bill_new.html", data)
}

// billPageData loads what both bill forms show: the payers and the events.
func (a *App) billPageData(trip store.Trip) (pageData, error) {
	people, err := a.store.ListBillPayers(trip.ID)
	if err != nil {
		return pageData{}, err
	}
	events, err := a.store.ListEvents(trip.ID)
	if err != nil {
		return pageData{}, err
	}
	return pageData{
		Trip:         trip,
		People:       people,
		Events:       events,
		EventPickers: buildEventPickers(events),
	}, nil
}

func buildEventPickers(events []store.Event) []eventPicker {
	pickers := make([]eventPicker, 0)
	seriesIndex := make(map[string]int)
	for _, event := range events {
		if event.SeriesID == "" {
			pickers = append(pickers, eventPicker{
				Name:   event.Name,
				Events: []store.Event{event},
			})
			continue
		}
		index, ok := seriesIndex[event.SeriesID]
		if !ok {
			index = len(pickers)
			seriesIndex[event.SeriesID] = index
			pickers = append(pickers, eventPicker{
				Name:   event.Name,
				Series: true,
				Events: []store.Event{},
			})
		}
		pickers[index].Events = append(pickers[index].Events, event)
	}
	return pickers
}

func (a *App) createBill(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	form, err := a.billFormFromRequest(r, trip)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	if _, err := a.store.CreateBill(trip.ID,
		form.Description, form.BillDate, form.PayerPersonID,
		form.AmountCents, form.AmountMode, form.UnitAmountCents, form.Note, form.EventIDs,
	); err != nil {
		a.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, localizedURL(r, "/t/"+trip.Token+"/bills"), http.StatusSeeOther)
}

// billFormFromRequest reads the fields of the add and edit bill forms. A
// per-part bill stores the total its current participations add up to.
func (a *App) billFormFromRequest(r *http.Request, trip store.Trip) (billInput, error) {
	payerID, err := strconv.ParseInt(r.FormValue("payer_person_id"), 10, 64)
	if err != nil {
		return billInput{}, errors.New("error.invalid_payer")
	}
	amountCents, err := parseAmountCents(r.FormValue("amount"))
	if err != nil {
		return billInput{}, err
	}
	eventIDs := make([]int64, 0, len(r.PostForm["events"]))
	for _, value := range r.PostForm["events"] {
		if eventID, err := strconv.ParseInt(value, 10, 64); err == nil {
			eventIDs = append(eventIDs, eventID)
		}
	}
	form := billInput{
		Description:   r.FormValue("description"),
		BillDate:      r.FormValue("bill_date"),
		PayerPersonID: payerID,
		AmountCents:   amountCents,
		AmountMode:    r.FormValue("amount_mode"),
		Note:          r.FormValue("note"),
		EventIDs:      eventIDs,
	}
	if form.AmountMode != "per_part" {
		form.AmountMode = "total"
		return form, nil
	}
	participations, err := a.store.ListParticipationsForEvents(trip.ID, eventIDs)
	if err != nil {
		return billInput{}, err
	}
	totalParts := int64(0)
	for _, participation := range participations {
		totalParts += participation.WeightMicro
	}
	form.UnitAmountCents = form.AmountCents
	form.AmountCents = roundPartsCents(form.UnitAmountCents, totalParts)
	return form, nil
}

func roundPartsCents(pricePerPartCents, totalPartsMicro int64) int64 {
	numerator := pricePerPartCents * totalPartsMicro
	rounded := numerator / 1000000
	if numerator%1000000 >= 500000 {
		rounded++
	}
	return rounded
}

// billEditPage shows one bill. Editors get the fields they filled in when the
// bill was created; read-only links get a plain summary.
func (a *App) billEditPage(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	billID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		a.notFound(w, r)
		return
	}
	bill, err := a.store.GetBill(trip.ID, billID)
	if err != nil || bill.DeletedAt != 0 {
		a.notFound(w, r)
		return
	}
	data, err := a.billPageData(trip)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	billEvents, err := a.store.ListBillEvents(trip.ID, bill.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	families, err := a.store.ListFamilies(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	participations, err := a.store.ListParticipationsForEvents(trip.ID, billEvents)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	eventNames := make(map[int64]string, len(data.Events))
	for _, event := range data.Events {
		eventNames[event.ID] = event.Date + " - " + event.Name
	}
	data.Bill = bill
	data.CheckedEvents = make(map[int64]bool, len(billEvents))
	data.PayerNames = make(map[int64]string, len(data.People))
	for _, person := range data.People {
		data.PayerNames[person.ID] = person.Name
	}
	for _, eventID := range billEvents {
		data.CheckedEvents[eventID] = true
		if name, ok := eventNames[eventID]; ok {
			data.BillEventNames = append(data.BillEventNames, name)
		}
	}
	data.BillShares, data.BillPartsMicro = billShareViews(bill, data.People, families, participations)
	a.render(w, r, "bill_edit.html", data)
}

func (a *App) updateBill(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	billID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		a.notFound(w, r)
		return
	}
	form, err := a.billFormFromRequest(r, trip)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	if _, err := a.store.UpdateBill(trip.ID, billID,
		form.Description, form.BillDate, form.PayerPersonID,
		form.AmountCents, form.AmountMode, form.UnitAmountCents, form.Note, form.EventIDs,
	); err != nil {
		a.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, localizedURL(r, fmt.Sprintf("/t/%s/bills/%d", trip.Token, billID)), http.StatusSeeOther)
}

func (a *App) deleteBill(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	billID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		a.notFound(w, r)
		return
	}
	if err := a.store.SoftDelete(trip.ID, "bill", billID); err != nil {
		a.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, localizedURL(r, "/t/"+trip.Token+"/bills"), http.StatusSeeOther)
}

func (a *App) auditPage(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	records, err := a.store.ListAudit(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	a.render(w, r, "audit.html", pageData{Trip: trip, AuditRecords: records})
}

func (a *App) settlementsPage(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	people, err := a.store.ListBillPayers(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	_, suggestions, err := a.calculateBalances(trip)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	transfers, err := a.store.ListTransfers(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	personByID := make(map[int64]store.Person)
	for _, person := range people {
		personByID[person.ID] = person
	}
	transferViews := make([]transferView, 0, len(transfers))
	for _, transfer := range transfers {
		from, fromOK := personByID[transfer.FromPersonID]
		to, toOK := personByID[transfer.ToPersonID]
		if fromOK && toOK {
			transferViews = append(transferViews, transferView{
				Transfer: transfer, From: from, To: to,
			})
		}
	}
	a.render(w, r, "settlements.html", pageData{
		Trip: trip, People: people, Settlements: suggestions, Transfers: transferViews,
	})
}

func (a *App) createTransfer(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	fromID, err := strconv.ParseInt(r.FormValue("from_person_id"), 10, 64)
	if err != nil {
		a.serverError(w, r, errors.New("error.invalid_transfer_people"))
		return
	}
	toID, err := strconv.ParseInt(r.FormValue("to_person_id"), 10, 64)
	if err != nil {
		a.serverError(w, r, errors.New("error.invalid_transfer_people"))
		return
	}
	amount, err := parseAmountCents(r.FormValue("amount"))
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	if _, err := a.store.CreateTransfer(
		trip.ID, fromID, toID, amount, r.FormValue("note"),
	); err != nil {
		a.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, localizedURL(r, "/t/"+trip.Token+"/settlements"), http.StatusSeeOther)
}

func (a *App) deleteTransfer(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	transferID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		a.notFound(w, r)
		return
	}
	if err := a.store.SoftDelete(trip.ID, "transfer", transferID); err != nil {
		a.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, localizedURL(r, "/t/"+trip.Token+"/settlements"), http.StatusSeeOther)
}

func (a *App) recoveryPage(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.editableTripFromRequest(w, r)
	if !ok {
		return
	}
	deleted, err := a.store.ListDeletedEntities(trip.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	a.render(w, r, "recovery.html", pageData{Trip: trip, Deleted: deleted})
}

func (a *App) restoreEntity(w http.ResponseWriter, r *http.Request) {
	trip, ok := a.tripFromRequest(w, r)
	if !ok {
		return
	}
	entityID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		a.notFound(w, r)
		return
	}
	if err := a.store.Restore(trip.ID, r.PathValue("type"), entityID); err != nil {
		a.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, localizedURL(r, "/t/"+trip.Token+"/recovery"), http.StatusSeeOther)
}

// billShareWeights adds a bill's participation weights to the person who pays
// each part. A family that pays together counts as its default payer.
func billShareWeights(participations []store.Participation, people []store.Person, familyByID map[int64]store.Family) map[int64]int64 {
	shares := make(map[int64]int64)
	for _, participation := range participations {
		family, ok := familyByID[participation.FamilyID]
		if !ok {
			continue
		}
		if family.PaymentMode == "together" {
			payerID := family.DefaultPayerID
			if payerID == 0 {
				for _, person := range people {
					if person.FamilyID == family.ID {
						payerID = person.ID
						break
					}
				}
			}
			if payerID != 0 {
				shares[payerID] += participation.WeightMicro
			}
			continue
		}
		if participation.PersonID != 0 {
			shares[participation.PersonID] += participation.WeightMicro
		}
	}
	return shares
}

// allocateBillShares splits a bill amount between people by their weights.
func allocateBillShares(amountCents int64, weights map[int64]int64) []split.Allocation {
	shares := make([]split.Share, 0, len(weights))
	for personID, weight := range weights {
		shares = append(shares, split.Share{ID: personID, Weight: weight})
	}
	return split.AllocateCents(amountCents, shares)
}

// billShareViews lists the people who pay parts of a bill, in the order of the
// payer list, with the cents each one owes.
func billShareViews(bill store.Bill, people []store.Person, families []store.Family, participations []store.Participation) ([]billShareView, int64) {
	familyByID := make(map[int64]store.Family, len(families))
	for _, family := range families {
		familyByID[family.ID] = family
	}
	weights := billShareWeights(participations, people, familyByID)
	centsByID := make(map[int64]int64, len(weights))
	for _, allocation := range allocateBillShares(bill.AmountCents, weights) {
		centsByID[allocation.ID] = allocation.Cents
	}
	views := make([]billShareView, 0, len(weights))
	totalParts := int64(0)
	for _, person := range people {
		weight, ok := weights[person.ID]
		if !ok || weight == 0 {
			continue
		}
		views = append(views, billShareView{
			Person:      person,
			FamilyName:  familyByID[person.FamilyID].Name,
			WeightMicro: weight,
			Cents:       centsByID[person.ID],
		})
		totalParts += weight
	}
	return views, totalParts
}

func (a *App) calculateBalances(trip store.Trip) ([]balanceView, []settlementView, error) {
	people, err := a.store.ListBillPayers(trip.ID)
	if err != nil {
		return nil, nil, err
	}
	families, err := a.store.ListFamilies(trip.ID)
	if err != nil {
		return nil, nil, err
	}
	bills, err := a.store.ListBills(trip.ID)
	if err != nil {
		return nil, nil, err
	}
	transfers, err := a.store.ListTransfers(trip.ID)
	if err != nil {
		return nil, nil, err
	}

	personByID := make(map[int64]store.Person)
	familyByID := make(map[int64]store.Family)
	for _, person := range people {
		personByID[person.ID] = person
	}
	for _, family := range families {
		familyByID[family.ID] = family
	}

	paid := make(map[int64]int64)
	owed := make(map[int64]int64)
	for _, person := range people {
		paid[person.ID] = 0
		owed[person.ID] = 0
	}
	for _, bill := range bills {
		paid[bill.PayerPersonID] += bill.AmountCents
		eventIDs, err := a.store.ListBillEvents(trip.ID, bill.ID)
		if err != nil {
			return nil, nil, err
		}
		participations, err := a.store.ListParticipationsForEvents(trip.ID, eventIDs)
		if err != nil {
			return nil, nil, err
		}
		for _, allocation := range allocateBillShares(bill.AmountCents, billShareWeights(participations, people, familyByID)) {
			owed[allocation.ID] += allocation.Cents
		}
	}
	for _, transfer := range transfers {
		paid[transfer.FromPersonID] += transfer.AmountCents
		owed[transfer.ToPersonID] += transfer.AmountCents
	}

	balances := make([]balanceView, 0, len(people))
	balanceShares := make([]split.Balance, 0, len(people))
	for _, person := range people {
		net := paid[person.ID] - owed[person.ID]
		balances = append(balances, balanceView{
			Person: person,
			Paid:   paid[person.ID],
			Owed:   owed[person.ID],
			Net:    net,
		})
		balanceShares = append(balanceShares, split.Balance{ID: person.ID, Cents: net})
	}

	settlementShares := split.ComputeSettlements(balanceShares)
	settlements := make([]settlementView, 0, len(settlementShares))
	for _, settlement := range settlementShares {
		from, fromOK := personByID[settlement.FromID]
		to, toOK := personByID[settlement.ToID]
		if !fromOK || !toOK {
			continue
		}
		settlements = append(settlements, settlementView{
			From:  from,
			To:    to,
			Cents: settlement.Cents,
		})
	}
	return balances, settlements, nil
}

// familyMembersFromForm reads the member names and weights of a family form.
// A blank name means the row is not used.
func familyMembersFromForm(r *http.Request) ([]store.FamilyMember, error) {
	names := r.PostForm["member_name"]
	weights := r.PostForm["member_weight"]
	members := make([]store.FamilyMember, 0, len(names))
	for index, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		rawWeight := formValueAt(weights, index)
		if rawWeight == "" {
			rawWeight = "1"
		}
		weight, err := parseWeight(rawWeight)
		if err != nil {
			return nil, err
		}
		members = append(members, store.FamilyMember{Name: name, DefaultWeightMicro: weight})
	}
	return members, nil
}

func formValueAt(values []string, index int) string {
	if index < len(values) {
		return values[index]
	}
	return ""
}

func familyPaymentMode(r *http.Request) string {
	if r.FormValue("separate_members") == "on" {
		return "separate"
	}
	return "together"
}

func familyMemberCount(r *http.Request) int64 {
	if r.FormValue("separate_members") == "on" {
		return 0
	}
	count, err := strconv.ParseInt(strings.TrimSpace(r.FormValue("member_count")), 10, 64)
	if err != nil {
		return 0
	}
	return count
}

func parseWeight(value string) (int64, error) {
	value = strings.TrimSpace(value)
	value = strings.ReplaceAll(value, ",", ".")
	if strings.HasPrefix(value, "-") {
		return 0, errors.New("error.invalid_weight")
	}
	if value == "" {
		return 0, nil
	}
	parts := strings.Split(value, ".")
	if len(parts) > 2 {
		return 0, errors.New("error.invalid_weight")
	}
	whole, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || whole < 0 {
		return 0, errors.New("error.invalid_weight")
	}
	fraction := int64(0)
	if len(parts) == 2 {
		digits := parts[1]
		if len(digits) > 6 {
			digits = digits[:6]
		}
		for len(digits) < 6 {
			digits += "0"
		}
		fraction, err = strconv.ParseInt(digits, 10, 64)
		if err != nil {
			return 0, errors.New("error.invalid_weight")
		}
	}
	if whole > (int64(^uint64(0)>>1)/1000000)-1 {
		return 0, errors.New("error.weight_too_large")
	}
	return whole*1000000 + fraction, nil
}

func formatWeight(weight int64) string {
	if weight == 0 {
		return "0"
	}
	whole := weight / 1000000
	fraction := weight % 1000000
	if fraction == 0 {
		return strconv.FormatInt(whole, 10)
	}
	digits := fmt.Sprintf("%06d", fraction)
	digits = strings.TrimRight(digits, "0")
	return fmt.Sprintf("%d.%s", whole, digits)
}

func parseAmountCents(value string) (int64, error) {
	value = strings.TrimSpace(value)
	value = strings.ReplaceAll(value, ",", ".")
	if strings.HasPrefix(value, "-") {
		return 0, errors.New("error.invalid_amount")
	}
	if value == "" {
		return 0, errors.New("error.amount_required")
	}
	parts := strings.Split(value, ".")
	if len(parts) > 2 {
		return 0, errors.New("error.invalid_amount")
	}
	whole, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || whole < 0 {
		return 0, errors.New("error.invalid_amount")
	}
	cents := int64(0)
	if len(parts) == 2 {
		fraction := parts[1]
		if len(fraction) > 2 {
			return 0, errors.New("error.amount_two_decimal_places")
		}
		for len(fraction) < 2 {
			fraction += "0"
		}
		cents, err = strconv.ParseInt(fraction, 10, 64)
		if err != nil {
			return 0, errors.New("error.invalid_amount")
		}
	}
	if whole > (int64(^uint64(0)>>1)/100)-1 {
		return 0, errors.New("error.amount_too_large")
	}
	amount := whole*100 + cents
	if amount < 0 {
		return 0, errors.New("error.amount_must_be_positive")
	}
	return amount, nil
}

// isUserError reports whether err carries a translatable "error." message.
func isUserError(err error) bool {
	return strings.HasPrefix(err.Error(), "error.")
}

// translateError maps an error to a localized message. Only user errors are
// shown; anything else might leak internals.
func translateError(r *http.Request, err error) string {
	language := i18n.FromRequest(r)
	if isUserError(err) {
		return i18n.T(language, err.Error())
	}
	log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
	return i18n.T(language, "error.server")
}

func (a *App) serverError(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusInternalServerError
	if isUserError(err) {
		status = http.StatusBadRequest
	}
	http.Error(w, translateError(r, err), status)
}

func (a *App) notFound(w http.ResponseWriter, r *http.Request) {
	http.Error(w, i18n.T(i18n.FromRequest(r), "error.not_found"), http.StatusNotFound)
}
