package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

const (
	apiTypeNewAPI   = "new-api"
	apiTypeAnyModel = "anymodel"
)

func normalizedAPIType(value string) string {
	if value == "" {
		return apiTypeNewAPI
	}
	return value
}

var anyModelErrors = responseErrors{
	network:      errors.New("Не удалось связаться с AnyModel: проверьте URL, сеть и сертификат"),
	unauthorized: errors.New("Сессия AnyModel истекла или отозвана. Войдите в личный кабинет и обновите Cookie с am_session"),
	forbidden:    errors.New("AnyModel отклонил доступ. Обновите Cookie из запроса /api/me; проверьте am_session и защитные cookies сайта"),
	rateLimited:  errors.New("AnyModel ограничил частоту запросов. Повторите позже"),
	redirect:     errors.New("AnyModel перенаправляет запрос. Проверьте URL сайта и обновите Cookie сессии"),
	status:       errors.New("API AnyModel вернул ошибку. Проверьте URL и доступность API"),
	invalid:      errors.New("Некорректный ответ AnyModel: ожидался JSON /api/me, возможна защита сайта"),
}

func validateAnyModelCookie(header string) error {
	for _, cookie := range parseCookieHeader(header) {
		if cookie.Name == "am_session" {
			if cookie.Value == "" || cookie.Valid() != nil {
				break
			}
			return nil
		}
	}
	return errors.New("Для AnyModel скопируйте заголовок Cookie из запроса /api/me с непустой cookie am_session")
}

func fetchAnyModelBalance(ctx context.Context, provider provider) (*balance, error) {
	if provider.AuthMode != "cookie" {
		return nil, errors.New("Для AnyModel нужна авторизация Cookie сессии")
	}
	req, err := newJSONRequest(ctx, http.MethodGet, provider.URL+"/api/me", nil)
	if err != nil {
		return nil, errors.New("Некорректный URL AnyModel")
	}
	req.Header.Set("Cookie", provider.Token)
	raw, _, err := doProviderRequest(req, anyModelErrors)
	if err != nil {
		return nil, err
	}
	// Decode only balances: /api/me also contains private user data and API keys.
	var data struct {
		Balance    *int64   `json:"balance"`
		BalanceUSD *float64 `json:"balanceUsd"`
	}
	if json.Unmarshal(raw, &data) != nil {
		return nil, anyModelErrors.invalid
	}
	if data.Balance == nil || data.BalanceUSD == nil || !finite(*data.BalanceUSD) {
		return nil, errors.New("В ответе AnyModel /api/me нет числовых полей balance и balanceUsd")
	}
	return &balance{
		Quota: float64(*data.Balance), Amount: *data.BalanceUSD, Unit: "USD",
		Tokens: data.Balance, CheckedAt: time.Now().UTC(),
	}, nil
}
