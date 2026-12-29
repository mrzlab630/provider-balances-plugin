package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestOrcaRouterManagementBalance(t *testing.T) {
	const cookie = "session=fake-session==; __Host-orca_login_device=fake-device; other=fake-cookie"
	store := newTestStore(t)
	saved := handleManagement(store, managementRequest{
		Method: http.MethodPut, Path: apiPath + "/providers",
		Body: []byte(`{"name":"OrcaRouter","api_type":"orcarouter","auth_mode":"cookie","workspace_id":"12345","user_id":"5678","token":"Cookie: ` + cookie + `"}`),
	})
	var result struct {
		Provider providerView `json:"provider"`
	}
	if saved.StatusCode != http.StatusOK || json.Unmarshal(saved.Body, &result) != nil || result.Provider.URL != orcaRouterURL || result.Provider.WorkspaceID != "12345" || result.Provider.UserID != "5678" || !result.Provider.HasToken {
		t.Fatalf("unexpected save result: %d %s", saved.StatusCode, saved.Body)
	}
	if strings.Contains(string(saved.Body), "fake-session") {
		t.Fatal("save response contains the Cookie")
	}

	client := providerClient
	t.Cleanup(func() { providerClient = client })
	mock := *client
	status, response := http.StatusOK, `{"success":true,"data":{"wallet_dollars":12.345678,"owner_email":"private@example.test","threshold_dollars":5}}`
	mock.Transport = testTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.String() != orcaRouterURL+"/api/workspaces/12345/billing-alerts" {
			t.Errorf("unexpected request: %s %s", req.Method, req.URL)
		}
		if req.Header.Get("X-Workspace-Id") != "12345" || req.Header.Get("New-Api-User") != "5678" || req.Header.Get("Cookie") != cookie || req.Header.Get("Authorization") != "" {
			t.Error("unexpected OrcaRouter request headers")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(response)), Header: make(http.Header)}, nil
	})
	providerClient = &mock
	request := managementRequest{
		Method: http.MethodPost, Path: apiPath + "/refresh",
		Body: []byte(`{"id":"` + result.Provider.ID + `"}`),
	}
	got := handleManagement(store, request)
	if got.StatusCode != http.StatusOK || json.Unmarshal(got.Body, &result) != nil || result.Provider.LastError != "" || result.Provider.Balance == nil || result.Provider.Balance.Amount != 12.345678 || result.Provider.Balance.Unit != "USD" {
		t.Fatalf("unexpected balance result: %d %s", got.StatusCode, got.Body)
	}
	previous := *result.Provider.Balance
	for _, failure := range []struct {
		status int
		body   string
		err    string
	}{
		{http.StatusOK, `{"success":true,"data":{"threshold_dollars":5}}`, "data.wallet_dollars"},
		{http.StatusOK, `{"success":false,"message":"private-response"}`, orcaRouterErrors.forbidden.Error()},
		{http.StatusUnauthorized, `{"message":"private-response"}`, orcaRouterErrors.unauthorized.Error()},
	} {
		status, response = failure.status, failure.body
		got = handleManagement(store, request)
		if got.StatusCode != http.StatusOK || json.Unmarshal(got.Body, &result) != nil || !strings.Contains(result.Provider.LastError, failure.err) || result.Provider.Balance == nil || *result.Provider.Balance != previous {
			t.Fatalf("balance was not preserved: %d %s", got.StatusCode, got.Body)
		}
	}
	listing := handleManagement(store, managementRequest{Method: http.MethodGet, Path: apiPath + "/providers"})
	for _, body := range [][]byte{got.Body, listing.Body} {
		if strings.Contains(string(body), "fake-session") || strings.Contains(string(body), "private-") || strings.Contains(string(body), "private@") {
			t.Fatal("management response contains private upstream data")
		}
	}
}

func TestOrcaRouterWorkspaceSettings(t *testing.T) {
	store := newTestStore(t)
	p := provider{Name: "OrcaRouter", APIType: apiTypeOrcaRouter, AuthMode: "cookie", WorkspaceID: "42", UserID: "101", Token: "session=valid"}
	for _, workspaceID := range []string{"", "0", "+42", "42/43", "18446744073709551616"} {
		invalid := p
		invalid.WorkspaceID = workspaceID
		if _, err := store.save(invalid); err == nil {
			t.Errorf("accepted invalid workspace ID %q", workspaceID)
		}
	}
	invalid := p
	invalid.URL = "https://example.test"
	if _, err := store.save(invalid); err == nil {
		t.Error("accepted alternate OrcaRouter origin")
	}
	invalid = p
	invalid.Token = "__Host-orca_login_device=device; session="
	if _, err := store.save(invalid); err == nil {
		t.Error("accepted empty session cookie")
	}
	invalid = p
	invalid.UserID = ""
	if _, err := store.save(invalid); err != errOrcaRouterUserID {
		t.Fatalf("expected New-Api-User validation error, got %v", err)
	}
	view, err := store.save(p)
	if err != nil {
		t.Fatal(err)
	}
	store.providers[0].Balance = &balance{Amount: 12, Unit: "USD"}
	p.ID, p.Token = view.ID, ""
	if view, err = store.save(p); err != nil || !view.HasToken || view.Balance == nil {
		t.Fatalf("saving the same workspace lost credentials or balance: %+v, %v", view, err)
	}
	changedUser := p
	changedUser.UserID = "102"
	if _, err := store.save(changedUser); err == nil {
		t.Error("accepted a different OrcaRouter user without requiring a Cookie")
	}
	p.WorkspaceID = "43"
	if _, err := store.save(p); err == nil {
		t.Fatal("accepted a different workspace without requiring a Cookie")
	}
	p.Token = "session=updated"
	if view, err = store.save(p); err != nil || view.WorkspaceID != "43" || view.Balance != nil {
		t.Fatalf("changing the workspace kept the previous balance: %+v, %v", view, err)
	}
}

func TestOrcaRouterCanAddUserIDToSavedAccount(t *testing.T) {
	store := newTestStore(t)
	p := provider{ID: "orca", Name: "OrcaRouter", APIType: apiTypeOrcaRouter, AuthMode: "cookie", URL: orcaRouterURL, WorkspaceID: "42", Token: "session=existing"}
	if err := store.persist([]provider{p}); err != nil {
		t.Fatal(err)
	}
	p.UserID, p.Token = "101", ""
	view, err := store.save(p)
	if err != nil || view.UserID != "101" || store.providers[0].Token != "session=existing" {
		t.Fatalf("could not add New-Api-User while keeping the saved Cookie: %+v, %v", view, err)
	}
}
