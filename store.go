package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

type provider struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	URL            string `json:"url"`
	APIType        string `json:"api_type"`
	AuthMode       string `json:"auth_mode"`
	Token          string `json:"token"`
	UserID         string `json:"user_id"`
	WorkspaceID    string `json:"workspace_id,omitempty"`
	Currency       string `json:"currency"`
	CustomCurrency string `json:"custom_currency,omitempty"`
	AutoRefresh    bool   `json:"auto_refresh"`
	RefreshCookie  string `json:"refresh_cookie,omitempty"`
	// RefreshCookieHeader keeps the complete Cookie header when the provider
	// needs auxiliary browser cookies (for example, a Cloudflare clearance)
	// alongside new_api_refresh. It is never returned in providerView.
	RefreshCookieHeader string     `json:"refresh_cookie_header,omitempty"`
	TokenExpiresAt      int64      `json:"token_expires_at,omitempty"`
	TokenRefreshedAt    *time.Time `json:"token_refreshed_at,omitempty"`
	Balance             *balance   `json:"balance,omitempty"`
	LastError           string     `json:"last_error,omitempty"`
	AttemptedAt         *time.Time `json:"attempted_at,omitempty"`
}

type providerView struct {
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	URL              string     `json:"url"`
	APIType          string     `json:"api_type"`
	AuthMode         string     `json:"auth_mode"`
	HasToken         bool       `json:"has_token"`
	UserID           string     `json:"user_id"`
	WorkspaceID      string     `json:"workspace_id,omitempty"`
	Currency         string     `json:"currency"`
	CustomCurrency   string     `json:"custom_currency,omitempty"`
	AutoRefresh      bool       `json:"auto_refresh"`
	HasRefreshCookie bool       `json:"has_refresh_cookie"`
	TokenExpiresAt   int64      `json:"token_expires_at,omitempty"`
	TokenRefreshedAt *time.Time `json:"token_refreshed_at,omitempty"`
	Balance          *balance   `json:"balance,omitempty"`
	LastError        string     `json:"last_error,omitempty"`
	AttemptedAt      *time.Time `json:"attempted_at,omitempty"`
	Refreshing       bool       `json:"refreshing"`
}

// maxDataFileSize bounds the data file for both reading and writing. 100
// providers with maximum-length plain credentials fit; persist rejects anything
// larger, so a save can never produce a file that fails to load after a restart.
// It is a variable only so tests can lower it.
var maxDataFileSize int64 = 8 << 20

type providerStore struct {
	mu            sync.Mutex
	path          string
	cliConfigFile string
	providers     []provider
	busy          map[string]bool
	renewing      map[string]bool
	renewDone     map[string]chan struct{}
	retryAt       map[string]time.Time
	revisions     map[string]uint64
}

func openStore(path string) (*providerStore, error) {
	store := &providerStore{path: path, providers: []provider{}, busy: map[string]bool{}, renewing: map[string]bool{}, renewDone: map[string]chan struct{}{}, retryAt: map[string]time.Time{}, revisions: map[string]uint64{}}
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return store, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxDataFileSize {
		return nil, errors.New("cannot read provider balance data file")
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return nil, errors.New("cannot secure provider balance data file")
	}
	raw, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(raw, &store.providers) != nil {
		return nil, errors.New("invalid provider balance data file")
	}
	if store.providers == nil {
		store.providers = []provider{}
	}
	for i := range store.providers {
		store.providers[i].APIType = normalizedAPIType(store.providers[i].APIType)
		if store.providers[i].AuthMode == "bearer" && store.providers[i].TokenExpiresAt == 0 {
			store.providers[i].TokenExpiresAt = bearerExpiry(store.providers[i].Token)
		}
	}
	return store, nil
}

func (store *providerStore) persist(providers []provider) error {
	raw, err := json.MarshalIndent(providers, "", "  ")
	if err != nil {
		return errors.New("Не удалось сохранить настройки")
	}
	// Never write a file that openStore would refuse after a restart.
	if int64(len(raw)) > maxDataFileSize {
		return errors.New("Слишком много данных поставщиков: файл настроек превысил бы 8 МиБ. Удалите лишних поставщиков или сократите токены/cookies")
	}
	dir := filepath.Dir(store.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return errors.New("Не удалось создать каталог настроек")
	}
	f, err := os.CreateTemp(dir, ".provider-balances-*")
	if err != nil {
		return errors.New("Не удалось создать файл настроек")
	}
	defer os.Remove(f.Name())
	_, errWrite := f.Write(raw)
	errSync := f.Sync()
	errClose := f.Close()
	if errWrite != nil || errSync != nil || errClose != nil || os.Rename(f.Name(), store.path) != nil {
		return errors.New("Не удалось сохранить настройки на диск")
	}
	store.providers = providers
	return nil
}

