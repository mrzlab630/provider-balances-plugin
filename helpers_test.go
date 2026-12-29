package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// newTestStore opens an empty store in a temporary directory.
func newTestStore(t *testing.T) *providerStore {
	t.Helper()
	store, err := openStore(filepath.Join(t.TempDir(), "providers.json"))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// newTestServer starts a provider stub that is closed when the test ends.
func newTestServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

type testTransport func(*http.Request) (*http.Response, error)

func (transport testTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func TestWithCookie(t *testing.T) {
	for _, tc := range []struct{ header, name, value, want string }{
		{"", "new_api_refresh", "next", "new_api_refresh=next"},
		{"cf_clearance=c; new_api_refresh=old; bnc=d", "new_api_refresh", "next", "cf_clearance=c; new_api_refresh=next; bnc=d"},
		{"cf_clearance=c", "new_api_refresh", "next", "cf_clearance=c; new_api_refresh=next"},
		{"cf_clearance=c; new_api_refresh=old; bnc=d", "new_api_refresh", "", "cf_clearance=c; bnc=d"},
		{"new_api_refresh=old", "new_api_refresh", "", ""},
		{"", "new_api_refresh", "", ""},
	} {
		if got := withCookie(tc.header, tc.name, tc.value); got != tc.want {
			t.Errorf("withCookie(%q, %q, %q) = %q, want %q", tc.header, tc.name, tc.value, got, tc.want)
		}
	}
}

func TestTrimPrefixFold(t *testing.T) {
	for _, tc := range []struct{ value, prefix, want string }{
		{"Bearer token", "bearer ", "token"},
		{"BEARER   token", "bearer ", "token"},
		{"Cookie: a=b", "cookie:", "a=b"},
		{"a=b", "cookie:", "a=b"},
		{"Bear", "bearer ", "Bear"},
	} {
		if got := trimPrefixFold(tc.value, tc.prefix); got != tc.want {
			t.Errorf("trimPrefixFold(%q, %q) = %q, want %q", tc.value, tc.prefix, got, tc.want)
		}
	}
}

// The server validates currency codes; the page offers them. Both lists must match.
func TestCurrencyListMatchesSelector(t *testing.T) {
	page, err := os.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	selector := regexp.MustCompile(`(?s)<select id="provider-currency".*?</select>`).Find(page)
	var offered []string
	for _, match := range regexp.MustCompile(`<option value="([^"]*)"`).FindAllSubmatch(selector, -1) {
		if code := string(match[1]); code != "" && code != "CUSTOM" {
			offered = append(offered, code)
		}
	}
	if !slices.Equal(offered, supportedCurrencies) {
		t.Fatalf("currency selector and server list differ:\npage:   %s\nserver: %s", strings.Join(offered, " "), strings.Join(supportedCurrencies, " "))
	}
}
