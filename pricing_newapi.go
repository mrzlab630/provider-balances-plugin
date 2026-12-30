package main

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type newAPIPricingRow struct {
	pricingModelLabels
	ID              string            `json:"model_name"`
	QuotaType       *int              `json:"quota_type"`
	ModelRatio      *float64          `json:"model_ratio"`
	CompletionRatio *float64          `json:"completion_ratio"`
	CacheRatio      *float64          `json:"cache_ratio"`
	ModelPrice      *float64          `json:"model_price"`
	Groups          []string          `json:"enable_groups"`
	Endpoints       []string          `json:"supported_endpoint_types"`
	BillingMode     string            `json:"billing_mode"`
	BillingExpr     string            `json:"billing_expr"`
	OrdinaryPricing *bool             `json:"ordinary_pricing"`
	PluginVariants  []json.RawMessage `json:"billing_plugin_variants"`
	DisplayPricing  struct {
		Unit                 string   `json:"unit"`
		AdditionalInputPrice *float64 `json:"additional_input_price"`
		Rates                []struct {
			Tier           string   `json:"tier"`
			Price          *float64 `json:"price"`
			ReferenceVideo bool     `json:"reference_video"`
		} `json:"rates"`
	} `json:"display_pricing"`
}

func loadNewAPIPricing(ctx context.Context, provider, url string) pricingCatalog {
	raw, err := requestPricing(ctx, url, "", "")
	if err != nil {
		return finishCatalog(provider, nil, "", err)
	}
	offers, err := decodeNewAPIPricing(raw)
	return finishCatalog(provider, offers, "Публичные тарифы. Доступность зависит от группы вашего ключа.", err)
}

func decodeNewAPIPricing(raw []byte) ([]modelOffer, error) {
	var reply struct {
		Success    bool               `json:"success"`
		Data       []newAPIPricingRow `json:"data"`
		GroupRatio map[string]float64 `json:"group_ratio"`
	}
	if json.Unmarshal(raw, &reply) != nil || !reply.Success || reply.Data == nil {
		return nil, pricingErrors.invalid
	}
	var offers []modelOffer
	for _, row := range reply.Data {
		if row.ID == "" {
			continue
		}
		base := newAPIBaseOffers(row)
		start := len(offers)
		for _, group := range row.Groups {
			ratio, ok := reply.GroupRatio[group]
			if group == "auto" || !ok || !validPrice(&ratio) {
				continue
			}
			for _, offer := range base {
				offer.Variant = group
				offer.Price = scaledPrice(offer.Price, ratio)
				rates := make([]tokenPrice, len(offer.Rates))
				for i, tier := range offer.Rates {
					rates[i] = scaledTokenPrice(tier, ratio)
				}
				offer.Rates = rates
				offers = append(offers, offer)
			}
		}
		if len(offers) == start {
			for _, offer := range base {
				offer.Price, offer.Rates = nil, nil
				offer.Note = "Коэффициент группы неизвестен"
				offers = append(offers, offer)
			}
		}
	}
	return offers, nil
}

func newAPIBaseOffers(row newAPIPricingRow) []modelOffer {
	offer := modelOffer{ID: row.ID, Model: modelName(row.ID), Kind: "llm"}
	row.pricingModelLabels.apply(&offer, false)
	display := row.DisplayPricing
	if (display.Unit == "image" || display.Unit == "second") && len(display.Rates) > 0 {
		offer.Kind, offer.Unit = "image", display.Unit
		if display.Unit == "second" {
			offer.Kind = "video"
		}
		if validPrice(display.AdditionalInputPrice) && *display.AdditionalInputPrice > 0 {
			offer.Note = "Дополнительные входные изображения оплачиваются отдельно"
		}
		offers := make([]modelOffer, 0, len(display.Rates))
		for _, rate := range display.Rates {
			offer.Price = scaledPrice(rate.Price, 1)
			offer.Profile = strings.ToLower(strings.TrimSpace(rate.Tier))
			offer.Reference = rate.ReferenceVideo
			if offer.Reference {
				offer.Profile += " · с референсом"
			}
			offers = append(offers, offer)
		}
		return offers
	}
	return []modelOffer{newAPIMeteredOffer(row, offer)}
}

