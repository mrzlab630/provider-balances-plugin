package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"
)

const orcaRouterURL = "https://www.orcarouter.ai"

var errOrcaRouterAuthMode = errors.New("Для OrcaRouter нужна авторизация Cookie сессии")
var errOrcaRouterUserID = errors.New("Укажите числовой New-Api-User из запроса OrcaRouter billing-alerts")

var orcaRouterErrors = responseErrors{
	network:      errors.New("Не удалось связаться с OrcaRouter. Проверьте сеть и доступность сайта"),
	unauthorized: errors.New("OrcaRouter не подтвердил авторизацию. Проверьте New-Api-User и актуальность Cookie из запроса billing-alerts"),
	forbidden:    errors.New("OrcaRouter отклонил запрос. Проверьте Workspace ID, New-Api-User и Cookie из запроса billing-alerts"),
	rateLimited:  errors.New("OrcaRouter ограничил частоту запросов. Повторите позже"),
	redirect:     errors.New("OrcaRouter перенаправил запрос. Войдите в OrcaRouter и обновите Cookie"),
	status:       errors.New("API OrcaRouter вернул ошибку. Проверьте Workspace ID и доступность сайта"),
	invalid:      errors.New("Получен некорректный ответ OrcaRouter. Ожидался JSON billing-alerts"),
}

func requestOrcaRouter(ctx context.Context, p provider, path string, errs responseErrors) ([]byte, error) {
	if p.AuthMode != "cookie" {
		return nil, errOrcaRouterAuthMode
	}
	if p.UserID == "" {
		return nil, errOrcaRouterUserID
	}
	req, err := newJSONRequest(ctx, http.MethodGet, orcaRouterURL+path, nil)
	if err != nil {
		return nil, errInvalidProviderURL
	}
	req.Header.Set("X-Workspace-Id", p.WorkspaceID)
	req.Header.Set("New-Api-User", p.UserID)
	req.Header.Set("Cookie", p.Token)
	raw, _, err := doProviderRequest(req, errs)
	return raw, err
}

func fetchOrcaRouterBalance(ctx context.Context, p provider) (*balance, error) {
	path := "/api/workspaces/" + url.PathEscape(p.WorkspaceID) + "/billing-alerts"
	raw, err := requestOrcaRouter(ctx, p, path, orcaRouterErrors)
	if err != nil {
		return nil, err
	}
	var reply struct {
		Success *bool `json:"success"`
		Data    struct {
			WalletDollars *float64 `json:"wallet_dollars"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &reply) != nil || reply.Success == nil {
		return nil, orcaRouterErrors.invalid
	}
	if !*reply.Success {
		return nil, orcaRouterErrors.forbidden
	}
	if reply.Data.WalletDollars == nil || !finite(*reply.Data.WalletDollars) {
		return nil, errors.New("В ответе OrcaRouter billing-alerts нет числового поля data.wallet_dollars")
	}
	amount := *reply.Data.WalletDollars
	return &balance{Quota: amount, Amount: amount, Unit: "USD", CheckedAt: time.Now().UTC()}, nil
}
