// Copyright © 2026 Jaime C. Acosta

'use strict';

const descriptionAPI = '/api/media/description';
const descriptionRunning = new Set(['queued', 'scanning', 'preparing', 'indexing']);

function mediaDescriptionControls() {
  return `<section class="surface description-search" aria-label="Description search">
    <div class="row spread">
      <label class="choose-label"><input type="checkbox" data-description-toggle disabled> Description search</label>
      <button type="button" class="button secondary small" data-description-reindex hidden>Re-index</button>
    </div>
    <div class="description-progress stack" data-description-progress hidden>
      <div data-description-state role="status"></div>
      <progress aria-label="Photo indexing progress" hidden></progress>
      <p class="quiet break" data-description-detail hidden></p>
    </div>
    <form class="description-query" role="search" aria-label="Search photos by description" hidden>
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

async function configureMediaDescription(action) {
  const {signal} = viewRequest;
  const result = action === 'reindex'
    ? await api(`${descriptionAPI}/reindex`, {method: 'POST', signal})
    : await api(`${descriptionAPI}/settings`, {method: 'PUT', body: {enabled: true}, signal});
  if (signal.aborted) return;
  dialog.close();
  main.dispatchEvent(new CustomEvent('description-settings', {detail: result}));
}

function mountMediaDescription(path, signal, switchView) {
  const panel = main.querySelector('.description-search');
  if (!panel) return;
  const toggle = panel.querySelector('[data-description-toggle]');
  const reindex = panel.querySelector('[data-description-reindex]');
  const progress = panel.querySelector('[data-description-progress]');
  const state = panel.querySelector('[data-description-state]');
  const meter = panel.querySelector('progress');
  const detail = panel.querySelector('[data-description-detail]');
  const form = panel.querySelector('.description-query');
  const input = form.elements.query;
  const submit = form.querySelector('[type="submit"]');
  const clear = form.querySelector('[data-description-clear]');
  const items = el('#items');
  let activeSearch;
  let searchRequest;
  let status;
  let settingsVersion = 0;
  let timer;

  function stopSearch() {
    searchRequest?.abort();
    clear.hidden = true;
    form.reset();
    if (!activeSearch) return;
    activeSearch = undefined;
    items.innerHTML = '<div class="surface load-state" role="status">Loading media timeline…</div>';
    switchView(false)?.catch(error => {
      if (!signal.aborted) items.innerHTML = failed(error);
    });
  }

  function display(next) {
    const previous = status;
    status = next;
    toggle.checked = next.enabled;
    toggle.disabled = false;
    progress.hidden = !next.enabled;
    reindex.hidden = !next.enabled;
    form.hidden = !next.enabled;
    if (!next.enabled) {
      stopSearch();
      return;
    }
    const running = descriptionRunning.has(next.phase);
    const count = `${numberFormat.format(next.indexed)} of ${plural(next.total, 'photo')} indexed`;
    const skipped = next.skipped ? ` · ${numberFormat.format(next.skipped)} skipped` : '';
    const messages = {
      queued: 'Indexing queued',
      scanning: 'Checking your photo library',
      preparing: 'Preparing the search model',
      indexing: 'Indexing in the background',
      ready: 'Index up to date',
      error: 'Indexing interrupted',
    };
    const summary = `${messages[next.phase]} · ${count}${skipped}`;
    const html = `${next.phase === 'ready' ? icon('check') : ''}<strong>${escape(summary)}</strong>`;
    if (state.innerHTML !== html) state.innerHTML = html;
    state.classList.toggle('description-ready', next.phase === 'ready');
    reindex.disabled = running;
    submit.disabled = next.indexed === 0;
    meter.hidden = !running;
    meter.max = Math.max(1, next.total);
    if (next.phase === 'indexing') meter.value = next.indexed + next.skipped;
    else meter.removeAttribute('value');
    const message = [next.error, next.current && `Processing ${next.current}`,
      next.lastSkip && `Last skipped · ${next.lastSkip}`,
      running && next.started && `Started at ${new Date(next.started).toLocaleTimeString([], {hour: 'numeric', minute: '2-digit'})}`,
      next.phase === 'ready' && next.finished && `Last indexed ${new Date(next.finished).toLocaleString()}`,
      next.phase === 'preparing' && 'The model is downloaded the first time it is needed.'].filter(Boolean).join(' · ');
    if (detail.textContent !== message) detail.textContent = message;
    detail.hidden = !message;
    if (activeSearch && (previous?.generation !== next.generation ||
        (previous?.phase !== 'ready' && next.phase === 'ready'))) refresh();
  }

  function statusError(error) {
    if (signal.aborted) return;
    progress.hidden = false;
    meter.hidden = true;
    detail.hidden = true;
    state.classList.remove('description-ready');
    state.textContent = error.message;
  }

  async function poll() {
    const version = settingsVersion;
    try {
      const next = await api(`${descriptionAPI}/status`, {signal});
      if (!signal.aborted && version === settingsVersion) display(next);
    } catch (error) {
      if (version === settingsVersion) statusError(error);
    } finally {
      if (!signal.aborted) timer = setTimeout(poll, descriptionRunning.has(status?.phase) ? 1500 : 5000);
    }
  }

  async function refresh() {
    if (!activeSearch || !status?.enabled || signal.aborted) return;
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
        ? `<p class="quiet">${matches.length === 60 ? 'Top 60 matches' : plural(matches.length, 'match')}</p><div class="gallery-grid">${matches.map(mediaCard).join('')}</div>`
        : empty('search', 'No photo matches', descriptionRunning.has(status.phase)
          ? 'More photos will become searchable as indexing continues.' : 'Try a shorter or different description.');
      if (focused) [...items.querySelectorAll('.media-card')].find(card => card.dataset.value === focused)?.focus({preventScroll: true});
      updateShareSelectionBar();
    } catch (error) {
      if (!searchSignal.aborted) items.innerHTML = failed(error);
    } finally {
      if (searchRequest === controller && !signal.aborted) items.removeAttribute('aria-busy');
    }
  }

  toggle.addEventListener('change', async () => {
    if (toggle.checked) {
      toggle.checked = false;
      confirm('Enable description search', 'Indexing your photo library can take a long time. It runs in the background and continues when you close this page. Photos are processed on this server.', 'enable-description-search');
      return;
    }
    toggle.disabled = true;
    settingsVersion++;
    try {
      const next = await api(`${descriptionAPI}/settings`, {method: 'PUT', body: {enabled: false}, signal});
      settingsVersion++;
      if (!signal.aborted) display(next);
    } catch (error) {
      if (status) display(status);
      statusError(error);
    }
  }, {signal});
  reindex.addEventListener('click', () => {
    confirm('Re-index photos', 'Rebuilding the description index can take a long time. It runs in the background even if you close this page. Photos will return to search results as they are indexed.', 'reindex-description-search');
  }, {signal});
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    const query = input.value.trim();
    if (!query || submit.disabled) return;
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
  main.addEventListener('description-settings', (event) => {
    settingsVersion++;
    display(event.detail);
  }, {signal});
  signal.addEventListener('abort', () => clearTimeout(timer), {once: true});
  poll();
  return {refresh};
}
