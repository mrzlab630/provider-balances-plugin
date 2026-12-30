package main

import "testing"

func TestUncensoredPricingLabelsAndExactVariants(t *testing.T) {
	open, err := decodeOpenUncensoredTextPricing([]byte(`{"data":[
		{"id":"deepseek-rsi","owned_by":"openuncensored"},
		{"id":"deepseek-v4.1-flash-1214-uncensored","owned_by":"deepseek"},
		{"id":"cyberheabsy","owned_by":"heabsy"},
		{"id":"opt-out","uncensored":false}
	]}`))
	if err != nil || len(open) != 4 || !open[0].Uncensored || !open[2].Uncensored || open[3].Uncensored {
		t.Fatalf("unexpected OpenUncensored text offers: %+v, %v", open, err)
	}

	tooken, err := decodeTookenPricing([]byte(`{"success":true,"data":{"models":[
		{"id":"deepseek/deepseek-v4.1-flash-1214-uncensored","rates":[1,2]},
		{"id":"deepseek/deepseek-v4.1-flash-1214","rates":[1,2]},
		{"id":"openuncensored/deepseek-rsi","rates":[1,2]},
		{"id":"unrelated/deepseek-rsi","rates":[1,2]},
		{"id":"deepseek-rsi","uncensored":false,"rates":[1,2]},
		{"id":"provider-model","display_name":"Example Heretic","rates":[1,2]}
	]}}`))
	if err != nil || len(tooken) != 6 {
		t.Fatalf("unexpected tooken offers: %+v, %v", tooken, err)
	}
	matchUncensoredTextVariants([]pricingCatalog{{Offers: tooken}}, open)
	for i, want := range []bool{true, false, true, false, false, true} {
		if tooken[i].Uncensored != want {
			t.Errorf("%s uncensored = %t, want %t", tooken[i].ID, tooken[i].Uncensored, want)
		}
	}
	if tooken[0].Model != open[1].Model || tooken[0].ID != "deepseek/deepseek-v4.1-flash-1214-uncensored" {
		t.Errorf("exact variant did not group or upstream ID changed: %+v", tooken[0])
	}
}

func TestUncensoredMediaAndProviderTags(t *testing.T) {
	images, err := decodeOpenUncensoredImagePricing([]byte(`{"data":[
		{"id":"chroma","tags":["photo","uncensored"],"price_per_image_usd":0.01},
		{"id":"seedream-edit","tags":["photo","edit"],"price_per_image_usd":0.02}
	]}`))
	if err != nil || len(images) != 2 || !images[0].Uncensored || images[1].Uncensored {
		t.Fatalf("unexpected image labels: %+v, %v", images, err)
	}
	videos, err := decodeOpenUncensoredVideoPricing([]byte(`{"data":[
		{"id":"wan-enhanced","description":"Animates an image. An uncensored version of Wan.","prices":[{"seconds":5,"usd":0.2}]},
		{"id":"wan-base","description":"This is not an uncensored version.","prices":[{"seconds":5,"usd":0.2}]}
	]}`))
	if err != nil || len(videos) != 2 || !videos[0].Uncensored || videos[1].Uncensored {
		t.Fatalf("unexpected video labels: %+v, %v", videos, err)
	}
	offers, err := decodeNewAPIPricing([]byte(`{"success":true,"data":[
		{"model_name":"neutral-id","tags":"art, uncensored"},
		{"model_name":"standard","tags":"open-weights,less-restricted,spicy,nsfw"},
		{"model_name":"non-uncensored"}
	]}`))
	if err != nil || len(offers) != 3 || !offers[0].Uncensored || offers[1].Uncensored || offers[2].Uncensored {
		t.Fatalf("unexpected New API labels: %+v, %v", offers, err)
	}
}
