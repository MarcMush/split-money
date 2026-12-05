package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

const cookieName = "splitmoney_language"

//go:embed locales/*.json
var localeFiles embed.FS

var translations map[string]map[string]string

func init() {
	translations = make(map[string]map[string]string)
	for _, language := range []string{"en", "fr"} {
		data, err := localeFiles.ReadFile("locales/" + language + ".json")
		if err != nil {
			panic("load " + language + " locale: " + err.Error())
		}

		catalog := make(map[string]string)
		if err := json.Unmarshal(data, &catalog); err != nil {
			panic("parse " + language + " locale: " + err.Error())
		}
		translations[language] = catalog
	}

	for key := range translations["en"] {
		if _, ok := translations["fr"][key]; !ok {
			panic("French locale is missing key " + key)
		}
	}
}

func Normalize(language string) string {
	language = strings.ToLower(strings.TrimSpace(language))
	if strings.HasPrefix(language, "fr") {
		return "fr"
	}
	return "en"
}

func Supported(language string) bool {
	language = strings.ToLower(strings.TrimSpace(language))
	_, ok := translations[language]
	return ok
}

func Languages() []string {
	languages := make([]string, 0, len(translations))
	for language := range translations {
		languages = append(languages, language)
	}
	return languages
}

func FromRequest(r *http.Request) string {
	pathLanguage := strings.TrimPrefix(r.URL.Path, "/")
	if separator := strings.IndexByte(pathLanguage, '/'); separator >= 0 {
		pathLanguage = pathLanguage[:separator]
	}
	if pathLanguage != "" && Supported(pathLanguage) {
		return Normalize(pathLanguage)
	}
	if requested := r.URL.Query().Get("lang"); requested != "" {
		return Normalize(requested)
	}
	if cookie, err := r.Cookie(cookieName); err == nil && cookie.Value != "" {
		return Normalize(cookie.Value)
	}
	for _, value := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		if language := strings.TrimSpace(strings.SplitN(value, ";", 2)[0]); language != "" {
			return Normalize(language)
		}
	}
	return "en"
}

func SetCookie(w http.ResponseWriter, language string) {
	language = Normalize(language)
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    language,
		Path:     "/",
		HttpOnly: false,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   60 * 60 * 24 * 365,
	})
}

func T(language, key string, args ...any) string {
	language = Normalize(language)
	text, ok := translations[language][key]
	if !ok {
		text, ok = translations["en"][key]
	}
	if !ok {
		return key
	}
	if len(args) == 0 {
		return text
	}
	return fmt.Sprintf(text, args...)
}
