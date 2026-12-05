package app

import "testing"

func TestLocalizedPath(t *testing.T) {
	tests := []struct {
		path     string
		language string
		want     string
	}{
		{path: "/fr/t/abc/families", language: "en", want: "/en/t/abc/families"},
		{path: "/fr/t/abc/families/new", language: "en", want: "/en/t/abc/families/new"},
		{path: "/en/t/abc/events/3", language: "fr", want: "/fr/t/abc/events/3"},
		{path: "/fr", language: "en", want: "/en"},
		{path: "/", language: "fr", want: "/fr"},
	}

	for _, test := range tests {
		t.Run(test.path+"_"+test.language, func(t *testing.T) {
			got := localizedPath(test.path, test.language)
			if got != test.want {
				t.Fatalf("localizedPath(%q, %q) = %q, want %q", test.path, test.language, got, test.want)
			}
		})
	}
}
