package window

import "testing"

func TestOnlyTheAppsOwnAddressIsAnswered(t *testing.T) {
	for uri, want := range map[string]bool{
		"http://exile-builder.localhost/":                     true,
		"http://exile-builder.localhost/api/save":             true,
		"http://exile-builder.localhost.example.com/":         false,
		"http://exile-builder.localhost:80@example.com/":      false,
		"http://exile-builder.localhost@example.com/":         false,
		"https://exile-builder.localhost/":                    false,
		"https://example.com/http://exile-builder.localhost/": false,
		"file:///C:/Windows/win.ini":                          false,
	} {
		if ours(uri) != want {
			t.Errorf("%s: %v", uri, !want)
		}
	}
}