func (store *providerStore) view(p provider) providerView {
	display := p.Balance
	if display != nil && display.Unit != "quota" && display.Unit != "tokens" && p.Currency != "" {
		copy := *display
		copy.DisplayUnit = p.Currency
		if p.Currency == "CUSTOM" {
			copy.DisplayUnit = p.CustomCurrency
		}
		display = &copy
	}
	return providerView{ID: p.ID, Name: p.Name, URL: p.URL, APIType: normalizedAPIType(p.APIType), AuthMode: p.AuthMode, HasToken: p.Token != "", UserID: p.UserID, WorkspaceID: p.WorkspaceID, Currency: p.Currency, CustomCurrency: p.CustomCurrency, AutoRefresh: p.AutoRefresh, HasRefreshCookie: p.RefreshCookie != "", TokenExpiresAt: p.TokenExpiresAt, TokenRefreshedAt: p.TokenRefreshedAt, Balance: display, LastError: p.LastError, AttemptedAt: p.AttemptedAt, Refreshing: store.busy[p.ID]}
}

func (store *providerStore) list() []providerView {
	store.mu.Lock()
	defer store.mu.Unlock()
	views := make([]providerView, 0, len(store.providers))
	for _, p := range store.providers {
		views = append(views, store.view(p))
	}
	return views
}

var (
	errProviderNotFound = errors.New("Поставщик не найден")
	errSettingsChanged  = errors.New("Настройки изменились во время запроса. Повторите проверку")
	errRenewSkipped     = errors.New("Автообновление отложено")
)

// supportedCurrencies are the codes offered by the currency selector in
// web/index.html (a test keeps both lists identical).
var supportedCurrencies = strings.Fields("USD EUR RUB CNY GBP JPY KRW INR UAH KZT BYN TRY AED SAR ILS CHF CAD AUD NZD SGD HKD TWD VND THB IDR MYR PHP BRL MXN PLN CZK SEK NOK DKK ZAR USDT USDC DAI BTC ETH TON SOL BNB TRX XRP LTC DOGE XMR BCH")

// indexOf returns the position of provider id or -1. Callers hold store.mu.
func (store *providerStore) indexOf(id string) int {
	return slices.IndexFunc(store.providers, func(p provider) bool { return p.ID == id })
}

// unchangedIndex returns the position of provider id, or -1 if it was removed
// or edited after revision was read. Callers hold store.mu.
func (store *providerStore) unchangedIndex(id string, revision uint64) int {
	if store.revisions[id] != revision {
		return -1
	}
	return store.indexOf(id)
}

// replaceAt persists the providers with p at index. Callers hold store.mu.
func (store *providerStore) replaceAt(index int, p provider) error {
	next := slices.Clone(store.providers)
	next[index] = p
	return store.persist(next)
}

func (store *providerStore) save(p provider) (providerView, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.renewing[p.ID] {
		return providerView{}, errors.New("Токен сейчас обновляется. Дождитесь завершения и повторите сохранение")
	}
	if err := normalizeProviderInput(&p); err != nil {
		return providerView{}, err
	}
	index := store.indexOf(p.ID)
	if p.ID != "" && index < 0 {
		return providerView{}, errors.New("Поставщик не найден; обновите страницу")
	}
	if index >= 0 {
		inheritSavedState(&p, store.providers[index])
	} else {
		if len(store.providers) >= 100 {
			return providerView{}, errors.New("Можно добавить до 100 поставщиков")
		}
		id := make([]byte, 12)
		if _, err := rand.Read(id); err != nil {
			return providerView{}, errors.New("Не удалось создать ID поставщика")
		}
		p.ID = hex.EncodeToString(id)
	}
	if err := finalizeCredentials(&p); err != nil {
		return providerView{}, err
	}
	if p.AuthMode == authModeCLIConfig {
		if _, err := readOpenUncensoredKey(store.cliConfigFile); err != nil {
			return providerView{}, err
		}
	}
	var err error
	if index < 0 {
		err = store.persist(append(slices.Clone(store.providers), p))
	} else {
		err = store.replaceAt(index, p)
	}
	if err != nil {
		return providerView{}, err
	}
	store.revisions[p.ID]++
	delete(store.retryAt, p.ID)
	return store.view(p), nil
}

