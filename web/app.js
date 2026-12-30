'use strict';

const apiBase = '/v0/management/provider-balances';
const $ = id => document.getElementById(id);
let managementKey = '';
let providers = [];
let editingID = '';
let deletingID = '';
let generation = 0;
const refreshing = new Set();
const refreshErrors = new Map();
const currencyOptions = new Map(Array.from($('provider-currency').options, option => [option.value, option]).filter(([code]) => code && code !== 'CUSTOM'));

function notice(message = '', failure = false) {
  $('notice').textContent = message;
  $('notice').hidden = !message;
  $('notice').classList.toggle('failure', failure);
}

async function api(path, method = 'GET', body) {
  const response = await fetch(apiBase + path, {
    method,
    headers: {Authorization: 'Bearer ' + managementKey, 'Content-Type': 'application/json'},
    body: body === undefined ? undefined : JSON.stringify(body),
    credentials: 'omit',
    cache: 'no-store',
    signal: AbortSignal.timeout(50000),
  });
  if (response.status === 401 || response.status === 403) {
    throw new Error('Доступ к управлению отклонён. Проверьте ключ управления и разрешение удалённого доступа CLIProxyAPI.');
  }
  let data;
  try { data = await response.json(); }
  catch { throw new Error('CLIProxyAPI вернул некорректный ответ. Проверьте, включён ли плагин.'); }
  if (!response.ok) throw new Error(data.error || 'Не удалось выполнить запрос');
  return data;
}

function showTab(name) {
  for (const tab of ['balances', 'pricing', 'settings']) {
    $(tab).hidden = tab !== name;
    $(tab + '-tab').classList.toggle('active', tab === name);
    if (tab === name) $(tab + '-tab').setAttribute('aria-current', 'page');
    else $(tab + '-tab').removeAttribute('aria-current');
  }
}

