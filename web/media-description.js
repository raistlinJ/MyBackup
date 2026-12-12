// Copyright © 2026 Jaime C. Acosta

'use strict';

const descriptionAPI = '/api/media/description';
const descriptionRunning = new Set(['queued', 'scanning', 'preparing', 'indexing']);
const descriptionMessages = {
  queued: 'Indexing queued',
  scanning: 'Checking your photo library',
  preparing: 'Preparing the search model',
  indexing: 'Indexing in the background',
  ready: 'Index up to date',
  stopped: 'Indexing stopped',
  off: 'Indexing has not started',
  error: 'Indexing interrupted',
};
const descriptionStatusEvents = new EventTarget();
const descriptionSearchStorageKey = 'mybackup.description-search.v1';
const savedDescriptionSearches = new Map();
let descriptionStatus;
let descriptionStatusError;

function storeDescriptionSearches() {
  try {
    if (session?.accountId && savedDescriptionSearches.size) {
      sessionStorage.setItem(descriptionSearchStorageKey, JSON.stringify({
        accountId: session.accountId,
        folders: [...savedDescriptionSearches],
      }));
    } else {
      sessionStorage.removeItem(descriptionSearchStorageKey);
    }
  } catch {
    // Keep the in-memory search available when storage is unavailable.
  }
}

function clearDescriptionSearches() {
  savedDescriptionSearches.clear();
  storeDescriptionSearches();
}

function restoreDescriptionSearches() {
  savedDescriptionSearches.clear();
  try {
    const stored = JSON.parse(sessionStorage.getItem(descriptionSearchStorageKey));
    if (session.accountId && stored?.accountId === session.accountId && Array.isArray(stored.folders)) {
      for (const [path, saved] of new Map(stored.folders)) {
        if (typeof path === 'string' && saved?.draft) savedDescriptionSearches.set(path, saved);
      }
      return;
    }
  } catch {
    // An unreadable record is treated as an empty search history.
  }
  clearDescriptionSearches();
}

function showDescriptionProgress(status) {
  const link = el('#description-index-link');
  link.hidden = !descriptionRunning.has(status?.phase);
  if (link.hidden) return;
  const percent = link.querySelector('[data-index-percent]');
  const processed = status.indexed + status.skipped;
  const details = [descriptionMessages[status.phase]];
  percent.hidden = status.phase !== 'indexing' || status.total <= 0;
  if (!percent.hidden) {
    percent.textContent = `${Math.min(100, Math.floor(processed * 100 / status.total))}%`;
    details[0] = `Indexing photos, ${numberFormat.format(processed)} of ${numberFormat.format(status.total)} processed`;
  }
  details.push(...descriptionRemaining(status), 'Open Search settings');
  link.title = details.join('\n');
  link.setAttribute('aria-label', details.join('. '));
}

function descriptionRemaining(status) {
  if ((status.phase !== 'indexing' && status.phase !== 'preparing') || status.total <= 0) return [];
  const remaining = Math.max(0, status.total - status.indexed - status.skipped);
  const count = `${plural(remaining, 'photo')} left`;
  return remaining ? [count, descriptionTimeRemaining(status.etaSeconds)] : [count];
}

function descriptionTimeRemaining(seconds) {
  if (!seconds) return 'Estimating time remaining…';
  if (seconds < 60) return 'Less than a minute remaining';
  const minutes = Math.round(seconds / 60);
  const hours = Math.floor(minutes / 60);
  const extraMinutes = minutes % 60;
  const parts = [hours && plural(hours, 'hour'), extraMinutes && plural(extraMinutes, 'minute')].filter(Boolean);
  return `About ${parts.join(' ')} remaining`;
}

function descriptionSearchAvailable(status) {
  return Boolean(status?.enabled && (status.finished || status.phase === 'ready'));
}

