package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

func loadOpenUncensoredPricing(ctx context.Context) pricingCatalog {
	sources := []struct {
		path, label string
		decode      func([]byte) ([]modelOffer, error)
		offers      []modelOffer
		err         error
	}{
		{path: "/v1/models", label: "текстовые модели", decode: decodeOpenUncensoredTextPricing},
		{path: "/v1/images/models", label: "изображения", decode: decodeOpenUncensoredImagePricing},
		{path: "/v1/videos/models", label: "видео", decode: decodeOpenUncensoredVideoPricing},
	}
	var wg sync.WaitGroup
	for i := range sources {
		source := &sources[i]
		wg.Go(func() {
			raw, err := requestPricing(ctx, openUncensoredAPI+source.path, "", "")
			if err != nil {
				source.err = err
				return
			}
			source.offers, source.err = source.decode(raw)
		})
	}
	wg.Wait()
	var offers []modelOffer
	var failures []string
	for _, source := range sources {
		if source.err != nil {
			failures = append(failures, source.label+" — "+source.err.Error())
		}
		offers = append(offers, source.offers...)
	}
	details := strings.Join(failures, "; ")
	if len(failures) == len(sources) {
		return finishCatalog("OpenUncensored", nil, "", errors.New(details))
	}
	if details != "" {
		details = "Часть каталога недоступна: " + details
	}
	return finishCatalog("OpenUncensored", offers, details, nil)
}

func decodeOpenUncensoredTextPricing(raw []byte) ([]modelOffer, error) {
	var catalog struct {
		Data []struct {
			pricingModelLabels
			ID        string `json:"id"`
			Publisher string `json:"owned_by"`
			Available *bool  `json:"available"`
			Context   int    `json:"context_length"`
			Pricing   struct {
				Prompt     json.Number `json:"prompt"`
				Completion json.Number `json:"completion"`
			} `json:"pricing"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &catalog) != nil || catalog.Data == nil {
		return nil, pricingErrors.invalid
	}
	var offers []modelOffer
	for _, model := range catalog.Data {
		if strings.TrimSpace(model.ID) == "" || (model.Available != nil && !*model.Available) {
			continue
		}
		offer := modelOffer{Model: modelName(model.ID), ID: model.ID, Kind: "llm", Unit: "token", Context: model.Context, publisher: model.Publisher}
		// The provider describes its text model cards as uncensored, including models without an abliteration method.
		model.pricingModelLabels.apply(&offer, true)
		rates := tokenPrice{
			Input:  openUncensoredTokenRate(model.Pricing.Prompt),
			Output: openUncensoredTokenRate(model.Pricing.Completion),
		}
		if rates.Input != nil || rates.Output != nil {
			offer.Rates = []tokenPrice{rates}
		} else {
			offer.Note = "Тариф за токены не опубликован"
		}
		offers = append(offers, offer)
	}
	return offers, nil
}

func openUncensoredTokenRate(rate json.Number) *float64 {
	value, err := rate.Float64()
	if err != nil {
		return nil
	}
	return scaledPrice(&value, 1_000_000)
}

func decodeOpenUncensoredImagePricing(raw []byte) ([]modelOffer, error) {
	var catalog struct {
		Data []struct {
			pricingModelLabels
			ID         string   `json:"id"`
			Price      *float64 `json:"price_per_image_usd"`
			InputPrice *float64 `json:"price_per_input_image_usd"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &catalog) != nil || catalog.Data == nil {
		return nil, pricingErrors.invalid
	}
	var offers []modelOffer
	for _, model := range catalog.Data {
		if strings.TrimSpace(model.ID) == "" || !validPrice(model.Price) {
			continue
		}
		offer := modelOffer{Model: modelName(model.ID), ID: model.ID, Kind: "image", Unit: "image", Price: model.Price}
		model.pricingModelLabels.apply(&offer, false)
		if validPrice(model.InputPrice) && *model.InputPrice > 0 {
			offer.Price = nil
			offer.Note = fmt.Sprintf("$%g за результат + $%g за каждое входное изображение", *model.Price, *model.InputPrice)
		}
		offers = append(offers, offer)
	}
	return offers, nil
}

func decodeOpenUncensoredVideoPricing(raw []byte) ([]modelOffer, error) {
	var catalog struct {
		Data []struct {
			pricingModelLabels
			ID         string `json:"id"`
			InputImage string `json:"input_image"`
			Prices     []struct {
				Seconds    int      `json:"seconds"`
				Resolution string   `json:"resolution"`
				USD        *float64 `json:"usd"`
			} `json:"prices"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &catalog) != nil || catalog.Data == nil {
		return nil, pricingErrors.invalid
	}
	var offers []modelOffer
	for _, model := range catalog.Data {
		if strings.TrimSpace(model.ID) == "" {
			continue
		}
		pricesByResolution := map[string]map[int]float64{}
		var resolutions []string
		for _, price := range model.Prices {
			if price.Seconds <= 0 || !validPrice(price.USD) {
				continue
			}
			resolution := strings.ToLower(strings.TrimSpace(price.Resolution))
			if pricesByResolution[resolution] == nil {
				pricesByResolution[resolution] = make(map[int]float64)
				resolutions = append(resolutions, resolution)
			}
			pricesByResolution[resolution][price.Seconds] = *price.USD
		}
		for _, resolution := range resolutions {
			prices := pricesByResolution[resolution]
			var durations []int
			for seconds := range prices {
				durations = append(durations, seconds)
			}
			slices.Sort(durations)
			offer := modelOffer{Model: modelName(model.ID), ID: model.ID, Kind: "video", Unit: "second", Profile: resolution, Durations: durations, ClipPrices: prices}
			model.pricingModelLabels.apply(&offer, false)
			if model.InputImage == "required" {
				offer.Note = "Требуется исходное изображение"
			}
			offers = append(offers, offer)
		}
	}
	return offers, nil
}
