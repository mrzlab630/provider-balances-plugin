package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

const tookenURL = "https://tooken.club"

var errTookenAuthMode = errors.New("Для tooken.club нужен Bearer-токен из личного кабинета")
var errTookenAuthorization = errors.New("tooken.club отклонил Bearer-токен. Войдите в личный кабинет и обновите токен")

var tookenErrors = responseErrors{
	network:      errors.New("Не удалось связаться с tooken.club. Проверьте сеть и доступность сайта"),
	unauthorized: errTookenAuthorization,
	forbidden:    errTookenAuthorization,
	rateLimited:  errors.New("tooken.club ограничил частоту запросов. Повторите позже"),
	redirect:     errors.New("tooken.club перенаправляет запрос к /api/club/keys"),
	status:       errors.New("API tooken.club вернул ошибку. Проверьте доступность сайта"),
	invalid:      errors.New("Получен некорректный ответ tooken.club. Ожидался JSON /api/club/keys"),
}

func fetchTookenBalance(ctx context.Context, p provider) (*balance, error) {
	if p.AuthMode != "bearer" {
		return nil, errTookenAuthMode
	}
	req, err := newJSONRequest(ctx, http.MethodGet, p.URL+"/api/club/keys", nil)
	if err != nil {
		return nil, errInvalidProviderURL
	}
	req.Header.Set("Authorization", "Bearer "+p.Token)
	req.Header.Set("Content-Type", "application/json")
	raw, _, err := doProviderRequest(req, tookenErrors)
	if err != nil {
		return nil, err
	}
	var reply struct {
		Success *bool `json:"success"`
		Data    struct {
			Balance *float64 `json:"balance"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &reply) != nil || reply.Success == nil {
		return nil, tookenErrors.invalid
	}
	if !*reply.Success {
		return nil, errTookenAuthorization
	}
	if reply.Data.Balance == nil || !finite(*reply.Data.Balance) {
		return nil, errors.New("В ответе tooken.club /api/club/keys нет числового поля data.balance")
	}
	amount := *reply.Data.Balance
	return &balance{Quota: amount, Amount: amount, Unit: "units", CheckedAt: time.Now().UTC()}, nil
}