function applyDescriptionStatus(next) {
  const previous = descriptionStatus;
  if (previous && next.generation < previous.generation) return;
  descriptionStatus = next;
  descriptionStatusError = undefined;
  if (!descriptionSearchAvailable(next) && savedDescriptionSearches.size) clearDescriptionSearches();
  showDescriptionProgress(next);
  descriptionStatusEvents.dispatchEvent(new Event('change'));
  if (previous && next.phase === 'ready' && next.finished && next.finished !== previous.finished) {
    const skipped = next.skipped ? `, ${plural(next.skipped, 'photo')} skipped` : '';
    showToast(`Photo indexing finished. ${plural(next.indexed, 'photo')} indexed${skipped}.`);
  }
}

function startDescriptionStatusWatch(signal) {
  restoreDescriptionSearches();
  signal.addEventListener('abort', () => {
    descriptionStatus = descriptionStatusError = undefined;
    savedDescriptionSearches.clear();
    showDescriptionProgress();
  }, {once: true});
  watchUpdates(signal, async () => {
    const previous = descriptionStatus;
    try {
      const next = await api(`${descriptionAPI}/status`, {signal: AbortSignal.any([signal, AbortSignal.timeout(10000)])});
      if (!signal.aborted && (previous === descriptionStatus || next.generation > descriptionStatus.generation)) {
        applyDescriptionStatus(next);
      }
    } catch (error) {
      if (!signal.aborted && previous === descriptionStatus) {
        descriptionStatusError = error;
        descriptionStatusEvents.dispatchEvent(new Event('change'));
      }
    }
  }, true, () => descriptionRunning.has(descriptionStatus?.phase) ? 1500 : 5000);
}

function descriptionSettingsPanel() {
  return `<section class="surface panel preferences description-settings" aria-labelledby="description-settings-title">
    <h3 id="description-settings-title">Description search</h3>
    <div class="description-setting-controls">
      <label class="choose-label"><input type="checkbox" data-description-toggle disabled> Enable description search</label>
    </div>
    <div class="description-progress stack" data-description-progress hidden>
      <div data-description-state role="status"></div>
      <progress aria-label="Photo indexing progress" aria-describedby="description-progress-estimate" hidden></progress>
      <p id="description-progress-estimate" class="quiet" hidden></p>
      <dl class="description-summary" hidden></dl>
      <p class="quiet break" data-description-detail hidden></p>
    </div>
    <div class="row description-actions">
      <button type="button" class="button secondary small" data-description-start hidden>Start indexing</button>
      <button type="button" class="button secondary small" data-description-stop hidden>Stop indexing</button>
      <button type="button" class="button plain small" data-description-reindex hidden>Rebuild index</button>
      <button type="button" class="button danger-text small" data-description-delete hidden>Delete index</button>
    </div>
  </section>`;
}

function mediaDescriptionSearch() {
  return `<section class="surface description-search" aria-label="Description search" hidden>
    <form class="description-query" role="search" aria-label="Search photos by description">
      <input type="search" name="query" aria-label="Describe a photo" maxlength="200" placeholder="Try ‘a dog in the snow’" autocomplete="off" required>
      <button type="submit" class="button primary" disabled>${icon('search')}Search</button>
      <button type="button" class="button plain" data-description-clear hidden>Back to timeline</button>
      <details class="description-dates">
        <summary>Date filters</summary>
        <div class="row"><label>From <input type="date" name="from"></label><label>Through <input type="date" name="through"></label></div>
      </details>
    </form>
  </section>`;
}

async function configureDescriptionSettings(action) {
  const account = session;
  const confirmation = dialog.querySelector('#confirm-form');
  const result = await changeDescriptionSettings(action);
  if (confirmation && dialog.open && dialog.contains(confirmation)) dialog.close();
  if (session === account) applyDescriptionStatus(result);
}

function changeDescriptionSettings(action) {
  if (action === 'enable' || action === 'disable') {
    return api(`${descriptionAPI}/settings`, {method: 'PUT', body: {enabled: action === 'enable'}, keepalive: true});
  }
  if (action === 'delete') return api(`${descriptionAPI}/index`, {method: 'DELETE', keepalive: true});
  return api(`${descriptionAPI}/${action}`, {method: 'POST', keepalive: true});
}

function watchDescriptionStatus(signal, onStatus, onError) {
  function display() {
    if (descriptionStatusError) onError(descriptionStatusError);
    else if (descriptionStatus) onStatus(descriptionStatus);
  }
  descriptionStatusEvents.addEventListener('change', display, {signal});
  display();
}

