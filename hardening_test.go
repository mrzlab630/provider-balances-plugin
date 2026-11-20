package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCallSafelyRecoversPanic(t *testing.T) {
	result, err := callSafely(func() (any, error) {
		var providers map[string]int
		providers["x"] = 1 // nil map write panics
		return providers, nil
	})
	if result != nil || err == nil || err.Error() != "internal plugin error" {
		t.Fatalf("panic was not converted into a plugin error: result=%v err=%v", result, err)
	}
	result, err = callSafely(func() (any, error) { return "ok", nil })
	if result != "ok" || err != nil {
		t.Fatalf("normal call changed: result=%v err=%v", result, err)
	}
}

func TestPersistNeverWritesUnloadableDataFile(t *testing.T) {
	previous := maxDataFileSize
	maxDataFileSize = 64 << 10
	t.Cleanup(func() { maxDataFileSize = previous })

	path := filepath.Join(t.TempDir(), "providers.json")
	store, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	saved := 0
	var saveErr error
	for i := 0; i < 100; i++ {
		_, saveErr = store.save(provider{Name: fmt.Sprint("p", i), URL: "https://example.com", AuthMode: "cookie", Token: "session=" + strings.Repeat("a", 16000)})
		if saveErr != nil {
			break
		}
		saved++
	}
	if saveErr == nil || !strings.Contains(saveErr.Error(), "файл настроек превысил бы") {
		t.Fatalf("oversized save was not rejected: saved=%d err=%v", saved, saveErr)
	}
	if len(store.list()) != saved {
		t.Fatalf("rejected save changed in-memory providers: %d != %d", len(store.list()), saved)
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() > maxDataFileSize {
		t.Fatalf("data file exceeds limit: %v %v", info.Size(), err)
	}
	reloaded, err := openStore(path)
	if err != nil {
		t.Fatalf("data file must stay loadable after a rejected save: %v", err)
	}
	if len(reloaded.list()) != saved {
		t.Fatalf("reloaded %d providers, want %d", len(reloaded.list()), saved)
	}
}

func TestDefaultDataFileLimitFitsMaximumProviders(t *testing.T) {
	providers := make([]provider, 100)
	for i := range providers {
		cookie := strings.Repeat("r", 16000)
		providers[i] = provider{ID: strings.Repeat("0", 24), Name: strings.Repeat("Ж", 200), URL: "https://example.com", APIType: apiTypeNewAPI, AuthMode: "bearer", Token: strings.Repeat("t", 16384), AutoRefresh: true, RefreshCookie: cookie, RefreshCookieHeader: refreshCookieName + "=" + cookie}
	}
	store := &providerStore{path: filepath.Join(t.TempDir(), "providers.json")}
	if err := store.persist(providers); err != nil {
		t.Fatalf("100 providers with maximum-length credentials must fit: %v", err)
	}
	if _, err := openStore(store.path); err != nil {
		t.Fatal(err)
	}
}

func TestProviderNameLimitCountsCharacters(t *testing.T) {
	store, err := openStore(filepath.Join(t.TempDir(), "providers.json"))
	if err != nil {
		t.Fatal(err)
	}
	// 200 Cyrillic characters are 400 bytes; the form allows them (maxlength=200).
	if _, err := store.save(provider{Name: strings.Repeat("Ж", 200), URL: "https://example.com", AuthMode: "cookie", Token: "a=b"}); err != nil {
		t.Fatalf("200-character name rejected: %v", err)
	}
	if _, err := store.save(provider{Name: strings.Repeat("Ж", 201), URL: "https://example.com", AuthMode: "cookie", Token: "a=b"}); err == nil {
		t.Fatal("201-character name accepted")
	}
}
