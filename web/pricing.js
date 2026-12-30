'use strict';

let pricingCatalogs = null;
let pricingPending = false;
let pricingError = '';

const priceFormat = new Intl.NumberFormat('ru-RU', {maximumFractionDigits: 8});
const pricingNumber = new Intl.NumberFormat('ru-RU', {maximumFractionDigits: 1});
const pricingVersions = new Intl.Collator('en', {numeric: true});
const pricingUnits = {token: 'за 1 млн токенов', image: 'за изображение', second: 'за секунду', request: 'за запрос', characters: 'за единицу текста'};
const pricingFamilies = [
  {name: 'Claude Opus', pattern: /^claude-(?:(\d+(?:-\d+)*)-)?opus(?:-(.*))?$/},
  {name: 'Claude Fable', pattern: /^claude-(?:(\d+(?:-\d+)*)-)?fable(?:-(.*))?$/},
  {name: 'GPT Astra', pattern: /^gpt-(?:(\d+(?:-\d+)*)-)?astra(?:-(.*))?$/},
  {name: 'GPT Sol', pattern: /^gpt-(?:(\d+(?:-\d+)*)-)?sol(?:-(.*))?$/},
];

function priceUSD(value) {
  return value == null ? '—' : '$' + (value > 0 && value < 0.00000001 ? value.toExponential(2) : priceFormat.format(value));
}

function pricingInput(id) {
  const field = $(id);
  return field.value !== '' && field.validity.valid ? field.valueAsNumber : null;
}

function offerQuote(offer, workload) {
  if (offer.unit === 'token') {
    if (workload.input == null || workload.output == null || workload.cache == null) {
      return {cost: null, reason: 'Проверьте параметры запроса'};
    }
    const rates = offer.rates?.find(rate => !rate.max_prompt || workload.input <= rate.max_prompt);
    if (workload.input + workload.output === 0) return {cost: null, rates, reason: 'Укажите объём запроса'};
    if ((offer.context && workload.input + workload.output > offer.context) || (offer.max_output && workload.output > offer.max_output)) {
      return {cost: null, rates, reason: 'Превышен лимит модели'};
    }
    const cached = Math.round(workload.input * workload.cache / 100);
    const inputs = [[rates?.input, workload.input - cached], [rates?.output, workload.output], [rates?.cache_read, cached]];
    if (!rates || inputs.some(([price, tokens]) => tokens > 0 && price == null)) return {cost: null, rates};
    const cost = inputs.reduce((sum, [price, tokens]) => sum + (price ?? 0) * (tokens / 1000000), 0);
    return {cost: Number.isFinite(cost) ? cost : null, rates};
  }
  if (offer.unit === 'second') {
    if (offer.reference_video) return {cost: null, reason: 'Нужна длительность видео-референса'};
    if (workload.seconds == null || (offer.durations?.length && !offer.durations.includes(workload.seconds))) {
      return {cost: null, reason: 'Недоступная длительность'};
    }
    if (offer.clip_prices) return {cost: offer.clip_prices[workload.seconds] ?? null};
    const cost = offer.price == null ? null : offer.price * workload.seconds;
    return {cost: Number.isFinite(cost) ? cost : null};
  }
  return {cost: offer.price ?? null};
}