func newAPIMeteredOffer(row newAPIPricingRow, offer modelOffer) modelOffer {
	switch {
	case slices.Contains(row.Endpoints, "openai-video"):
		offer.Kind = "video"
	case slices.Contains(row.Endpoints, "image-generation"):
		offer.Kind = "image"
	}
	if len(row.PluginVariants) > 0 && (row.OrdinaryPricing == nil || !*row.OrdinaryPricing) {
		offer.Note = "Тариф зависит от плагина поставщика"
		return offer
	}
	if row.BillingMode == "tiered_expr" || row.BillingExpr != "" {
		if row.QuotaType != nil && *row.QuotaType == 0 {
			offer.Unit = "token"
			offer.Rates = newAPITokenTiers(row.BillingExpr)
			if len(offer.Rates) > 0 {
				return offer
			}
		}
		offer.Note = "Тариф зависит от параметров запроса"
		return offer
	}
	if row.QuotaType == nil || (row.BillingMode != "" && row.BillingMode != "ratio") {
		return offer
	}
	switch *row.QuotaType {
	case 0:
		offer.Unit = "token"
		if input := scaledPrice(row.ModelRatio, 2); input != nil {
			offer.Rates = []tokenPrice{{Input: input, Output: scaledPrice(row.CompletionRatio, *input), CacheRead: scaledPrice(row.CacheRatio, *input)}}
		}
	case 1:
		offer.Unit = "request"
		offer.Price = scaledPrice(row.ModelPrice, 1)
	}
	return offer
}

// Match the pricing catalog's linear token formulas and its two-tier prompt
// limits. Other expressions can depend on parameters outside the comparison.
var (
	newAPIConditionalTier = regexp.MustCompile(`^len\s*<=\s*([0-9]+)\s*\?\s*(tier\(.+?\))\s*:\s*(tier\(.+\))$`)
	newAPILinearTier      = regexp.MustCompile(`^tier\("[^"\\]+"\s*,\s*([^()]+)\)$`)
	newAPILinearTerm      = regexp.MustCompile(`^([a-z][a-z0-9]*)\s*\*\s*([0-9]+(?:\.[0-9]+)?)$`)
)

func newAPITokenTiers(expression string) []tokenPrice {
	expression = strings.TrimSpace(expression)
	if match := newAPIConditionalTier.FindStringSubmatch(expression); match != nil {
		maxPrompt, err := strconv.Atoi(match[1])
		lower, lowerOK := newAPITokenTier(match[2])
		upper, upperOK := newAPITokenTier(match[3])
		if err != nil || maxPrompt <= 0 || !lowerOK || !upperOK {
			return nil
		}
		lower.MaxPrompt = maxPrompt
		return []tokenPrice{lower, upper}
	}
	if tier, ok := newAPITokenTier(expression); ok {
		return []tokenPrice{tier}
	}
	return nil
}

func newAPITokenTier(expression string) (tokenPrice, bool) {
	var rates tokenPrice
	match := newAPILinearTier.FindStringSubmatch(expression)
	if match == nil {
		return rates, false
	}
	seen := make(map[string]bool)
	for _, term := range strings.Split(match[1], "+") {
		parts := newAPILinearTerm.FindStringSubmatch(strings.TrimSpace(term))
		if parts == nil || seen[parts[1]] {
			return rates, false
		}
		key := parts[1]
		seen[key] = true
		value, err := strconv.ParseFloat(parts[2], 64)
		if err != nil || !validPrice(&value) {
			return rates, false
		}
		switch key {
		case "p":
			rates.Input = &value
		case "c":
			rates.Output = &value
		case "cr":
			rates.CacheRead = &value
		case "cc", "cc1h", "cc12h":
			// Cache writes fall outside the workload used for comparison.
		default:
			return rates, false
		}
	}
	return rates, rates.Input != nil && rates.Output != nil
}