// normalizeProviderInput validates and normalizes the editable fields sent by
// the editor, before they are merged with the saved record.
func normalizeProviderInput(p *provider) error {
	p.Name, p.Token, p.UserID = strings.TrimSpace(p.Name), strings.TrimSpace(p.Token), strings.TrimSpace(p.UserID)
	p.APIType = normalizedAPIType(strings.TrimSpace(p.APIType))
	if p.APIType != apiTypeOrcaRouter {
		p.WorkspaceID = ""
	}
	switch p.APIType {
	case apiTypeNewAPI:
	case apiTypeAnyModel:
		if p.AuthMode != "cookie" {
			return errors.New("Для AnyModel нужна авторизация Cookie сессии")
		}
		if p.AutoRefresh || p.RefreshCookie != "" || p.UserID != "" {
			return errors.New("Для AnyModel не используются New-Api-User и автообновление Bearer New API")
		}
	case apiTypeTooken:
		if p.AuthMode != "bearer" {
			return errTookenAuthMode
		}
		if p.UserID != "" {
			return errors.New("Для tooken.club поле New-Api-User не используется")
		}
		if strings.TrimSpace(p.URL) == "" {
			p.URL = tookenURL
		}
	case apiTypeOrcaRouter:
		if p.AuthMode != "cookie" {
			return errOrcaRouterAuthMode
		}
		if p.AutoRefresh || p.RefreshCookie != "" {
			return errors.New("Для OrcaRouter укажите Workspace ID, New-Api-User и Cookie сессии")
		}
		p.WorkspaceID = strings.TrimSpace(p.WorkspaceID)
		if id, err := strconv.ParseUint(p.WorkspaceID, 10, 64); err != nil || id == 0 || len(p.WorkspaceID) > 20 {
			return errors.New("Workspace ID OrcaRouter должен быть положительным числом из заголовка X-Workspace-Id")
		}
		if strings.TrimSpace(p.URL) == "" {
			p.URL = orcaRouterURL
		}
	case apiTypeOpenUncensored:
		if p.AuthMode == "" {
			p.AuthMode = authModeCLIConfig
			if p.Token != "" {
				p.AuthMode = authModeAPIKey
			}
		}
		if p.AuthMode != authModeAPIKey && p.AuthMode != authModeCLIConfig {
			return errors.New("Выберите источник API-ключа OpenUncensored")
		}
		if p.AutoRefresh || p.RefreshCookie != "" || p.UserID != "" || (p.AuthMode == authModeCLIConfig && p.Token != "") {
			return errors.New("Укажите API-ключ OpenUncensored вручную или выберите ключ из конфигурации CLIProxyAPI")
		}
		if strings.TrimSpace(p.URL) == "" {
			p.URL = openUncensoredURL
		}
	default:
		return errors.New("Выберите поддерживаемый тип поставщика")
	}
	if p.AuthMode != "bearer" && p.AutoRefresh {
		return errors.New("Автообновление доступно для Bearer-токена")
	}
	if p.RefreshCookie != "" {
		var err error
		p.RefreshCookie, p.RefreshCookieHeader, err = normalizeRefreshCookieInput(p.RefreshCookie)
		if err != nil {
			return err
		}
	}
	p.Currency = strings.ToUpper(strings.TrimSpace(p.Currency))
	p.CustomCurrency = strings.TrimSpace(p.CustomCurrency)
	if p.Currency == "AUTO" {
		p.Currency = ""
	}
	if p.Currency != "" && p.Currency != "CUSTOM" && !slices.Contains(supportedCurrencies, p.Currency) {
		return errors.New("Выберите валюту из списка или вариант «Своя валюта»")
	}
	if p.Currency == "CUSTOM" {
		if p.CustomCurrency == "" || utf8.RuneCountInString(p.CustomCurrency) > 24 || strings.IndexFunc(p.CustomCurrency, unicode.IsControl) >= 0 {
			return errors.New("Укажите своё обозначение валюты (до 24 символов, без переносов строк)")
		}
	} else {
		p.CustomCurrency = ""
	}
	if p.Name == "" || utf8.RuneCountInString(p.Name) > 200 {
		return errors.New("Укажите имя поставщика (до 200 символов)")
	}
	var err error
	if p.URL, err = normalizeURL(p.URL); err != nil {
		return err
	}
	if p.APIType == apiTypeTooken && p.URL != tookenURL {
		return errors.New("Для tooken.club укажите https://tooken.club")
	}
	if p.APIType == apiTypeOrcaRouter && p.URL != orcaRouterURL {
		return errors.New("Для OrcaRouter укажите " + orcaRouterURL)
	}
	if p.APIType == apiTypeOpenUncensored {
		if p.URL != openUncensoredURL {
			return errors.New("Для OpenUncensored укажите " + openUncensoredURL)
		}
		if len(p.Token) > 16384 || strings.ContainsAny(p.Token, "\r\n") {
			return errors.New("Скопируйте значение API-ключа OpenUncensored без переносов строк")
		}
		return nil
	}
	if p.AuthMode != "bearer" && p.AuthMode != "cookie" {
		return errors.New("Выберите способ авторизации")
	}
	if p.UserID != "" || p.APIType == apiTypeOrcaRouter {
		if id, err := strconv.ParseUint(p.UserID, 10, 63); err != nil || id == 0 {
			if p.APIType == apiTypeOrcaRouter {
				return errOrcaRouterUserID
			}
			return errors.New("New-Api-User должен быть положительным числом")
		}
	}
	if len(p.Token) > 16384 || strings.ContainsAny(p.Token, "\r\n") {
		return errors.New("Скопируйте только значение токена или Cookie без переносов строк")
	}
	if p.AuthMode == "bearer" {
		p.Token = trimPrefixFold(p.Token, "bearer ")
	} else {
		p.Token = trimPrefixFold(p.Token, "cookie:")
	}
	return nil
}