function pricingGroups(catalogs, kind, query, workload, onlyUncensored = false) {
  const groups = new Map();
  for (const catalog of catalogs) {
    for (const offer of catalog.offers ?? []) {
      if ((kind && offer.kind !== kind) || (onlyUncensored && !offer.uncensored)) continue;
      const key = JSON.stringify([offer.model, offer.kind, offer.unit || '', offer.profile || '']);
      if (!groups.has(key)) groups.set(key, []);
      const {cost, rates, reason} = offerQuote(offer, workload);
      groups.get(key).push({...offer, provider: catalog.provider, cost, rates, reason});
    }
  }
  const ranked = [];
  const family = pricingFamilies.find(({name}) => pricingSearch(name) === query);
  for (const [key, offers] of groups) {
    const [first] = offers;
    const familyMatch = family && first.kind === 'llm' && matchPricingFamily(first.model, family);
    if (query && !familyMatch && !offers.some(offer => [offer.model, offer.id, offer.provider].some(value => pricingSearch(value).includes(query)))) continue;
    offers.sort((a, b) => (a.cost ?? Infinity) - (b.cost ?? Infinity) || a.provider.localeCompare(b.provider) || a.id.localeCompare(b.id) || (a.variant ?? '').localeCompare(b.variant ?? ''));
    const best = offers[0];
    const next = offers.find(offer => offer.cost != null && offer.provider !== best.provider);
    const difference = next?.cost > 0 ? (next.cost - best.cost) / next.cost : 0;
    ranked.push({key, offers, next, saving: difference > 1e-10 ? difference : 0});
  }
  return ranked.sort((a, b) => Number(!!b.next) - Number(!!a.next) || b.saving - a.saving || a.offers[0].model.localeCompare(b.offers[0].model));
}

function pricingSearch(value) {
  return value.toLowerCase().trim().replace(/\s+/g, '-').replace(/(?<=\d)\.(?=\d)/g, '-');
}

function matchPricingFamily(model, family) {
  return family.pattern.exec(model.split('/').at(-1));
}

function familyRelease(match) {
  const [, leadingVersion, tail = ''] = match;
  const date = /(?:^|-)(20\d{2}-\d{2}-\d{2}|(?:20)?\d{6})(?=-|$)/.exec(tail);
  const versionTail = date ? tail.slice(0, date.index) : tail;
  const version = leadingVersion || versionTail.match(/^\d+(?:-\d+)*(?=-|$)/)?.[0] || '';
  const suffix = leadingVersion ? tail : tail.slice(version.length).replace(/^-/, '');
  const dateDigits = date?.[1].replaceAll('-', '') ?? '';
  return {
    parts: version ? version.split('-').map(Number) : [],
    suffix,
    date: dateDigits.length === 6 ? '20' + dateDigits : dateDigits,
  };
}

function compareFamilyReleases(a, b) {
  for (let i = 0; i < Math.max(a.parts.length, b.parts.length); i++) {
    const difference = (b.parts[i] ?? 0) - (a.parts[i] ?? 0);
    if (difference) return difference;
  }
  return Number(!!a.suffix) - Number(!!b.suffix) || pricingVersions.compare(b.date, a.date)
    || pricingVersions.compare(a.group.offers[0].model, b.group.offers[0].model);
}

function familyRankings(groups) {
  return pricingFamilies.map(family => {
    const versions = new Map();
    for (const group of groups) {
      const {model, kind, cost} = group.offers[0];
      const match = kind === 'llm' && matchPricingFamily(model, family);
      if (!match) continue;
      const previous = versions.get(model);
      if (!previous || (cost ?? Infinity) < (previous.group.offers[0].cost ?? Infinity)) {
        versions.set(model, {group, ...familyRelease(match)});
      }
    }
    const ranked = Array.from(versions.values()).sort(compareFamilyReleases);
    return {name: family.name, versions: ranked.map(release => release.group)};
  });
}

function renderPricingFamilies(groups, cards, showEmptyFamilies) {
  const rankings = familyRankings(groups).filter(family => showEmptyFamilies || family.versions.length);
  $('pricing-families').hidden = !rankings.length;
  $('pricing-family-results').replaceChildren(...rankings.map(({name, versions}) => {
    const section = element('section', 'panel price-family');
    section.append(element('h4', '', name));
    if (!versions.length) {
      section.append(element('p', 'muted', 'Нет предложений по выбранным параметрам.'));
      return section;
    }
    const list = element('ol', 'price-family-list');
    for (const group of versions) {
      const best = group.offers[0];
      const row = element('li');
      const link = element('button', 'price-family-link');
      link.type = 'button';
      link.title = 'Показать тарифы ' + best.model;
      const identity = element('span', 'price-family-identity');
      const provider = best.cost == null ? 'Нет цены для этих параметров' : best.provider;
      identity.append(element('strong', '', best.model), element('span', 'muted', provider));
      link.append(identity, element('span', 'price-family-cost', priceUSD(best.cost)));
      link.addEventListener('click', () => {
        const card = cards.get(group.key);
        card.open = true;
        card.querySelector('summary').focus({preventScroll: true});
        card.scrollIntoView({block: 'nearest'});
      });
      row.append(link);
      list.append(row);
    }
    section.append(list);
    return section;
  }));
}

