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

func TestManagementPricingFallsBackToPublicTookenCatalog(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.save(provider{Name: "Tooken", APIType: apiTypeTooken, AuthMode: "bearer", Token: "example-token"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.save(provider{Name: "OrcaRouter", APIType: apiTypeOrcaRouter, AuthMode: "cookie", WorkspaceID: "42", UserID: "84", Token: "session=example-session"}); err != nil {
		t.Fatal(err)
	}
	client := providerClient
	defer func() { providerClient = client }()
	mock := *client
	mock.Transport = testTransport(func(req *http.Request) (*http.Response, error) {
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
		case orcaRouterURL + "/api/pricing?workspace_id=42":
			if req.Method != http.MethodGet || req.Header.Get("Cookie") != "session=example-session" || req.Header.Get("New-Api-User") != "84" || req.Header.Get("X-Workspace-Id") != "42" {
				t.Error("missing saved OrcaRouter credentials or workspace ID")
			}
			body = `{"success":true,"workspace_id":42,"effective_group_ratio":1.2,"workspace_discount":0.9,"model_discounts":{"anthropic/claude-opus-5.6":0.5},"data":[{"model_name":"anthropic/claude-opus-5.6","quota_type":0,"model_ratio":2.5,"completion_ratio":5,"cache_ratio":0.1,"context_length":1000000,"max_completion_tokens":128000}]}`
		case openUncensoredAPI + "/v1/models":
			body = `{"data":[{"id":"test-text-4.1","available":true,"context_length":1024,"pricing":{"prompt":"0","completion":"0.000002"}},{"id":"unavailable","available":false,"pricing":{"prompt":"0"}}]}`
		case openUncensoredAPI + "/v1/images/models":
			body = `{"data":[{"id":"test-image","price_per_image_usd":0.04},{"id":"test-edit","price_per_image_usd":0.0255,"price_per_input_image_usd":0.0102}]}`
		case openUncensoredAPI + "/v1/videos/models":
			body = `{"data":[{"id":"test-video","input_image":"required","price_per_clip_usd":0.17,"prices":[{"seconds":5,"resolution":"768p","usd":0.17},{"seconds":7,"resolution":"768p","usd":0.26},{"seconds":5,"resolution":"480p","usd":0.14}]}]}`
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
	if response.StatusCode != 200 || json.Unmarshal(response.Body, &payload) != nil || len(payload.Catalogs) != 6 {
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
	orca := payload.Catalogs[4]
	if orca.Provider != "OrcaRouter" || orca.Error != "" || len(orca.Offers) != 1 {
		t.Fatalf("unexpected OrcaRouter catalog: %+v", orca)
	}
	offer := orca.Offers[0]
	if offer.ID != "anthropic/claude-opus-5.6" || offer.Model != "claude-opus-5-6" || offer.Unit != "token" || offer.Context != 1000000 || offer.MaxOutput != 128000 || len(offer.Rates) != 1 {
		t.Fatalf("unexpected OrcaRouter offer: %+v", offer)
	}
	expectPrice(t, offer.Rates[0].Input, 3)
	expectPrice(t, offer.Rates[0].Output, 15)
	expectPrice(t, offer.Rates[0].CacheRead, 0.3)
	open := payload.Catalogs[5]
	if open.Provider != "OpenUncensored" || open.Error != "" || len(open.Offers) != 5 {
		t.Fatalf("unexpected OpenUncensored catalog: %+v", open)
	}
	text, image, edit, video := open.Offers[0], open.Offers[1], open.Offers[2], open.Offers[3]
	if text.Model != "test-text-4-1" || text.Context != 1024 || len(text.Rates) != 1 || text.Rates[0].CacheRead != nil {
		t.Fatalf("unexpected OpenUncensored text offer: %+v", text)
	}
	expectPrice(t, text.Rates[0].Input, 0)
	expectPrice(t, text.Rates[0].Output, 2)
	expectPrice(t, image.Price, 0.04)
	if edit.Price != nil || !strings.Contains(edit.Note, "$0.0102") {
		t.Fatalf("unexpected OpenUncensored image edit offer: %+v", edit)
	}
	if video.Profile != "768p" || video.ClipPrices[5] != 0.17 || video.ClipPrices[7] != 0.26 || open.Offers[4].ClipPrices[5] != 0.14 {
		t.Fatalf("unexpected OpenUncensored video offers: %+v", open.Offers[3:])
	}
	if strings.Contains(string(response.Body), "example-token") || strings.Contains(string(response.Body), "example-session") || strings.Contains(string(response.Body), "private-error") {
		t.Fatal("catalog response exposed the credential or upstream error body")
	}
}

func TestOrcaRouterPricingUnitsAndWorkspace(t *testing.T) {
	const raw = `{"success":true,"workspace_id":"42","effective_group_ratio":1.5,"workspace_discount":0.8,"model_discounts":{"managed/economy":0.1},"data":[
		{"model_name":"kling/kling-preview","quota_type":1,"model_price":0.066,"per_call_unit":"second","output_modalities":["video"]},
		{"model_name":"managed/economy","quota_type":0,"model_ratio":0.3,"completion_ratio":4,"is_routed":true},
		{"model_name":"deepseek/deepseek-test","quota_type":0,"model_ratio":0.121,"completion_ratio":3,"timed_pricing":{"timezone":"UTC","windows":[]}},
		{"model_name":"openai/gpt-test","quota_type":0,"model_ratio":5,"completion_ratio":4.5,"tiered_pricing":true},
		{"model_name":"openai/tts-test","quota_type":0,"model_ratio":7.5,"completion_ratio":1,"token_unit":"character"},
		{"model_name":"anthropic/locked-test","quota_type":0,"model_ratio":1,"completion_ratio":3,"required_tier":"pro"}
	]}`
	offers, err := decodeOrcaRouterPricing([]byte(raw), "42")
	if err != nil || len(offers) != 6 {
		t.Fatalf("unexpected OrcaRouter offers: %+v, %v", offers, err)
	}
	if video := offers[0]; video.Kind != "video" || video.Unit != "second" {
		t.Fatalf("unexpected OrcaRouter video offer: %+v", video)
	}
	expectPrice(t, offers[0].Price, 0.0792)
	if len(offers[1].Rates) != 1 {
		t.Fatalf("missing routed offer rates: %+v", offers[1])
	}
	expectPrice(t, offers[1].Rates[0].Input, 0.6)
	expectPrice(t, offers[1].Rates[0].Output, 2.4)
	for _, offer := range offers[2:] {
		if offer.Price != nil || len(offer.Rates) != 0 || offer.Note == "" {
			t.Errorf("ineligible OrcaRouter offer received a quote: %+v", offer)
		}
	}
	if _, err := decodeOrcaRouterPricing([]byte(raw), "43"); err == nil {
		t.Fatal("accepted an OrcaRouter catalog for another workspace")
	}
}