function mountDescriptionSettings(signal) {
  const panel = main.querySelector('.description-settings');
  const toggle = panel.querySelector('[data-description-toggle]');
  const start = panel.querySelector('[data-description-start]');
  const stop = panel.querySelector('[data-description-stop]');
  const reindex = panel.querySelector('[data-description-reindex]');
  const deleteIndex = panel.querySelector('[data-description-delete]');
  const progress = panel.querySelector('[data-description-progress]');
  const state = panel.querySelector('[data-description-state]');
  const meter = panel.querySelector('progress');
  const estimate = panel.querySelector('#description-progress-estimate');
  const summary = panel.querySelector('.description-summary');
  const detail = panel.querySelector('[data-description-detail]');
  let status;
  let saving = false;

  function display(next) {
    status = next;
    if (!saving) toggle.checked = next.enabled;
    for (const control of [toggle, start, stop, reindex, deleteIndex]) control.disabled = saving;
    start.hidden = next.indexing;
    stop.hidden = !next.indexing;
    reindex.hidden = deleteIndex.hidden = !(next.indexing || next.finished || next.indexed || next.skipped);
    progress.hidden = false;
    const ready = next.phase === 'ready';
    const completed = next.finished && (ready || next.phase === 'stopped');
    const running = descriptionRunning.has(next.phase);
    const count = `${numberFormat.format(next.indexed)} of ${plural(next.total, 'photo')} indexed`;
    const skipped = next.skipped ? ` · ${numberFormat.format(next.skipped)} skipped` : '';
    const label = next.phase === 'stopped' && !completed
      ? `${descriptionMessages.stopped} · ${plural(next.indexed, 'photo')} indexed${skipped}`
      : running || next.phase === 'error' ? `${descriptionMessages[next.phase]} · ${count}${skipped}` : descriptionMessages[next.phase];
    const html = `${ready ? icon('check') : ''}<strong>${escape(label)}</strong>`;
    if (state.innerHTML !== html) state.innerHTML = html;
    state.classList.toggle('description-ready', ready);
    meter.hidden = !running;
    meter.max = Math.max(1, next.total);
    if (next.phase === 'indexing') meter.value = next.indexed + next.skipped;
    else meter.removeAttribute('value');
    const remaining = descriptionRemaining(next).join(' · ');
    if (estimate.textContent !== remaining) estimate.textContent = remaining;
    estimate.hidden = !remaining;
    summary.hidden = !completed;
    if (completed) {
      const completedAt = new Date(next.finished).toLocaleString(undefined, {dateStyle: 'medium', timeStyle: 'short'});
      const indexed = numberFormat.format(next.indexed);
      const photoCount = ready ? `${indexed} of ${numberFormat.format(next.total)}` : indexed;
      const metrics = `<div><dt>Last completed</dt><dd><time datetime="${escape(next.finished)}">${escape(completedAt)}</time></dd></div>
        <div><dt>Photos indexed</dt><dd>${photoCount}</dd></div>
        <div><dt>Photos skipped</dt><dd>${numberFormat.format(next.skipped)}</dd></div>
        <div><dt>Index size</dt><dd>${size(next.indexBytes)}</dd></div>`;
      if (summary.innerHTML !== metrics) summary.innerHTML = metrics;
    }
    const message = [next.error, next.current && `Processing ${next.current}`,
      next.lastSkip && `Last skipped · ${next.lastSkip}`,
      !next.enabled && next.indexing && 'Indexing continues while search is turned off.',
      next.phase === 'stopped' && 'Start indexing to resume from saved progress.',
      running && next.started && `Started at ${new Date(next.started).toLocaleTimeString([], {hour: 'numeric', minute: '2-digit'})}`,
      next.phase === 'preparing' && 'The model is downloaded the first time it is needed.'].filter(Boolean).join(' · ');
    if (detail.textContent !== message) detail.textContent = message;
    detail.hidden = !message;
  }

  function statusError(error) {
    if (signal.aborted) return;
    progress.hidden = false;
    meter.hidden = true;
    estimate.hidden = true;
    summary.hidden = true;
    detail.hidden = true;
    state.classList.remove('description-ready');
    state.textContent = error.message;
  }

  watchDescriptionStatus(signal, display, statusError);
  async function save(action) {
    const account = session;
    saving = true;
    display(status);
    try {
      const next = await changeDescriptionSettings(action);
      saving = false;
      if (session === account) applyDescriptionStatus(next);
      if (!signal.aborted && status !== next) display(status);
    } catch (error) {
      if (signal.aborted) return;
      saving = false;
      if (status) display(status);
      statusError(error);
    }
  }
  toggle.addEventListener('change', () => {
    if (toggle.checked && status.generation === 0) {
      toggle.checked = false;
      confirm('Enable description search', 'Indexing your photo library can take a long time. It runs in the background and continues when you close this page. Search will appear in Media when indexing finishes. Photos are processed on this server.', 'enable-description-search');
      return;
    }
    save(toggle.checked ? 'enable' : 'disable');
  }, {signal});
  start.addEventListener('click', () => {
    confirm('Start indexing', 'Photo indexing can take a long time. It resumes from any saved progress and runs on the server even after you leave this page.', 'start-description-index');
  }, {signal});
  stop.addEventListener('click', () => save('stop'), {signal});
  deleteIndex.addEventListener('click', () => {
    confirm('Delete index', 'Delete all saved description search data for this library and stop indexing? Choose Start indexing to create a new index.', 'delete-description-index', '', true);
  }, {signal});
  reindex.addEventListener('click', () => {
    confirm('Rebuild index', 'Delete the current description index and start from scratch? Rebuilding can take a long time, and it runs in the background even if you close this page.', 'reindex-description-search', '', true);
  }, {signal});
}

