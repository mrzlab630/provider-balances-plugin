package main

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
)

type pricingModelLabels struct {
	Tags        json.RawMessage `json:"tags"`
	Name        string          `json:"name"`
	DisplayName string          `json:"display_name"`
	Description string          `json:"description"`
	Uncensored  *bool           `json:"uncensored"`
}

// Match an affirmative model description like the one published for Wan 2.2
// Enhanced. Mentions elsewhere can refer to an alternative or a restriction.
var uncensoredDescription = regexp.MustCompile(`(?i)(?:^|[.!?]\s+)(?:an?\s+|the\s+)?uncensored\s+(?:version|variant|model|derivative|fine[- ]?tune)\b`)

func (labels pricingModelLabels) apply(offer *modelOffer, catalogDeclaresUncensored bool) {
	if labels.Uncensored != nil {
		offer.Uncensored = *labels.Uncensored
		offer.explicitlyCensored = !*labels.Uncensored
		return
	}
	id := offer.ID[strings.LastIndex(offer.ID, "/")+1:]
	offer.Uncensored = catalogDeclaresUncensored ||
		hasUncensoredVariantName(id) || hasUncensoredVariantName(labels.Name) || hasUncensoredVariantName(labels.DisplayName) ||
		hasUncensoredTag(labels.Tags) || uncensoredDescription.MatchString(strings.TrimSpace(labels.Description))
}

func hasUncensoredVariantName(name string) bool {
	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for i, word := range words {
		switch word {
		case "uncensored", "uncensured", "abliterated", "heretic", "derestricted", "unshackled":
			if i == 0 || (words[i-1] != "not" && words[i-1] != "non") {
				return true
			}
		}
	}
	return false
}

func hasUncensoredTag(raw json.RawMessage) bool {
	var tags []string
	if json.Unmarshal(raw, &tags) != nil {
		var csv string
		if json.Unmarshal(raw, &csv) != nil {
			return false
		}
		tags = strings.Split(csv, ",")
	}
	for _, tag := range tags {
		switch strings.ToLower(strings.TrimSpace(tag)) {
		case "uncensored", "uncensured", "abliterated", "abliteration", "heretic", "derestricted", "unshackled", "без цензуры", "无审查", "無審查":
			return true
		}
	}
	return false
}

// The OpenUncensored text catalog identifies the model variants it serves.
// Match exact IDs and publisher-qualified IDs, preserving the upstream ID of
// each offer. Media tags can describe a provider's own moderation policy.
func matchUncensoredTextVariants(catalogs []pricingCatalog, reference []modelOffer) {
	names := make(map[string]string)
	for _, offer := range reference {
		if offer.Kind != "llm" || !offer.Uncensored {
			continue
		}
		id := modelName(offer.ID)
		names[id] = offer.Model
		if offer.publisher != "" {
			names[modelName(offer.publisher)+"/"+id] = offer.Model
		}
	}
	for _, catalog := range catalogs {
		for i := range catalog.Offers {
			offer := &catalog.Offers[i]
			model, known := names[modelName(offer.ID)]
			if offer.Kind == "llm" && known && !offer.explicitlyCensored {
				offer.Model = model
				offer.Uncensored = true
			}
		}
	}
}