// inheritSavedState keeps saved credentials, token expiry and the cached
// balance when the edit does not change the identity they belong to; blank
// credential fields in the editor mean "keep the saved value".
func inheritSavedState(p *provider, old provider) {
	if p.APIType != normalizedAPIType(old.APIType) || p.URL != old.URL || p.WorkspaceID != old.WorkspaceID {
		return
	}
	if p.APIType == apiTypeOrcaRouter && old.UserID != "" && p.UserID != old.UserID {
		return
	}
	if p.Token == "" && p.AuthMode == old.AuthMode {
		p.Token = old.Token
	}
	if p.AutoRefresh && p.RefreshCookie == "" && old.AuthMode == "bearer" && p.UserID == old.UserID {
		p.RefreshCookie = old.RefreshCookie
		p.RefreshCookieHeader = old.RefreshCookieHeader
	}
	if p.Token != old.Token || p.AuthMode != old.AuthMode {
		return
	}
	p.TokenRefreshedAt = old.TokenRefreshedAt
	p.TokenExpiresAt = old.TokenExpiresAt
	if p.UserID == old.UserID {
		p.Balance, p.LastError, p.AttemptedAt = old.Balance, old.LastError, old.AttemptedAt
	}
}

// finalizeCredentials applies the checks that depend on the merged record.
func finalizeCredentials(p *provider) error {
	if p.APIType == apiTypeOpenUncensored {
		if p.AuthMode == authModeAPIKey && p.Token == "" {
			return errOpenUncensoredKey
		}
		return nil
	}
	if p.AutoRefresh && p.RefreshCookie == "" {
		return errors.New("Для автообновления нужна cookie new_api_refresh. При изменении URL или пользователя введите её заново")
	}
	if !p.AutoRefresh {
		p.RefreshCookie = ""
		p.RefreshCookieHeader = ""
	}
	if p.TokenExpiresAt == 0 && p.AuthMode == "bearer" {
		p.TokenExpiresAt = bearerExpiry(p.Token)
	}
	if p.APIType == apiTypeOrcaRouter && !hasValidCookie(p.Token, "session") {
		return errors.New("Для OrcaRouter скопируйте заголовок Cookie с непустой cookie session из запроса billing-alerts для этого Workspace ID")
	}
	if p.Token == "" && !p.AutoRefresh {
		return errors.New("Укажите токен/cookie. При изменении URL или типа авторизации введите его заново")
	}
	if p.APIType == apiTypeAnyModel {
		return validateAnyModelCookie(p.Token)
	}
	return nil
}

func (store *providerStore) remove(id string) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	index := store.indexOf(id)
	if index < 0 {
		return errProviderNotFound
	}
	if err := store.persist(slices.Delete(slices.Clone(store.providers), index, index+1)); err != nil {
		return err
	}
	store.revisions[id]++
	delete(store.retryAt, id)
	return nil
}