function element(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

function render() {
  $('cards').replaceChildren();
  $('provider-list').replaceChildren();
  if (!providers.length) {
    const empty = element('div', 'empty');
    empty.append(element('h3', '', 'Поставщиков пока нет'), element('p', '', 'Добавьте поставщика во вкладке «Настройки».'));
    $('cards').append(empty);
    $('provider-list').append(element('p', 'muted', 'Список пуст'));
  }
  for (const provider of providers) {
    const card = element('article', 'card');
    const busy = refreshing.has(provider.id);
    card.dataset.providerId = provider.id;
    card.classList.toggle('loading', busy);
    card.setAttribute('aria-busy', String(busy));
    const content = element('div', 'card-content');
    content.inert = busy;
    const heading = element('div', 'card-heading');
    const identity = element('div');
    const link = element('a', 'provider-url', provider.url);
    link.href = provider.url;
    link.target = '_blank';
    link.rel = 'noopener noreferrer';
    identity.append(element('h3', '', provider.name), link);
    const wallet = element('button', 'wallet');
    wallet.title = 'Обновить баланс: ' + provider.name;
    wallet.setAttribute('aria-label', wallet.title);
    wallet.disabled = busy;
    // The SVG is static; all provider-controlled content uses textContent.
    wallet.innerHTML = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><path d="M20 8V5a2 2 0 0 0-2-2H6a3 3 0 0 0 0 6h14v11H6a3 3 0 0 1-3-3V6"/><path d="M20 12h-5a2 2 0 0 0 0 4h5"/><path d="M15 14h1"/></svg>';
    wallet.addEventListener('click', () => refresh(provider.id));
    heading.append(identity, wallet);
    content.append(heading);
    const value = element('div', 'amount');
    if (provider.balance) {
      const balance = provider.balance;
      const raw = balance.unit === 'tokens' || balance.unit === 'quota';
      const custom = provider.currency === 'CUSTOM' && !!balance.display_unit;
      const code = balance.display_unit || balance.unit;
      const currency = custom ? undefined : currencyOptions.get(code);
      const preciseBalance = provider.api_type === 'tooken' || provider.api_type === 'orcarouter';
      const digits = raw ? 0 : preciseBalance || custom || currency?.parentElement.dataset.digits === '8' ? 8 : 4;
      value.textContent = new Intl.NumberFormat('ru-RU', {maximumFractionDigits: digits}).format(balance.amount);
      const unit = raw ? (balance.unit === 'quota' ? 'квота' : 'токены') : custom ? code : currency?.dataset.symbol || (code === 'units' ? 'ед.' : code);
      const unitLabel = element('span', 'unit', unit);
      unitLabel.title = currency ? currency.textContent : code;
      unitLabel.setAttribute('aria-label', currency ? currency.textContent : unit);
      value.append(unitLabel);
    } else value.textContent = '—';
    if (provider.balance) value.title = 'Последний успешный запрос: ' + new Date(provider.balance.checked_at).toLocaleString('ru-RU');
    content.append(value);
    if (provider.api_type === 'anymodel' && provider.balance?.tokens !== undefined) {
      content.append(element('p', 'token-balance', new Intl.NumberFormat('ru-RU').format(provider.balance.tokens) + ' токенов'));
    }
    const error = refreshErrors.get(provider.id) || provider.last_error;
    if (error && !busy) {
      const message = element('p', 'error', error);
      message.setAttribute('role', 'alert');
      content.append(message);
    }
    if (provider.balance?.warning) content.append(element('p', 'warning', provider.balance.warning));
    const footer = element('div', 'card-footer');
    const edit = element('button', '', 'Настроить');
    edit.disabled = busy;
    edit.addEventListener('click', () => { editProvider(provider.id); showTab('settings'); });
    footer.append(edit);
    content.append(footer);
    card.append(content);
    if (busy) {
      const loader = element('div', 'card-loader');
      loader.setAttribute('role', 'status');
      const spinner = element('span', 'spinner');
      spinner.setAttribute('aria-hidden', 'true');
      loader.append(spinner, element('span', 'sr-only', 'Загрузка баланса: ' + provider.name));
      card.append(loader);
    }
    $('cards').append(card);
    const entry = element('button', 'provider-entry', provider.name);
    entry.classList.toggle('selected', editingID === provider.id);
    entry.addEventListener('click', () => editProvider(provider.id));
    $('provider-list').append(entry);
  }
}

function authHint() {
  const apiType = $('api-type').value;
  const authMode = $('auth-mode').value;
  const cookie = authMode === 'cookie';
  const configuredKey = authMode === 'cli-config';
  const canAutoRefresh = (apiType === 'new-api' || apiType === 'tooken') && !cookie;
  const auto = canAutoRefresh && $('auto-refresh').checked;
  const provider = providers.find(item => item.id === editingID);
  const sameURL = $('provider-url').disabled || $('provider-url').value.trim().replace(/\/$/, '') === provider?.url;
  const sameWorkspace = $('provider-workspace-id').disabled || $('provider-workspace-id').value.trim() === provider?.workspace_id;
  const userID = $('provider-user-id').disabled ? '' : $('provider-user-id').value.trim();
  const sameOrcaUser = apiType !== 'orcarouter' || !provider?.user_id || userID === provider.user_id;
  const sameProvider = (provider?.api_type || 'new-api') === apiType && sameURL && sameWorkspace && sameOrcaUser;
  const savedCookie = sameProvider && provider?.has_refresh_cookie && provider.auth_mode === 'bearer' && userID === (provider.user_id || '');
  $('bearer-refresh-settings').hidden = !canAutoRefresh;
  $('auto-refresh').disabled = !canAutoRefresh;
  $('refresh-cookie-field').hidden = !auto;
  $('refresh-cookie').disabled = !auto;
  $('refresh-cookie').required = auto && !savedCookie;
  $('refresh-cookie').placeholder = savedCookie ? 'Сохранена · оставьте пустым, чтобы не менять' : 'Cookie из запроса /api/user/auth/refresh';
  const savedToken = sameProvider && provider?.has_token && authMode === provider.auth_mode;
  $('provider-token').hidden = configuredKey;
  $('provider-token').disabled = configuredKey;
  $('provider-token').required = !configuredKey && !auto && !savedToken;
  $('provider-token').placeholder = savedToken ? 'Сохранено · оставьте пустым, чтобы не менять' : '';
  $('token-label').hidden = configuredKey;
  $('token-label').textContent = cookie ? 'Cookie сессии' : apiType === 'openuncensored' ? 'API-ключ OpenUncensored' : 'Токен доступа';
  $('token-hint').textContent = configuredKey
    ? 'Используется первый активный ключ поставщика openuncensored из конфигурации CLIProxyAPI.'
    : apiType === 'openuncensored'
    ? 'Вставьте ключ из личного кабинета OpenUncensored.'
    : auto
    ? 'Необязательно. Сервер получит Bearer-токен по Cookie из запроса обновления.'
    : apiType === 'tooken'
    ? 'В DevTools → Network скопируйте значение Authorization из запроса GET /api/club/keys.'
    : apiType === 'anymodel'
    ? 'Скопируйте весь Request Headers → Cookie из запроса /api/me. Нужна cookie am_session; дополнительные cookies защиты сайта тоже можно оставить. При завершении сессии замените Cookie здесь.'
    : apiType === 'orcarouter'
    ? 'Скопируйте весь Request Headers → Cookie из того же запроса billing-alerts. В заголовке должна быть cookie session.'
    : cookie
    ? 'Только для старых версий New API: значение Cookie из Request Headers запроса /api/user/self. Новые версии принимают только токен (Bearer).'
    : 'Новые версии New API: создайте в личном кабинете токен доступа с правом profile:read — он не требует обновления. Старые версии: значение Authorization из запроса /api/user/self в DevTools → Network.';
  const expiry = sameProvider ? provider?.token_expires_at : undefined;
  $('token-expiry').hidden = cookie || !expiry;
  if (expiry) $('token-expiry').textContent = 'Срок текущего токена: ' + new Date(expiry * 1000).toLocaleString('ru-RU') + (provider?.token_refreshed_at ? '. Автообновлён: ' + new Date(provider.token_refreshed_at).toLocaleString('ru-RU') : '');
}

function currencyHint() {
  const custom = $('provider-currency').value === 'CUSTOM';
  $('custom-currency-field').hidden = !custom;
  $('custom-currency').disabled = !custom;
  $('custom-currency').required = custom;
  $('currency-hint').textContent = $('provider-currency').value
    ? 'Меняется только обозначение валюты. Сумма и курс поставщика сохраняются; обмена валют нет. Исходная квота и токены показываются в своих единицах.'
    : 'В режиме «Авто» используется валюта поставщика. Если она не указана, показываются единицы баланса.';
}

function editProvider(id = '') {
  editingID = id;
  const provider = providers.find(item => item.id === id);
  $('provider-form').reset();
  $('provider-name').value = provider?.name || '';
  $('provider-url').value = provider?.url || '';
  $('provider-workspace-id').value = provider?.workspace_id || '';
  $('api-type').value = provider?.api_type || 'new-api';
  $('auth-mode').value = provider?.auth_mode || 'bearer';
  $('provider-user-id').value = provider?.user_id || '';
  $('provider-currency').value = provider?.currency || '';
  $('custom-currency').value = provider?.custom_currency || '';
  $('auto-refresh').checked = provider?.auto_refresh || false;
  $('editor-title').textContent = provider ? 'Настройки: ' + provider.name : 'Новый поставщик';
  $('delete-provider').hidden = !provider;
  apiTypeHint();
  render();
}

function apiTypeHint() {
  const apiType = $('api-type').value;
  const anymodel = apiType === 'anymodel';
  const tooken = apiType === 'tooken';
  const orcaRouter = apiType === 'orcarouter';
  const openUncensored = apiType === 'openuncensored';
  const newAPI = apiType === 'new-api';
  $('api-type-hint').textContent = tooken
    ? 'Баланс аккаунта tooken.club. Вход через Bearer-токен личного кабинета.'
    : anymodel
    ? 'Баланс в USD и остаток токенов AnyModel. Вход через Cookie личного кабинета.'
    : orcaRouter
    ? 'Баланс рабочего пространства OrcaRouter в USD.'
    : openUncensored
    ? 'Баланс OpenUncensored в USD.'
    : 'Баланс аккаунта поставщика на базе New API. Вход через токен доступа (Bearer); Cookie — только для старых версий.';
  $('provider-url-hint').textContent = anymodel
    ? 'Адрес сайта: https://anymodel.org, без /app/dashboard и /api/me.'
    : 'Адрес сайта личного кабинета. Без /console и /api/user/self.';
  $('provider-url-settings').hidden = tooken || orcaRouter || openUncensored;
  $('provider-url').disabled = tooken || orcaRouter || openUncensored;
  $('orca-workspace-settings').hidden = !orcaRouter;
  $('provider-workspace-id').disabled = !orcaRouter;
  $('provider-workspace-id').required = orcaRouter;
  $('provider-user-settings').hidden = !newAPI && !orcaRouter;
  $('provider-user-id').disabled = !newAPI && !orcaRouter;
  $('provider-user-id').required = orcaRouter;
  $('provider-user-optional').hidden = orcaRouter;
  $('provider-user-hint').textContent = orcaRouter
    ? 'Скопируйте New-Api-User из запроса billing-alerts или найдите поле id объекта user в DevTools → Application → Local Storage на сайте OrcaRouter.'
    : 'Только для старых версий New API. Скопируйте New-Api-User из того же запроса.';
  const auth = $('auth-mode');
  const previousMode = auth.value;
  for (const option of auth.options) {
    const keyOption = option.value === 'cli-config' || option.value === 'api-key';
    option.hidden = option.disabled = keyOption !== openUncensored;
  }
  $('auth-mode-label').textContent = openUncensored ? 'Источник API-ключа' : 'Способ авторизации';
  auth.disabled = !newAPI && !openUncensored;
  if (anymodel) {
    auth.value = 'cookie';
    if (!$('provider-url').value.trim()) $('provider-url').value = 'https://anymodel.org';
  } else if (tooken) {
    auth.value = 'bearer';
  } else if (orcaRouter) {
    auth.value = 'cookie';
  } else if (openUncensored) {
    auth.value = previousMode === 'api-key' ? 'api-key' : 'cli-config';
  } else {
    auth.value = previousMode === 'cookie' ? 'cookie' : 'bearer';
  }
  authHint();
  currencyHint();
}

async function refresh(id) {
  if (refreshing.has(id)) return;
  const currentGeneration = generation;
  refreshing.add(id);
  refreshErrors.delete(id);
  render();
  notice();
  try {
    const {provider} = await api('/refresh', 'POST', {id});
    if (currentGeneration !== generation) return;
    providers = providers.map(item => item.id === id ? provider : item);
  } catch (error) {
    if (currentGeneration === generation) {
      const message = error.name === 'TimeoutError'
        ? 'Время ожидания истекло. Повторите запрос.'
        : error instanceof TypeError ? 'Не удалось связаться с сервером. Проверьте соединение и повторите запрос.' : error.message;
      refreshErrors.set(id, message);
    }
  } finally {
    if (currentGeneration === generation) { refreshing.delete(id); render(); }
  }
}

$('login-form').addEventListener('submit', async event => {
  event.preventDefault();
  managementKey = $('management-key').value.trim();
  const button = event.submitter;
  button.disabled = true;
  try {
    const data = await api('/providers');
    providers = data.providers;
    $('management-key').value = '';
    $('login').hidden = true;
    $('app').hidden = false;
    $('logout').hidden = false;
    notice();
    editProvider();
  } catch (error) { managementKey = ''; notice(error.message, true); }
  finally { button.disabled = false; }
});

$('logout').addEventListener('click', () => {
  generation++;
  managementKey = '';
  providers = [];
  refreshing.clear();
  refreshErrors.clear();
  editProvider();
  showTab('balances');
  $('app').hidden = true;
  $('login').hidden = false;
  $('logout').hidden = true;
  notice();
});
$('balances-tab').addEventListener('click', () => showTab('balances'));
$('settings-tab').addEventListener('click', () => showTab('settings'));
$('add-from-balances').addEventListener('click', () => { editProvider(); showTab('settings'); $('provider-name').focus(); });
$('new-provider').addEventListener('click', () => { editProvider(); notice(); $('provider-name').focus(); });
$('cancel-edit').addEventListener('click', () => { editProvider(); notice(); });
$('auth-mode').addEventListener('change', authHint);
$('api-type').addEventListener('change', apiTypeHint);
$('auto-refresh').addEventListener('change', authHint);
$('provider-url').addEventListener('input', authHint);
$('provider-user-id').addEventListener('input', authHint);
$('provider-workspace-id').addEventListener('input', authHint);
$('provider-currency').addEventListener('change', currencyHint);
$('provider-form').addEventListener('submit', async event => {
  event.preventDefault();
  const currentGeneration = generation;
  const autoRefresh = !$('auto-refresh').disabled && $('auto-refresh').checked;
  $('save-provider').disabled = true;
  try {
    const {provider} = await api('/providers', 'PUT', {
      id: editingID, name: $('provider-name').value, url: $('provider-url').disabled ? '' : $('provider-url').value, api_type: $('api-type').value,
      auth_mode: $('auth-mode').value, token: $('provider-token').disabled ? '' : $('provider-token').value, user_id: $('provider-user-id').disabled ? '' : $('provider-user-id').value,
      workspace_id: $('provider-workspace-id').disabled ? '' : $('provider-workspace-id').value,
      currency: $('provider-currency').value, custom_currency: $('custom-currency').value,
      auto_refresh: autoRefresh,
      refresh_cookie: autoRefresh ? $('refresh-cookie').value : '',
    });
    if (currentGeneration !== generation) return;
    const index = providers.findIndex(item => item.id === provider.id);
    if (index < 0) providers.push(provider); else providers[index] = provider;
    refreshErrors.delete(provider.id);
    editProvider(provider.id);
    showTab('balances');
    notice('Поставщик сохранён. Нажмите на кошелёк, чтобы получить баланс.');
  } catch (error) {
    if (currentGeneration === generation) notice(error.message, true);
  } finally { $('save-provider').disabled = false; }
});
$('delete-provider').addEventListener('click', () => {
  deletingID = editingID;
  const provider = providers.find(item => item.id === deletingID);
  if (!provider) return;
  $('delete-message').textContent = 'Будут удалены настройки, токен и сохранённый баланс «' + provider.name + '».';
  $('delete-dialog').returnValue = '';
  $('delete-dialog').showModal();
});
$('delete-dialog').addEventListener('close', async () => {
  if ($('delete-dialog').returnValue !== 'delete') return;
  const id = deletingID;
  const currentGeneration = generation;
  try {
    await api('/providers?id=' + encodeURIComponent(id), 'DELETE');
    if (currentGeneration !== generation) return;
    providers = providers.filter(item => item.id !== id);
    refreshErrors.delete(id);
    editProvider();
    notice('Поставщик удалён');
  } catch (error) { if (currentGeneration === generation) notice(error.message, true); }
});
