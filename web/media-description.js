// Copyright © 2026 Jaime C. Acosta

'use strict';

const descriptionAPI = '/api/media/description';
const descriptionRunning = new Set(['queued', 'scanning', 'preparing', 'indexing']);

function descriptionSettingsPanel() {
  return `<section class="surface panel preferences description-settings" aria-labelledby="description-settings-title">
    <h3 id="description-settings-title">Description search</h3>
    <div class="description-setting-controls">
      <label class="choose-label"><input type="checkbox" data-description-toggle disabled> Enable description search</label>
    </div>
    <div class="description-progress stack" data-description-progress hidden>
      <div data-description-state role="status"></div>
      <progress aria-label="Photo indexing progress" hidden></progress>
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
  const {signal} = viewRequest;
  const confirmation = dialog.querySelector('#confirm-form');
  const result = await changeDescriptionSettings(action);
  if (confirmation && dialog.open && dialog.contains(confirmation)) dialog.close();
  if (signal.aborted) return;
  main.dispatchEvent(new CustomEvent('description-settings', {detail: result}));
}

function changeDescriptionSettings(action) {
  if (action === 'enable' || action === 'disable') {
    return api(`${descriptionAPI}/settings`, {method: 'PUT', body: {enabled: action === 'enable'}, keepalive: true});
  }
  if (action === 'delete') return api(`${descriptionAPI}/index`, {method: 'DELETE', keepalive: true});
  return api(`${descriptionAPI}/${action}`, {method: 'POST', keepalive: true});
}

function watchDescriptionStatus(signal, onStatus, onError) {
  let current;
  let timer;

  function display(next) {
    if (signal.aborted || (current && next.generation < current.generation)) return;
    current = next;
    onStatus(next);
  }

  async function poll() {
    const previous = current;
    try {
      const next = await api(`${descriptionAPI}/status`, {signal});
      if (previous === current || next.generation > current.generation) display(next);
    } catch (error) {
      if (!signal.aborted && previous === current) onError(error);
    } finally {
      if (!signal.aborted) timer = setTimeout(poll, descriptionRunning.has(current?.phase) ? 1500 : 5000);
    }
  }

  signal.addEventListener('abort', () => clearTimeout(timer), {once: true});
  poll();
  return display;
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
    const messages = {
      queued: 'Indexing queued',
      scanning: 'Checking your photo library',
      preparing: 'Preparing the search model',
      indexing: 'Indexing in the background',
      ready: 'Index up to date',
      stopped: 'Indexing stopped',
      off: 'Indexing has not started',
      error: 'Indexing interrupted',
    };
    const label = next.phase === 'stopped' && !completed
      ? `${messages.stopped} · ${plural(next.indexed, 'photo')} indexed${skipped}`
      : running || next.phase === 'error' ? `${messages[next.phase]} · ${count}${skipped}` : messages[next.phase];
    const html = `${ready ? icon('check') : ''}<strong>${escape(label)}</strong>`;
    if (state.innerHTML !== html) state.innerHTML = html;
    state.classList.toggle('description-ready', ready);
    meter.hidden = !running;
    meter.max = Math.max(1, next.total);
    if (next.phase === 'indexing') meter.value = next.indexed + next.skipped;
    else meter.removeAttribute('value');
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
    summary.hidden = true;
    detail.hidden = true;
    state.classList.remove('description-ready');
    state.textContent = error.message;
  }

  const apply = watchDescriptionStatus(signal, display, statusError);
  async function save(action) {
    saving = true;
    display(status);
    try {
      const next = await changeDescriptionSettings(action);
      saving = false;
      apply(next);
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
  main.addEventListener('description-settings', (event) => apply(event.detail), {signal});
}

function descriptionResult(item) {
  const day = item.date.slice(0, 10);
  return `<article class="description-result">${mediaCard(item)}
    <div class="description-caption"><strong>${escape(item.name)}</strong><time datetime="${escape(day)}">${escape(mediaDay(item.date))}</time></div>
  </article>`;
}

function mountMediaDescription(path, signal, switchView) {
  const panel = main.querySelector('.description-search');
  if (!panel) return;
  const form = panel.querySelector('.description-query');
  const input = form.elements.query;
  const submit = form.querySelector('[type="submit"]');
  const clear = form.querySelector('[data-description-clear]');
  const items = el('#items');
  let activeSearch;
  let searchRequest;

  function stopSearch() {
    if (!activeSearch) return;
    searchRequest?.abort();
    clear.hidden = true;
    form.reset();
    activeSearch = undefined;
    items.innerHTML = '<div class="surface load-state" role="status">Loading media timeline…</div>';
    switchView(false)?.catch(error => {
      if (!signal.aborted) items.innerHTML = failed(error);
    });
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
      const focused = document.activeElement?.closest('.media-card')?.dataset.value;
      entries.clear();
      remember(matches);
      items.innerHTML = matches.length
        ? `<div class="description-results"><p class="quiet">${matches.length === 60 ? 'Top 60 matches' : plural(matches.length, 'match')}</p><div class="gallery-grid">${matches.map(descriptionResult).join('')}</div></div>`
        : empty('search', 'No photo matches', 'Try a shorter or different description.');
      if (focused) [...items.querySelectorAll('.media-card')].find(card => card.dataset.value === focused)?.focus({preventScroll: true});
      updateShareSelectionBar();
    } catch (error) {
      if (!searchSignal.aborted) items.innerHTML = failed(error);
    } finally {
      if (searchRequest === controller && !signal.aborted) items.removeAttribute('aria-busy');
    }
  }

  form.addEventListener('submit', (event) => {
    event.preventDefault();
    const query = input.value.trim();
    if (!query || panel.hidden || submit.disabled) return;
    activeSearch = {query, from: form.elements.from.value, through: form.elements.through.value};
    clear.hidden = false;
    switchView(true);
    items.innerHTML = '<div class="surface load-state" role="status">Searching photos…</div>';
    refresh();
  }, {signal});
  clear.addEventListener('click', () => {
    stopSearch();
    input.focus();
  }, {signal});
  function hideSearch() {
    panel.hidden = true;
    stopSearch();
  }
  watchDescriptionStatus(signal, (status) => {
    if (status.enabled && (status.phase === 'ready' || (status.phase === 'stopped' && status.finished))) {
      submit.disabled = status.indexed === 0;
      panel.hidden = false;
    } else {
      hideSearch();
    }
  }, hideSearch);
  return {refresh};
}