function descriptionResult(item) {
  const day = item.date.slice(0, 10);
  return `<article class="description-result">${mediaCard(item)}
    <div class="description-caption"><strong>${escape(item.name)}</strong><time datetime="${escape(day)}">${escape(mediaDay(item.date))}</time></div>
  </article>`;
}

function mountMediaDescription(path, signal, switchView, preserveTimelineScroll) {
  const panel = main.querySelector('.description-search');
  if (!panel) return;
  const form = panel.querySelector('.description-query');
  const input = form.elements.query;
  const submit = form.querySelector('[type="submit"]');
  const clear = form.querySelector('[data-description-clear]');
  const dates = form.querySelector('.description-dates');
  const items = el('#items');
  let saved = savedDescriptionSearches.get(path) ?? {};
  let activeSearch;
  let searchRequest;
  let scrollTimer;

  if (saved.draft) {
    const {query, from, through} = saved.draft;
    input.value = query;
    form.elements.from.value = from;
    form.elements.through.value = through;
    dates.open = Boolean(from || through);
  }

  function draftValues() {
    return {query: input.value, from: form.elements.from.value, through: form.elements.through.value};
  }

  function rememberSearch() {
    savedDescriptionSearches.set(path, saved);
    storeDescriptionSearches();
  }

  function readingLine() {
    return mobileLayout.matches ? el('.topbar').getBoundingClientRect().bottom : 0;
  }

  function resultScrollPosition() {
    const cards = items.querySelectorAll('.description-result');
    if (!cards.length) return;
    const y = Math.max(0, window.scrollY);
    if (y === 0) return {y};
    const line = readingLine();
    for (const card of cards) {
      const bounds = card.getBoundingClientRect();
      if (bounds.bottom > line) {
        return {y, path: card.querySelector('.media-card').dataset.value, offset: bounds.top - line};
      }
    }
    return {y};
  }

  function saveScrollPosition() {
    clearTimeout(scrollTimer);
    scrollTimer = undefined;
    if (!activeSearch || !session || !items.isConnected) return;
    const position = resultScrollPosition();
    const previous = saved.scroll;
    if (!position || (position.y === previous?.y && position.path === previous.path && position.offset === previous.offset)) return;
    saved.scroll = position;
    rememberSearch();
  }

  function restoreScrollPosition() {
    const position = saved.scroll;
    if (!position || !Number.isFinite(position.y)) return;
    const card = position.path && items.querySelector(`.media-card[data-value="${CSS.escape(position.path)}"]`)?.closest('.description-result');
    if (card && Number.isFinite(position.offset)) {
      const {top, height} = card.getBoundingClientRect();
      const offset = Math.max(position.offset, 1 - height);
      window.scrollBy({top: top - readingLine() - offset, behavior: 'instant'});
    } else {
      window.scrollTo({top: position.y, behavior: 'instant'});
    }
  }

  window.addEventListener('scroll', () => {
    if (activeSearch && scrollTimer === undefined) scrollTimer = setTimeout(saveScrollPosition, 150);
  }, {passive: true, signal});
  window.addEventListener('pagehide', saveScrollPosition, {signal});
  signal.addEventListener('abort', saveScrollPosition, {once: true});

  function stopSearch() {
    if (savedDescriptionSearches.delete(path)) storeDescriptionSearches();
    saved = {};
    form.reset();
    dates.open = false;
    if (!activeSearch) return;
    searchRequest?.abort();
    clear.hidden = true;
    activeSearch = undefined;
    items.innerHTML = '<div class="surface load-state" role="status">Loading media timeline…</div>';
    switchView(false)?.catch(error => {
      if (!signal.aborted && !activeSearch) items.innerHTML = failed(error);
    });
  }

  function renderMatches(matches) {
    const focused = document.activeElement?.closest('.media-card')?.dataset.value;
    entries.clear();
    remember(matches);
    items.innerHTML = matches.length
      ? `<div class="description-results"><p class="quiet">${matches.length === 60 ? 'Top 60 matches' : plural(matches.length, 'match')}</p><div class="gallery-grid">${matches.map(descriptionResult).join('')}</div></div>`
      : empty('search', 'No photo matches', 'Try a shorter or different description.');
    if (focused) [...items.querySelectorAll('.media-card')].find(card => card.dataset.value === focused)?.focus({preventScroll: true});
    updateShareSelectionBar();
    restoreScrollPosition();
  }

  async function refresh() {
    if (!activeSearch || panel.hidden || signal.aborted) return;
    searchRequest?.abort();
    const controller = new AbortController();
    searchRequest = controller;
    const searchSignal = AbortSignal.any([signal, controller.signal]);
    items.setAttribute('aria-busy', 'true');
    try {
      const {items: matches} = await api(endpoint('media/description/search', path), {
        method: 'POST', body: activeSearch, signal: searchSignal,
      });
      if (searchSignal.aborted) return;
      saved.scroll = resultScrollPosition() ?? saved.scroll;
      saved.matches = matches;
      rememberSearch();
      renderMatches(matches);
    } catch (error) {
      if (!searchSignal.aborted) items.innerHTML = failed(error);
    } finally {
      if (searchRequest === controller && !signal.aborted) items.removeAttribute('aria-busy');
    }
  }

  function showSearch() {
    activeSearch = saved.criteria;
    clear.hidden = false;
    switchView(true);
    if (saved.matches) {
      renderMatches(saved.matches);
      return;
    }
    items.innerHTML = '<div class="surface load-state" role="status">Searching photos…</div>';
    refresh();
  }

  form.addEventListener('input', () => {
    saved.draft = draftValues();
    rememberSearch();
  }, {signal});
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    const draft = draftValues();
    const query = draft.query.trim();
    if (!query || panel.hidden || submit.disabled) return;
    saved = {draft, criteria: {...draft, query}};
    rememberSearch();
    showSearch();
  }, {signal});
  clear.addEventListener('click', () => {
    stopSearch();
    input.focus();
  }, {signal});
  function displayStatus(status) {
    if (!status) return;
    const available = descriptionSearchAvailable(status);
    if (panel.hidden !== !available) preserveTimelineScroll(() => { panel.hidden = !available; });
    submit.disabled = !available || status.indexed === 0;
    if (!available) stopSearch();
    else if (!activeSearch && saved.criteria) showSearch();
  }
  watchDescriptionStatus(signal, displayStatus, () => displayStatus(descriptionStatus));
  return {refresh};
}
