package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	anyModelPricingURL  = "https://anymodel.org"
	byesuPricingURL     = "https://byesu.com/api/pricing"
	apiawPricingURL     = "https://newapi.apiaw.com/api/pricing"
	anyModelPricingPath = "/api/me/models?kinds=llm,decision,image,video"
)

type tokenPrice struct {
	Input     *float64 `json:"input,omitempty"`
	Output    *float64 `json:"output,omitempty"`
	CacheRead *float64 `json:"cache_read,omitempty"`
	MaxPrompt int      `json:"max_prompt,omitempty"`
}

type modelOffer struct {
	Model       string          `json:"model"`
	ID          string          `json:"id"`
	Kind        string          `json:"kind"`
	Unit        string          `json:"unit,omitempty"`
	Variant     string          `json:"variant,omitempty"`
	Profile     string          `json:"profile,omitempty"`
	Rates       []tokenPrice    `json:"rates,omitempty"`
	Price       *float64        `json:"price,omitempty"`
	Context     int             `json:"context,omitempty"`
	MaxOutput   int             `json:"max_output,omitempty"`
	Durations   []int           `json:"durations,omitempty"`
	ClipPrices  map[int]float64 `json:"clip_prices,omitempty"`
	Reference   bool            `json:"reference_video,omitempty"`
	LatencyMS   *float64        `json:"latency_ms,omitempty"`
	SuccessRate *float64        `json:"success_rate,omitempty"`
	Note        string          `json:"note,omitempty"`
	Uncensored  bool            `json:"uncensored,omitempty"`

	publisher          string
	explicitlyCensored bool
}

type pricingCatalog struct {
	Provider  string       `json:"provider"`
	Offers    []modelOffer `json:"offers,omitempty"`
	CheckedAt *time.Time   `json:"checked_at,omitempty"`
	Notice    string       `json:"notice,omitempty"`
	Error     string       `json:"error,omitempty"`
}

var pricingErrors = responseErrors{
	network:      errors.New("Не удалось связаться с каталогом"),
	unauthorized: errors.New("Обновите данные входа поставщика в настройках"),
	forbidden:    errors.New("Каталог отклонил доступ. Проверьте данные входа поставщика"),
	rateLimited:  errors.New("Каталог ограничил частоту запросов. Повторите позже"),
	redirect:     errors.New("Каталог перенаправил запрос"),
	status:       errors.New("Каталог вернул ошибку"),
	invalid:      errors.New("Получен некорректный ответ каталога"),
}

func (store *providerStore) pricing(ctx context.Context) []pricingCatalog {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	store.mu.Lock()
	anyModel := store.pricingAccount(apiTypeAnyModel, anyModelPricingURL, "cookie")
	tooken := store.pricingAccount(apiTypeTooken, tookenURL, "bearer")
	orcaRouter := store.pricingAccount(apiTypeOrcaRouter, orcaRouterURL, "cookie")
	store.mu.Unlock()

	catalogs := make([]pricingCatalog, 6)
	var wg sync.WaitGroup
	wg.Go(func() { catalogs[0] = loadTookenPricing(ctx, tooken) })
	wg.Go(func() { catalogs[1] = loadAnyModelPricing(ctx, anyModel) })
	wg.Go(func() { catalogs[2] = loadNewAPIPricing(ctx, "Byesu", byesuPricingURL) })
	wg.Go(func() { catalogs[3] = loadNewAPIPricing(ctx, "NewAPI APIAW", apiawPricingURL) })
	wg.Go(func() { catalogs[4] = loadOrcaRouterPricing(ctx, orcaRouter) })
	wg.Go(func() { catalogs[5] = loadOpenUncensoredPricing(ctx) })
	wg.Wait()
	matchUncensoredTextVariants(catalogs[:5], catalogs[5].Offers)
	return catalogs
}

// Select credentials only for the exact provider origin. Callers hold store.mu.
func (store *providerStore) pricingAccount(apiType, url, mode string) provider {
	var selected provider
	for _, p := range store.providers {
		if p.APIType != apiType || p.URL != url || p.AuthMode != mode || p.Token == "" {
			continue
		}
		if apiType == apiTypeOrcaRouter && (p.WorkspaceID == "" || p.UserID == "") {
			continue
		}
		if selected.Token == "" || (p.Balance != nil && (selected.Balance == nil || p.Balance.CheckedAt.After(selected.Balance.CheckedAt))) {
			selected = p
		}
	}
	return selected
}

func requestPricing(ctx context.Context, endpoint, authHeader, credential string) ([]byte, error) {
	req, err := newJSONRequest(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errInvalidProviderURL
	}
	if authHeader != "" {
		req.Header.Set(authHeader, credential)
		req.Header.Set("Content-Type", "application/json")
	}
	raw, _, err := doProviderRequest(req, pricingErrors)
	return raw, err
}

func finishCatalog(provider string, offers []modelOffer, notice string, err error) pricingCatalog {
	result := pricingCatalog{Provider: provider, Offers: offers, Notice: notice}
	if err != nil {
		result.Error = err.Error()
		return result
	}
	now := time.Now().UTC()
	result.CheckedAt = &now
	return result
}

func modelName(id string) string {
	name := []byte(strings.ToLower(strings.TrimSpace(id)))
	for i := 1; i < len(name)-1; i++ {
		if name[i] == '.' && name[i-1] >= '0' && name[i-1] <= '9' && name[i+1] >= '0' && name[i+1] <= '9' {
			name[i] = '-'
		}
	}
	return string(name)
}

func validPrice(amount *float64) bool {
	return amount != nil && finite(*amount) && *amount >= 0
}

func scaledPrice(amount *float64, factor float64) *float64 {
	if !validPrice(amount) || !finite(factor) || factor < 0 {
		return nil
	}
	value := *amount * factor
	if !finite(value) {
		return nil
	}
	return &value
}

func scaledTokenPrice(rates tokenPrice, factor float64) tokenPrice {
	rates.Input = scaledPrice(rates.Input, factor)
	rates.Output = scaledPrice(rates.Output, factor)
	rates.CacheRead = scaledPrice(rates.CacheRead, factor)
	return rates
}
