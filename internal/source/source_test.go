package source

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func encode(xml string) string {
	var b bytes.Buffer
	z := zlib.NewWriter(&b)
	z.Write([]byte(xml))
	z.Close()
	return base64.URLEncoding.EncodeToString(b.Bytes())
}

func TestResolve(t *testing.T) {
	code := encode("<PathOfBuilding2>ok</PathOfBuilding2>")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/5APcGhn-zstF/raw" || r.URL.Path == "/u/some.one/abc/raw" {
			w.Write([]byte(code))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	f := &Fetcher{BaseURL: srv.URL, Client: srv.Client()}
	for _, in := range []string{"https://pobb.in/5APcGhn-zstF", " pobb.in/5APcGhn-zstF/ ", "https://pobb.in/5APcGhn-zstF/raw", "http://pobb.in/5APcGhn-zstF?x#y",
		"https://pobb.in/u/some.one/abc", "pob2://pobbin/5APcGhn-zstF", code, code[:9] + "\r\n" + code[9:], strings.NewReplacer("-", "+", "_", "/").Replace(code), strings.TrimRight(code, "=")} {
		if xml, _, err := f.Resolve(context.Background(), in); err != nil || !strings.Contains(string(xml), "ok") {
			t.Errorf("%q: %v", in, err)
		}
	}
	for in, want := range map[string]string{
		"":                                     "Paste",
		"https://pobb.in/missing":              "no build",
		"https://mobalytics.gg/poe-2/builds/x": "Only pobb.in",
		"https://evil.example/pobb.in/abc":     "Only pobb.in",
		"hello there":                          "isn't a Path of Building code",
		code[:len(code)/2]:                     "isn't a Path of Building code",
		encode("<PathOfBuilding></PathOfBuilding>"): "Path of Exile 1",
	} {
		if _, _, err := f.Resolve(context.Background(), in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", in, err, want)
		}
	}
}
