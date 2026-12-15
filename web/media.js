// Copyright © 2026 Jaime C. Acosta

'use strict';

const MEDIA_CHUNK_SIZE = 24;
const MEDIA_CONCURRENT_LOADS = 2;
const MEDIA_RENDERED_CHUNKS = 24;
const MEDIA_CACHED_CHUNKS = 40;
const MEDIA_MONTH_LINE = 64;
const mediaTimelineStorageKey = 'mybackup.media-timeline.v1';
const savedTimelinePositions = new Map();
const mediaMonthFormat = new Intl.DateTimeFormat(undefined, {month: 'long', year: 'numeric', timeZone: 'UTC'});
const mediaShortMonthFormat = new Intl.DateTimeFormat(undefined, {month: 'short', timeZone: 'UTC'});
const mediaDayFormat = new Intl.DateTimeFormat(undefined, {month: 'short', day: 'numeric', year: 'numeric', timeZone: 'UTC'});
// Track selected items across filters without retaining the contents of every month.
const selectedMediaMembership = new Map();
let selectedMediaRevision;
let selectedMediaEpoch;

function clearMediaTimelinePositions() {
  savedTimelinePositions.clear();
  try {
    sessionStorage.removeItem(mediaTimelineStorageKey);
  } catch {
    // Storage can be unavailable in this tab.
  }
}

function restoreMediaTimelinePositions(accountId) {
  savedTimelinePositions.clear();
  try {
    const stored = JSON.parse(sessionStorage.getItem(mediaTimelineStorageKey));
    if (accountId && stored?.accountId === accountId && Array.isArray(stored.positions)) {
      for (const [view, anchor] of new Map(stored.positions)) {
        if (typeof view === 'string' && Number.isFinite(anchor?.y)) savedTimelinePositions.set(view, anchor);
      }
      return;
    }
  } catch {
    // An unreadable record is treated as an empty history.
  }
  clearMediaTimelinePositions();
}

function saveMediaTimelinePosition(view, anchor, accountId) {
  if (anchor.y === 0) {
    if (!savedTimelinePositions.delete(view)) return;
  } else {
    const previous = savedTimelinePositions.get(view);
    if (previous && JSON.stringify(previous) === JSON.stringify(anchor)) return;
    savedTimelinePositions.set(view, anchor);
  }
  try {
    if (accountId && savedTimelinePositions.size) {
      sessionStorage.setItem(mediaTimelineStorageKey, JSON.stringify({accountId, positions: [...savedTimelinePositions]}));
    } else {
      sessionStorage.removeItem(mediaTimelineStorageKey);
    }
  } catch {
    // The in-memory positions are still available while navigating in this tab.
  }
}

function mediaDay(timestamp) {
  return mediaDayFormat.format(new Date(`${timestamp.slice(0, 10)}T00:00:00Z`));
}

function mediaCard(item) {
  const detail = item.date ? `${item.path} · ${mediaDay(item.date)}` : item.path;
  return `<div class="media-tile">${shareCheckbox(item)}<button type="button" class="media-card media-card-${item.kind}" data-action="preview" data-value="${escape(item.path)}"
    aria-label="Open ${escape(item.name)}" title="${escape(detail)}">${thumb(item)}
    <span class="media-label">${escape(item.name)}</span></button></div>`;
}