function renderPricingGroup(group, expanded) {
  const {key, offers, next, saving} = group;
  const best = offers[0];
  const card = element('details', 'panel price-group');
  card.dataset.priceKey = key;
  card.open = expanded.has(key);
  const summary = element('summary', 'price-summary');
  const label = best.profile ? `${best.model} · ${best.profile}` : best.model;
  const profile = best.unit === 'second' ? 'за видео' : best.unit === 'token' ? 'за запрос' : pricingUnits[best.unit];
  const title = element('strong', '', label);
  const headline = element('span', 'price-headline');
  if (best.uncensored) headline.append(element('span', 'price-uncensored', 'Uncensored'));
  if (best.cost != null) {
    headline.append(element('span', '', `${best.provider} · ${priceUSD(best.cost)}${profile ? ' ' + profile : ''}`));
    if (next && saving > 0) {
      const percent = saving < 0.001 ? 'менее 0,1' : pricingNumber.format(saving * 100);
      headline.append(element('span', 'price-saving', `Дешевле на ${percent}% · ${next.provider}`));
    }
    else if (next) headline.append(element('span', 'muted', `Равная цена с ${next.provider}`));
  } else {
    headline.append(element('span', 'muted', 'Нет цены для этих параметров'));
  }
  summary.append(title, headline);
  card.append(summary);
  const wrapper = element('div', 'price-table-wrap');
  wrapper.tabIndex = 0;
  const table = element('table', 'price-table');
  const headers = table.createTHead().insertRow();
  for (const label of ['Поставщик и модель', 'Стоимость', 'Тариф в USD', 'Лимиты и статистика']) {
    const cell = element('th', '', label);
    cell.scope = 'col';
    headers.append(cell);
  }
  const body = table.createTBody();
  for (const offer of offers) {
    const row = body.insertRow();
    const identity = row.insertCell();
    identity.append(element('strong', '', offer.provider));
    if (offer.uncensored) identity.append(element('span', 'price-uncensored', 'Uncensored'));
    identity.append(element('div', 'muted', offer.id));
    if (offer.variant) identity.append(element('div', 'muted', offer.variant));
    const cost = row.insertCell();
    cost.textContent = priceUSD(offer.cost);
    if (offer.reason) cost.append(element('div', 'muted', offer.reason));
    const tariff = row.insertCell();
    if (offer.rates) {
      tariff.append(element('div', 'muted', 'За 1 млн токенов'));
      tariff.append(element('div', '', `Ввод ${priceUSD(offer.rates.input)} · вывод ${priceUSD(offer.rates.output)}`));
      if (offer.rates.cache_read != null) tariff.append(element('div', 'muted', `Чтение кэша ${priceUSD(offer.rates.cache_read)}`));
    } else if (offer.clip_prices) {
      tariff.textContent = offer.cost == null ? '—' : priceUSD(offer.cost) + ' за клип';
      if (offer.note) tariff.append(element('div', 'muted', offer.note));
    } else {
      tariff.textContent = offer.price == null ? (offer.note || '—') : [priceUSD(offer.price), pricingUnits[offer.unit]].filter(Boolean).join(' ');
      if (offer.price != null && offer.note) tariff.append(element('div', 'muted', offer.note));
    }
    const info = row.insertCell();
    if (offer.context) info.append(element('div', '', `Контекст ${pricingNumber.format(offer.context)}`));
    if (offer.max_output) info.append(element('div', '', `Макс. вывод ${pricingNumber.format(offer.max_output)}`));
    if (offer.durations?.length) info.append(element('div', '', `${offer.durations.join(', ')} с`));
    if (offer.latency_ms != null) info.append(element('div', '', `${pricingNumber.format(offer.latency_ms / 1000)} с задержка`));
    if (offer.success_rate != null) info.append(element('div', '', `${pricingNumber.format(offer.success_rate)}% успеха`));
    if (!info.childNodes.length) info.textContent = '—';
  }
  wrapper.append(table);
  card.append(wrapper);
  return card;
}

