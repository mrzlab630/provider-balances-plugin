package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestTookenBalance(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		body    string
		amount  float64
		wantErr string
	}{
		{"balance", 200, `{"success":true,"data":{"balance":45.88048,"rate":81.904,"keys":[{"spent":1.280128}]}}`, 45.88048, ""},
		{"zero", 200, `{"success":true,"data":{"balance":0}}`, 0, ""},
		{"negative", 200, `{"success":true,"data":{"balance":-0.125}}`, -0.125, ""},
		{"missing", 200, `{"success":true,"data":{}}`, 0, "data.balance"},
		{"malformed", 200, `{"success":true,"data":{"balance":"bad"}}`, 0, "некорректный ответ"},
		{"rejected", 200, `{"success":false,"message":"private-response"}`, 0, "отклонил Bearer-токен"},
		{"unauthorized", 401, `{"message":"private-response"}`, 0, "отклонил Bearer-токен"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.RequestURI() != "/api/club/keys" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
				if r.Header.Get("Authorization") != "Bearer example-token" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Cookie") != "" || r.Header.Get("New-Api-User") != "" {
					t.Error("unexpected request headers")
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			})
			result, err := fetchBalance(context.Background(), provider{APIType: apiTypeTooken, URL: server.URL, AuthMode: "bearer", Token: "example-token"})
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) || strings.Contains(err.Error(), "private-response") {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err != nil || result.Amount != tc.amount || result.Unit != "units" || result.CheckedAt.IsZero() {
				t.Fatalf("unexpected balance: %+v, %v", result, err)
			}
		})
	}
}

func TestTookenProviderSettings(t *testing.T) {
	store := newTestStore(t)
	p := provider{Name: "Tooken", APIType: apiTypeTooken, AuthMode: "bearer", Token: "Bearer example-token"}
	saved, err := store.save(p)
	if err != nil || saved.URL != tookenURL || !saved.HasToken || store.providers[0].Token != "example-token" {
		t.Fatalf("unexpected saved provider: %+v, %v", saved, err)
	}
	p.ID, p.Token = saved.ID, ""
	if _, err := store.save(p); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []provider{
		{URL: "https://example.test", AuthMode: "bearer"},
		{AuthMode: "cookie"},
		{AuthMode: "bearer", UserID: "42"},
		{AuthMode: "bearer", AutoRefresh: true},
	} {
		invalid.Name, invalid.APIType, invalid.Token = p.Name, p.APIType, "example-token"
		if _, err := store.save(invalid); err == nil {
			t.Fatalf("accepted invalid settings: %+v", invalid)
		}
	}
}