func (store *providerStore) refresh(ctx context.Context, id string) (providerView, int, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	for {
		store.mu.Lock()
		index := store.indexOf(id)
		if index < 0 {
			store.mu.Unlock()
			return providerView{}, 404, errProviderNotFound
		}
		if store.busy[id] {
			store.mu.Unlock()
			return providerView{}, 409, errors.New("Проверка баланса уже выполняется")
		}
		if store.renewing[id] {
			done := store.renewDone[id]
			store.mu.Unlock()
			if done == nil {
				return providerView{}, 409, errors.New("Токен сейчас обновляется. Повторите проверку")
			}
			select {
			case <-done:
				continue
			case <-ctx.Done():
				return providerView{}, 409, errors.New("Токен сейчас обновляется. Повторите проверку")
			}
		}
		store.busy[id] = true
		p, revision := store.providers[index], store.revisions[id]
		cliConfigFile := store.cliConfigFile
		store.mu.Unlock()
		// A single deadline covers renewal, one authorization retry and balance/status.
		renewed := false
		var result *balance
		var errFetch error
		if p.AutoRefresh && p.AuthMode == "bearer" && needsBearerRefresh(p) {
			p, errFetch = store.renewBearer(ctx, id, revision)
			renewed = true
		}
		if errFetch == nil {
			if p.APIType == apiTypeOpenUncensored && p.AuthMode == authModeCLIConfig {
				var key string
				key, errFetch = readOpenUncensoredKey(cliConfigFile)
				if errFetch == nil {
					result, errFetch = fetchOpenUncensoredBalance(ctx, key)
				}
			} else {
				result, errFetch = fetchBalance(ctx, p)
			}
		}
		rejected := errors.Is(errFetch, errAuthorization) || errors.Is(errFetch, errTookenAuthorization)
		if rejected && p.AutoRefresh && p.AuthMode == "bearer" && !renewed {
			p, errFetch = store.renewBearer(ctx, id, revision)
			if errFetch == nil {
				result, errFetch = fetchBalance(ctx, p)
			}
		}
		store.mu.Lock()
		defer store.mu.Unlock()
		delete(store.busy, id)
		index = store.unchangedIndex(id, revision)
		if index < 0 {
			return providerView{}, 409, errSettingsChanged
		}
		now := time.Now().UTC()
		p.AttemptedAt, p.LastError = &now, ""
		if errFetch != nil {
			p.LastError = errFetch.Error()
		} else {
			p.Balance = result
		}
		if err := store.replaceAt(index, p); err != nil {
			return providerView{}, 500, err
		}
		return store.view(p), 200, nil
	}
}

// autoRefreshInterval is deliberately shorter than the one-minute expiry
// safety window. The worker only wakes up here. It sends a request when a
// provider actually needs a new access token.
const autoRefreshInterval = 30 * time.Second

const unknownExpiryRefreshInterval = 10 * time.Minute

const backgroundRefreshRetryDelay = 5 * time.Minute

// autoRefreshLoop keeps short-lived Bearer tokens and one-time refresh cookies
// rotating even when nobody opens the balances page. A refresh session still
// has the lifetime chosen by the provider, so this cannot extend a revoked or
// expired login session.
func (store *providerStore) autoRefreshLoop(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	store.autoRefreshOnce(ctx)
	ticker := time.NewTicker(autoRefreshInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			store.autoRefreshOnce(ctx)
		}
	}
}

func (store *providerStore) autoRefreshOnce(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	type candidate struct {
		id       string
		revision uint64
	}
	store.mu.Lock()
	candidates := make([]candidate, 0, len(store.providers))
	now := time.Now()
	for _, p := range store.providers {
		if p.AutoRefresh && p.AuthMode == "bearer" && needsBackgroundBearerRefresh(p) && !store.busy[p.ID] && !store.renewing[p.ID] && !now.Before(store.retryAt[p.ID]) {
			candidates = append(candidates, candidate{id: p.ID, revision: store.revisions[p.ID]})
		}
	}
	store.mu.Unlock()

	for _, item := range candidates {
		if ctx.Err() != nil {
			return
		}
		if _, err := store.renewBearerBackground(ctx, item.id, item.revision); err != nil {
			if errors.Is(err, errRenewSkipped) || errors.Is(err, errSettingsChanged) {
				continue
			}
			store.mu.Lock()
			if store.retryAt == nil {
				store.retryAt = make(map[string]time.Time)
			}
			store.retryAt[item.id] = time.Now().Add(backgroundRefreshRetryDelay)
			store.mu.Unlock()
			continue
		}
		store.mu.Lock()
		delete(store.retryAt, item.id)
		store.mu.Unlock()
	}
}

func needsBackgroundBearerRefresh(p provider) bool {
	if needsBearerRefresh(p) {
		return true
	}
	if p.TokenExpiresAt > 0 {
		return false
	}
	if p.TokenRefreshedAt == nil {
		// Start renewing Tooken dashboard sessions even when the saved token has no expiry hint.
		return p.APIType == apiTypeTooken
	}
	return p.TokenRefreshedAt.Add(unknownExpiryRefreshInterval).Before(time.Now())
}
