package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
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

func TestTookenBearerAutoRefresh(t *testing.T) {
	const (
		sessionID   = "11111111-2222-4333-8444-555555555555"
		cookies     = "; bnc-uuid=device; __ddg1_=guard; tc_onboarded=complete; new_api_has_session=1"
		oldCookie   = refreshCookieName + "=" + sessionID + ".previous" + cookies
		refreshPath = "/api/user/auth/refresh"
		balancePath = "/api/club/keys"
	)
	for _, tc := range []struct {
		name       string
		token      string
		background bool
		wantPaths  []string
	}{
		{"refresh with Cookie alone", "", false, []string{refreshPath, balancePath}},
		{"retry after token rejection", "old-token", false, []string{balancePath, refreshPath, balancePath}},
		{"renew saved opaque token in background", "old-token", true, []string{refreshPath, balancePath}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newTestStore(t)
			p := provider{Name: "Tooken", APIType: apiTypeTooken, AuthMode: "bearer", Token: tc.token, AutoRefresh: true, RefreshCookie: "Cookie: " + oldCookie}
			view, err := store.save(p)
			if err != nil || !view.AutoRefresh || !view.HasRefreshCookie {
				t.Fatalf("saving Tooken refresh settings: %+v, %v", view, err)
			}
			var paths []string
			client := providerClient
			t.Cleanup(func() { providerClient = client })
			mock := *client
			mock.Transport = testTransport(func(req *http.Request) (*http.Response, error) {
				paths = append(paths, req.URL.Path)
				if req.URL.Scheme+"://"+req.URL.Host != tookenURL {
					t.Errorf("unexpected provider origin: %s", req.URL)
				}
				header := make(http.Header)
				body := `{"success":true,"data":{"balance":12.5}}`
				switch req.URL.Path {
				case refreshPath:
					if req.Method != http.MethodPost || req.Header.Get("Cookie") != oldCookie || req.Header.Get("X-Auth-Session") != sessionID || req.Header.Get("Authorization") != "" {
						t.Error("unexpected Tooken refresh method or headers")
					}
					header.Add("Set-Cookie", (&http.Cookie{Name: refreshCookieName, Value: sessionID + ".rotated", Path: "/api/user/auth"}).String())
					body = `{"success":true,"data":{"access_token":"new-token","access_expires_at":4102444800}}`
				case balancePath:
					if req.Method != http.MethodGet || req.Header.Get("Cookie") != "" || req.Header.Get("X-Auth-Session") != "" {
						t.Error("unexpected Tooken balance method or headers")
					}
					if req.Header.Get("Authorization") != "Bearer new-token" {
						body = `{"success":false}`
					}
				default:
					t.Errorf("unexpected request: %s", req.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			providerClient = &mock
			if tc.background {
				store.autoRefreshOnce(context.Background())
			}
			view, status, err := store.refresh(context.Background(), view.ID)
			if err != nil || status != http.StatusOK || view.LastError != "" || view.Balance == nil || view.Balance.Amount != 12.5 {
				t.Fatalf("Tooken balance after renewal: %+v, status %d, %v", view, status, err)
			}
			if !slices.Equal(paths, tc.wantPaths) {
				t.Fatalf("requested %v, want %v", paths, tc.wantPaths)
			}
			reopened, err := openStore(store.path)
			if err != nil {
				t.Fatal(err)
			}
			p = reopened.providers[0]
			if p.Token != "new-token" || p.RefreshCookie != sessionID+".rotated" || p.RefreshCookieHeader != refreshCookieName+"="+sessionID+".rotated"+cookies || p.TokenRefreshedAt == nil {
				t.Fatal("renewed Tooken credentials were not persisted")
			}
		})
	}
}
