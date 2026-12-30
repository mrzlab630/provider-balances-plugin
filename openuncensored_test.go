package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenUncensoredRefreshWithConfiguredAndManualKeys(t *testing.T) {
	store := newTestStore(t)
	store.cliConfigFile = filepath.Join(t.TempDir(), "config.yaml")
	writeConfig := func(key string) {
		t.Helper()
		if err := os.WriteFile(store.cliConfigFile, []byte(`api-keys:
  openai-compatibility:
    - name: openuncensored
      base-url: https://unrelated.example/v1
      keys: [{api-key: wrong-host}]
    - name: openuncensored
      base-url: https://api.openuncensored.com/v1
      keys: [{api-key: disabled-key, disabled: true}, {api-key: `+key+`}]
`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeConfig("configured-example")
	wantKey, status, reply := "configured-example", http.StatusOK, `{"credits_cents":1001,"hint":"mock","autopay":null,"routing":"default"}`
	client := providerClient
	t.Cleanup(func() { providerClient = client })
	mock := *client
	mock.Transport = testTransport(func(req *http.Request) (*http.Response, error) {
		var body map[string]string
		err := json.NewDecoder(req.Body).Decode(&body)
		if req.Method != http.MethodPost || req.URL.String() != openUncensoredURL+"/api/credits/balance" ||
			req.Header.Get("Content-Type") != "application/json" || req.Header.Get("Authorization") != "" ||
			err != nil || len(body) != 1 || body["key"] != wantKey {
			t.Fatalf("unexpected OpenUncensored balance request: %s %s", req.Method, req.URL)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(reply)), Header: make(http.Header)}, nil
	})
	providerClient = &mock
	p := provider{Name: "OpenUncensored", APIType: apiTypeOpenUncensored, AuthMode: authModeCLIConfig}
	view, err := store.save(p)
	if err != nil || view.HasToken {
		t.Fatalf("save configured key: %+v, %v", view, err)
	}
	p.ID = view.ID

	refresh := func() providerView {
		t.Helper()
		view, status, err := store.refresh(context.Background(), p.ID)
		if err != nil || status != 200 {
			t.Fatalf("refresh: %d %v", status, err)
		}
		return view
	}
	view = refresh()
	if view.Balance == nil || view.Balance.Amount != 10.01 || view.Balance.Unit != "USD" || view.Balance.Quota != 1001 {
		t.Fatalf("unexpected USD balance: %+v", view.Balance)
	}
	writeConfig("rotated-example")
	wantKey, reply = "rotated-example", `{"credits_cents":0}`
	view = refresh()
	if view.Balance == nil || view.Balance.Amount != 0 || view.LastError != "" {
		t.Fatalf("unexpected zero balance: %+v", view)
	}
	status, reply = http.StatusBadRequest, `{"error":"rotated-example"}`
	failed := refresh()
	if !failed.Balance.CheckedAt.Equal(view.Balance.CheckedAt) || failed.LastError == "" || strings.Contains(failed.LastError, wantKey) {
		t.Fatalf("unexpected rejection result: %+v", failed)
	}
	p.AuthMode, p.Token = authModeAPIKey, "manual-example"
	view, err = store.save(p)
	if err != nil || !view.HasToken || view.Balance != nil {
		t.Fatalf("save manual key: %+v, %v", view, err)
	}
	p.Token = ""
	if _, err := store.save(p); err != nil {
		t.Fatal(err)
	}
	wantKey, status, reply = "manual-example", http.StatusOK, `{"credits_cents":-25}`
	view = refresh()
	if view.Balance == nil || view.Balance.Amount != -0.25 || view.LastError != "" {
		t.Fatalf("unexpected manual balance: %+v", view)
	}
	raw, err := os.ReadFile(store.path)
	if err != nil || strings.Contains(string(raw), "configured-example") || strings.Contains(string(raw), "rotated-example") {
		t.Fatal("configured key was copied into the provider store")
	}
}
