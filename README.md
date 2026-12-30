# Provider Balances for CLIProxyAPI

A C ABI plugin with a Russian-language interface for New API, AnyModel,
tooken.club, OrcaRouter and OpenUncensored balances. It compares model prices from
tooken.club, AnyModel, Byesu, NewAPI APIAW, OrcaRouter and OpenUncensored.
Version **0.10.0**, tested with CLIProxyAPI **8.1.35** on Linux amd64.

Source: [mrzlab630/provider-balances-plugin](https://github.com/mrzlab630/provider-balances-plugin).
See [CHANGELOG.md](CHANGELOG.md) for version history.

After installation, open `/v0/resource/plugins/provider-balances/balances`
on your CLIProxyAPI server. The page is also registered in the host resource menu.
Enter the CLIProxyAPI management key, select Settings, and add a provider with
its dashboard credentials. Click the wallet on the
Balances tab to refresh that provider. The page asks for the management key again
after a reload; it keeps the key only in browser memory.

Select the provider type when adding an account. Existing records without an
api_type field remain New API providers; their saved credentials and balances
continue to work. Changing a provider's API type requires re-entering its
credential and clears the cached balance.

## Model prices

Open **Цены моделей** to compare catalog prices from tooken.club, AnyModel,
Byesu, NewAPI APIAW, OrcaRouter and OpenUncensored. The tab loads the catalogs when opened.
Use **Обновить цены** to fetch current prices. Search by model or choose a model
type. Expand a result to see provider model IDs, routes or groups, unit rates, and available
limits and statistics. The ranking shows the lowest eligible quote and the
savings against the next distinct provider. Use the checkbox to require
comparable quotes from at least two providers.

Use **Только модели без цензуры (Uncensored)** to compare offers that carry
that label. The plugin checks published model tags, variant names and explicit
descriptions, including terms such as Abliterated and Heretic. It also uses
the OpenUncensored text catalog to identify the same model by its exact ID or
publisher-qualified ID across providers. Media offers use their own labels.
When the filter is on, only matching offers count toward the lowest price and
the comparison between providers.

The **Топ по семействам** section lists Claude Opus, Claude Fable, GPT Astra and
GPT Sol from newest to oldest by model version. Each version shows the lowest
quote for the selected request. Choose a version to open its provider tariffs.

For text, enter input and output tokens per request and optionally the share
of input read from cache. Token tariffs are shown in USD per million tokens.
The estimate includes input, output and cache reads. For video, enter the
duration in seconds. The comparison groups media quotes by model, billing unit
and reported resolution or image size. Offers whose reported limits rule out
the selected workload are excluded from the ranking.

The management endpoint `GET /v0/management/provider-balances/pricing` returns
the normalized catalogs and per-provider availability messages. Use the same
management key as the balances page. Provider credentials stay server-side.

- **tooken.club** uses `GET /api/club/models` with the saved Bearer token and
  falls back to the public `/api/club/catalog` with a notice when applicable.
- **AnyModel** uses `GET /api/me/models?kinds=llm,decision,image,video` with the
  saved session Cookie. It converts credits to USD using the account balance's
  reported credit and USD values. For image tariffs with scales, the comparison
  uses 1024 × 1024 and medium quality when offered.
- **Byesu** and **NewAPI APIAW** use their public `/api/pricing` catalogs and
  apply the published multiplier for each group. The calculator supports
  static, linear token and published media rates, including prompt-length and
  resolution tiers. Offers with other dynamic formulas appear with a pricing
  note. Quotes for video with a reference clip show the unit rate and require
  the reference duration for a total. Check which groups your key can use.
- **OrcaRouter** uses `GET /api/pricing?workspace_id=<id>` with the Workspace ID,
  `New-Api-User` and Cookie already saved for balance checks. When several
  workspaces are configured, the latest successful balance check takes precedence.
  Prices use the effective group ratio and the workspace or model discount.
  OrcaRouter's managed routes use their published rates. The comparison groups
  models by name and shows the full OrcaRouter IDs in the offer details.
  Models with timed, tiered or otherwise parameter-dependent rates appear
  with a note when a quote cannot be calculated.
- **OpenUncensored** uses the public endpoints for text, image and video from
  its [model catalog](https://openuncensored.com/models). Text rates are
  converted to USD per million tokens. Video quotes use the published total
  for the selected duration and resolution. Image edit offers with a surcharge
  for input images show the published rates without an estimated total.

## AnyModel

Select **AnyModel**, use https://anymodel.org as the website URL, and paste the
complete Cookie request header from GET /api/me in the signed-in dashboard
(DevTools → Network). It must include a nonempty am_session cookie. Auxiliary
cookies used by the site's browser protection can be included in the same
header. The optional Cookie: prefix is accepted.

The plugin reads balanceUsd directly as USD and balance as the remaining integer
token count. Both appear on the card: the money amount first and a separate
token line below it. No fixed token-to-dollar ratio is assumed, and the debt
field is not subtracted from either returned balance. Both values must be
present; zero and negative balances are supported. Only these two balance
fields are decoded from the response: user details and model API keys returned
by /api/me are never saved or returned by the plugin.

Cookie authentication is required. New-Api-User and New API's Bearer renewal
settings are hidden and are not used for AnyModel. There is no confirmed
AnyModel session-renewal integration: after expiry or revocation, sign in again
and replace the saved Cookie. Errors preserve the last successful USD and token
balances, including their timestamp. Redirects are rejected and response bodies
are never included in error messages.

The management API uses api_type: "anymodel" (or "new-api" for New API).
Successful AnyModel balances contain amount, unit: "USD", and tokens; quota
mirrors the raw token count. Manual currency selection still changes only the
money label and never the token count.

## tooken.club

1. Sign in to tooken.club and open the browser's Network tab.
2. In the plugin settings, add or edit a **tooken.club** provider. Enable
   **Автоматически обновлять Bearer-токен** and paste the full `Cookie` header
   from `POST /api/user/auth/refresh`. If the response sets a new
   `new_api_refresh` cookie, replace its value in the copied header with the
   one from the response. The plugin derives `X-Auth-Session` from
   `new_api_refresh`. You can leave the access token field blank.
3. Save the provider and click its wallet button to check the balance.

For manual authentication, paste the `Authorization` value from
`GET /api/club/keys`. The `Bearer` prefix is optional.

The plugin displays `data.balance` directly in balance units. The currency
selector can change the label. A failed request preserves the last successful
balance and its timestamp.

For the management API, set `api_type` to `tooken` and `auth_mode` to `bearer`.
Omit `url` to use https://tooken.club. To enable renewal, set `auto_refresh` to
`true` and pass the Cookie header in `refresh_cookie`.

## OrcaRouter

1. Sign in to `https://www.orcarouter.ai`, open the workspace billing page,
   and find `GET /api/workspaces/<id>/billing-alerts` in DevTools → Network.
2. Select **OrcaRouter** in the plugin settings. Copy `X-Workspace-Id` and
   `New-Api-User` into their respective fields, then paste the complete request
   `Cookie` header in **Cookie сессии**. It must include a nonempty `session`
   cookie.
3. Save the provider and click its wallet button to read `data.wallet_dollars`
   in USD. If the session expires, sign in again and replace the saved Cookie.

OrcaRouter's console reads `New-Api-User` from the `id` property of its `user`
entry in Local Storage. In DevTools → Console on the signed-in OrcaRouter tab,
`JSON.parse(localStorage.getItem('user') || 'null')?.id` prints that ID.

For the management API, set `api_type` to `orcarouter`, `auth_mode` to `cookie`,
`workspace_id` and `user_id` to the numeric IDs as strings, and `token` to the
Cookie header. The host is supplied by the plugin. Changing either saved ID
requires entering the Cookie again and clears the previous balance. When
adding the user ID to an existing record, you can keep the saved Cookie.

## OpenUncensored

Select **OpenUncensored** and choose the key source. **Из настроек CLIProxyAPI**
uses the first enabled API key for the `openuncensored` provider from the
active configuration. Set `plugins.configs.provider-balances.cli_config_file`
to the path to that configuration. The plugin reads the current key each time
you check the balance. **Ввести API-ключ** uses the key you save for that card.

The wallet sends the key in the JSON body of `POST /api/credits/balance` and
displays `credits_cents / 100` in USD. For the management API, set `api_type`
to `openuncensored` and `auth_mode` to `cli-config` or `api-key`. Pass
the manual key in `token`.

## New API authentication

### Current New API versions: personal access token (recommended)

Current versions (verified with v1.0.0-rc.51) accept only an Authorization
header on the dashboard API. In the provider's dashboard, open the security
settings and create an access token with the `profile:read` permission. Select
Bearer authentication, paste the token and leave automatic renewal off. Such a
token is not rotated by browser sign-ins and does not expire unless an expiry
was chosen, so it needs no refresh cookie.

These versions explain rejected requests with an error code. The plugin shows
a specific message for a retired legacy access token, an expired access token,
a token without `profile:read`, and a Cookie that the provider does not accept;
other rejections keep the generic message.

### Older New API versions

1. Sign in to the provider's dashboard.
2. Open browser developer tools, select Network, and reload the page.
3. Find the request to /api/user/self.
4. Copy the value of its Authorization header and select Bearer authentication.
   If it uses a browser session instead, select Cookie and copy the Cookie header.
5. If present, copy the New-Api-User header into the optional user ID field.

Cookie authentication and the New-Api-User header apply only to these older
versions; current versions ignore New-Api-User and reject a Cookie.

Use the website URL, without /console or /api/user/self. A trailing /v1 is
removed automatically. Provider URLs require HTTPS, except localhost for testing.
Bearer session tokens can be renewed automatically as described below. Expired
or revoked refresh sessions need manual replacement. A model API key is not
necessarily authorized to read the dashboard account balance.

## Automatic Bearer renewal

For tooken.club and other providers that implement `POST /api/user/auth/refresh`,
enable **Автоматически обновлять Bearer-токен**. In DevTools → Network,
find the refresh request and copy its complete Request Headers → Cookie
value. Include the HttpOnly `new_api_refresh` cookie and any auxiliary
cookies sent by the browser. If the response sets a new `new_api_refresh`,
paste that value in place of the one sent in the request.

Use a separate provider login session for the plugin. The refresh cookie rotates
on use; sharing the same session with a browser that also renews it can cause
refresh-token replay detection and revoke the session. Signing out of that
session or revoking it at the provider also stops renewal.

The initial Bearer token is optional when renewal is enabled. The plugin checks
enabled providers every 30 seconds and rotates a token when its known expiry is
within one minute. A wallet click also renews before expiry or renews and
retries once if authentication is rejected. Expiry is read from the JWT exp
scheduling hint or the provider's access_expires_at; the provider still verifies
authentication. If a saved tooken.club token has no known expiry, the first
background check can renew it. Tokens with no expiry hint are rotated every
10 minutes after the first successful renewal.

The new access token and any replacement `Set-Cookie: new_api_refresh` value or
JSON refresh token are saved atomically before requesting the balance. They
survive reloads and failed balance requests. One provider cannot start
overlapping renewals. Saving edits during cookie rotation is rejected to avoid
losing a newly issued credential.
All operations for a wallet click share a 45-second deadline.

Both credentials stay on the server in the existing 0600 data file. Management
responses return only has_token, has_refresh_cookie, expiry and renewal time.
Blank fields preserve saved credentials when the provider identity matches;
changing the URL or user ID requires a new refresh cookie. Disabling renewal
removes the saved refresh cookie while retaining the current Bearer token.

If the refresh session expires, fails or is revoked, the last successful balance
is kept and an error appears inside that provider's card. Re-enter a current
new_api_refresh cookie to reconnect. Providers using other refresh mechanisms
need a provider-specific integration; an expired Bearer alone cannot issue a new
token.

## API and currency

For New API, the plugin reads data.quota from GET /api/user/self, using the
selected dashboard credential. It reads the public GET /api/status without
credentials to obtain quota_per_unit and currency display settings. The default is Auto: use the
provider's reported USD, CNY, custom currency, or token display. Missing or unknown
currency settings never assume USD. If quota_per_unit is available without a
known currency, the plugin shows generic balance units; if the conversion factor
is unavailable, it shows raw quota with an explanation.

Each provider has a separate currency selector with 35 fiat currencies and
14 cryptocurrencies/stablecoins, including RUB, EUR, CNY, USDT, USDC, BTC, ETH,
TON and SOL. The Custom option accepts a symbol, code, word, or emoji up to
24 characters. Symbols are displayed on balance cards; hovering a known symbol
shows its currency code and name. Crypto and custom balances show up to eight
decimal places.

Manual currency selection changes only the displayed label. It preserves the
provider's amount and conversion settings and does not exchange currencies. Raw
quota and token counts retain their own units. Changing the label immediately
updates the cached balance; switching back to Auto restores the original label.
Existing provider records without a currency field use Auto.

While a wallet request runs, a spinner covers only that provider's card and
blocks mouse and keyboard interaction with its contents. Other cards remain
usable. There is no separate refresh status line or global refresh notification.
Provider/API/network errors appear inside the affected card, preserving the
last successful amount. Its timestamp is available by hovering the amount.

Requests originate on the CLIProxyAPI server, avoiding browser CORS restrictions.
Redirects are rejected so credentials are never forwarded to a redirected URL.
Provider failures preserve the last successful balance with its timestamp and
an error message. Updating credentials resets the saved balance. Requests that
finish after an edit or removal cannot overwrite the newer settings.

## Installation

Requires a CLIProxyAPI build with C ABI plugin support. Version 8.1.35 on
Linux amd64 has been verified. Building requires Go 1.26+, CGO and a C compiler;
Node.js is used only to check the embedded JavaScript.

Clone and build:

```sh
git clone https://github.com/mrzlab630/provider-balances-plugin.git
cd provider-balances-plugin
git checkout v0.10.0
go test -race ./...
node --check web/app.js
node --check web/pricing.js
go build -buildmode=c-shared -o build/provider-balances-v0.1.0.so .
```

The library is built inside the checkout (`build/` is ignored by git), not in
a shared directory such as `/tmp`. The UI is embedded in the library; no
frontend dependency installation is needed. The `v0.1.0` library filename is retained for existing installations;
the plugin metadata reports **0.10.0**. Keep only one copy of the plugin in the
host's discovery directory.

For a first installation, copy the built library to
`plugins/linux/amd64/provider-balances-v0.1.0.so` inside the CLIProxyAPI
installation. Enable the plugin in the **active** host configuration, preserving
other plugin entries and replacing the example absolute data path:

```yaml
plugins:
    enabled: true
    dir: plugins
    configs:
        provider-balances:
            enabled: true
            data_file: /path/to/cliproxyapi/data/provider-balances.json
```

Restart your CLIProxyAPI process or service after installing the library. For
example, if it is managed by a user service named `cliproxyapi.service`:

```sh
systemctl --user restart cliproxyapi.service
```

Configure the host's management authentication according to your CLIProxyAPI
installation. Use that management key to sign in to the plugin page.

### Optional installation helpers

The helper scripts accept explicit paths, so the repository and the CLIProxyAPI
installation do not have to share a parent directory. `--root` defaults to the
parent of the repository and `--source` defaults to the build path shown above.

Before installing, both helpers check the built library: it must be a regular
file (not a symlink) owned by the current user, not writable by others or by a
shared group, a CLIProxyAPI plugin, and built from this checkout (its version
must match `pluginVersion` in `main.go`). The verified bytes are installed by
staging a file next to the target and renaming it atomically. Each run writes
its backup to a new directory under `ROOT/operations/`.

For a first installation, `install-local.py` requires Python 3 and PyYAML. It
expects an existing enabled `plugins` block, `dir: plugins`, and a `configs`
mapping using the four-space indentation shown above. It backs up the active
configuration, adds only the plugin entry and installs the library:

```sh
python3 install-local.py --root /path/to/cliproxyapi --config /path/to/active-config.yaml
```

`--config` defaults to `ROOT/config.yaml`. For a different configuration layout,
use the manual installation steps instead of this helper.

For an existing installation, build the updated library and run:

```sh
python3 update-local.py --root /path/to/cliproxyapi
systemctl --user restart cliproxyapi.service
```

The updater needs only Python's standard library. It creates a dated backup
under `ROOT/operations/`, including the existing library and provider data, then
atomically replaces the library. The data file defaults to
`ROOT/data/provider-balances.json`; if the active configuration uses another
`data_file`, pass it with `--data-file`. A missing data file is reported as a
warning and is not backed up. It does not change the host configuration or
provider data. The service restart is a separate step.

Never overwrite a loaded shared library in place. Stage a new file and
atomically rename it, or stop the host before replacing the library.

## Data and access

The server stores provider credentials and cached balances in the configured
`data_file`. Credentials are plaintext, with file mode 0600; newly created
parent directories have mode 0700. Back up this file as a secret.
The file is limited to 8 MiB for both reading and writing; a save that would
exceed it is rejected, so the plugin always loads after a restart.
List and save responses expose credential presence through `has_token` and
`has_refresh_cookie`. Blank credential fields keep the saved values when the
provider type, URL, authentication mode and applicable account identifiers
match the saved record. See the provider setup sections for the account fields.

The page and its static assets are public. Provider data and mutations are
protected by the host's management authentication. No provider data is embedded
in the public page.

To disable the plugin, set `plugins.configs.provider-balances.enabled` to
`false` in the active host configuration and restart the service. Restore a
saved library to roll back a plugin update; keep the current host configuration
when it contains unrelated changes.

The direct page URL works independently of management-panel menu support.
Plugin metadata links to this plugin's own GitHub repository.

Runtime data, credentials, local configurations, logs, backups, HAR captures,
compiled libraries and caches are excluded by `.gitignore`. Keep the actual
provider data outside the source checkout. Tests use synthetic credentials and
responses; real provider credentials are not needed to run them.

## Verification

From the repository directory:

```sh
go test -race ./...
node --check web/app.js
node --check web/pricing.js
go build -buildmode=c-shared -o build/provider-balances-v0.1.0.so .
```

Validation completed: race-enabled tests, shared-library build, integration with
the installed CLIProxyAPI binary, protected API, provider CRUD, balance refresh,
and Chromium desktop/mobile flows, including cookie-only enrollment, renewal
before expiry, one authorization retry, cookie rotation, secret masking,
failure handling and concurrent requests. The end-to-end provider was a local New API
test server with known quota, not a real provider account. Provider-specific
forks and anti-bot protection can require additional compatibility work.

AnyModel tests use synthetic responses and cookies. They cover both balances,
zero and negative amounts, direct USD mapping without recalculation, session
failures, invalid responses, redirect rejection, secret masking, persistence,
provider-type changes, and backward compatibility with New API records.
The shared library was also loaded into an isolated CLIProxyAPI 8.0.31 instance
and checked in Chromium on desktop and mobile viewports,
including adding a provider, masked credentials, blank saves, reloading,
expired-session errors, zero balances, and both displayed amounts.
No real AnyModel account was contacted by these tests.

For the 0.8.0 integrations, live checks confirmed Tooken background renewal
with rotation of the access token and refresh cookie, and an OrcaRouter
workspace balance with the saved session Cookie and `New-Api-User` header.

For 0.9.0, a live refresh loaded all five pricing catalogs and found
comparable OrcaRouter offers in the tooken.club, Byesu and NewAPI APIAW catalogs.

For 0.10.0, live checks verified the OpenUncensored balance and all three public
model catalogs. Chromium checks covered the Uncensored filter on desktop and
mobile, including a model variant with comparable offers from OpenUncensored
and tooken.club.
