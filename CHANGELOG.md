# Changelog

## 0.10.0 — 2026-12-30

- Add OpenUncensored balances in USD, using a key from the active CLIProxyAPI
  configuration or a key entered for the balance card.
- Compare public OpenUncensored text, image and video prices. Use the
  published clip price for the selected duration and resolution.
- Add an Uncensored filter and offer labels. Use catalog metadata and exact
  text model variants, including models without an `uncensored` suffix.
  Compare prices among matching offers when the filter is enabled.

## 0.9.0 — 2026-12-29

- Add OrcaRouter to model price comparison using the workspace and session
  already saved for balance checks. Apply the workspace group multiplier and
  the workspace or model discount to supported rates.
- Match OrcaRouter models by name across catalogs and keep their full IDs in
  the offer details. Display an explanation when a rate cannot be compared.

## 0.8.0 — 2026-12-29

- Enable automatic Bearer renewal for tooken.club using the shared New API
  refresh flow. The plugin renews in the background and retries the balance
  request once after an authorization failure.
- Add OrcaRouter balances in USD from `data.wallet_dollars` in the workspace
  billing API. The provider editor asks for the workspace ID, the user ID
  (`New-Api-User`) and the session Cookie.

## 0.7.0 — 2026-12-28

- Add model price comparisons for tooken.club, AnyModel, Byesu and NewAPI APIAW
  with source status, provider rankings, workload estimates and model limits.
- Show Claude Opus, Claude Fable, GPT Astra and GPT Sol from newest to oldest,
  with the lowest quote for each version.

## 0.6.0 — 2026-12-28

- Add tooken.club as a provider type. Read `data.balance` from
  `GET /api/club/keys` using the dashboard Bearer token and show the amount in
  the provider's balance units.
- Preserve the last successful tooken.club balance if the token expires or
  the request fails.

## 0.5.1 — 2026-12-03

- Do not immediately rotate a newly entered opaque Bearer/PAT token when it has
  no expiry hint. Retry a failed background renewal after five minutes instead
  of sending rate-limited requests every 30 seconds. Saving corrected
  credentials clears the retry delay.

## 0.5.0 — 2026-12-02

- Rotate enabled Bearer sessions in a background worker every 30 seconds when
  the access token is within one minute of expiry, including when the balances
  page is not open.
- Stop the worker cleanly on plugin shutdown or data-file reconfiguration and
  avoid overlapping background and manual rotations.
- Send `Cache-Control: no-cache, no-store` and the refresh session binding when
  supported. Accept a rotated refresh token returned in the JSON response as
  well as `Set-Cookie`.

## 0.4.4 — 2026-11-20

Support for current New API versions (verified live with v1.0.0-rc.51);
behaviour with older versions and AnyModel is unchanged.

- Explain the error codes current New API versions return with 401/403: a
  retired legacy access token, an expired access token, a token without
  `profile:read`, and a Cookie rejected because these versions accept only an
  Authorization header. Replies without a known code keep the generic message,
  and every such error is still an authorization error, so Bearer renewal
  works as before.
- Recommend a personal access token with `profile:read` for current New API
  versions in the page hints and README; Cookie and New-Api-User are marked as
  options for older versions.

## 0.4.3 — 2026-11-20

Internal refactoring; behaviour, API, data file format and UI are unchanged.

- One HTTP layer for all provider requests: a shared client without redirects,
  common status handling, a bounded body read and per-provider error texts
  (replaces near-identical New API and AnyModel code).
- Shared helpers for Cookie headers (parse, set/remove one cookie, strip a
  copied prefix) and for store lookups/updates; `save()` is split into input
  normalization, inheritance of saved state and final credential checks.
- Tests use common helpers for stores and stub servers; new tests cover the
  cookie helpers and keep the server currency list identical to the page.
- Installation helpers share argument parsing, paths, hashing and backup
  directory creation.

## 0.4.2 — 2026-11-20

- Never write a data file larger than the 8 MiB read limit: such a save is now
  rejected instead of preventing the plugin from loading after a restart.
- Count the 200-character provider name limit in characters, not bytes, so
  Cyrillic names accepted by the form are no longer rejected.
- Recover from panics in plugin calls: a plugin bug fails one call instead of
  terminating the CLIProxyAPI process. Validate the provider URL before building
  the Origin header for Bearer renewal.
- Installation helpers: build into `build/` in the checkout instead of shared
  `/tmp`; verify the library (regular file, owner, permissions, plugin and
  version from `main.go`) and install exactly the verified bytes atomically;
  replace `assert` checks with explicit errors; create a unique backup
  directory per run; add `update-local.py --data-file` and warn when the data
  file is not found.

## 0.4.1 — 2026-11-11

- Use the plugin's own GitHub repository in metadata and its public Go module path.
- Document building, first installation, updates, rollback, supported providers
  and credential storage without referring to a specific server deployment.
- Allow installation helpers to select the CLIProxyAPI directory and built
  library; let the first-install helper select the active configuration.
- Create missing plugin and backup directories during installation.

## 0.4.0 — 2026-11-11

- Add AnyModel Cookie authentication through `GET /api/me`.
- Show `balanceUsd` as the money amount and `balance` as a separate token count,
  taking both values directly from the provider response.
- Preserve cached balances on session or network errors, including zero balances.
- Keep legacy records compatible with New API and bind saved credentials to
  the selected provider type.
- Ignore user details and API keys returned by AnyModel.

## 0.3.0

- Initial imported implementation: New API balances, Bearer/Cookie authentication,
  optional Bearer renewal, currency labels, protected management routes and
  the Russian-language interface.
