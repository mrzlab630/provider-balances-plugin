package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	apiTypeOpenUncensored = "openuncensored"
	openUncensoredURL     = "https://openuncensored.com"
	openUncensoredAPI     = "https://api.openuncensored.com"
	authModeAPIKey        = "api-key"
	authModeCLIConfig     = "cli-config"
)

var errOpenUncensoredKey = errors.New("Укажите API-ключ OpenUncensored или добавьте действующий ключ поставщика в конфигурацию CLIProxyAPI")

var openUncensoredErrors = responseErrors{
	network:      errors.New("Не удалось связаться с OpenUncensored"),
	unauthorized: errors.New("OpenUncensored отклонил API-ключ. Проверьте ключ поставщика"),
	forbidden:    errors.New("OpenUncensored отклонил API-ключ. Проверьте ключ поставщика"),
	rateLimited:  errors.New("OpenUncensored ограничил частоту запросов. Повторите позже"),
	redirect:     errors.New("OpenUncensored перенаправил запрос баланса"),
	status:       errors.New("OpenUncensored вернул ошибку проверки баланса"),
	invalid:      errors.New("В ответе OpenUncensored нет целочисленного поля credits_cents"),
}

func readOpenUncensoredKey(path string) (string, error) {
	if path == "" {
		return "", errOpenUncensoredKey
	}
	type keyEntry struct {
		Key      string `yaml:"api-key"`
		Disabled bool   `yaml:"disabled"`
		Weight   *int   `yaml:"weight"`
	}
	type group struct {
		Name       string     `yaml:"name"`
		BaseURL    string     `yaml:"base-url"`
		Disabled   bool       `yaml:"disabled"`
		Keys       []keyEntry `yaml:"keys"`
		APIEntries []keyEntry `yaml:"api-key-entries"`
	}
	var cfg struct {
		APIKeys   map[string][]group `yaml:"api-keys"`
		Providers []group            `yaml:"openai-compatibility"`
	}
	raw, err := os.ReadFile(path)
	if err != nil || yaml.Unmarshal(raw, &cfg) != nil {
		return "", errors.New("Не удалось прочитать конфигурацию поставщиков CLIProxyAPI")
	}
	for _, provider := range append(cfg.APIKeys["openai-compatibility"], cfg.Providers...) {
		if !strings.EqualFold(strings.TrimSpace(provider.Name), apiTypeOpenUncensored) || provider.Disabled {
			continue
		}
		base, err := normalizeURL(provider.BaseURL)
		if err != nil || (base != openUncensoredAPI && base != openUncensoredURL) {
			continue
		}
		for _, entry := range append(provider.Keys, provider.APIEntries...) {
			key := strings.TrimSpace(entry.Key)
			if key != "" && !entry.Disabled && (entry.Weight == nil || *entry.Weight > 0) {
				return key, nil
			}
		}
	}
	return "", errOpenUncensoredKey
}

func fetchOpenUncensoredBalance(ctx context.Context, key string) (*balance, error) {
	if key == "" {
		return nil, errOpenUncensoredKey
	}
	body, _ := json.Marshal(map[string]string{"key": key})
	req, err := newJSONRequest(ctx, http.MethodPost, openUncensoredURL+"/api/credits/balance", bytes.NewReader(body))
	if err != nil {
		return nil, errInvalidProviderURL
	}
	req.Header.Set("Content-Type", "application/json")
	raw, _, err := doProviderRequest(req, openUncensoredErrors)
	if err != nil {
		return nil, err
	}
	var reply struct {
		Cents *int64 `json:"credits_cents"`
	}
	if json.Unmarshal(raw, &reply) != nil || reply.Cents == nil {
		return nil, openUncensoredErrors.invalid
	}
	cents := float64(*reply.Cents)
	return &balance{Quota: cents, Amount: cents / 100, Unit: "USD", CheckedAt: time.Now().UTC()}, nil
}
