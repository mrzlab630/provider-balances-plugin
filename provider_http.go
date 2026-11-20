package main

import (
	"context"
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
		return nil, nil, errs.unauthorized
	case status == http.StatusForbidden:
		return nil, nil, errs.forbidden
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
