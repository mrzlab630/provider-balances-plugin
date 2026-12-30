package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

type orcaRouterPricingRow struct {
	newAPIPricingRow
	Context                int       `json:"context_length"`
	MaxOutput              int       `json:"max_completion_tokens"`
	OutputModalities       []string  `json:"output_modalities"`
	TokenUnit              string    `json:"token_unit"`
	PerCallUnit            string    `json:"per_call_unit"`
	RequiredTier           string    `json:"required_tier"`
	Locked                 bool      `json:"locked"`
	Routed                 bool      `json:"is_routed"`
	TieredPricing          bool      `json:"tiered_pricing"`
	TimedPricing           *struct{} `json:"timed_pricing"`
	DisplayPriceOverridden bool      `json:"display_price_overridden"`
}

func loadOrcaRouterPricing(ctx context.Context, account provider) pricingCatalog {
	const source = "OrcaRouter"
	if account.Token == "" {
		return finishCatalog(source, nil, "", errors.New("Добавьте OrcaRouter с Workspace ID, New-Api-User и Cookie в настройках"))
	}
	query := url.Values{"workspace_id": {account.WorkspaceID}}
	raw, err := requestOrcaRouter(ctx, account, "/api/pricing?"+query.Encode(), pricingErrors)
	if err != nil {
		return finishCatalog(source, nil, "", err)
	}
	offers, err := decodeOrcaRouterPricing(raw, account.WorkspaceID)
	return finishCatalog(source, offers, "Тарифы рабочего пространства с учётом его скидок.", err)
}

func decodeOrcaRouterPricing(raw []byte, workspaceID string) ([]modelOffer, error) {
	var reply struct {
		Success             bool                   `json:"success"`
		Data                []orcaRouterPricingRow `json:"data"`
		WorkspaceID         json.Number            `json:"workspace_id"`
		EffectiveGroupRatio *float64               `json:"effective_group_ratio"`
		WorkspaceDiscount   *float64               `json:"workspace_discount"`
		ModelDiscounts      map[string]*float64    `json:"model_discounts"`
	}
	if json.Unmarshal(raw, &reply) != nil || !reply.Success || reply.Data == nil {
		return nil, pricingErrors.invalid
	}
	requested, requestErr := strconv.ParseUint(workspaceID, 10, 64)
	returned, responseErr := strconv.ParseUint(reply.WorkspaceID.String(), 10, 64)
	if requestErr != nil || responseErr != nil || requested == 0 || returned != requested {
		return nil, errors.New("OrcaRouter не подтвердил Workspace ID каталога. Проверьте данные в настройках")
	}
	offers := make([]modelOffer, 0, len(reply.Data))
	for _, row := range reply.Data {
		if row.ID == "" {
			continue
		}
		discount := reply.WorkspaceDiscount
		if override := reply.ModelDiscounts[row.ID]; override != nil {
			discount = override
		}
		factor := orcaRouterMultiplier(reply.EffectiveGroupRatio) * orcaRouterMultiplier(discount)
		if row.Routed {
			// OrcaRouter publishes the effective rate for its managed routes.
			factor = 1
		}
		offers = append(offers, orcaRouterOffer(row, factor))
	}
	return offers, nil
}

func orcaRouterMultiplier(value *float64) float64 {
	if validPrice(value) && *value > 0 {
		return *value
	}
	return 1
}

func orcaRouterOffer(row orcaRouterPricingRow, factor float64) modelOffer {
	id := row.ID
	if _, name, ok := strings.Cut(id, "/"); ok && name != "" {
		id = name
	}
	offer := modelOffer{ID: row.ID, Model: modelName(id), Kind: "llm", Context: row.Context, MaxOutput: row.MaxOutput}
	row.pricingModelLabels.apply(&offer, false)
	switch {
	case slices.Contains(row.Endpoints, "openai-video"), slices.Contains(row.OutputModalities, "video"):
		offer.Kind = "video"
	case slices.Contains(row.Endpoints, "image-generation"), slices.Contains(row.OutputModalities, "image"), strings.HasPrefix(offer.Model, "imagen-"):
		offer.Kind = "image"
	case row.TokenUnit == "character", slices.Contains(row.OutputModalities, "audio") && !slices.Contains(row.OutputModalities, "text"):
		offer.Kind = "audio"
	}
	switch {
	case row.Locked || row.RequiredTier != "":
		offer.Note = "Доступ к модели зависит от уровня аккаунта"
	case row.TimedPricing != nil:
		offer.Note = "Тариф зависит от времени запроса"
	case row.TieredPricing || row.DisplayPriceOverridden:
		offer.Note = "Тариф зависит от параметров запроса"
	case row.TokenUnit != "" && row.TokenUnit != "token":
		offer.Note = "У модели другая единица тарификации"
	case row.QuotaType != nil && *row.QuotaType == 0 && offer.Kind != "llm":
		offer.Note = "Тариф зависит от типа данных запроса"
	}
	if offer.Note != "" {
		return offer
	}
	// The OrcaRouter console uses the input rate when no output multiplier is set.
	outputRatio := orcaRouterMultiplier(row.CompletionRatio)
	row.CompletionRatio = &outputRatio
	if row.CacheRatio != nil && *row.CacheRatio == 0 {
		row.CacheRatio = nil
	}
	offer = newAPIMeteredOffer(row.newAPIPricingRow, offer)
	if offer.Unit == "request" {
		switch row.PerCallUnit {
		case "second":
			offer.Unit = "second"
		case "image":
			offer.Unit = "image"
		case "", "request":
		default:
			offer.Price = nil
			offer.Note = "У модели другая единица тарификации"
		}
	}
	offer.Price = scaledPrice(offer.Price, factor)
	for i, rates := range offer.Rates {
		offer.Rates[i] = scaledTokenPrice(rates, factor)
	}
	return offer
}
