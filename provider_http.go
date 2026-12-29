package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

// maxResponseBytes bounds every provider response body that is decoded.
const maxResponseBytes = 1 << 20

// providerClient sends all requests to providers. Redirects are never followed,
// so credentials cannot be forwarded to a redirected URL.
var providerClient = &http.Client{
	Timeout:       20 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

var errInvalidProviderURL = errors.New("Некорректный URL поставщика")

// responseErrors holds the provider-specific messages for failed requests.
// Response bodies are never included in errors.
type responseErrors struct {
	network, unauthorized, forbidden, rateLimited, redirect, status, invalid error
	// rejections explains 401/403 replies by the "code" field of their JSON
	// body (sent by current New API versions). Without a known code, or when
	// nil, the generic unauthorized/forbidden error is returned.
	rejections map[string]string
}

// rejection is a 401/403 reply that carries the provider's error code. It
// unwraps to the generic error for that status, so errors.Is(err,
// errAuthorization) still holds and a rejected Bearer token is still renewed.
type rejection struct {
	code, message string
	generic       error
}

func (r *rejection) Error() string { return r.message }
func (r *rejection) Unwrap() error { return r.generic }

// explainRejection returns the provider's explanation of a 401/403 reply, or
// generic when the reply carries no error code.
func (errs responseErrors) explainRejection(body io.Reader, generic error) error {
	if errs.rejections == nil {
		return generic
	}
	raw, err := io.ReadAll(io.LimitReader(body, 64<<10))
	var reply struct {
		Code string `json:"code"`
	}
	if err != nil || json.Unmarshal(raw, &reply) != nil || reply.Code == "" {
		return generic
	}
	message, known := errs.rejections[reply.Code]
	if !known {
		message = generic.Error()
	}
	return &rejection{code: reply.Code, message: message, generic: generic}
}

// newJSONRequest builds a provider request that expects a JSON response.
func newJSONRequest(ctx context.Context, method, url string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	return req, nil
}

// doProviderRequest returns the body (at most maxResponseBytes) and cookies of
// a 2xx response; any other outcome becomes the matching message in errs.
func doProviderRequest(req *http.Request, errs responseErrors) ([]byte, []*http.Cookie, error) {
	response, err := providerClient.Do(req)
	if err != nil {
		return nil, nil, errs.network
	}
	defer response.Body.Close()
	switch status := response.StatusCode; {
	case status == http.StatusUnauthorized:
		return nil, nil, errs.explainRejection(response.Body, errs.unauthorized)
	case status == http.StatusForbidden:
		return nil, nil, errs.explainRejection(response.Body, errs.forbidden)
	case status == http.StatusTooManyRequests:
		return nil, nil, errs.rateLimited
	case status >= 300 && status < 400:
		return nil, nil, errs.redirect
	case status < 200 || status >= 300:
		return nil, nil, errs.status
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil || len(body) > maxResponseBytes {
		return nil, nil, errs.invalid
	}
	return body, response.Cookies(), nil
}

// parseCookieHeader returns the valid cookies of a Cookie request header.
func parseCookieHeader(header string) []*http.Cookie {
	return (&http.Request{Header: http.Header{"Cookie": {header}}}).Cookies()
}

func hasValidCookie(header, name string) bool {
	for _, cookie := range parseCookieHeader(header) {
		if cookie.Name == name {
			return cookie.Value != "" && cookie.Valid() == nil
		}
	}
	return false
}

// withCookie returns a Cookie request header with every cookie called name set
// to value (appended if absent), keeping the other cookies, such as a WAF
// clearance, in order. An empty value removes the cookie instead.
func withCookie(header, name, value string) string {
	cookies := parseCookieHeader(header)
	parts := make([]string, 0, len(cookies)+1)
	found := false
	for _, cookie := range cookies {
		switch {
		case cookie.Name != name:
			parts = append(parts, cookie.Name+"="+cookie.Value)
		case value != "":
			parts = append(parts, name+"="+value)
			found = true
		}
	}
	if value != "" && !found {
		parts = append(parts, name+"="+value)
	}
	return strings.Join(parts, "; ")
}

// trimPrefixFold removes a case-insensitive prefix such as "Bearer " or
// "Cookie:" that users copy together with a header value.
func trimPrefixFold(value, prefix string) string {
	if len(value) >= len(prefix) && strings.EqualFold(value[:len(prefix)], prefix) {
		return strings.TrimSpace(value[len(prefix):])
	}
	return value
}
