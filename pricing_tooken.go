package main

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
)

type tookenPricingRoute struct {
	ID           int        `json:"id"`
	Rates        []*float64 `json:"rates"`
	Disabled     bool       `json:"disabled"`
	Capabilities struct {
		Context int `json:"context"`
		Output  int `json:"output"`
	} `json:"capabilities"`
	Image struct {
		Price *float64 `json:"per_image"`
	} `json:"image"`
	ImageSizes []string `json:"image_sizes"`
	Media      struct {
		Unit       string   `json:"unit"`
		Price      *float64 `json:"price"`
		Resolution string   `json:"resolution"`
		Seconds    []int    `json:"seconds"`
		FirstFrame bool     `json:"first_frame"`
	} `json:"media"`
	Latency *float64 `json:"latency"`
	Success *float64 `json:"success"`
}

func loadTookenPricing(ctx context.Context, account provider) pricingCatalog {
	notice := "Публичный каталог. Добавьте аккаунт для просмотра тарифов в личном кабинете."
	if account.Token != "" {
		raw, err := requestPricing(ctx, tookenURL+"/api/club/models", "Authorization", "Bearer "+account.Token)
		if err == nil {
			offers, decodeErr := decodeTookenPricing(raw)
			if decodeErr == nil {
				return finishCatalog("tooken.club", offers, "", nil)
			}
			err = decodeErr
		}
		notice = "Тарифы аккаунта недоступны. " + err.Error() + ". Показан публичный каталог."
	}
	raw, err := requestPricing(ctx, tookenURL+"/api/club/catalog", "", "")
	if err != nil {
		return finishCatalog("tooken.club", nil, notice, err)
	}
	offers, err := decodeTookenPricing(raw)
	return finishCatalog("tooken.club", offers, notice, err)
}

func decodeTookenPricing(raw []byte) ([]modelOffer, error) {
	var reply struct {
		Success bool `json:"success"`
		Data    struct {
			Models []struct {
				pricingModelLabels
				ID          string               `json:"id"`
				Ready       *bool                `json:"ready"`
				APIDisabled bool                 `json:"api_disabled"`
				Rates       []*float64           `json:"rates"`
				Providers   []tookenPricingRoute `json:"providers"`
			} `json:"models"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &reply) != nil || !reply.Success || reply.Data.Models == nil {
		return nil, pricingErrors.invalid
	}
	var offers []modelOffer
	for _, model := range reply.Data.Models {
		if model.ID == "" || model.APIDisabled || (model.Ready != nil && !*model.Ready) {
			continue
		}
		start := len(offers)
		for _, route := range model.Providers {
			if !route.Disabled {
				offers = appendTookenOffers(offers, model.ID, model.pricingModelLabels, route)
			}
		}
		if len(offers) == start && len(model.Providers) == 0 {
			offers = appendTookenOffers(offers, model.ID, model.pricingModelLabels, tookenPricingRoute{Rates: model.Rates})
		}
	}
	return offers, nil
}

func appendTookenOffers(offers []modelOffer, id string, labels pricingModelLabels, route tookenPricingRoute) []modelOffer {
	offer := modelOffer{
		Model: modelName(id), ID: id, Kind: "llm",
		Context: route.Capabilities.Context, MaxOutput: route.Capabilities.Output,
		LatencyMS: scaledPrice(route.Latency, 1), SuccessRate: scaledPrice(route.Success, 1),
	}
	labels.apply(&offer, false)
	if route.ID > 0 {
		offer.Variant = "Маршрут №" + strconv.Itoa(route.ID)
	}
	if validPrice(route.Image.Price) {
		offer.Kind, offer.Unit, offer.Price = "image", "image", route.Image.Price
		if len(route.ImageSizes) == 0 {
			return append(offers, offer)
		}
		for _, size := range route.ImageSizes {
			offer.Profile = strings.ToLower(strings.TrimSpace(size))
			offers = append(offers, offer)
		}
		return offers
	}
	if route.Media.Unit != "" {
		offer.Kind, offer.Unit = "audio", route.Media.Unit
		offer.Price = scaledPrice(route.Media.Price, 1)
		if route.Media.Unit == "second" {
			offer.Kind = "video"
			offer.Profile = strings.ToLower(strings.TrimSpace(route.Media.Resolution))
			if offer.Profile != "" {
				offer.Model = strings.TrimSuffix(offer.Model, "-"+offer.Profile)
			}
			offer.Durations = route.Media.Seconds
			if route.Media.FirstFrame {
				offer.Profile += "+first-frame"
			}
		}
		return append(offers, offer)
	}
	if len(route.Rates) >= 2 {
		offer.Unit = "token"
		price := tokenPrice{Input: route.Rates[0], Output: route.Rates[1]}
		if len(route.Rates) >= 3 {
			price.CacheRead = route.Rates[2]
		}
		offer.Rates = []tokenPrice{scaledTokenPrice(price, 1)}
		return append(offers, offer)
	}
	var tags string
	_ = json.Unmarshal(labels.Tags, &tags)
	for _, tag := range strings.Split(tags, ",") {
		switch strings.TrimSpace(tag) {
		case "audio", "image", "video":
			offer.Kind = strings.TrimSpace(tag)
		}
	}
	return append(offers, offer)
}