function renderPricing() {
  const kind = $('pricing-kind').value;
  const onlyUncensored = $('pricing-uncensored').checked;
  for (const field of document.querySelectorAll('.pricing-token-filter')) field.hidden = !['', 'llm', 'decision'].includes(kind);
  $('pricing-video-filter').hidden = !!kind && kind !== 'video';
  $('pricing-reload').disabled = pricingPending;
  $('pricing-families').setAttribute('aria-busy', String(pricingPending));
  $('pricing-results').setAttribute('aria-busy', String(pricingPending));

  const sourceList = $('pricing-sources');
  sourceList.replaceChildren();
  for (const catalog of pricingCatalogs ?? []) {
    const offers = (catalog.offers ?? []).filter(offer => !onlyUncensored || offer.uncensored);
    const count = new Set(offers.map(offer => offer.id)).size;
    const modelCount = onlyUncensored ? `Моделей Uncensored: ${count}.` : `Моделей: ${count}.`;
    const text = catalog.error || `${modelCount} ${catalog.notice ?? ''}`.trim();
    const item = element('li', catalog.error ? 'price-source-error' : '');
    item.append(element('strong', '', catalog.provider), element('span', 'muted', text));
    if (catalog.checked_at) item.title = `Обновлено ${new Date(catalog.checked_at).toLocaleString('ru-RU')}`;
    sourceList.append(item);
  }
  const workload = {input: pricingInput('pricing-input'), output: pricingInput('pricing-output'), cache: pricingInput('pricing-cache'), seconds: pricingInput('pricing-seconds')};
  const query = pricingSearch($('pricing-query').value);
  const groups = pricingGroups(pricingCatalogs ?? [], kind, query, workload, onlyUncensored);
  const visible = groups.filter(group => !$('pricing-comparable').checked || group.next);
  const results = $('pricing-results');
  const expanded = new Set(Array.from(results.querySelectorAll('details[open]'), item => item.dataset.priceKey));
  const cards = new Map(visible.map(group => [group.key, renderPricingGroup(group, expanded)]));
  results.replaceChildren(...cards.values());
  renderPricingFamilies(visible, cards, !onlyUncensored && groups.length && !query && (!kind || kind === 'llm'));
  const message = pricingPending ? 'Загружаем каталоги поставщиков…' : pricingError || (pricingCatalogs && !visible.length ? 'По выбранным параметрам нет предложений.' : '');
  $('pricing-state').textContent = message;
  $('pricing-state').hidden = !message;
}

async function loadPricing() {
  if (pricingPending) return;
  const currentGeneration = generation;
  pricingPending = true;
  pricingError = '';
  renderPricing();
  try {
    const {catalogs} = await api('/pricing');
    if (currentGeneration === generation) pricingCatalogs = catalogs;
  } catch (error) {
    if (currentGeneration === generation) pricingError = error.message;
  } finally {
    if (currentGeneration === generation) {
      pricingPending = false;
      renderPricing();
    }
  }
}

function resetPricing() {
  pricingCatalogs = null;
  pricingPending = false;
  pricingError = '';
  renderPricing();
}

$('pricing-tab').addEventListener('click', () => {
  showTab('pricing');
  if (pricingCatalogs === null) loadPricing();
});
$('pricing-reload').addEventListener('click', loadPricing);
$('logout').addEventListener('click', resetPricing);
for (const id of ['pricing-query', 'pricing-kind', 'pricing-input', 'pricing-output', 'pricing-cache', 'pricing-seconds', 'pricing-uncensored', 'pricing-comparable']) {
  $(id).addEventListener('input', renderPricing);
}
