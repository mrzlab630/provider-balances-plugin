package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

type anyModelPricingRow struct {
	pricingModelLabels
	ID        string `json:"id"`
	OwnedBy   string `json:"owned_by"`
	Kind      string `json:"kind"`
	Context   int    `json:"context_length"`
	MaxOutput int    `json:"max_completion_tokens"`
	Billing   struct {
		Unit            string             `json:"unit"`
		BaseTokens      *float64           `json:"base_tokens"`
		Rates           map[string]float64 `json:"rates"`
		Durations       []int              `json:"durations"`
		Coefficient     tokenPrice         `json:"coefficient"`
		CacheReadFactor *float64           `json:"cache_read_discount"`
		Scales          struct {
			Quality map[string]float64 `json:"quality"`
			Size    map[string]float64 `json:"size"`
		} `json:"scales"`
	} `json:"billing"`
}

func loadAnyModelPricing(ctx context.Context, account provider) pricingCatalog {
	if account.Token == "" {
		return finishCatalog("AnyModel", nil, "", errors.New("Добавьте AnyModel с Cookie сессии в настройках"))
	}
	raw, err := requestPricing(ctx, anyModelPricingURL+anyModelPricingPath, "Cookie", account.Token)
	if err != nil {
		return finishCatalog("AnyModel", nil, "", err)
	}
	rate := anyModelCreditsPerUSD(account.Balance)
	if rate == 0 {
		if current, err := fetchAnyModelBalance(ctx, account); err == nil {
			rate = anyModelCreditsPerUSD(current)
		}
	}
	notice := ""
	if rate == 0 {
		notice = "Курс кредитов к USD недоступен. Цены AnyModel появятся после получения ненулевого баланса."
	}
	offers, err := decodeAnyModelPricing(raw, rate)
	return finishCatalog("AnyModel", offers, notice, err)
}

func anyModelCreditsPerUSD(balance *balance) float64 {
	if balance == nil || balance.Unit != "USD" || balance.Tokens == nil || balance.Amount == 0 {
		return 0
	}
	rate := float64(*balance.Tokens) / balance.Amount
	if !finite(rate) || rate <= 0 {
		return 0
	}
	return rate
}

func decodeAnyModelPricing(raw []byte, creditsPerUSD float64) ([]modelOffer, error) {
	var reply struct {
		Data []anyModelPricingRow `json:"data"`
	}
	if json.Unmarshal(raw, &reply) != nil || reply.Data == nil {
		return nil, pricingErrors.invalid
	}
	var offers []modelOffer
	for _, row := range reply.Data {
		if row.ID == "" {
			continue
		}
		id := row.ID
		if row.OwnedBy != "" {
			id = strings.TrimPrefix(id, row.OwnedBy+"/")
		}
		offer := modelOffer{Model: modelName(id), ID: row.ID, Kind: row.Kind, Unit: row.Billing.Unit, Context: row.Context, MaxOutput: row.MaxOutput}
		row.pricingModelLabels.apply(&offer, false)
		if offer.Kind == "" {
			offer.Kind = "llm"
		}
		if creditsPerUSD > 0 {
			offers = appendAnyModelOffers(offers, offer, row, creditsPerUSD)
		} else {
			offers = append(offers, offer)
		}
	}
	return offers, nil
}

func appendAnyModelOffers(offers []modelOffer, offer modelOffer, row anyModelPricingRow, creditsPerUSD float64) []modelOffer {
	billing := row.Billing
	switch offer.Unit {
	case "token":
		rates := scaledTokenPrice(billing.Coefficient, 1_000_000/creditsPerUSD)
		if validPrice(rates.Input) && validPrice(billing.CacheReadFactor) {
			rates.CacheRead = scaledPrice(rates.Input, *billing.CacheReadFactor)
		}
		offer.Rates = []tokenPrice{rates}
	case "image":
		if validPrice(billing.Coefficient.Output) {
			factor := *billing.Coefficient.Output / creditsPerUSD
			if size, ok := billing.Scales.Size["1024x1024"]; ok {
				offer.Profile = "1024x1024"
				factor *= size
			}
			if quality, ok := billing.Scales.Quality["medium"]; ok {
				offer.Variant = "Качество medium"
				factor *= quality
			}
			offer.Price = scaledPrice(billing.BaseTokens, factor)
		}
	case "second":
		if len(billing.Rates) > 0 {
			offer.Durations = billing.Durations
			for variant, raw := range billing.Rates {
				offer.Profile = strings.ToLower(variant)
				if offer.Profile == "default" {
					offer.Profile = ""
				}
				offer.Price = scaledPrice(&raw, 1/creditsPerUSD)
				offers = append(offers, offer)
			}
			return offers
		}
	}
	return append(offers, offer)
}
