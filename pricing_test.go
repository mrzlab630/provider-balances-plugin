package main

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
)

func expectPrice(t *testing.T, got *float64, want float64) {
	t.Helper()
	if got == nil {
		t.Fatalf("expected price %v, received no quote", want)
	}
	if math.Abs(*got-want) > 1e-10 {
		t.Fatalf("expected price %v, got %v", want, *got)
	}
}

func TestAnyModelPricingUnits(t *testing.T) {
	const raw = `{"object":"list","data":[
		{"id":"cc/claude-opus-5.6","owned_by":"cc","context_length":1000000,"billing":{"unit":"token","coefficient":{"input":12,"output":60},"cache_read_discount":0.03}},
		{"id":"cx/gpt-image-2.5","owned_by":"cx","kind":"image","billing":{"unit":"image","base_tokens":100000,"coefficient":{"input":2,"output":2},"scales":{"size":{"1024x1024":1},"quality":{"medium":1}}}},
		{"id":"xai/grok-imagine-video","owned_by":"xai","kind":"video","billing":{"unit":"second","rates":{"480p":125000},"durations":[3,6]}}
	]}`
	credits := int64(40000000)
	rate := anyModelCreditsPerUSD(&balance{Amount: 2, Unit: "USD", Tokens: &credits})
	offers, err := decodeAnyModelPricing([]byte(raw), rate)
	if err != nil || len(offers) != 3 || offers[0].Model != "claude-opus-5-6" || offers[1].Profile != "1024x1024" || offers[2].Profile != "480p" {
		t.Fatalf("unexpected AnyModel catalog: %+v, %v", offers, err)
	}
	expectPrice(t, offers[0].Rates[0].Input, 0.6)
	expectPrice(t, offers[0].Rates[0].Output, 3)
	expectPrice(t, offers[0].Rates[0].CacheRead, 0.018)
	expectPrice(t, offers[1].Price, 0.01)
	expectPrice(t, offers[2].Price, 0.00625)
	withoutRate, err := decodeAnyModelPricing([]byte(raw), 0)
	if err != nil || len(withoutRate) != 3 || len(withoutRate[0].Rates) != 0 || withoutRate[1].Price != nil || withoutRate[2].Price != nil {
		t.Fatalf("unknown USD rate produced a quote: %+v, %v", withoutRate, err)
	}
}

func TestByesuPricingGroupFactorsAndTiers(t *testing.T) {
	const raw = `{"success":true,"group_ratio":{"Codex":0.015},"data":[
		{"model_name":"gpt-6.3-astra","quota_type":0,"model_ratio":4,"completion_ratio":5,"enable_groups":["Codex"],"billing_mode":"tiered_expr","billing_expr":"len <= 272000 ? tier(\"base\", p * 8 + cr * 0.4 + cc12h * 20 + c * 40) : tier(\"plus\", p * 16 + cr * 0.8 + c * 60)"},
		{"model_name":"gpt-5.6-sol","quota_type":0,"model_ratio":1,"completion_ratio":5,"cache_ratio":0.1,"enable_groups":["Codex"]},
		{"model_name":"test-image","quota_type":1,"model_price":0.5,"enable_groups":["Codex"],"supported_endpoint_types":["image-generation"],"billing_mode":"tiered_expr","billing_expr":"tier(\"image\", fixed(0.5)) * image_count"},
		{"model_name":"unknown-group","quota_type":1,"model_price":0.5,"enable_groups":["unknown"]}
	]}`
	offers, err := decodeNewAPIPricing([]byte(raw))
	if err != nil || len(offers) != 4 || offers[0].Model != "gpt-6-3-astra" || offers[0].Variant != "Codex" || len(offers[0].Rates) != 2 || offers[0].Rates[0].MaxPrompt != 272000 {
		t.Fatalf("unexpected Byesu catalog: %+v, %v", offers, err)
	}
	expectPrice(t, offers[0].Rates[0].Input, 0.12)
	expectPrice(t, offers[0].Rates[1].Output, 0.9)
	expectPrice(t, offers[1].Rates[0].Output, 0.15)
	if offers[2].Price != nil || offers[3].Price != nil || offers[2].Note == "" || offers[3].Note == "" {
		t.Fatalf("a variable tariff or missing group produced a quote: %+v", offers)
	}
}

