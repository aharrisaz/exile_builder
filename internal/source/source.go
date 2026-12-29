// Package source turns what someone pastes (a pobb.in link or a PoB code) into build XML.
package source

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const (
	maxCode = 4 << 20
	maxXML  = 32 << 20
)

var (
	pobbin    = regexp.MustCompile(`(?i)^(?:https?://)?(?:www\.)?pobb\.in/(?:pob/)?((?:u/[A-Za-z0-9_\-.~%]+/)?[A-Za-z0-9_-]+)(?:/raw)?/?(?:[?#].*)?$`)
	pobScheme = regexp.MustCompile(`(?i)^pob2?:(?://)?pobbin/([A-Za-z0-9_-]+)/?$`)
	anyLink   = regexp.MustCompile(`(?i)^(?:[a-z0-9+.-]+://|www\.|[a-z0-9-]+(?:\.[a-z0-9-]+)*\.[a-z]{2,}/)`)
	space     = regexp.MustCompile(`\s+`)
)

// Fetcher downloads codes. BaseURL is replaceable for tests.
type Fetcher struct {
	BaseURL string
	Client  *http.Client
}

func New() *Fetcher {
	return &Fetcher{BaseURL: "https://pobb.in", Client: &http.Client{Timeout: 20 * time.Second}}
}

// Resolve returns the build XML and, for links, the short link it came from.
func (f *Fetcher) Resolve(ctx context.Context, input string) (xml []byte, link string, err error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return nil, "", errors.New("Paste a pobb.in link or a Path of Building code first.")
	}
	id := ""
	if m := pobbin.FindStringSubmatch(input); m != nil {
		id = m[1]
	} else if m := pobScheme.FindStringSubmatch(input); m != nil {
		id = m[1]
	} else if anyLink.MatchString(input) {
		return nil, "", errors.New("Only pobb.in links work. For other sites, copy the Path of Building code from the page and paste that instead.")
	}
	code := input
	if id != "" {
		link = "pobb.in/" + id
		if code, err = f.fetch(ctx, id); err != nil {
			return nil, "", err
		}
	}
	xml, err = Decode(code)
	return xml, link, err
}

func (f *Fetcher) fetch(ctx context.Context, id string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", f.BaseURL+"/"+id+"/raw", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "exile_builder")
	resp, err := f.Client.Do(req)
	if err != nil {
		return "", errors.New("Couldn't reach pobb.in. Check your internet connection and try again.")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "", errors.New("pobb.in has no build at that link. Check that the whole link was copied.")
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("pobb.in answered with an error (%d). Try again in a minute.", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxCode+1))
	if err != nil {
		return "", errors.New("The download from pobb.in was cut off. Try again.")
	}
	return string(b), nil
}

// Decode unpacks a PoB code: base64 (either alphabet) around zlib around XML.
func Decode(code string) ([]byte, error) {
	bad := errors.New("That isn't a Path of Building code. Check that the whole code was copied.")
	if len(code) > maxCode {
		return nil, errors.New("That code is too long to be a build.")
	}
	code = space.ReplaceAllString(code, "")
	code = strings.TrimRight(strings.NewReplacer("+", "-", "/", "_").Replace(code), "=")
	raw, err := base64.RawURLEncoding.DecodeString(code)
	if err != nil {
		return nil, bad
	}
	z, err := zlib.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, bad
	}
	xml, err := io.ReadAll(io.LimitReader(z, maxXML+1))
	if err != nil || len(xml) > maxXML {
		return nil, bad
	}
	if !bytes.Contains(xml, []byte("<PathOfBuilding2")) {
		if bytes.Contains(xml, []byte("<PathOfBuilding")) {
			return nil, errors.New("That's a Path of Exile 1 build. Only Path of Exile 2 builds work.")
		}
		return nil, bad
	}
	return xml, nil
}