async function mediaView(signal) {
  const filters = [['', 'All media'], ['image', 'Photos'], ['video', 'Videos'], ['audio', 'Audio']];
  const kind = filters.find(([value]) => value === route.params.get('kind'))?.[0] || '';
  const path = route.params.get('path') || '';
  const account = session;
  const timelineView = JSON.stringify([path, kind]);
  const buttons = filters.map(([value, label]) => {
    const query = {};
    if (path) query.path = path;
    if (value) query.kind = value;
    return `<a href="${escape(withQuery('#media', query))}" class="button plain small"${kind === value ? ' aria-current="true"' : ''}>${label}</a>`;
  }).join('');
  const upload = button('Upload media', 'upload-media', {appearance: 'primary', glyph: 'upload'});
  const refresh = button('Refresh', 'refresh', {glyph: 'refresh'});
  const mediaType = filters.find(([value]) => value === kind)[1];
  main.innerHTML = `${header('Media', 'Browse photos, videos, and audio from your backups.', `${upload}${refresh}`)}
    <div class="toolbar media-toolbar"><nav id="media-type-filters" class="filter-group" aria-label="Media type">${buttons}</nav>${menuButton(mediaType, 'media-type-filters', `Media type · ${mediaType}`)}${shareSelectionControls()}</div>
    ${kind === 'video' || kind === 'audio' ? '' : mediaDescriptionSearch()}
    ${path ? `<p class="breadcrumbs">${linkButton('All folders', '#media', 'plain small')}<span aria-current="location">${escape(path)}</span></p>` : ''}
    <p class="quiet media-refresh-status" id="media-refresh-status" role="status" hidden></p><div id="items"></div>${shareSelectionToolbar()}`;

  const container = el('#items');
  const refreshStatus = el('#media-refresh-status');
  let snapshot;
  let revision;
  let workspaceRevision;
  let lastRead = -Infinity;
  let pending;
  let searching = false;
  let startup;
  let positionTimer;

  function savePosition() {
    clearTimeout(positionTimer);
    positionTimer = undefined;
    if (snapshot && session === account) saveMediaTimelinePosition(timelineView, snapshot.anchor(), account.accountId);
  }

  function clearGallery() {
    snapshot?.dispose();
    snapshot = undefined;
    mediaImageSource = undefined;
    entries.clear();
  }

  function displayTimeline(result) {
    if (revision === result.revision) return;
    revision = result.revision;
    const anchor = snapshot?.anchor() ?? savedTimelinePositions.get(timelineView);
    clearGallery();
    if (!result.months.length) {
      container.innerHTML = empty('image', 'No media found', kind ? 'Try another media type.' : 'Upload photos, videos, or audio to add them to your library.');
      return;
    }
    snapshot = mountMediaTimeline(container, path, kind, result, () => read(true));
    mediaImageSource = snapshot.images;
    snapshot.restore(anchor);
  }

  async function update(force, observedRevision) {
    if (searching) return;
    let result;
    try {
      result = await api(endpoint('media/timeline', path, {kind, first: MEDIA_CHUNK_SIZE, ...(force ? {refresh: '1'} : {})}), {signal});
    } catch (error) {
      if (signal.aborted || searching) return;
      if (!path || error.status !== 404) {
        if (!snapshot && !container.querySelector('.media-card')) throw error;
        refreshStatus.textContent = 'Could not update the media timeline. Try Refresh.';
        refreshStatus.hidden = false;
        return;
      }
      startup?.abort();
      refreshStatus.hidden = true;
      lastRead = performance.now();
      workspaceRevision = observedRevision;
      if (revision !== 'missing') {
        revision = 'missing';
        clearGallery();
        const parent = path.split('/').slice(0, -1).join('/');
        const href = parent ? withQuery('#media', {kind, path: parent}) : '#media';
        container.innerHTML = empty('folder', 'Folder unavailable', 'This folder may have been moved or deleted.',
          linkButton(parent ? 'Open parent folder' : 'Open all folders', href));
      }
      return;
    }
    if (signal.aborted || searching) return;
    startup?.abort();
    refreshStatus.hidden = true;
    lastRead = performance.now();
    workspaceRevision = result.workspaceRevision ?? observedRevision;
    displayTimeline(result);
  }

  function read(force = false, observedRevision) {
    if (!pending) {
      pending = update(force, observedRevision).finally(() => { pending = undefined; });
    }
    return pending;
  }

  function openTimeline() {
    if (searching || signal.aborted) return;
    startup?.abort();
    const controller = new AbortController();
    startup = controller;
    const startupSignal = controller.signal;
    signal.addEventListener('abort', () => controller.abort(), {once: true, signal: startupSignal});
    const previewGrid = (tiles) => `<div class="media-months media-startup"><div class="media-month-chunks">
      <div class="media-chunk"><div class="gallery-grid">${tiles}</div></div></div></div>`;
    container.innerHTML = previewGrid('<span class="media-placeholder" aria-hidden="true"></span>'.repeat(12));
    refreshStatus.textContent = 'Finding media on the server…';
    refreshStatus.hidden = false;
    let previewCount = 0;
    watchUpdates(startupSignal, async () => {
      const early = await api(endpoint('media/timeline', path, {kind, startup: '1', first: MEDIA_CHUNK_SIZE}), {signal: startupSignal});
      if (startupSignal.aborted) return;
      if (!early.starting) {
        controller.abort();
        displayTimeline(early);
        refreshStatus.textContent = 'Checking for updates…';
      } else if (early.items.length > previewCount) {
        const added = early.items.slice(previewCount);
        remember(added);
        if (previewCount === 0) container.innerHTML = previewGrid(added.map(mediaCard).join(''));
        else container.querySelector('.gallery-grid').insertAdjacentHTML('beforeend', added.map(mediaCard).join(''));
        previewCount = early.items.length;
        refreshStatus.textContent = 'Loading media timeline…';
      }
    }, true, () => 650);
    return read().finally(() => controller.abort());
  }

  const descriptions = mountMediaDescription(path, signal, (active) => {
    if (active) savePosition();
    startup?.abort();
    refreshStatus.hidden = true;
    searching = active;
    clearGallery();
    revision = undefined;
    if (!active) return openTimeline();
  }, (change) => {
    const anchor = snapshot?.anchor();
    change();
    if (anchor?.y) snapshot.restore(anchor);
  });
  refreshMedia = () => searching ? descriptions.refresh() : read(true);
  window.addEventListener('scroll', () => {
    if (snapshot && positionTimer === undefined) positionTimer = setTimeout(savePosition, 150);
  }, {passive: true, signal});
  window.addEventListener('pagehide', savePosition, {signal});
  signal.addEventListener('abort', () => {
    savePosition();
    snapshot?.dispose();
  }, {once: true});
  try {
    await openTimeline();
  } finally {
    watchChanges(signal, (current, resumed) => {
      if (resumed || current !== workspaceRevision || performance.now() - lastRead >= FILESYSTEM_REFRESH_MS) {
        return read(resumed, current);
      }
    }, () => !searching);
  }
}