type pricingTransport func(*http.Request) (*http.Response, error)

func (transport pricingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func TestManagementPricingFallsBackToPublicTookenCatalog(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.save(provider{Name: "Tooken", APIType: apiTypeTooken, AuthMode: "bearer", Token: "example-token"}); err != nil {
		t.Fatal(err)
	}
	client := providerClient
	defer func() { providerClient = client }()
	mock := *client
	mock.Transport = pricingTransport(func(req *http.Request) (*http.Response, error) {
		status, body := 200, ""
		switch req.URL.String() {
		case tookenURL + "/api/club/models":
			if req.Header.Get("Authorization") != "Bearer example-token" {
				t.Error("missing account authorization")
			}
			status, body = 401, `{"success":false,"message":"private-error"}`
		case tookenURL + "/api/club/catalog":
			if req.Header.Get("Authorization") != "" {
				t.Error("public catalog received a credential")
			}
			body = `{"success":true,"data":{"models":[
				{"id":"grok-imagine-video-480p","providers":[{"id":2,"media":{"unit":"second","price":0.0621,"resolution":"480p","seconds":[3,6]}}]},
				{"id":"claude-opus-5-6","api_disabled":true,"rates":[1,2]},
				{"id":"gpt-image-2.5","providers":[{"id":3,"image":{"per_image":0.024},"image_sizes":["1024x1024","1536x1024"]}]}
			]}}`
		case byesuPricingURL:
			status = 503
		case apiawPricingURL:
			body = `{"success":true,"group_ratio":{"media":0.97},"data":[{"model_name":"test-video","quota_type":1,"enable_groups":["media"],"display_pricing":{"unit":"second","rates":[{"tier":"480p","price":0.42},{"tier":"480p","price":0.25,"reference_video":true}]}}]}`
		default:
			t.Errorf("unexpected request to %s", req.URL)
			status = 500
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
	providerClient = &mock
	response := handleManagement(store, managementRequest{Method: http.MethodGet, Path: apiPath + "/pricing"})
	var payload struct {
		Catalogs []pricingCatalog `json:"catalogs"`
	}
	if response.StatusCode != 200 || json.Unmarshal(response.Body, &payload) != nil || len(payload.Catalogs) != 4 {
		t.Fatalf("unexpected response status %d", response.StatusCode)
	}
	tooken := payload.Catalogs[0]
	if len(tooken.Offers) != 3 || tooken.Error != "" || tooken.Notice == "" || tooken.Offers[0].Model != "grok-imagine-video" || tooken.Offers[0].Profile != "480p" || tooken.Offers[1].Profile != "1024x1024" || payload.Catalogs[1].Error == "" || payload.Catalogs[2].Error == "" {
		t.Fatalf("unexpected partial result: %+v", payload.Catalogs)
	}
	expectPrice(t, tooken.Offers[0].Price, 0.0621)
	expectPrice(t, tooken.Offers[1].Price, 0.024)
	apiaw := payload.Catalogs[3]
	if len(apiaw.Offers) != 2 || apiaw.Offers[0].Kind != "video" || apiaw.Offers[0].Profile != "480p" || apiaw.Offers[0].Reference || !apiaw.Offers[1].Reference {
		t.Fatalf("unexpected APIAW media result: %+v", apiaw)
	}
	expectPrice(t, apiaw.Offers[0].Price, 0.4074)
	expectPrice(t, apiaw.Offers[1].Price, 0.2425)
	if strings.Contains(string(response.Body), "example-token") || strings.Contains(string(response.Body), "private-error") {
		t.Fatal("catalog response exposed the credential or upstream error body")
	}
}