function mountMediaTimeline(container, path, kind, result, reload) {
  const {revision} = result;
  const controller = new AbortController();
  const {signal} = controller;
  const months = result.months;
  const byMonth = new Map(months.map((month, index) => [month.month, index]));
  const positions = new Map();
  const rendered = new Map();
  const pages = new Map();
  const waiting = new Set();
  const chunksByNode = new WeakMap();
  let inFlight = 0;
  let scrollFrame;
  let activeMonth;
  let activeYear;
  const thumbnails = new Map([...container.querySelectorAll('img[data-thumb].loaded')]
    .slice(0, MEDIA_CHUNK_SIZE * 3).map((image) => [image.getAttribute('src'), image]));

  const years = new Map();
  for (const month of months) {
    const year = month.month.slice(0, 4);
    if (!years.has(year)) years.set(year, []);
    const time = new Date(`${month.month}-01T00:00:00Z`);
    month.label = mediaMonthFormat.format(time);
    month.shortLabel = mediaShortMonthFormat.format(time);
    years.get(year).push(month);
  }
  container.innerHTML = `<div class="media-layout">
    <div class="media-month-jump">
      <span>Jump to month</span>
      <button type="button" class="button secondary" data-menu-target="media-month-options" aria-label="Jump to month"
        aria-describedby="media-month-current" aria-controls="action-menu" aria-expanded="false">
        <span id="media-month-current">${escape(months[0].label)}</span><span class="dropdown-chevron" aria-hidden="true"></span>
      </button>
      <nav id="media-month-options" aria-label="Months by year">${[...years].map(([year, yearMonths]) => `<div>
        <h3>${year}</h3>
        ${yearMonths.map((month) => `<button type="button" class="button plain" data-jump-month="${month.month}">${escape(month.label)}</button>`).join('')}
      </div>`).join('')}</nav>
    </div>
    <div class="media-months">${months.map((month) => `<section class="media-month" data-month="${month.month}" aria-labelledby="month-${month.month}">
      <header class="media-month-heading"><label class="share-select"><input type="checkbox" data-select-month="${month.month}" aria-label="Select all in ${escape(month.label)}"></label>
        <h2 id="month-${month.month}">${escape(month.label)}</h2><span class="quiet">${plural(month.count, 'item')}</span></header>
      <div class="media-month-chunks"></div></section>`).join('')}</div>
    <nav class="media-timeline" aria-label="Media timeline"><div class="media-timeline-label" aria-hidden="true">Timeline</div>
      <div class="media-timeline-entries">${[...years].map(([year, yearMonths]) => `<div class="media-timeline-year">
        <button type="button" class="media-timeline-jump year" data-year="${year}" aria-label="Jump to ${year}">${year}</button>
        ${yearMonths.map((month) => `<button type="button" class="media-timeline-jump month" data-month="${month.month}"
          aria-label="Jump to ${escape(month.label)}" title="${escape(month.label)}">${escape(month.shortLabel)}</button>`).join('')}
      </div>`).join('')}</div></nav></div>`;

  mountMediaDragSelection(container, signal);
  const mobileTimeline = container.querySelector('.media-month-jump');
  const monthButton = mobileTimeline.querySelector('[data-menu-target]');
  const monthLabel = monthButton.querySelector('#media-month-current');
  const mobileMonths = mobileTimeline.querySelectorAll('[data-jump-month]');
  const timeline = container.querySelector('.media-timeline');
  const timelineEntries = timeline.querySelector('.media-timeline-entries');
  const monthNodes = container.querySelectorAll('.media-month');
  const timelineMonths = timeline.querySelectorAll('[data-month]');
  const timelineYears = new Map([...timeline.querySelectorAll('[data-year]')].map((node) => [node.dataset.year, node]));

  const observer = new IntersectionObserver((changes) => {
    if (signal.aborted) return;
    for (const change of changes) {
      const chunk = chunksByNode.get(change.target);
      chunk.near = change.isIntersecting;
      if (chunk.near) {
        if (rendered.has(chunk)) {
          rendered.delete(chunk);
          rendered.set(chunk, chunk.items);
        } else if (!chunk.loading && !chunk.failed) {
          waiting.add(chunk);
        }
      } else {
        waiting.delete(chunk);
      }
    }
    drain();
    trimRendered();
  }, {rootMargin: '360px 0px 540px'});

  for (const [index, month] of months.entries()) {
    month.node = monthNodes[index];
    month.jump = timelineMonths[index];
    month.mobileJump = mobileMonths[index];
    month.checkbox = month.node.querySelector('[data-select-month]');
    month.selectedPaths = new Set();
    month.chunks = [];
    const shells = document.createDocumentFragment();
    for (let offset = 0; offset < month.count; offset += MEDIA_CHUNK_SIZE) {
      const count = Math.min(MEDIA_CHUNK_SIZE, month.count - offset);
      const node = document.createElement('div');
      node.className = 'media-chunk';
      node.dataset.offset = offset;
      for (const columns of [2, 3, 4, 6]) node.style.setProperty(`--media-rows-${columns}`, Math.ceil(count / columns));
      const chunk = {node, monthIndex: index, offset, count};
      month.chunks.push(chunk);
      chunksByNode.set(node, chunk);
      shells.append(node);
      observer.observe(node);
    }
    month.node.querySelector('.media-month-chunks').append(shells);
  }

  function updateMonthCheckbox(month) {
    month.checkbox.checked = month.selectedPaths.size === month.count;
    month.checkbox.indeterminate = month.selectedPaths.size > 0 && !month.checkbox.checked;
  }

  function selectionMonth(name, membership) {
    if (!membership || (kind && membership.kind !== kind) || (path && !name.startsWith(`${path}/`))) return;
    return months[byMonth.get(membership.month)];
  }

  function rememberSelectedMedia(name, month, itemKind) {
    selectedMediaMembership.set(name, {month: month.month, kind: itemKind || selectedMediaMembership.get(name)?.kind});
    month.selectedPaths.add(name);
  }

  if (selectedMediaRevision !== revision || selectedMediaEpoch !== shareSelectionEpoch) {
    selectedMediaMembership.clear();
    selectedMediaRevision = revision;
    selectedMediaEpoch = shareSelectionEpoch;
  }
  for (const [name, membership] of selectedMediaMembership) {
    if (!shareSelection.has(name)) {
      selectedMediaMembership.delete(name);
      continue;
    }
    selectionMonth(name, membership)?.selectedPaths.add(name);
  }
  for (const month of months) updateMonthCheckbox(month);

  main.addEventListener('share-selection-change', (event) => {
    const {added = [], removed = [], cleared} = event.detail;
    if (cleared) {
      selectedMediaEpoch = shareSelectionEpoch;
      selectedMediaMembership.clear();
      for (const month of months) {
        month.selectedPaths.clear();
        updateMonthCheckbox(month);
      }
      return;
    }
    const changed = new Set();
    for (const name of removed) {
      const month = selectionMonth(name, selectedMediaMembership.get(name));
      selectedMediaMembership.delete(name);
      if (month?.selectedPaths.delete(name)) changed.add(month);
    }
    for (const name of added) {
      const position = positions.get(name);
      if (!position) continue;
      const month = months[position.monthIndex];
      rememberSelectedMedia(name, month, position.item.kind);
      changed.add(month);
    }
    for (const month of changed) updateMonthCheckbox(month);
  }, {signal});

  container.querySelector('.media-months').addEventListener('change', async (event) => {
    const control = event.target.closest('[data-select-month]');
    if (!control || control.disabled) return;
    const month = months[byMonth.get(control.dataset.selectMonth)];
    if (!control.checked) {
      setShareSelections([...month.selectedPaths], false);
      return;
    }
    const selectionEpoch = shareSelectionEpoch;
    control.disabled = true;
    control.setAttribute('aria-busy', 'true');
    try {
      const {paths, kinds} = await api(endpoint('media/selection', path, {
        kind, month: month.month, revision, ...(kind ? {} : {includeKinds: '1'}),
      }), {signal});
      if (signal.aborted || selectionEpoch !== shareSelectionEpoch) return;
      paths.forEach((name, index) => rememberSelectedMedia(name, month, kind || kinds?.[index]));
      setShareSelections(paths, true);
    } catch (error) {
      if (signal.aborted || selectionEpoch !== shareSelectionEpoch) return;
      if (error.status === 409) {
        showToast('This month changed. Try again after the gallery refreshes.');
        await reload().catch(() => {});
      } else {
        showToast(error.message);
      }
    } finally {
      control.disabled = false;
      control.removeAttribute('aria-busy');
      updateMonthCheckbox(month);
    }
  }, {signal});

  async function readChunk(chunk, requestSignal) {
    if (chunk.items) return chunk.items;
    if (pages.has(chunk)) {
      const items = pages.get(chunk);
      pages.delete(chunk);
      pages.set(chunk, items);
      return items;
    }
    const month = months[chunk.monthIndex].month;
    const {items} = await api(endpoint('media/month', path, {kind, month, offset: chunk.offset, limit: MEDIA_CHUNK_SIZE, revision}),
      {signal: requestSignal});
    pages.set(chunk, items);
    if (pages.size > MEDIA_CACHED_CHUNKS) pages.delete(pages.keys().next().value);
    return items;
  }

  function trimRendered() {
    for (const [chunk, items] of rendered) {
      if (rendered.size <= MEDIA_RENDERED_CHUNKS) break;
      if (chunk.near || chunk.node.contains(document.activeElement)) continue;
      for (const item of items) {
        positions.delete(item.path);
        entries.delete(item.path);
      }
      rendered.delete(chunk);
      chunk.items = undefined;
      chunk.node.replaceChildren();
    }
  }

  async function load(chunk) {
    inFlight++;
    chunk.loading = true;
    chunk.node.setAttribute('aria-busy', 'true');
    chunk.node.innerHTML = `<div class="gallery-grid" aria-hidden="true">${'<span class="media-placeholder"></span>'.repeat(chunk.count)}</div>`;
    try {
      const items = await readChunk(chunk, signal);
      if (signal.aborted) return;
      remember(items);
      items.forEach((item, index) => positions.set(item.path, {item, monthIndex: chunk.monthIndex, offset: chunk.offset + index}));
      const month = months[chunk.monthIndex];
      for (const item of items) {
        if (shareSelection.has(item.path)) rememberSelectedMedia(item.path, month, item.kind);
      }
      updateMonthCheckbox(month);
      chunk.items = items;
      replaceItems(`<div class="gallery-grid">${items.map(mediaCard).join('')}</div>`, chunk.node, thumbnails);
      rendered.set(chunk, items);
      trimRendered();
    } catch (error) {
      if (signal.aborted) return;
      if (error.status === 409) {
        await reload().catch(() => {});
        if (signal.aborted) return;
      }
      chunk.failed = true;
      chunk.node.innerHTML = '<div class="media-chunk-error"><p role="status">Could not load media.</p><button type="button" class="button secondary small">Try again</button></div>';
      chunk.node.querySelector('button').addEventListener('click', () => {
        chunk.failed = false;
        waiting.add(chunk);
        drain();
      }, {once: true});
    } finally {
      inFlight--;
      chunk.loading = false;
      chunk.node.removeAttribute('aria-busy');
      drain();
    }
  }

  function drain() {
    while (!signal.aborted && waiting.size && inFlight < MEDIA_CONCURRENT_LOADS) {
      const next = [...waiting].reduce((closest, chunk) => {
        const distance = (value) => Math.abs(value.node.getBoundingClientRect().top);
        return distance(chunk) < distance(closest) ? chunk : closest;
      });
      waiting.delete(next);
      load(next);
    }
  }

  function* adjacentChunks(position, direction) {
    for (let index = position.monthIndex; index >= 0 && index < months.length; index += direction) {
      const month = months[index];
      const sameMonth = index === position.monthIndex;
      if (month.imageCount === 0 || (sameMonth && month.imageCount === 1)) continue;
      let offset = sameMonth ? position.offset + direction : direction < 0 ? month.count - 1 : 0;
      while (offset >= 0 && offset < month.count) {
        const chunk = month.chunks[Math.floor(offset / MEDIA_CHUNK_SIZE)];
        yield {chunk, index: offset - chunk.offset};
        offset = direction < 0 ? chunk.offset - 1 : chunk.offset + MEDIA_CHUNK_SIZE;
      }
    }
  }

  function imageAt(items, start, direction) {
    for (let index = start; index >= 0 && index < items.length; index += direction) {
      if (items[index].kind === 'image') return index;
    }
    return -1;
  }

  function monthLine() {
    return Math.max(MEDIA_MONTH_LINE, mobileTimeline.getBoundingClientRect().bottom + 18);
  }

  function entryAtLine(items, line) {
    let low = 0;
    let high = items.length;
    while (low < high) {
      const middle = (low + high) >> 1;
      if (items[middle].node.getBoundingClientRect().top <= line) low = middle + 1;
      else high = middle;
    }
    return items[Math.max(0, low - 1)];
  }

  function monthAtTop() {
    return entryAtLine(months, monthLine());
  }

  function scrollAnchorLine() {
    const jumpHeight = mobileTimeline.offsetHeight;
    return jumpHeight ? el('.topbar').offsetHeight + jumpHeight + 18 : MEDIA_MONTH_LINE;
  }

  function setActive(month) {
    if (activeMonth === month) return;
    activeMonth?.jump.removeAttribute('aria-current');
    activeMonth?.mobileJump.removeAttribute('aria-current');
    activeMonth = month;
    monthLabel.textContent = month.label;
    month.mobileJump.setAttribute('aria-current', 'date');
    month.jump.setAttribute('aria-current', 'date');
    activeYear?.classList.remove('active-year');
    activeYear = timelineYears.get(month.month.slice(0, 4));
    activeYear.classList.add('active-year');
    if (timelineEntries.contains(document.activeElement)) return;
    const bounds = timelineEntries.getBoundingClientRect();
    const target = month.jump.getBoundingClientRect();
    if (target.top < bounds.top) timelineEntries.scrollTop += target.top - bounds.top - 8;
    else if (target.bottom > bounds.bottom) timelineEntries.scrollTop += target.bottom - bounds.bottom + 8;
  }

  function trackScroll() {
    if (scrollFrame !== undefined) return;
    scrollFrame = requestAnimationFrame(() => {
      scrollFrame = undefined;
      setActive(monthAtTop());
    });
  }

  function jumpTo(month) {
    if (!month) return;
    month.node.scrollIntoView({block: 'start', inline: 'nearest', behavior: 'instant'});
    setActive(month);
  }

  timeline.addEventListener('click', (event) => {
    const jump = event.target.closest('.media-timeline-jump');
    if (!jump) return;
    jumpTo(jump.dataset.month ? months[byMonth.get(jump.dataset.month)] : years.get(jump.dataset.year)[0]);
  }, {signal});
  mobileTimeline.addEventListener('click', (event) => {
    const option = event.target.closest('[data-jump-month]');
    if (!option) return;
    closeActionMenu(true);
    jumpTo(months[byMonth.get(option.dataset.jumpMonth)]);
  }, {signal});
  window.addEventListener('scroll', trackScroll, {signal, passive: true});
  window.addEventListener('resize', trackScroll, {signal});

  if (result.firstPage) {
    const firstChunk = months[byMonth.get(result.firstPage.month)]?.chunks[0];
    if (firstChunk && result.firstPage.items.length === firstChunk.count) {
      pages.set(firstChunk, result.firstPage.items);
      load(firstChunk);
    }
  }

  return {
    images: {
      position: (name) => positions.get(name),
      hasAdjacent(position, direction) {
        for (const {chunk, index} of adjacentChunks(position, direction)) {
          const items = chunk.items || pages.get(chunk);
          if (!items || imageAt(items, index, direction) >= 0) return true;
        }
        return false;
      },
      async adjacent(position, direction, requestSignal, uncachedPages = Infinity) {
        for (const {chunk, index} of adjacentChunks(position, direction)) {
          if (!chunk.items && !pages.has(chunk) && uncachedPages-- <= 0) return;
          const items = await readChunk(chunk, requestSignal);
          const match = imageAt(items, index, direction);
          if (match >= 0) return {item: items[match], monthIndex: chunk.monthIndex, offset: chunk.offset + match};
        }
      },
    },
    anchor() {
      const y = Math.max(0, window.scrollY);
      if (y === 0) return {y};
      const line = scrollAnchorLine();
      const month = entryAtLine(months, line);
      const top = month.node.getBoundingClientRect().top;
      if (top > line) return {y};
      const anchor = {y, month: month.month, top};
      const chunk = entryAtLine(month.chunks, line);
      const bounds = chunk?.node.getBoundingClientRect();
      if (bounds && bounds.top <= line && bounds.bottom > line) {
        anchor.chunkOffset = chunk.offset;
        anchor.chunkProgress = (line - bounds.top) / bounds.height;
      }
      return anchor;
    },
    restore(anchor) {
      const month = months[byMonth.get(anchor?.month)];
      const chunk = month?.chunks[Math.floor(anchor.chunkOffset / MEDIA_CHUNK_SIZE)];
      if (chunk && Number.isFinite(anchor.chunkProgress)) {
        const {top, height} = chunk.node.getBoundingClientRect();
        window.scrollBy({top: top + height * anchor.chunkProgress - scrollAnchorLine(), behavior: 'instant'});
      } else if (month && Number.isFinite(anchor.top)) {
        const {top, height} = month.node.getBoundingClientRect();
        window.scrollBy({top: top - Math.max(anchor.top, -height + scrollAnchorLine()), behavior: 'instant'});
      } else {
        window.scrollTo({top: anchor?.y ?? 0, behavior: 'instant'});
      }
      setActive(monthAtTop());
    },
    dispose() {
      if (activeMenu?.trigger === monthButton) closeActionMenu();
      controller.abort();
      observer.disconnect();
      cancelAnimationFrame(scrollFrame);
    },
  };
}
