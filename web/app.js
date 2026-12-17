// Copyright © 2026 Jaime C. Acosta

'use strict';

const paths = {
  archive: '<rect x="3" y="4" width="18" height="5" rx="1"/><path d="M5 9v10a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V9M10 13h4"/>',
  image: '<rect x="3" y="3" width="18" height="18" rx="3"/><circle cx="9" cy="9" r="2"/><path d="m21 16-5-5L6 21"/>',
  folder: '<path d="M3 7a2 2 0 0 1 2-2h5l2 2h7a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z"/>',
  layers: '<rect x="8" y="8" width="13" height="13" rx="2"/><path d="M16 8V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h3"/>',
  link: '<path d="M10 13a4 4 0 0 0 6 .5l4-4a4 4 0 0 0-5.7-5.7l-2.3 2.3m2 5a4 4 0 0 0-6-.5l-4 4a4 4 0 0 0 5.7 5.7l2.3-2.3"/>',
  external: '<path d="M13 4h7v7m0-7-9 9m8 1v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1h5"/>',
  qr: '<path d="M3 3h7v7H3zm11 0h7v7h-7zM3 14h7v7H3zm11 0h3v3h-3zm7 0v3m-7 4h3m4-2v2M6.5 6.5h.01m11 0h.01m-11 11h.01"/>',
  trash: '<path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 10v7m4-7v7"/>',
  users: '<circle cx="9" cy="8" r="3"/><path d="M3 20v-2a4 4 0 0 1 4-4h4a4 4 0 0 1 4 4v2M16 5a3 3 0 0 1 0 6m2 3a4 4 0 0 1 3 4v2"/>',
  terminal: '<rect x="3" y="4" width="18" height="16" rx="2"/><path d="m7 8 4 4-4 4m6 0h4"/>',
  file: '<path d="M6 3h8l5 5v13H6a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2Zm8 0v6h5M8 14h7m-7 3h5"/>',
  video: '<rect x="3" y="5" width="18" height="14" rx="2"/><path d="m10 9 5 3-5 3Z"/>',
  audio: '<path d="M9 18V5l10-2v13M9 18c0 1.1-1.3 2-3 2s-3-.9-3-2 1.3-2 3-2 3 .9 3 2Zm10-2c0 1.1-1.3 2-3 2s-3-.9-3-2 1.3-2 3-2 3 .9 3 2Z"/>',
  chevron: '<path d="m9 6 6 6-6 6"/>',
  back: '<path d="m15 6-6 6 6 6"/>',
  close: '<path d="m6 6 12 12M18 6 6 18"/>',
  download: '<path d="M12 3v12m-5-5 5 5 5-5M4 15v5h16v-5"/>',
  upload: '<path d="M12 15V3m-5 5 5-5 5 5M4 16v4h16v-4"/>',
  refresh: '<path d="M20 7v5h-5M4 17v-5h5M6 7a7 7 0 0 1 12-1l2 6m-2 5a7 7 0 0 1-12 1l-2-6"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  play: '<path d="m9 5 11 7-11 7Z" fill="currentColor" stroke="none"/>',
  search: '<circle cx="10.5" cy="10.5" r="6.5"/><path d="m16 16 4 4"/>',
  eye: '<path d="M2 12s3.6-6 10-6 10 6 10 6-3.6 6-10 6S2 12 2 12Z"/><circle cx="12" cy="12" r="2.5"/>',
  'eye-off': '<path d="M3 3l18 18M10.4 6.2A11 11 0 0 1 12 6c6.4 0 10 6 10 6a14 14 0 0 1-2.8 3.2M6.2 7.9A15 15 0 0 0 2 12s3.6 6 10 6a10.5 10.5 0 0 0 4.1-.8"/>',
  menu: '<path d="M4 6h16M4 12h16M4 18h16"/>',
  more: '<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>',
  'sort-up': '<path d="M12 19V5m-5 5 5-5 5 5"/>',
  'sort-down': '<path d="M12 5v14m-5-5 5 5 5-5"/>',
  sort: '<path d="m8 9 4-4 4 4m-8 6 4 4 4-4"/>',
  check: '<path d="m5 12 4 4L19 6"/>',
};

const svg = (name) => `<svg viewBox="0 0 24 24" width="19" height="19" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" focusable="false">${paths[name]}</svg>`;
const icon = (name, className = '') => `<span class="${className}" data-icon="${name}" aria-hidden="true">${svg(name)}</span>`;
const el = (selector) => document.querySelector(selector);
const main = el('#main');
const dialog = el('#dialog');
const toast = el('#toast');
const workspace = el('#workspace');
const workspaceMenu = el('#workspace-menu');
const workspaceNavigation = el('#workspace-navigation');
const drawer = el('#workspace-drawer');
const actionMenu = el('#action-menu');
const duplicateQueue = el('#duplicate-queue');
const duplicateJobToggle = el('#duplicate-job-toggle');
const duplicateJobPanel = el('#duplicate-job-panel');
const duplicateJobCancel = el('#duplicate-job-cancel');
const searchDialog = el('#file-search-dialog');
const searchBody = searchDialog.querySelector('.file-search-body');
const visualViewport = window.visualViewport;
const mobileLayout = window.matchMedia('(max-width: 680px), (pointer: coarse) and (max-height: 500px)');
const sections = {media: 'Media', files: 'Files', duplicates: 'Duplicates', shares: 'Shares', trash: 'Trash', users: 'Users', account: 'Settings'};
const PAGE_SIZE = 60;
const RECENT_SEARCH_LIMIT = 7;
const CHANGE_POLL_MS = 2500;
const DUPLICATE_JOB_URL = '/api/duplicates/trash/job';
const PREVIEW_UNAVAILABLE = 'Preview unavailable. Download the original to open it on your device.';
const FILESYSTEM_REFRESH_MS = 30000;
const dateFormat = new Intl.DateTimeFormat(undefined, {year: 'numeric', month: 'short', day: 'numeric'});
const shareDateFormat = new Intl.DateTimeFormat(undefined, {dateStyle: 'medium', timeStyle: 'short'});
const numberFormat = new Intl.NumberFormat(undefined, {maximumFractionDigits: 1});
const htmlEscapes = {'&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'};

let session;
let route = {name: 'media', params: new URLSearchParams()};
let viewRequest;
let toastTimer;
let entries = new Map();
let imageListing;
let imageViewer;
let mediaImageSource;
let refreshMedia;
let users = new Map();
let shares = new Map();
let sharedFolders = new Map();
let removedFolders = new Map();
let trashItems = new Map();
const trashSelection = new Set();
let duplicateResults;
let duplicateJob;
let duplicateJobWatch;
let descriptionIndexWatch;
let duplicatePanelPinned = false;
let duplicateCancelID;
let lastScan;
let scanLocation;
const selections = new Set();
const keepers = new Map();
const shareSelection = new Set();
let shareSelectionEpoch = 0;
let fileSelectionScope;
let activeMenu;
let searchOrigin;

function escape(value) {
  return String(value ?? '').replace(/[&<>"']/g, (character) => htmlEscapes[character]);
}

function date(value) {
  const timestamp = new Date(value);
  return Number.isFinite(timestamp.getTime()) ? dateFormat.format(timestamp) : '—';
}

function size(bytes) {
  let value = Number(bytes) || 0;
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
  let index = 0;
  while (value >= 1024 && index < units.length - 1) {
    value /= 1024;
    index++;
  }
  return `${numberFormat.format(value)} ${units[index]}`;
}

function plural(count, word, pluralWord = `${word}s`) {
  return `${numberFormat.format(count)} ${count === 1 ? word : pluralWord}`;
}

function withQuery(path, params) {
  const query = new URLSearchParams(params).toString();
  return query ? `${path}?${query}` : path;
}

function endpoint(operation, path, params = {}) {
  return withQuery(`/api/${operation}`, {path, ...params});
}

function linkButton(text, href, appearance = 'secondary', glyph = '') {
  return `<a class="button ${appearance}" href="${escape(href)}">${glyph ? icon(glyph) : ''}${text}</a>`;
}

function button(text, action, {value, appearance = 'secondary', glyph, disabled = false} = {}) {
  return `<button type="button" class="button ${appearance}" data-action="${action}"${value === undefined ? '' : ` data-value="${escape(value)}"`}${disabled ? ' disabled' : ''}>${glyph ? icon(glyph) : ''}${text}</button>`;
}

function passwordField(id, label, {name = 'password', autocomplete = 'current-password', placeholder, visibilityName = label.toLowerCase()} = {}) {
  const toggleLabel = escape(`Show ${visibilityName}`);
  return `<div class="password-field">
    <label for="${escape(id)}">${escape(label)}</label>
    <div class="password-entry">
      <input id="${escape(id)}" name="${escape(name)}" type="password" autocomplete="${escape(autocomplete)}" autocapitalize="none" autocorrect="off" spellcheck="false"${placeholder ? ` placeholder="${escape(placeholder)}"` : ' required'}>
      <button type="button" class="button plain icon-only" data-password-toggle="${escape(visibilityName)}" aria-controls="${escape(id)}" aria-label="${toggleLabel}" title="${toggleLabel}">${icon('eye')}</button>
    </div>
  </div>`;
}

function setPasswordVisibility(input, visible) {
  const toggle = input.nextElementSibling;
  const label = `${visible ? 'Hide' : 'Show'} ${toggle.dataset.passwordToggle}`;
  const {selectionStart, selectionEnd, selectionDirection} = input;
  input.type = visible ? 'text' : 'password';
  if (selectionStart !== null) input.setSelectionRange(selectionStart, selectionEnd, selectionDirection);
  toggle.setAttribute('aria-label', label);
  toggle.title = label;
  toggle.innerHTML = icon(visible ? 'eye-off' : 'eye');
}

function hidePasswords(container) {
  for (const input of container.querySelectorAll('.password-entry input[type="text"]')) setPasswordVisibility(input, false);
}

function rowSwipeActions(label, action, value, glyph, removeLabel) {
  return `<span class="row-swipe-remove" aria-hidden="true">${icon('trash')}${removeLabel}</span>
    <button type="button" class="button row-swipe-reveal" data-action="${action}" data-value="${escape(value)}" hidden>${icon(glyph)}${label}</button>`;
}

function download(item, compact = false) {
  return photoDownloadButton(item, endpoint('file', item.path, {download: '1'}), {
    appearance: compact ? 'plain small icon-only' : 'primary',
    glyph: icon('download'), iconOnly: compact,
  });
}

async function api(path, {method = 'GET', body, signal, keepalive = false} = {}) {
  const response = await fetch(path, {
    method, signal, keepalive, cache: 'no-store',
    headers: body === undefined ? {} : {'Content-Type': 'application/json'},
    body: JSON.stringify(body),
  });
  if (response.ok) return response.status === 204 ? null : response.json();
  const problem = await response.json().catch(() => ({}));
  throw requestError(response.status, problem?.error, signal);
}

function requestError(status, message, signal) {
  if (status === 401 && session && !signal?.aborted) showSignin('Your session ended. Sign in to continue.');
  const error = new Error(message || `Request failed (${status}).`);
  error.status = status;
  return error;
}

function showToast(message) {
  clearTimeout(toastTimer);
  toast.textContent = message;
  toast.hidden = false;
  toastTimer = setTimeout(() => { toast.hidden = true; }, 4500);
}

function errorIn(form, message) {
  const output = form.querySelector('.form-error');
  output.textContent = message || '';
  output.hidden = !message;
}

async function submit(form, operation) {
  const send = form.querySelector('button[type="submit"]');
  if (send.disabled) return;
  send.disabled = true;
  send.setAttribute('aria-busy', 'true');
  errorIn(form, '');
  try {
    await operation(new FormData(form));
  } catch (error) {
    errorIn(form, error.message);
  } finally {
    send.removeAttribute('aria-busy');
    send.disabled = false;
  }
}

function showSignin(message) {
  session = undefined;
  stopImageViewer();
  clearImagePreviewCache();
  clearJPGDownloads();
  viewRequest?.abort();
  duplicateJobWatch?.abort();
  descriptionIndexWatch?.abort();
  clearDescriptionSearches();
  clearMediaTimelinePositions();
  fileSelectionScope = undefined;
  setWorkspaceMenu(false);
  closeActionMenu();
  closeFileSearch();
  workspace.classList.remove('mobile-selecting');
  if (dialog.open) dialog.close();
  duplicateResults = undefined;
  duplicateCancelID = undefined;
  showDuplicateJob(undefined);
  lastScan = undefined;
  scanLocation = undefined;
  selections.clear();
  keepers.clear();
  clearShareSelection();
  entries.clear();
  users.clear();
  shares.clear();
  sharedFolders.clear();
  removedFolders.clear();
  trashItems.clear();
  trashSelection.clear();
  toast.hidden = true;
  main.replaceChildren();
  workspace.hidden = true;
  el('#startup').hidden = true;
  el('#signin').hidden = false;
  const form = el('#signin-form');
  form.elements.password.value = '';
  hidePasswords(form);
  errorIn(form, message);
  document.title = 'Sign in · MyBackup';
  if (message) form.elements.username.focus();
}

function showWorkspace(account) {
  session = account;
  restoreMediaTimelinePositions(account.accountId);
  el('#signin').hidden = true;
  el('#startup').hidden = true;
  workspace.hidden = false;
  el('#users-nav').hidden = !session.admin;
  el('#account-name').textContent = session.username;
  el('#avatar').textContent = session.username.slice(0, 2).toUpperCase();
  descriptionIndexWatch?.abort();
  descriptionIndexWatch = new AbortController();
  startDescriptionStatusWatch(descriptionIndexWatch.signal);
  navigate();
  duplicateJobWatch?.abort();
  duplicateJobWatch = new AbortController();
  const {signal} = duplicateJobWatch;
  watchUpdates(signal, () => pollDuplicateJob(signal), true);
}

function setWorkspaceMenu(open) {
  workspaceMenu.setAttribute('aria-expanded', String(open));
  if (open) {
    drawer.append(workspaceNavigation);
    drawer.showModal();
  } else {
    if (drawer.open) drawer.close();
    if (workspaceNavigation.parentNode === drawer) {
      main.before(workspaceNavigation);
      if (mobileLayout.matches && !workspace.hidden) workspaceMenu.focus({preventScroll: true});
    }
  }
}

function readRoute() {
  const [requested, query] = location.hash.slice(1).split('?', 2);
  const allowed = Object.hasOwn(sections, requested) && (requested !== 'users' || session?.admin);
  return {name: allowed ? requested : 'media', params: new URLSearchParams(query)};
}

function menuButton(label, target, title) {
  return `<button type="button" class="button secondary small menu-trigger${label ? '' : ' icon-only'}" data-menu-target="${target}" aria-label="${escape(title)}" aria-controls="action-menu" aria-expanded="false">${icon('more')}${escape(label)}</button>`;
}

function toggleActionMenu(trigger) {
  const wasOpen = activeMenu?.trigger === trigger;
  closeActionMenu(wasOpen);
  if (wasOpen) return;
  const controls = document.getElementById(trigger.dataset.menuTarget);
  if (!controls) return;
  const origin = document.createComment('action controls');
  controls.before(origin);
  activeMenu = {trigger, origin};
  trigger.after(actionMenu);
  trigger.setAttribute('aria-expanded', 'true');
  actionMenu.setAttribute('aria-label', trigger.getAttribute('aria-label'));
  actionMenu.append(controls);
  actionMenu.hidden = false;
  actionMenu.scrollTop = 0;
  positionActionMenu();
  const current = actionMenu.querySelector('[aria-current="date"]');
  if (current) actionMenu.scrollTop = current.offsetTop - (actionMenu.clientHeight - current.offsetHeight) / 2;
  (current || actionMenu.querySelector('button:not(:disabled), a[href]'))?.focus({preventScroll: true});
}

function positionActionMenu() {
  if (!activeMenu) return;
  const {trigger} = activeMenu;
  const bounds = trigger.getBoundingClientRect();
  const top = visualViewport?.offsetTop ?? 0;
  const left = visualViewport?.offsetLeft ?? 0;
  const right = left + (visualViewport?.width ?? document.documentElement.clientWidth);
  const bottom = top + (visualViewport?.height ?? window.innerHeight);
  const pageTop = trigger.closest('.topbar') ? top : Math.max(top, el('.topbar').getBoundingClientRect().bottom);
  const inset = 8;
  const gap = 6;
  if (bounds.bottom <= pageTop || bounds.top >= bottom || bounds.right <= left || bounds.left >= right) {
    closeActionMenu();
    return;
  }
  actionMenu.style.maxWidth = `${right - left - 2 * inset}px`;
  const below = bottom - bounds.bottom - gap - inset;
  const above = bounds.top - pageTop - gap - inset;
  const opensAbove = actionMenu.scrollHeight + 2 > below && above > below;
  actionMenu.style.maxHeight = `${Math.max(0, opensAbove ? above : below)}px`;
  actionMenu.style.top = `${opensAbove ? bounds.top - gap - actionMenu.offsetHeight : bounds.bottom + gap}px`;
  actionMenu.style.left = `${Math.max(left + inset, Math.min(bounds.right, right - inset) - actionMenu.offsetWidth)}px`;
}

function closeActionMenu(restoreFocus = false) {
  if (!activeMenu) return;
  const {trigger, origin} = activeMenu;
  activeMenu = undefined;
  origin.replaceWith(actionMenu.firstElementChild);
  actionMenu.hidden = true;
  searchDialog.before(actionMenu);
  trigger.setAttribute('aria-expanded', 'false');
  if (restoreFocus) trigger.focus({preventScroll: true});
}

function openFileSearch() {
  const controls = el('#file-controls');
  if (!controls || searchDialog.open) return;
  closeActionMenu();
  searchOrigin = document.createComment('file search controls');
  controls.before(searchOrigin);
  searchBody.append(controls);
  renderRecentSearches();
  searchDialog.showModal();
  el('#file-name-filter').focus({preventScroll: true});
  fitFileSearch();
}

function fitFileSearch() {
  if (!searchDialog.open || !visualViewport) return;
  const bottom = Math.max(0, window.innerHeight - visualViewport.height - visualViewport.offsetTop);
  searchDialog.style.setProperty('--search-bottom', `${bottom}px`);
  searchDialog.style.setProperty('--search-viewport-height', `${visualViewport.height}px`);
}

function restoreFileSearch() {
  if (!searchOrigin) return;
  searchOrigin.replaceWith(searchBody.firstElementChild);
  searchOrigin = undefined;
}

function closeFileSearch() {
  if (searchDialog.open) searchDialog.close();
  restoreFileSearch();
}

function header(title, description, actions = '', moreActions = '') {
  const more = moreActions ? `<div id="page-more-actions" class="page-more-actions">${moreActions}</div>` : '';
  return `<header class="page-header"><div><h1>${title}</h1><p class="subtle">${description}</p></div>${actions || more ? `<div class="page-actions">${actions}${more}</div>` : ''}</header>`;
}

function empty(glyph, title, description, action = '') {
  return `<section class="surface empty">${icon(glyph, 'empty-icon')}<h2>${title}</h2><p class="subtle">${description}</p>${action}</section>`;
}

function loading() {
  return '<div class="surface load-state" role="status">Loading…</div>';
}

function failed(error) {
  return `<div class="surface load-state error" role="alert"><p>${escape(error.message)}</p>${button('Try again', 'refresh')}</div>`;
}

function pageOffset() {
  const offset = Number(route.params.get('offset'));
  return Number.isSafeInteger(offset) && offset > 0 ? offset : 0;
}

function pageLink(offset) {
  const params = new URLSearchParams(route.params);
  if (offset) params.set('offset', String(offset));
  else params.delete('offset');
  return withQuery(`#${route.name}`, params);
}

function pager({total, offset, limit}) {
  if (total <= limit) return '';
  const previous = offset > 0 ? linkButton('Previous', pageLink(Math.max(0, offset - limit)), 'secondary small', 'back') : '';
  const next = offset + limit < total ? linkButton('Next', pageLink(offset + limit), 'secondary small', 'chevron') : '';
  return `<nav class="pager" aria-label="Pagination">${previous}<span class="quiet">${offset + 1}–${Math.min(offset + limit, total)} of ${total}</span>${next}</nav>`;
}

function watchChanges(signal, update, active = () => true) {
  watchUpdates(signal, async (resumed) => {
    if (!active()) return;
    const {revision} = await api('/api/changes', {signal});
    if (!signal.aborted && !document.hidden && navigator.onLine) await update(revision, resumed);
  });
}

function watchUpdates(signal, update, immediately = false, interval = () => CHANGE_POLL_MS) {
  if (signal.aborted) return;
  let timer;
  let busy = false;
  let recheck = immediately;
  const canPoll = () => !signal.aborted && !document.hidden && navigator.onLine;

  function schedule() {
    clearTimeout(timer);
    if (canPoll() && !busy) timer = setTimeout(poll, recheck ? 0 : interval());
  }

  async function poll() {
    if (!canPoll()) return;
    busy = true;
    const resumed = recheck;
    recheck = false;
    try {
      await update(resumed);
    } catch {
      // Leave the current view visible while the connection recovers.
    } finally {
      busy = false;
      schedule();
    }
  }

  function wake() {
    recheck = !document.hidden;
    schedule();
  }

  document.addEventListener('visibilitychange', wake, {signal});
  window.addEventListener('focus', wake, {signal});
  window.addEventListener('online', wake, {signal});
  window.addEventListener('pageshow', (event) => {
    if (event.persisted) wake();
  }, {signal});
  signal.addEventListener('abort', () => clearTimeout(timer), {once: true});
  schedule();
}

function replaceItems(markup, container = el('#items'), thumbnails) {
  const next = document.createElement('template');
  next.innerHTML = markup;
  thumbnails ??= new Map([...container.querySelectorAll('img[data-thumb]')].map((image) => [image.getAttribute('src'), image]));
  for (const image of next.content.querySelectorAll('img[data-thumb]')) {
    const src = image.getAttribute('src');
    const previous = thumbnails.get(src);
    if (previous) {
      image.replaceWith(previous);
      thumbnails.delete(src);
    }
  }
  container.replaceChildren(next.content);
}

async function liveFileListing(scope, sort, order) {
  const {signal, path, filter} = scope;
  const name = 'files';
  const params = {...filter, sort, order};
  const count = el('#files-count');
  let revision;
  let signature;
  let lastRead = -Infinity;

  async function read(observedRevision) {
    const offset = pageOffset();
    let result;
    try {
      result = await api(endpoint(name, path, {...params, limit: PAGE_SIZE, offset, clamp: '1'}), {signal});
    } catch (error) {
      if (signal.aborted) return;
      if (!path || error.status !== 404) throw error;
      lastRead = performance.now();
      revision = observedRevision;
      if (signature !== 'missing') {
        signature = 'missing';
        imageListing = undefined;
        entries.clear();
        count.textContent = '';
        const parent = path.split('/').slice(0, -1).join('/');
        const href = parent ? withQuery(`#${name}`, {...params, path: parent}) : `#${name}`;
        replaceItems(empty('folder', 'Folder unavailable', 'This folder may have been moved or deleted.', linkButton(parent ? 'Open parent folder' : 'Open all folders', href)));
        updateFileSelection();
      }
      return;
    }
    if (signal.aborted) return;
    lastRead = performance.now();
    revision = result.revision;
    if (result.offset !== offset) {
      history.replaceState(history.state, '', pageLink(result.offset));
      route = readRoute();
    }
    const items = result.items || [];
    scope.loaded = true;
    imageListing = {name, path, params, offset: result.offset, limit: result.limit, total: result.total};
    const nextSignature = JSON.stringify([result.total, result.offset, result.limit, items]);
    if (nextSignature !== signature) {
      signature = nextSignature;
      entries.clear();
      remember(items);
      count.textContent = plural(result.total, filter.q ? 'match' : 'item', filter.q ? 'matches' : 'items');
      replaceItems(fileListing(items, result, sort, order, Boolean(filter.q)));
      updateFileSelection();
    }
    if (filter.q && result.total && selectedFilePaths(path).length) fileSelectionPaths(scope).catch(() => {});
  }

  try {
    await read();
  } catch (error) {
    if (signal.aborted) return;
    if (error.status !== 400 || !filter.q) throw error;
    const form = el('#file-filter-form');
    errorIn(form, error.message);
    form.elements.q.setAttribute('aria-invalid', 'true');
    replaceItems('');
    updateFileSelection();
    if (mobileLayout.matches) openFileSearch();
    return;
  }
  watchChanges(signal, (current, resumed) => {
    if (resumed || current !== revision || performance.now() - lastRead >= FILESYSTEM_REFRESH_MS) return read(current);
  });
}

function remember(items) {
  for (const item of items) entries.set(item.path, item);
}

function previewVersion(item) {
  const version = item.version || item.modified;
  return isHEIF(item) ? `${version || ''}-primary` : version;
}

function thumbnailURL(item) {
  return endpoint('thumb', item.path, {v: previewVersion(item)});
}

function thumb(item, compact = false) {
  const image = ['image', 'video'].includes(item.kind)
    ? `<img src="${escape(thumbnailURL(item))}" alt="" loading="lazy" decoding="async" data-thumb>` : '';
  const play = !compact && item.kind === 'video' ? icon('play', 'play-icon') : '';
  return `<span class="${compact ? 'mini-art' : 'media-art'}" aria-hidden="true">${icon(item.kind)}${image}${play}</span>`;
}

function fileItem(item) {
  if (item.kind === 'folder') {
    return `<a class="item" href="${escape(withQuery('#files', {path: item.path}))}">${icon('folder')}${escape(item.name)}</a>`;
  }
  return `<button type="button" class="item" data-action="preview" data-value="${escape(item.path)}">${icon(item.kind)}${escape(item.name)}</button>`;
}

function shareCheckbox(item) {
  return `<label class="share-select" title="Select ${escape(item.name)}">
    <input type="checkbox" data-share-select value="${escape(item.path)}" aria-label="Select ${escape(item.path)}"${shareSelection.has(item.path) ? ' checked' : ''}>
  </label>`;
}

function shareSelectionToolbar() {
  const files = route.name === 'files';
  const status = files ? ' role="status"' : '';
  const disabled = shareSelection.size === 0;
  const downloadAction = files ? 'download-selected-files' : 'download-selected-media';
  const download = splitDownloadButton(
    button('Download', downloadAction, {appearance: 'secondary small', glyph: 'download', disabled: files || disabled}),
    button('Originals (ZIP)', downloadAction, {value: 'original', appearance: 'plain'}) +
      button('Convert HEIC to JPG (ZIP)', downloadAction, {value: 'jpg', appearance: 'plain'}),
    'secondary small', 'Download formats for selected items', {selection: true, showFormats: !files && shareSelection.size > 1},
  );
  const trash = files ? button('Move to Trash', 'trash-selected-files', {appearance: 'danger-text small', glyph: 'trash', disabled: true}) : '';
  return `<div id="share-selection-bar" class="row spread share-selection-bar${files ? ' files-selection-bar' : ''}"${shareSelection.size ? '' : ' hidden'}>
    <strong data-share-selection-count${status}>${plural(shareSelection.size, 'item')} selected</strong>
    <div class="row selection-actions" id="selection-actions">${download}${trash}${button('Share selected', 'share-selected', {appearance: 'primary small', glyph: 'link', disabled})}${button('Clear', 'clear-share-selection', {appearance: 'plain small', disabled})}</div>
  </div>`;
}

function updateSelectionDownload(group, count, disabled) {
  if (!group) return;
  group.firstElementChild.disabled = disabled;
  const toggle = group.querySelector('.download-format-toggle');
  const control = toggle.closest('details') || toggle;
  const hideFormats = count < 2 || disabled;
  if (hideFormats) {
    const menu = openDownloadOptions(group);
    if (menu) closeDownloadOptions(menu);
  }
  control.hidden = hideFormats;
}

function shareSelectionControls(countId) {
  const count = countId
    ? `<span id="${countId}" class="muted-text"></span>`
    : `<span class="muted-text" data-share-selection-tally role="status">${numberFormat.format(shareSelection.size)} selected</span>`;
  const clear = button('Clear selection', 'clear-share-selection', {appearance: 'secondary small', disabled: !shareSelection.size});
  return `<div class="row">${count}${clear}</div>`;
}

function updateMobileSelectionCount() {
  const count = route.name === 'trash' ? trashSelection.size : shareSelection.size;
  el('#mobile-selection-count').textContent = `${numberFormat.format(count)} selected`;
}

function updateShareSelectionBar(change) {
  updateMobileSelectionCount();
  for (const action of el('#selection-actions')?.querySelectorAll('[data-action="clear-share-selection"], [data-action="share-selected"]') || []) {
    action.disabled = shareSelection.size === 0;
  }
  if (route.name === 'media') updateSelectionDownload(el('[data-selection-download]'), shareSelection.size, shareSelection.size === 0);
  const clear = main.querySelector('.toolbar [data-action="clear-share-selection"]');
  if (clear) clear.disabled = shareSelection.size === 0;
  const tally = main.querySelector('[data-share-selection-tally]');
  if (tally) tally.textContent = `${numberFormat.format(shareSelection.size)} selected`;
  const bar = el('#share-selection-bar');
  if (bar) {
    bar.hidden = shareSelection.size === 0;
    bar.querySelector('[data-share-selection-count]').textContent = `${plural(shareSelection.size, 'item')} selected`;
  }
  updateFileSelection();
  main.dispatchEvent(new CustomEvent('share-selection-change', {detail: change}));
}

function setShareSelections(paths, checked) {
  const changed = [];
  for (const path of paths) {
    if (shareSelection.has(path) === checked) continue;
    if (checked) shareSelection.add(path);
    else shareSelection.delete(path);
    changed.push(path);
  }
  for (const input of main.querySelectorAll('[data-share-select]')) {
    const selected = shareSelection.has(input.value);
    if (input.checked !== selected) input.checked = selected;
  }
  updateShareSelectionBar(checked ? {added: changed} : {removed: changed});
}

function clearShareSelection() {
  shareSelectionEpoch++;
  shareSelection.clear();
  for (const input of main.querySelectorAll('[data-share-select]:checked')) input.checked = false;
  updateShareSelectionBar({cleared: true});
}

function setMobileSelection(enabled) {
  closeActionMenu();
  workspace.classList.toggle('mobile-selecting', enabled);
  if (!enabled) {
    if (route.name === 'trash') clearTrashSelection();
    else clearShareSelection();
  }
  el(enabled ? '#mobile-selection-actions' : '#start-selection').focus({preventScroll: true});
}

main.addEventListener('click', (event) => {
  if (!mobileLayout.matches || !workspace.classList.contains('mobile-selecting') ||
      event.defaultPrevented || event.target.closest('.share-select')) return;
  const item = event.target.closest('.file-table tbody tr, .media-tile');
  const checkbox = item?.querySelector('[data-share-select], [data-select-trash]');
  if (!checkbox) return;
  event.preventDefault();
  event.stopPropagation();
  checkbox.click();
});

function breadcrumbs(path) {
  if (!path) return '<nav class="breadcrumbs" aria-label="Folder"><span aria-current="location">All files</span></nav>';
  const parts = path.split('/');
  const crumbs = parts.map((part, index) => {
    const name = escape(part);
    if (index === parts.length - 1) return `<span aria-current="location">${name}</span>`;
    return `<a href="${escape(withQuery('#files', {path: parts.slice(0, index + 1).join('/')}))}">${name}</a>`;
  });
  return `<nav class="breadcrumbs" aria-label="Folder">${['<a href="#files">All files</a>', ...crumbs].join(icon('chevron'))}</nav>`;
}

async function filesView(signal) {
  const path = route.params.get('path') || '';
  const filter = listingSearch(route.params);
  const [sort, order] = listingSort();
  const scope = {signal, path, filter};
  fileSelectionScope = scope;
  const upload = button('Upload files', 'upload-files', {value: path, appearance: 'primary', glyph: 'upload'});
  const uploadFolder = button('Upload folder', 'upload-folder', {value: path, glyph: 'folder'});
  const newFolder = button('New folder', 'new-folder', {value: path, glyph: 'plus'});
  const refresh = button('Refresh', 'refresh', {glyph: 'refresh'});
  const galleryLink = path ? linkButton('View media', withQuery('#media', {path}), 'secondary', 'image') : '';
  const scan = path ? linkButton('Find duplicates', withQuery('#duplicates', {folder: path}), 'secondary', 'layers') : '';
  const share = path ? button('Share folder', 'create-share', {value: path, glyph: 'link'}) : '';
  main.innerHTML = `${header('Files', 'Upload, browse, and download files in your vault.', upload, `${uploadFolder}${newFolder}${refresh}${galleryLink}${scan}${share}`)}
    <div class="toolbar files-toolbar">${breadcrumbs(path)}<div class="row">${shareSelectionControls('files-count')}${menuButton('', 'page-more-actions', 'Folder actions')}</div></div>
    ${listingSearchControls('file', filter, sort, order)}<div id="items">${loading()}</div>${shareSelectionToolbar()}
    <button type="button" class="button file-search-launcher" aria-label="Search files" aria-haspopup="dialog" aria-controls="file-search-dialog">
      ${icon('search')}<span>${escape(filter.q || 'Search files')}</span>
    </button>`;
  mountRowSwipe(el('#items'), signal,
    () => mobileLayout.matches && !workspace.classList.contains('mobile-selecting'),
    (row) => confirmTrashFiles(row.dataset.filePath).catch((error) => showToast(error.message)));
  await liveFileListing(scope, sort, order);
}

function listingSearchControls(prefix, {q, regex}, sort, order) {
  const dateColumn = prefix === 'trash' ? 'trashed' : 'modified';
  const options = [
    ['name:asc', 'Name A–Z'], ['name:desc', 'Name Z–A'],
    [`${dateColumn}:desc`, 'Newest first'], [`${dateColumn}:asc`, 'Oldest first'],
    ['size:desc', 'Largest first'], ['size:asc', 'Smallest first'],
  ];
  return `<div id="${prefix}-controls" class="file-controls">
    <form id="${prefix}-filter-form" class="file-filter">
      <div class="row">
        <label class="file-filter-label" for="${prefix}-name-filter">Search by name</label>
        <input type="search" id="${prefix}-name-filter" name="q" value="${escape(q)}" placeholder="Search by name" aria-label="Search by name" maxlength="1024"
          aria-describedby="${prefix}-filter-error" autocomplete="off" autocapitalize="off" spellcheck="false" enterkeyhint="search">
        <div class="file-search-buttons">
          <label class="choose-label file-search-regex" title="Use a regular expression">
            <input type="checkbox" role="switch" name="regex" value="1"${regex ? ' checked' : ''}><span class="regex-switch" aria-hidden="true"></span>Regex
          </label>
          <button type="submit" class="button secondary small">Search</button>
          ${q || regex ? button('Clear search', `clear-${prefix}-filter`, {appearance: 'plain small'}) : ''}
        </div>
        <label class="file-sort-choice">Sort by<select id="${prefix}-sort">
          ${options.map(([value, label]) => `<option value="${value}"${value === `${sort}:${order}` ? ' selected' : ''}>${label}</option>`).join('')}
        </select></label>
      </div>
      <p id="${prefix}-filter-error" class="form-error" role="alert" hidden></p>
    </form>
    ${prefix === 'file' ? '<section id="recent-file-searches" class="recent-file-searches" aria-label="Recent searches"></section>' : ''}
  </div>`;
}

function listingSortHeader(field, label, sort, order, {className = '', prefix = '', action = 'sort-files'} = {}) {
  const active = field === sort;
  const direction = order === 'desc' ? 'descending' : 'ascending';
  const glyph = active ? (order === 'desc' ? 'sort-down' : 'sort-up') : 'sort';
  const control = `<button type="button" class="file-sort-button" data-action="${action}" data-value="${field}">${label}${icon(glyph)}</button><span class="file-sort-label">${label}</span>`;
  return `<th role="columnheader" scope="col" class="${className}"${active ? ` aria-sort="${direction}"` : ''}>${prefix ? `<div class="file-select-name">${prefix}${control}</div>` : control}</th>`;
}

function fileListing(items, result, sort, order, filtered) {
  if (!items.length && filtered) return empty('search', 'No matching items', 'Try a different filename search.');
  if (!items.length) return empty('folder', 'This folder is empty', 'Create a folder or upload files to get started.');
  const selectionLabel = filtered ? 'Select all matching items' : 'Select all items in this folder';
  const prefix = `<label class="share-select" title="${selectionLabel}"><input type="checkbox" data-file-folder-select data-total="${result.total}" aria-label="${selectionLabel}"></label>`;
  return `<div class="surface table-panel"><table class="data-table file-table" role="table" aria-label="Files">
    <thead role="rowgroup"><tr role="row">
      ${listingSortHeader('name', 'Name', sort, order, {prefix})}
      ${listingSortHeader('modified', 'Modified', sort, order, {className: 'optional-cell'})}
      ${listingSortHeader('size', 'Size', sort, order, {className: 'secondary-cell'})}
      <th role="columnheader" scope="col" class="actions">Actions</th>
    </tr></thead>
    <tbody role="rowgroup">${items.map(fileRow).join('')}</tbody>
    </table></div>${pager(result)}`;
}

async function changeListingView(params, focusTarget) {
  const view = route.name;
  params.delete('offset');
  const href = withQuery(`#${view}`, params);
  if (location.hash !== href) history.pushState(null, '', href);
  await navigate();
  if (location.hash !== href) return;
  const focus = view === 'files' && mobileLayout.matches && !searchDialog.open ? '.file-search-launcher' : focusTarget;
  el(focus)?.focus({preventScroll: true});
}

function recentSearchesKey() {
  return `mybackup.file-searches.${session.accountId}`;
}

function recentSearches() {
  try {
    const items = JSON.parse(localStorage.getItem(recentSearchesKey()) || '[]');
    return Array.isArray(items) ? items.filter((item) => typeof item?.q === 'string' && item.q && ['', '1'].includes(item.regex)).slice(0, RECENT_SEARCH_LIMIT) : [];
  } catch {
    return [];
  }
}

function saveRecentSearches(items) {
  try {
    localStorage.setItem(recentSearchesKey(), JSON.stringify(items.slice(0, RECENT_SEARCH_LIMIT)));
  } catch {
    // Search works even when browser storage is unavailable.
  }
}

function renderRecentSearches() {
  const items = recentSearches();
  el('#recent-file-searches').innerHTML = `<div class="row spread recent-search-heading">
    <h3>Recent searches</h3>${items.length ? '<button type="button" class="button plain small" id="clear-search-history">Clear history</button>' : ''}
    </div>
    ${items.length ? `<ul>${items.map((item) => `<li>${button(`<span class="recent-term">${escape(item.q)}</span>${item.regex ? '<span class="quiet">Regex</span>' : ''}`, 'repeat-file-search', {value: JSON.stringify(item), appearance: 'plain small', glyph: 'search'})}</li>`).join('')}</ul>` : '<p class="quiet">No recent searches.</p>'}`;
}

function listingSearch(params) {
  return {q: params.get('q') || '', regex: params.get('regex') === '1' ? '1' : ''};
}

function listingSearchParams(fields) {
  const params = new URLSearchParams(route.params);
  const {q, regex} = listingSearch(fields || new URLSearchParams());
  params.delete('q');
  params.delete('regex');
  if (q) params.set('q', q);
  if (regex) params.set('regex', regex);
  return params;
}

async function filterFiles(fields) {
  const mobileSearch = mobileLayout.matches;
  const params = listingSearchParams(fields);
  const {q, regex} = listingSearch(params);
  const account = session;
  await changeListingView(params, '#file-name-filter');
  const current = fileSelectionScope;
  if (!mobileSearch || session !== account || !current?.loaded || !q || q !== current.filter.q || regex !== current.filter.regex) return;
  saveRecentSearches([{q, regex}, ...recentSearches().filter((item) => item.q !== q || item.regex !== regex)]);
}

function repeatFileSearch(value) {
  const {q, regex} = JSON.parse(value);
  return filterFiles(new URLSearchParams({q, regex}));
}

function setListingSort(field, order, focusTarget) {
  const params = new URLSearchParams(route.params);
  params.set('sort', field);
  params.set('order', order);
  return changeListingView(params, focusTarget);
}

function listingSort() {
  const trash = route.name === 'trash';
  const field = route.params.get('sort') || (trash ? 'trashed' : 'name');
  const order = route.params.get('order') || (trash && field !== 'name' ? 'desc' : 'asc');
  return [field, order];
}

function sortListing(field, action) {
  const [current, order] = listingSort();
  const next = field === current ? (order === 'asc' ? 'desc' : 'asc') : (field === 'name' ? 'asc' : 'desc');
  return setListingSort(field, next, `[data-action="${action}"][data-value="${field}"]`);
}

function fileRow(item) {
  const path = escape(item.path);
  const name = escape(item.name);
  const folder = item.kind === 'folder';
  return `<tr role="row" data-swipe-item data-file-path="${path}">
    <td role="cell" data-swipe-content><div class="file-select-name">${shareCheckbox(item)}${fileItem(item)}</div></td>
    <td role="cell" class="optional-cell file-modified nowrap" data-swipe-content>${escape(date(item.modified))}</td>
    <td role="cell" class="secondary-cell file-size nowrap" data-swipe-content>${folder ? '—' : size(item.size)}</td>
    <td role="cell" class="actions"><div class="row file-row-actions" data-swipe-content>
      ${folder ? '' : download(item, true)}
      <button type="button" class="button plain small icon-only" data-action="create-share" data-value="${path}" aria-label="Share ${name}" title="Share ${name}">${icon('link')}</button>
      <button type="button" class="button danger-text small icon-only" data-action="trash-file" data-value="${path}" aria-label="Move ${name} to Trash" title="Move to Trash">${icon('trash')}</button>
    </div>
    ${rowSwipeActions('Share', 'create-share', item.path, 'link', 'Delete')}
    </td>
  </tr>`;
}

function fileParent(path) {
  const slash = path.lastIndexOf('/');
  return slash < 0 ? '' : path.slice(0, slash);
}

function selectedFilePaths(folder) {
  return [...shareSelection].filter((path) => fileParent(path) === folder);
}

function selectedListedFiles(scope) {
  const selected = selectedFilePaths(scope.path);
  if (!scope.filter.q) return selected;
  return selected.filter((path) => entries.has(path) || scope.matches?.has(path));
}

function fileSelectionPaths(scope) {
  if (!scope.pathsRequest) {
    const {path, filter, signal} = scope;
    scope.pathsRequest = api(endpoint('files/selection', path, filter), {signal}).then(({paths}) => {
      if (filter.q) scope.matches = new Set(paths);
      return paths;
    }).finally(() => {
      scope.pathsRequest = undefined;
      if (!signal.aborted) updateFileSelection();
    });
  }
  return scope.pathsRequest;
}

async function selectedFileActionPaths(scope) {
  if (!scope.filter.q) return selectedListedFiles(scope);
  const selectionEpoch = shareSelectionEpoch;
  try {
    const matches = await fileSelectionPaths(scope);
    if (scope.signal.aborted || selectionEpoch !== shareSelectionEpoch) return [];
    return matches.filter((item) => shareSelection.has(item));
  } catch (error) {
    if (scope.signal.aborted) return [];
    throw error;
  }
}

function updateFileSelection() {
  const scope = fileSelectionScope;
  if (!scope) return;
  const control = el('[data-file-folder-select]');
  const selected = control ? selectedListedFiles(scope).length : 0;
  const download = el('[data-selection-download]');
  const trash = el('[data-action="trash-selected-files"]');
  download.hidden = selected === 0 && !mobileLayout.matches;
  updateSelectionDownload(download, selected, selected === 0 || Boolean(scope.downloading));
  trash.hidden = selected === 0 && !mobileLayout.matches;
  trash.disabled = selected === 0;
  if (!control) return;
  const busy = Boolean(scope.selecting);
  const pageSelected = [...entries.keys()].every((path) => shareSelection.has(path));
  control.checked = selected === Number(control.dataset.total) && pageSelected;
  control.indeterminate = selected > 0 && !control.checked;
  control.disabled = busy;
  if (busy) control.setAttribute('aria-busy', 'true');
  else control.removeAttribute('aria-busy');
}

async function selectFolderItems(checked) {
  const scope = fileSelectionScope;
  if (!scope || scope.selecting) return;
  const {signal} = scope;
  const selectionEpoch = shareSelectionEpoch;
  if (!checked) {
    setShareSelections(selectedListedFiles(scope), false);
    return;
  }
  const selected = selectedListedFiles(scope);
  scope.selecting = true;
  updateFileSelection();
  try {
    const paths = await fileSelectionPaths(scope);
    if (signal.aborted || selectionEpoch !== shareSelectionEpoch) return;
    const currentPaths = new Set(paths);
    const unavailable = selected.filter((item) => !currentPaths.has(item));
    if (unavailable.length) setShareSelections(unavailable, false);
    setShareSelections(paths, true);
  } catch (error) {
    if (!signal.aborted) throw error;
  } finally {
    scope.selecting = false;
    if (!signal.aborted) updateFileSelection();
  }
}

async function downloadFileSelection(format) {
  const scope = fileSelectionScope;
  if (!scope || scope.downloading) return;
  scope.downloading = true;
  updateFileSelection();
  try {
    const paths = await selectedFileActionPaths(scope);
    if (!scope.signal.aborted) submitSelectionDownload('/api/files/download', paths, {path: scope.path, format: format || ''});
  } finally {
    scope.downloading = false;
    if (!scope.signal.aborted) updateFileSelection();
  }
}

function submitSelectionDownload(url, paths, fields = {}) {
  if (!paths.length) return;
  if (fields.format === 'jpg') {
    const folder = fields.path?.split('/').filter(Boolean).at(-1);
    enqueueJPGDownload(url, `${folder || 'Selected files'} - JPG.zip`, {paths, fields});
    return;
  }
  submitSelectionDownloadForm(url, paths, fields);
}

function submitSelectionDownloadForm(url, paths, fields) {
  const form = document.createElement('form');
  form.hidden = true;
  form.method = 'post';
  form.action = url;
  for (const [name, value] of Object.entries({...fields, paths: JSON.stringify(paths)})) {
    const field = document.createElement('input');
    field.type = 'hidden';
    field.name = name;
    field.value = value;
    form.append(field);
  }
  document.body.append(form);
  form.submit();
  form.remove();
}

async function confirmTrashFiles(path) {
  const scope = fileSelectionScope;
  if (!scope) return;
  const {path: folder, filter, signal} = scope;
  const paths = path ? [path] : await selectedFileActionPaths(scope);
  if (signal.aborted || !paths.length) return;
  const name = path && entries.get(path)?.name;
  const target = name ? `<strong>${escape(name)}</strong>` : plural(paths.length, filter.q ? 'matching item' : 'item from this folder', filter.q ? 'matching items' : 'items from this folder');
  confirm('Move to Trash', `Move ${target} to Trash? You can restore items from Trash.`, 'files-trash', folder, true);
  el('#confirm-form').filePaths = paths;
}

async function moveFilesToTrash(folder, form) {
  const account = session;
  const {signal} = viewRequest;
  const {moved, error} = await api('/api/files/trash', {method: 'POST', body: {path: folder, paths: form.filePaths}});
  if (session !== account) return;
  const removed = new Set(moved.map((item) => item.path));
  const folders = new Set(moved.filter((item) => item.kind === 'folder').map((item) => item.path));
  if (folders.size) {
    for (const path of shareSelection) {
      for (let parent = fileParent(path); parent; parent = fileParent(parent)) {
        if (!folders.has(parent)) continue;
        removed.add(path);
        break;
      }
    }
  }
  setShareSelections(removed, false);
  if (form.isConnected && dialog.open) dialog.close();
  const summary = `${plural(moved.length, 'item')} moved to Trash.`;
  showToast(error ? `${summary} ${error}` : summary);
  if (!signal.aborted) await navigate();
}

function newFolderForm(path) {
  showDialog('New folder', `<form id="folder-form" class="stack" data-path="${escape(path)}">
    <p class="subtle break">Create in <strong>${escape(path || 'All files')}</strong>.</p>
    <label>Folder name<input name="name" type="text" autocomplete="off" required></label>
    <p class="form-error" role="alert" hidden></p>
    <div class="row end">${button('Cancel', 'close', {appearance: 'plain'})}<button type="submit" class="button primary">Create folder</button></div>
  </form>`);
  el('#folder-form input').focus();
}

async function createFolder(fields, form) {
  const name = String(fields.get('name') ?? '').trim();
  if (!name || name === '.' || name === '..' || name.includes('/') || name.includes('\0')) {
    throw new Error('Enter a valid folder name without slashes.');
  }
  const path = [form.dataset.path, name].filter(Boolean).join('/');
  const {signal} = viewRequest;
  await api(endpoint('folder', path, {exclusive: '1'}), {method: 'PUT', signal});
  if (signal.aborted || !form.isConnected || !dialog.open) return;
  dialog.close();
  showToast('Folder created.');
  await navigate();
}

function uploadForm(path, mode, folder) {
  const directory = mode === 'folder';
  const media = mode === 'media';
  const title = media ? 'Upload media' : directory ? 'Upload folder' : 'Upload files';
  let destination = `Upload to <strong>${escape(path || 'All files')}</strong>.`;
  if (folder) {
    destination = `Add to <strong>${escape(folder.name)}</strong>. Files and folders are kept together in its directory under <strong>Shared uploads</strong>.`;
  } else if (media) {
    destination = 'Uploads go into a month-year folder under <strong>Photos</strong> based on the upload date (UTC).';
  }
  const pickerOptions = media ? 'accept="image/*,video/*,audio/*"' : directory ? 'webkitdirectory' : '';
  showDialog(title, `<form id="upload-form" class="stack" data-path="${escape(path)}" data-mode="${mode}"${folder ? ` data-folder-id="${escape(folder.id)}"` : ''}>
    <p class="subtle break">${destination}</p>
    <label>${directory ? 'Choose a folder' : 'Choose files'}<input name="files" type="file" multiple ${pickerOptions} required></label>
    ${directory ? '' : uploadPhotoFormatHelp()}
    <p class="subtle break" role="status" hidden></p>
    <progress class="upload-progress" aria-label="Current file upload" max="100" hidden></progress>
    <p class="subtle" data-upload-bytes hidden></p>
    <div class="row upload-destinations" hidden></div>
    <details class="upload-details" hidden><summary>Upload details</summary><ul></ul></details>
    <p class="form-error" role="alert" hidden></p>
    <div class="row end">${button('Cancel', 'close', {appearance: 'plain'})}<button type="submit" class="button primary">Upload</button></div>
  </form>`);
}

function sendUpload(url, {method, body, signal, headers = {}, onProgress}) {
  return new Promise((resolve, reject) => {
    if (signal.aborted) {
      reject(signal.reason);
      return;
    }
    const request = new XMLHttpRequest();
    request.open(method, url);
    request.responseType = 'json';
    request.setRequestHeader('Content-Type', 'application/octet-stream');
    for (const [name, value] of Object.entries(headers)) request.setRequestHeader(name, value);

    const cancel = () => request.abort();
    signal.addEventListener('abort', cancel, {once: true});
    request.addEventListener('loadend', () => signal.removeEventListener('abort', cancel));
    request.upload.addEventListener('progress', (event) => onProgress(Math.min(event.loaded, body.size)));
    request.upload.addEventListener('load', () => onProgress(body.size));
    request.addEventListener('abort', () => reject(signal.reason));
    request.addEventListener('error', () => reject(new TypeError('The upload connection was interrupted.')));
    request.addEventListener('load', () => {
      if (request.status === 204) {
        resolve(null);
      } else if (request.status >= 200 && request.status < 300 && request.response !== null) {
        resolve(request.response);
      } else if (request.status >= 200 && request.status < 300) {
        reject(new Error('The server returned an invalid upload response.'));
      } else {
        const resize = request.status === 413 && !request.getResponseHeader('X-MyBackup-Storage-Limit');
        const message = resize
          ? `The server or reverse proxy rejected a ${size(body.size)} upload request (HTTP 413).`
          : request.response?.error;
        const error = requestError(request.status, message, signal);
        error.uploadSizeRejected = resize;
        reject(error);
      }
    });
    request.send(body);
  });
}

async function uploadVaultFile(url, file, signal, onProgress) {
  let chunkSize = 16 * 1024 * 1024;
  if (file.size <= chunkSize) {
    try {
      return await sendUpload(url, {method: 'PUT', body: file, signal, onProgress});
    } catch (error) {
      if (!error.uploadSizeRejected || file.size < 2) throw error;
      chunkSize = Math.floor(file.size / 2);
      onProgress(0, 'Retrying with smaller requests');
    }
  }

  const uploadID = Array.from(crypto.getRandomValues(new Uint8Array(16)), byte => byte.toString(16).padStart(2, '0')).join('');
  let offset = 0;
  let retries = 0;
  let completed = false;
  try {
    while (offset < file.size) {
      if (signal.aborted) throw signal.reason;
      const end = Math.min(offset + chunkSize, file.size);
      const body = file.slice(offset, end);
      let result;
      try {
        result = await sendUpload(url, {
          method: 'PATCH', body, signal,
          onProgress: (sent) => onProgress(offset + sent),
          headers: {
            'X-MyBackup-Upload-ID': uploadID,
            'X-MyBackup-Upload-Length': String(file.size),
            'X-MyBackup-Upload-Offset': String(offset),
            'X-MyBackup-Chunk-Length': String(body.size),
          },
        });
      } catch (error) {
        if (signal.aborted) throw error;
        if (error.uploadSizeRejected && body.size > 1) {
          chunkSize = Math.floor(body.size / 2);
          retries = 0;
          onProgress(offset, 'Retrying with smaller requests');
          continue;
        }
        if ((error instanceof TypeError || [408, 429, 500, 502, 503, 504].includes(error.status)) && retries < 2) {
          onProgress(offset, 'Retrying upload');
          await new Promise(resolve => setTimeout(resolve, 400 * ++retries));
          continue;
        }
        throw error;
      }
      retries = 0;
      if (result?.offset === undefined && end === file.size) {
        completed = true;
        return result;
      }
      if (!Number.isSafeInteger(result?.offset) || result.offset < end || result.offset >= file.size) {
        throw new Error('The server returned an invalid upload offset.');
      }
      offset = result.offset;
      onProgress(offset);
    }
  } finally {
    if (!completed) {
      fetch(`/api/chunk-uploads/${uploadID}`, {method: 'DELETE', keepalive: true}).catch(() => {});
    }
  }
}

async function uploadFiles(_, form) {
  const picker = form.elements.files;
  const directory = form.dataset.mode === 'folder';
  const media = form.dataset.mode === 'media';
  const sharedFolder = form.dataset.folderId;
  const files = Array.from(picker.files);
  if (!files.length) throw new Error('Select files to upload.');
  if (directory && files.some(file => !file.webkitRelativePath?.includes('/'))) {
    throw new Error('This browser did not return the folder structure. Use Upload files to select individual files.');
  }

  const viewSignal = viewRequest.signal;
  const controller = new AbortController();
  const {signal} = controller;
  const cancel = () => controller.abort();
  viewSignal.addEventListener('abort', cancel, {once: true});
  dialog.addEventListener('close', cancel, {once: true});

  const progress = form.querySelector('progress');
  const status = form.querySelector('[role="status"]');
  const bytes = form.querySelector('[data-upload-bytes]');
  const destinations = form.querySelector('.upload-destinations');
  const details = form.querySelector('details');
  const close = form.querySelector('[data-action="close"]');
  const parents = new Map();
  const uploadedFolders = new Set();
  const issues = [];
  let processed = 0;
  let uploaded = 0;
  let skipped = 0;
  let rejected = 0;
  picker.disabled = true;
  close.textContent = 'Cancel upload';
  progress.hidden = false;
  status.hidden = false;
  bytes.hidden = false;
  destinations.hidden = true;
  details.hidden = true;

  try {
    for (const file of files) {
      if (!dialog.open || !form.isConnected || signal.aborted) break;
      const relative = directory ? file.webkitRelativePath : file.name;
      const path = [form.dataset.path, relative].filter(Boolean).join('/');
      const started = performance.now();
      const updateProgress = (sent, phase = sent === file.size ? 'Saving' : 'Uploading') => {
        const percent = phase === 'Saving' ? 100 : Math.floor(100 * sent / (file.size || 1));
        const label = `${phase} file ${processed + 1} of ${files.length} · ${relative}`;
        if (status.textContent !== label) status.textContent = label;
        progress.value = percent;
        const seconds = (performance.now() - started) / 1000;
        const rate = phase === 'Uploading' && seconds >= 1 && sent > 0 ? ` · ${size(sent / seconds)}/s` : '';
        const transferred = `${size(sent)} of ${size(file.size)} sent · ${percent}%${rate}`;
        if (bytes.textContent !== transferred) bytes.textContent = transferred;
      };
      updateProgress(0, 'Uploading');
      try {
        if (directory && !sharedFolder) {
          const parent = path.slice(0, path.lastIndexOf('/'));
          if (!parents.has(parent)) parents.set(parent, api(endpoint('folder', parent), {method: 'PUT', signal}));
          await parents.get(parent);
          if (!dialog.open || !form.isConnected || signal.aborted) break;
        }
        let url = endpoint('file', path);
        if (sharedFolder) url = withQuery(`/api/shared-folders/${encodeURIComponent(sharedFolder)}/file`, {path});
        else if (media) url = withQuery('/api/media', {name: file.name});
        const result = await uploadVaultFile(url, file, signal, updateProgress);
        if (media) uploadedFolders.add(result.path.slice(0, result.path.lastIndexOf('/')));
        uploaded++;
      } catch (error) {
        if (signal.aborted) break;
        if (error.status === 409) skipped++;
        else rejected++;
        if (issues.length < 10) issues.push([relative, error.message]);
      }
      processed++;
    }
  } finally {
    viewSignal.removeEventListener('abort', cancel);
    dialog.removeEventListener('close', cancel);
    picker.disabled = false;
    close.textContent = 'Close';
    progress.hidden = true;
    bytes.hidden = true;
  }

  const summary = [`${plural(uploaded, 'file')} uploaded`, skipped ? `${skipped} skipped` : '', rejected ? `${rejected} failed` : ''].filter(Boolean).join(' · ');
  if (viewSignal.aborted || !session) return;
  if (signal.aborted || !dialog.open || !form.isConnected) {
    showToast(`Upload cancelled. ${summary}.`);
    return;
  }
  if (!issues.length && uploadedFolders.size <= 1) {
    dialog.close();
    showToast(`${summary}.`);
    const [folder] = uploadedFolders;
    const destination = folder ? withQuery('#media', {path: folder}) : location.hash;
    if (destination !== location.hash) location.hash = destination;
    else await navigate();
    return;
  }
  status.textContent = `${summary}.`;
  destinations.innerHTML = [...uploadedFolders].map((path) => linkButton(`View uploads in ${escape(path)}`, withQuery('#media', {path}))).join('');
  destinations.hidden = !uploadedFolders.size;
  details.hidden = !issues.length;
  details.querySelector('ul').innerHTML = issues.map(([file, reason]) => `<li>${escape(file)} — ${escape(reason)}</li>`).join('');
  details.querySelector('summary').textContent = skipped + rejected > issues.length ? `First ${issues.length} upload issues` : 'Upload details';
}

function showDialog(title, body, layout = '') {
  stopImageViewer();
  dialog.className = layout ? `dialog ${layout}` : 'dialog';
  dialog.innerHTML = `<header class="dialog-header"><h2 id="dialog-title">${escape(title)}</h2><button type="button" class="button plain icon-only dialog-close" data-action="close" aria-label="Close">${icon('close')}</button></header><div class="dialog-body">${body}</div>`;
  if (!dialog.open) dialog.showModal();
}

function preview(path) {
  const item = entries.get(path);
  if (!item) return;
  const controls = item.kind === 'image' ? `<nav class="image-navigation row spread" aria-label="Image navigation">
    ${imageButton('previous-image', 'Previous image', 'back')}${imageButton('next-image', 'Next image', 'chevron')}
    <span class="image-announcement" role="status"></span>
  </nav><p class="form-error" data-image-error role="alert" hidden></p>` : '';
  const text = item.kind === 'file' && item.previewable;
  const player = text ? '<section class="text-preview" aria-label="Text preview"><p class="subtle" role="status">Loading preview…</p></section>' : `<div class="preview">${previewPlayer(item)}</div>`;
  const layout = item.kind === 'image' || item.kind === 'video' ? 'media-viewer' : 'wide';
  showDialog(item.name, `${player}${controls}<div class="row spread preview-details">${previewDetails(item)}</div>`, layout);
  if (item.kind === 'image') {
    startImageViewer(item);
    loadImagePreview(item);
  }
  if (text) loadTextPreview(item);
}

async function loadTextPreview(item) {
  const output = dialog.querySelector('.text-preview');
  const {signal} = viewRequest;
  try {
    const {text, truncated} = await api(endpoint('preview', item.path), {signal});
    if (signal.aborted || !output.isConnected || !dialog.open) return;
    const content = document.createElement('pre');
    content.textContent = text;
    output.replaceChildren(content);
    if (truncated) {
      const notice = document.createElement('p');
      notice.className = 'quiet';
      notice.textContent = 'Showing the first 256 KiB. Download the original to read the full file.';
      output.append(notice);
    }
  } catch (error) {
    if (!signal.aborted && output.isConnected && dialog.open) output.firstElementChild.textContent = error.message;
  }
}
function previewPlayer(item) {
  const unavailable = `<div class="empty">${PREVIEW_UNAVAILABLE}</div>`;
  if (item.kind === 'image') {
    const preview = item.previewable || isHEIF(item)
      ? `<img alt="${escape(item.name)}" data-preview hidden>
        <img alt="" data-preview-thumbnail hidden>
        ${imagePreviewLoading('Loading preview…')}`
      : unavailable;
    return `<div class="image-preview">${preview}</div>`;
  }
  const path = item.path;
  const src = escape(endpoint('preview', path, {v: previewVersion(item)}));
  const types = {
    video: `<video controls playsinline preload="metadata" poster="${escape(thumbnailURL(item))}" src="${src}" data-preview></video>`,
    audio: `<audio controls preload="metadata" src="${src}" data-preview></audio>`,
  };
  return item.previewable && types[item.kind] ? types[item.kind] : unavailable;
}

async function loadImagePreview(item, direction = 1) {
  const viewer = imageViewer;
  viewer.previewRequest?.abort();
  const preview = dialog.querySelector('.image-preview');
  const image = preview.querySelector('[data-preview]');
  if (!image) return;
  viewer.previewRequest = new AbortController();
  const {signal} = viewer.previewRequest;
  const loading = preview.querySelector('[data-preview-loading]');
  const sources = imageSources(item);
  const placeholder = preview.querySelector('[data-preview-thumbnail]');
  const ready = showCachedPhotoPreview(image, sources, signal);
  const tile = main.querySelector(`[data-action="preview"][data-value="${CSS.escape(item.path)}"] img[data-thumb]`);
  const thumbnail = ready ? placeholder : showPhotoThumbnail(placeholder, tile, thumbnailURL(item), signal);
  const currentPhoto = ready ? null : loadPhotoPreview(image, loading, signal, sources, {
    preparing: 'Preparing preview…',
    downloading: 'Downloading preview…',
    opening: 'Opening preview…',
  });
  prefetchPhotoPreviews(async (step) => {
    if (!viewer.mediaSource) return viewer.images[viewer.index + step];
    const position = await viewer.mediaSource.adjacent(viewer.position, step, signal, 1);
    return position?.item;
  }, imageSources, signal, direction, currentPhoto);

  function showFailedPreview() {
    loading.querySelector('[role="status"]').textContent = PREVIEW_UNAVAILABLE;
    loading.querySelector('progress').hidden = true;
    loading.querySelector('[data-preview-percent]').hidden = true;
  }

  try {
    if (currentPhoto) {
      const native = await currentPhoto;
      if (signal.aborted) return;
      if (native) image.dataset.nativePreview = '';
      image.hidden = false;
    }
    loading.remove();
    thumbnail.removeAttribute('src');
    thumbnail.remove();
  } catch {
    if (!signal.aborted) showFailedPreview();
  }
}

function showPreviewUnavailable(player) {
  const preview = player.closest('.image-preview, .preview');
  if (!preview) return;
  const message = document.createElement('div');
  message.className = 'empty';
  message.textContent = PREVIEW_UNAVAILABLE;
  preview.replaceChildren(message);
}

function previewDetails(item) {
  const displayDate = item.date ? mediaDay(item.date) : date(item.modified);
  const fullSize = item.kind === 'image' && isHEIF(item) ? button('View full size', 'toggle-full-size', {appearance: 'secondary'}) : '';
  return `<p class="subtle break">${escape(item.path)}<span class="path-label">${size(item.size)} · ${escape(displayDate)}</span></p><div class="row">${fullSize}${button('Share', 'create-share', {value: item.path, glyph: 'link'})}${download(item)}</div>`;
}

function imageButton(action, label, glyph) {
  const previous = action === 'previous-image';
  const contents = previous ? `${icon(glyph)}${label}` : `${label}${icon(glyph)}`;
  return `<button type="button" class="button secondary" data-action="${action}" aria-label="${label}" aria-keyshortcuts="${previous ? 'ArrowLeft' : 'ArrowRight'}" disabled>${contents}</button>`;
}

function startImageViewer(item) {
  const position = mediaImageSource?.position(item.path);
  if (position) {
    imageViewer = {mediaSource: mediaImageSource, position, controller: new AbortController(), loading: false};
    updateImageControls(imageViewer);
    return;
  }
  const images = [...main.querySelectorAll('[data-action="preview"]')]
    .map((control) => entries.get(control.dataset.value))
    .filter((entry) => entry?.kind === 'image');
  const index = images.findIndex((entry) => entry.path === item.path);
  const listing = imageListing;
  imageViewer = {
    images: index === -1 ? [item] : images,
    index: Math.max(0, index),
    listing,
    before: listing?.offset ?? 0,
    after: listing ? listing.offset + listing.limit : 0,
    total: listing?.total ?? 0,
    controller: new AbortController(),
    loading: false,
  };
  updateImageControls(imageViewer);
}

function stopImageViewer() {
  if (!imageViewer) return;
  stopFullImagePreview(imageViewer);
  imageViewer.previewRequest?.abort();
  imageViewer.controller.abort();
  imageViewer = undefined;
}

function imageSources(item, full = false) {
  if (!item.previewable && !isHEIF(item)) return;
  const params = {v: previewVersion(item)};
  return {
    original: isHEIF(item) ? endpoint('preview', item.path, {...params, size: 'full', original: '1'}) : undefined,
    fallback: endpoint('preview', item.path, full ? {...params, size: 'full'} : params),
    converted: item.convertedPreview,
  };
}

function toggleViewerFullImage() {
  const viewer = imageViewer;
  if (!viewer || viewer.loading) return;
  const item = viewer.mediaSource ? viewer.position.item : viewer.images[viewer.index];
  if (!isHEIF(item)) return;
  return toggleFullImagePreview(viewer, dialog, item.name, imageSources(item, true),
    dialog.querySelector('.image-preview [data-native-preview]'));
}

function updateImageControls(viewer) {
  const previous = dialog.querySelector('[data-action="previous-image"]');
  const next = dialog.querySelector('[data-action="next-image"]');
  const focused = document.activeElement;
  previous.disabled = viewer.mediaSource
    ? !viewer.mediaSource.hasAdjacent(viewer.position, -1)
    : viewer.index === 0 && viewer.before === 0;
  next.disabled = viewer.mediaSource
    ? !viewer.mediaSource.hasAdjacent(viewer.position, 1)
    : viewer.index === viewer.images.length - 1 && viewer.after >= viewer.total;
  if ((focused === previous || focused === next) && focused.disabled) {
    const other = focused === previous ? next : previous;
    (other.disabled ? dialog.querySelector('.dialog-close') : other).focus({preventScroll: true});
  }
}

async function loadAdjacentImages(viewer, direction) {
  const listing = viewer.listing;
  if (!listing) return;
  const seen = new Set(viewer.images.map((item) => item.path));
  while (direction < 0 ? viewer.before > 0 : viewer.after < viewer.total) {
    const offset = direction < 0 ? Math.max(0, viewer.before - listing.limit) : viewer.after;
    const limit = direction < 0 ? viewer.before - offset : listing.limit;
    const page = await api(endpoint(listing.name, listing.path, {...listing.params, offset, limit}), {signal: viewer.controller.signal});
    if (imageViewer !== viewer || !dialog.open) return;
    const images = page.items.filter((item) => item.kind === 'image' && !seen.has(item.path));
    viewer.total = Math.min(viewer.total, page.total);
    if (direction < 0) {
      viewer.before = offset;
      viewer.images.unshift(...images);
      viewer.index += images.length;
    } else {
      viewer.after = offset + limit;
      viewer.images.push(...images);
    }
    if (images.length) return;
  }
}

async function moveImage(direction) {
  const viewer = imageViewer;
  if (!viewer || !dialog.open || viewer.loading) return;
  const notice = dialog.querySelector('[data-image-error]');
  notice.hidden = true;
  try {
    if (viewer.mediaSource || !viewer.images[viewer.index + direction]) {
      viewer.loading = true;
      dialog.querySelector('.image-navigation').setAttribute('aria-busy', 'true');
    }
    let item;
    if (viewer.mediaSource) {
      const signal = viewer.controller.signal;
      let position;
      try {
        position = await viewer.mediaSource.adjacent(viewer.position, direction, signal);
      } catch (error) {
        const current = mediaImageSource;
        const updated = current?.position(viewer.position.item.path);
        if (signal.aborted || error.status !== 409 || current === viewer.mediaSource || !updated) throw error;
        viewer.mediaSource = current;
        viewer.position = updated;
        position = await current.adjacent(updated, direction, signal);
      }
      if (!position) return;
      viewer.position = position;
      item = position.item;
    } else {
      if (viewer.loading) await loadAdjacentImages(viewer, direction);
      item = viewer.images[viewer.index + direction];
      if (item) viewer.index += direction;
    }
    if (imageViewer !== viewer || !dialog.open) return;
    if (!item) return;
    const details = dialog.querySelector('.preview-details');
    const focused = details.contains(document.activeElement) && (document.activeElement.tagName === 'A' ? 'a' : 'button');
    dialog.querySelector('#dialog-title').textContent = item.name;
    stopFullImagePreview(viewer);
    dialog.querySelector('.preview').innerHTML = previewPlayer(item);
    loadImagePreview(item, direction);
    details.innerHTML = previewDetails(item);
    if (focused) details.querySelector(focused).focus({preventScroll: true});
    dialog.querySelector('.image-announcement').textContent = item.name;
  } catch (error) {
    if (imageViewer !== viewer || !dialog.open) return;
    notice.textContent = error.message;
    notice.hidden = false;
  } finally {
    if (imageViewer === viewer && dialog.open) {
      viewer.loading = false;
      dialog.querySelector('.image-navigation').removeAttribute('aria-busy');
      updateImageControls(viewer);
    }
  }
}

async function shareSelected() {
  const paths = [...shareSelection];
  if (!paths.length) return;
  const {signal} = viewRequest;
  showDialog('Share selected', loading());
  const panel = dialog.querySelector('.dialog-body');
  try {
    const {folders} = await api('/api/shared-folders', {signal});
    if (!signal.aborted && panel.isConnected && dialog.open) sharedFolderForm(folders, paths);
  } catch (error) {
    if (signal.aborted || !panel.isConnected || !dialog.open) return;
    dialog.close();
    throw error;
  }
}

function sharedFolderForm(folders = [], paths = []) {
  showDialog(paths.length ? 'Share selected' : 'New shared folder', `<form id="shared-folder-form" class="stack"${paths.length ? ' data-selection' : ''}>
    ${folders.length ? `<label>Shared folder<select name="folderId"><option value="">New shared folder</option>${folders.map((folder) =>
      `<option value="${escape(folder.id)}">${escape(folder.name)}</option>`).join('')}</select></label>` : ''}
    <label>Folder name<input name="name" type="text" autocomplete="off" required></label>
    ${paths.length ? `<details class="shared-folder-selection"><summary>Review ${plural(paths.length, 'selected item')}</summary><ul>${paths.map((path) =>
      `<li><label class="choose-label"><input name="paths" type="checkbox" value="${escape(path)}" checked><span>${escape(path)}</span></label></li>`).join('')}</ul></details>` : ''}
    <p class="form-error" role="alert" hidden></p>
    <div class="row end">${button('Cancel', 'close', {appearance: 'plain'})}<button type="submit" class="button primary">${paths.length ? 'Save and continue' : 'Create folder'}</button></div>
  </form>`);
  const {elements} = el('#shared-folder-form');
  (elements.folderId || elements.name).focus();
}

function selectSharedFolder(input) {
  const {name} = input.form.elements;
  name.disabled = input.value !== '';
  name.closest('label').hidden = name.disabled;
}

async function saveSharedFolder(fields, form) {
  const paths = fields.getAll('paths');
  const fromSelection = form.hasAttribute('data-selection');
  if (fromSelection && !paths.length) throw new Error('Select at least one item to share.');
  const id = fields.get('folderId');
  const {signal} = viewRequest;
  const base = '/api/shared-folders';
  const folder = await (id
    ? api(`${base}/${encodeURIComponent(id)}/items`, {method: 'POST', body: {paths}, signal})
    : api(base, {method: 'POST', body: {name: fields.get('name').trim(), paths}, signal}));
  if (signal.aborted || !form.isConnected || !dialog.open) return;
  if (fromSelection) clearShareSelection();
  if (route.name === 'shares') await navigate();
  if (form.isConnected && dialog.open) createShareForm('', folder);
}

function shareLinkFields(share) {
  const maximum = share?.maxUses ?? 1;
  const isPublic = maximum === 0;
  const sessionHours = share?.sessionHours ?? 1;
  const durations = [[1, '1 hour'], [24, '24 hours'], [168, '7 days'], [0, 'Never expires']];
  if (!durations.some(([hours]) => hours === sessionHours)) durations.unshift([sessionHours, `${sessionHours} hours`]);
  return `<label>Link uses<select name="useMode"><option value="limited">Limited</option><option value="public"${isPublic ? ' selected' : ''}>Public (unlimited)</option></select></label>
    <label${isPublic ? ' hidden' : ''}>Maximum uses<input name="maxUses" type="number" min="1" max="${Number.MAX_SAFE_INTEGER}" step="1" value="${maximum || 1}" required${isPublic ? ' disabled' : ''}></label>
    <label>Link expiration<select name="expiresInHours">
      ${share ? '<option value="keep" selected>Keep current expiration</option>' : ''}
      <option value="1">1 hour</option><option value="24"${share ? '' : ' selected'}>24 hours</option><option value="168">7 days</option><option value="never">Never expires</option>
    </select></label>
    <label>Browser session<select name="sessionHours">${durations.map(([hours, label]) =>
      `<option value="${hours}"${hours === sessionHours ? ' selected' : ''}>${label}</option>`).join('')}
    </select></label>`;
}

function shareUploadFields(share) {
  const allowed = share?.mode === 'write';
  return `<label class="choose-label"><input type="checkbox" name="allowUpload"${allowed ? ' checked' : ''}>Allow others to upload media</label>
    <div class="stack" data-share-upload-settings${allowed ? '' : ' hidden'}>
      ${shareUploadLimitField('Guest upload size', 'Limit per file', 'Maximum MB per file', 'uploadLimitMode', 'maxUploadMB', share?.maxUploadMB, allowed)}
      ${shareUploadLimitField('Total guest upload size', 'Limit total', 'Maximum MB total', 'totalUploadLimitMode', 'maxTotalUploadMB', share?.maxTotalUploadMB, allowed)}
    </div>`;
}

function shareUploadLimitField(label, option, amountLabel, modeName, amountName, limit, enabled) {
  return `<label>${label}<select name="${modeName}"${enabled ? '' : ' disabled'}>
    <option value="unlimited">No limit</option><option value="limited"${limit ? ' selected' : ''}>${option}</option>
  </select></label>
  <label${limit ? '' : ' hidden'}>${amountLabel}<input name="${amountName}" type="number"
    min="1" max="9223372036854" step="1" value="${limit || ''}" required${enabled && limit ? '' : ' disabled'}></label>`;
}

function shareLinkSettings(fields, allowsFolderUploads) {
  const lifetime = fields.get('expiresInHours');
  const settings = {
    maxUses: fields.get('useMode') === 'public' ? 0 : Number(fields.get('maxUses')),
    sessionHours: Number(fields.get('sessionHours')),
  };
  if (allowsFolderUploads) {
    settings.allowUpload = fields.has('allowUpload');
    if (settings.allowUpload) {
      settings.maxUploadMB = fields.get('uploadLimitMode') === 'limited' ? Number(fields.get('maxUploadMB')) : 0;
      settings.maxTotalUploadMB = fields.get('totalUploadLimitMode') === 'limited' ? Number(fields.get('maxTotalUploadMB')) : 0;
    }
  }
  if (lifetime === 'never') settings.neverExpires = true;
  else if (lifetime !== 'keep') settings.expiresInHours = Number(lifetime);
  return settings;
}

function createShareForm(path, folder, sourceLink) {
  const target = folder ? `data-folder-id="${escape(folder.id)}"` : `data-path="${escape(path)}"`;
  const isFolder = folder || path === '' || (sourceLink?.kind ?? entries.get(path)?.kind) === 'folder';
  showDialog('Create share link', `<form id="share-form" class="stack" data-link-settings ${target}>
    <p class="subtle break">Share <strong>${escape(folder?.name ?? (path || 'All files'))}</strong>.</p>
    ${isFolder ? shareUploadFields(sourceLink) : `<label>Access<select name="mode">
      <option value="read">Read-only</option><option value="write"${sourceLink?.mode === 'write' ? ' selected' : ''}>Allow replacement</option>
    </select></label>`}
    ${shareLinkFields()}
    <p class="form-error" role="alert" hidden></p>
    <div class="row end">${button('Cancel', 'close', {appearance: 'plain'})}<button type="submit" class="button primary">Create link</button></div>
  </form>`);
}

async function createShare(fields, form) {
  const {folderId, path} = form.dataset;
  const record = await api('/api/shares', {method: 'POST', body: {
    ...(folderId ? {folderId} : {path}),
    ...(fields.has('mode') ? {mode: fields.get('mode')} : {}),
    ...shareLinkSettings(fields, !!form.elements.allowUpload),
  }});
  if (!form.isConnected || !dialog.open) return;
  if (route.name === 'shares') await navigate();
  if (!form.isConnected || !dialog.open) return;
  showShareLink(record, 'Share link ready');
}

function showShareLink(record, title) {
  const expires = record.neverExpires ? 'This link never expires.' : `It expires ${shareDateFormat.format(new Date(record.expiresAt))}.`;
  showDialog(title, `<div class="stack"><p class="subtle">${escape(expires)}</p>
    ${shareLinkTools()}
    <div class="row end">${button('Done', 'close', {appearance: 'plain'})}</div>
  </div>`);
  fillShareLinkTools(el('.share-link-tools'), record);
}

function shareLinkTools() {
  return `<section class="share-link-tools" aria-label="Link actions">
    <p class="quiet" data-share-link-message role="status">Loading share link…</p>
    <div class="stack" data-share-link-actions hidden>
      <label>Share link<input id="share-url" type="text" readonly spellcheck="false"></label>
      <div class="row">
        ${button('Copy link', 'copy-share', {appearance: 'primary small', glyph: 'layers'})}
        <a class="button secondary small" data-share-open target="_blank" rel="noopener noreferrer">${icon('external')}Go to link</a>
        <button type="button" class="button secondary small" data-action="toggle-share-qr" aria-expanded="false" aria-controls="share-qr">${icon('qr')}Show QR code</button>
        ${navigator.share ? button('Share link', 'system-share', {appearance: 'secondary small', glyph: 'upload'}) : ''}
      </div>
      <p id="share-copy-status" class="quiet" role="status"></p>
      <figure class="share-qr" id="share-qr" hidden>
        <p class="quiet" data-share-qr-status role="status"></p>
        <img alt="Share link QR code" hidden>
        <figcaption class="quiet" hidden>Scan to open this share.</figcaption>
      </figure>
    </div>
  </section>`;
}

function shareURLPath(id) {
  return `/api/shares/${encodeURIComponent(id)}/url`;
}

function fillShareLinkTools(tools, record) {
  if (!record.url?.startsWith('/share#')) throw new Error('The server did not return a share link.');
  const url = new URL(record.url, location.origin);
  tools.dataset.shareId = record.id;
  tools.querySelector('#share-url').value = url.href;
  tools.querySelector('[data-share-open]').href = url.href;
  tools.querySelector('[data-share-link-message]').hidden = true;
  tools.querySelector('[data-share-link-actions]').hidden = false;
}

async function loadShareLinkTools(id) {
  const tools = el('.share-link-tools');
  const {signal} = viewRequest;
  try {
    const record = await api(shareURLPath(id), {signal});
    if (tools.isConnected && dialog.open) fillShareLinkTools(tools, record);
  } catch (error) {
    if (!signal.aborted && tools.isConnected && dialog.open) {
      tools.querySelector('[data-share-link-message]').textContent = error.message;
    }
  }
}

function viewShareLink(id) {
  showDialog('Share link', shareLinkTools());
  return loadShareLinkTools(id);
}

function toggleShareQRCode() {
  const tools = el('.share-link-tools');
  const figure = tools.querySelector('#share-qr');
  const button = tools.querySelector('[data-action="toggle-share-qr"]');
  const open = figure.hidden;
  figure.hidden = !open;
  button.setAttribute('aria-expanded', String(open));
  button.innerHTML = `${icon('qr')}${open ? 'Hide QR code' : 'Show QR code'}`;
  const image = figure.querySelector('img');
  if (!open || image.hasAttribute('src')) return;

  const status = figure.querySelector('[data-share-qr-status]');
  status.textContent = 'Generating QR code…';
  image.onload = () => {
    image.hidden = false;
    figure.querySelector('figcaption').hidden = false;
    status.textContent = '';
  };
  image.onerror = () => {
    image.removeAttribute('src');
    status.textContent = 'Could not load the QR code.';
  };
  image.src = withQuery(shareURLPath(tools.dataset.shareId), {format: 'qr', origin: location.origin});
}

async function systemShareLink() {
  try {
    await navigator.share({url: el('#share-url').value});
  } catch (error) {
    if (error.name !== 'AbortError') throw error;
  }
}

function editShareLink(id) {
  const share = shares.get(id);
  if (!share) return;
  const expiry = share.neverExpires ? 'Never expires' : `Expires ${shareDateFormat.format(new Date(share.expiresAt))}`;
  const created = shareDateFormat.format(new Date(share.createdAt));
  showDialog('Edit share link', `<form id="edit-share-form" class="stack" data-link-settings data-share-id="${escape(id)}" data-max-uses="${share.maxUses ?? 1}">
    <div><strong class="break">${escape(shareLabel(share))}</strong>
      <p class="subtle">Created ${escape(created)}</p>
      <p class="subtle">${escape(expiry)} · ${escape(plural(share.uses, 'use'))} so far</p></div>
    ${share.canCopyURL ? shareLinkTools() : ''}
    ${share.kind === 'file' ? '' : shareUploadFields(share)}
    ${shareLinkFields(share)}
    <p class="quiet">Shorter session durations also cap open sessions. Longer durations apply the next time someone opens the link. Previous uses count toward the new use limit.</p>
    ${share.needsNewURL ? '<p class="quiet">If you allow more uses, MyBackup will give you a replacement URL for this older link.</p>' : ''}
    <p class="form-error" role="alert" hidden></p>
    <div class="row end">${button('Cancel', 'close', {appearance: 'plain'})}<button type="submit" class="button primary">Save changes</button></div>
  </form>`);
  if (share.canCopyURL) return loadShareLinkTools(id);
}

async function saveShareLink(fields, form) {
  const id = form.dataset.shareId;
  const share = shares.get(id);
  if (!share) return;
  const body = shareLinkSettings(fields, !!form.elements.allowUpload);
  if (body.allowUpload === (share.mode === 'write')) delete body.allowUpload;
  if (body.maxUploadMB === (share.maxUploadMB ?? 0)) delete body.maxUploadMB;
  if (body.maxTotalUploadMB === (share.maxTotalUploadMB ?? 0)) delete body.maxTotalUploadMB;
  if (body.maxUses === Number(form.dataset.maxUses)) delete body.maxUses;
  if (body.sessionHours === (share.sessionHours ?? 1)) delete body.sessionHours;
  if (!Object.keys(body).length) {
    dialog.close();
    return;
  }
  const {signal} = viewRequest;
  const record = await api(`/api/shares/${encodeURIComponent(id)}`, {method: 'PATCH', body, signal});
  if (signal.aborted || !form.isConnected || !dialog.open) return;
  if (record.url) showShareLink(record, 'Replacement link ready');
  else {
    dialog.close();
    showToast('Share link updated.');
  }
  await navigate();
  if (!dialog.open) el(`[data-action="edit-share-link"][data-value="${CSS.escape(id)}"]`)?.focus({preventScroll: true});
}

async function copyShare() {
  const input = el('#share-url');
  const status = el('#share-copy-status');
  try {
    await navigator.clipboard.writeText(input.value);
    status.textContent = 'Link copied.';
  } catch {
    input.focus();
    input.select();
    input.setSelectionRange(0, input.value.length);
    status.textContent = 'Link selected. Use your browser’s copy command.';
  }
}

function shareAccessLabel(share) {
  if (share.mode !== 'write') return 'Read-only';
  if (share.kind === 'file') return 'Replacement allowed';
  const parts = ['Uploads allowed'];
  if (share.maxUploadMB) parts.push(`${share.maxUploadMB.toLocaleString()} MB per file`);
  if (share.maxTotalUploadMB) parts.push(`${share.maxTotalUploadMB.toLocaleString()} MB total`);
  return parts.join(' · ');
}

function shareStatus(share) {
  const now = Date.now();
  if (!share.neverExpires && new Date(share.expiresAt).getTime() <= now) return 'Expired';
  const uses = numberFormat.format(share.uses);
  if (share.maxUses === 0) return `Public · ${uses} used`;
  if (share.maxUses != null) {
    const limit = numberFormat.format(share.maxUses);
    return share.uses > share.maxUses ? `${uses} used · Limit ${limit}` : `${uses} of ${limit} used`;
  }
  if (!share.claimedAt) return 'Unopened';
  return new Date(share.claimedAt).getTime() + 3600000 <= now ? 'Session ended' : 'Redeemed';
}

async function sharesView(signal) {
  const create = button('New shared folder', 'new-shared-folder', {appearance: 'primary', glyph: 'plus'});
  const refresh = button('Refresh', 'refresh', {glyph: 'refresh'});
  const removedOpen = el('#removed-shared-folders')?.open;
  main.innerHTML = `${header('Shares', 'Manage shared folders and share links.', `${create}${refresh}`)}<div id="items">${loading()}</div>`;
  const [linkResult, folderResult] = await Promise.all([api('/api/shares', {signal}), api('/api/shared-folders', {signal})]);
  if (signal.aborted) return;
  const folders = folderResult.folders || [];
  sharedFolders = new Map(folders.map((folder) => [folder.id, folder]));
  const removed = folderResult.removedFolders || [];
  removedFolders = new Map(removed.map((folder) => [folder.id, folder]));
  const records = (linkResult.shares || []).filter((share) => !share.folderId || sharedFolders.has(share.folderId));
  shares = new Map(records.map((share) => [share.id, share]));
  const items = el('#items');
  items.innerHTML = `<div class="stack">
    <section class="stack" aria-labelledby="shared-folders-title"><h2 id="shared-folders-title" tabindex="-1">Shared folders</h2>
      ${folders.length ? folders.map(sharedFolderCard).join('') : '<p class="subtle">Select items in Files or Media to share them together.</p>'}
      ${removed.length ? removedSharedFolders(removed, removedOpen) : ''}
    </section>
    <section class="stack" aria-labelledby="share-links-title"><h2 id="share-links-title">Share links</h2>
      ${records.length ? shareLinkTable(records) : '<p class="subtle">No share links yet.</p>'}
    </section>
  </div>`;
  mountRowSwipe(items, signal, () => mobileLayout.matches, (row) => {
    if (row.dataset.shareId) confirmRevokeShare(row.dataset.shareId);
    else confirmRemoveSharedFolder(row.dataset.sharedFolderId);
  });
}

function sharedFolderCard(folder) {
  const {id, name} = folder;
  const items = folder.items || [];
  const link = button('Create link', 'share-folder-link', {value: id, glyph: 'link', appearance: 'primary small'});
  const files = button('Upload files', 'upload-shared-files', {value: id, glyph: 'upload', appearance: 'secondary small'});
  const directory = button('Upload folder', 'upload-shared-folder', {value: id, glyph: 'folder', appearance: 'secondary small'});
  const remove = removeSharedFolderButton(id, name);
  return `<article class="surface panel shared-folder" data-swipe-item data-shared-folder-id="${escape(id)}">
    <div data-swipe-content>
    <div class="row spread"><div><h3 class="break">${escape(name)}</h3><p class="quiet">${plural(items.length, 'item')}</p></div>
      <div class="row">${link}${files}${directory}${remove}</div></div>
    ${items.length ? `<details><summary>View items</summary><ul>${items.map((item) => {
      const path = item.kind === 'folder' ? item.path : item.path.split('/').slice(0, -1).join('/');
      const value = escape(JSON.stringify([id, item.path]));
      return `<li class="row spread">
        <div><a href="${escape(withQuery('#files', {path}))}">${escape(item.alias)}</a><span class="path-label">${escape(item.path)}</span></div>
        <button type="button" class="button plain small danger-text" data-action="remove-shared-item" data-value="${value}"
          aria-label="Remove ${escape(item.alias)} from share">Remove</button>
      </li>`;
    }).join('')}</ul></details>` : ''}
    </div>
    ${rowSwipeActions('Create link', 'share-folder-link', id, 'link', 'Remove')}
  </article>`;
}

function removeSharedFolderButton(id, name, archived = false) {
  const text = archived ? 'Delete permanently' : 'Remove';
  const label = archived ? 'Permanently delete shared folder' : 'Remove shared folder';
  return `<button type="button" class="button danger-text small" data-action="remove-shared-folder" data-value="${escape(id)}" aria-label="${label} ${escape(name)}">${text}</button>`;
}

function removedSharedFolders(folders, open) {
  return `<details id="removed-shared-folders" class="surface panel removed-shared-folders"${open ? ' open' : ''}>
    <summary>Removed shared folders <span class="quiet">(${numberFormat.format(folders.length)})</span></summary>
    <ul class="stack">${folders.map(({id, name, removedAt}) => `<li data-swipe-item data-shared-folder-id="${escape(id)}"><div class="row spread" data-swipe-content>
      <div><strong class="break">${escape(name)}</strong><p class="quiet">Removed ${escape(date(removedAt))}</p></div>
      <div class="row">
        <button type="button" class="button secondary small" data-action="restore-shared-folder" data-value="${escape(id)}" aria-label="Restore shared folder ${escape(name)}">Restore</button>
        ${removeSharedFolderButton(id, name, true)}
      </div></div>
      ${rowSwipeActions('Restore', 'restore-shared-folder', id, 'refresh', 'Delete')}
    </li>`).join('')}</ul>
  </details>`;
}

function shareLabel(share) {
  return share.folderId ? sharedFolders.get(share.folderId)?.name || 'Shared folder' : share.path || 'All files';
}

function recordField(label, value, className = '') {
  return `<td role="cell" class="record-field ${className}"><span class="record-field-label" aria-hidden="true">${label}</span>${value}</td>`;
}

function shareLinkTable(records) {
  return `<div class="surface table-panel"><table class="data-table record-table share-links" role="table" aria-label="Share links">
    <thead role="rowgroup"><tr role="row"><th role="columnheader" scope="col">Shared item</th><th role="columnheader" scope="col">Status</th><th role="columnheader" scope="col" class="optional-cell">Created</th><th role="columnheader" scope="col" class="optional-cell">Link expires</th><th role="columnheader" scope="col" class="actions">Actions</th></tr></thead>
    <tbody role="rowgroup">${records.map((share) => {
      const status = shareStatus(share);
      const finished = status === 'Expired' || status === 'Session ended' || (share.maxUses > 0 && share.uses >= share.maxUses);
      return `<tr role="row" data-swipe-item data-share-id="${escape(share.id)}"><td role="cell" data-swipe-content><strong class="break">${escape(shareLabel(share))}</strong><span class="path-label">${escape(shareAccessLabel(share))}</span></td>
        ${recordField('Status', `<span class="pill${finished ? ' disabled' : ''}">${status}</span>`)}
        ${recordField('Created', escape(shareDateFormat.format(new Date(share.createdAt))), 'optional-cell nowrap')}
        ${recordField('Link expires', share.neverExpires ? 'Never expires' : escape(shareDateFormat.format(new Date(share.expiresAt))), 'optional-cell nowrap')}
        <td role="cell" class="actions"><div class="row" data-swipe-content>
          ${share.canCopyURL ? button('View link', 'view-share-link', {value: share.id, appearance: 'secondary small', glyph: 'link'}) : ''}
          ${button('Edit link', 'edit-share-link', {value: share.id, appearance: 'secondary small'})}
          ${button('New link', 'new-link-from-share', {value: share.id, appearance: 'secondary small'})}
          ${button('Revoke', 'revoke-share', {value: share.id, appearance: 'danger-text small'})}
        </div>${rowSwipeActions('New link', 'new-link-from-share', share.id, 'link', 'Revoke')}</td></tr>`;
    }).join('')}</tbody>
    </table></div>`;
}

function confirmRevokeShare(id) {
  const share = shares.get(id);
  if (share) confirm('Revoke share', `End access to <strong>${escape(shareLabel(share))}</strong> through this link?`, 'revoke-share', id, true);
}

function confirmRemoveSharedFolder(id) {
  const folder = sharedFolders.get(id) || removedFolders.get(id);
  if (folder) confirm('Delete shared folder permanently',
    `Permanently delete the collection <strong>${escape(folder.name)}</strong> and revoke all its links? The files are stored separately in your vault.`,
    'remove-shared-folder', id, true);
}

async function removeSharedFolder(id) {
  const form = el('#confirm-form');
  const wasArchived = removedFolders.has(id);
  const {signal} = viewRequest;
  await api(`/api/shared-folders/${encodeURIComponent(id)}`, {method: 'DELETE', signal});
  if (signal.aborted) return;
  if (form?.isConnected && dialog.open) dialog.close();
  showToast('Shared folder permanently removed.');
  await navigate();
  const next = (wasArchived && el('#removed-shared-folders summary')) || el('#shared-folders-title');
  next?.focus();
}

function confirmRemoveSharedItem(value) {
  const [id, path] = JSON.parse(value);
  const item = sharedFolders.get(id)?.items.find((reference) => reference.path === path);
  if (item) confirm('Remove from share',
    `Remove <strong>${escape(item.alias)}</strong> from this shared folder? The original stays in your vault.`,
    'remove-shared-item', value, true);
}

async function removeSharedItem(value) {
  const [id, path] = JSON.parse(value);
  const {signal} = viewRequest;
  await api(`/api/shared-folders/${encodeURIComponent(id)}/items`, {method: 'DELETE', body: {path}, signal});
  if (signal.aborted) return;
  dialog.close();
  showToast('Item removed from share.');
  await navigate();
  const card = el(`.shared-folder[data-shared-folder-id="${CSS.escape(id)}"]`);
  const details = card?.querySelector('details');
  if (details) details.open = true;
  (details?.querySelector('summary') || card?.querySelector('[data-action="share-folder-link"]'))?.focus();
}

async function restoreSharedFolder(id) {
  const control = el(`#removed-shared-folders [data-action="restore-shared-folder"][data-value="${CSS.escape(id)}"]`);
  if (!control || control.disabled) return;
  const {signal} = viewRequest;
  control.disabled = true;
  control.setAttribute('aria-busy', 'true');
  try {
    await api(`/api/shared-folders/${encodeURIComponent(id)}/restore`, {method: 'POST', signal});
    if (signal.aborted) return;
    showToast('Shared folder restored. Create a new link to share it.');
    await navigate();
    const next = el('#removed-shared-folders summary') || el(`[data-action="share-folder-link"][data-value="${CSS.escape(id)}"]`);
    next?.focus();
  } catch (error) {
    if (!signal.aborted) throw error;
  } finally {
    control.removeAttribute('aria-busy');
    control.disabled = false;
  }
}

function shareFolderLink(id) {
  const folder = sharedFolders.get(id);
  if (folder) createShareForm('', folder);
}

function newLinkFromShare(id) {
  const share = shares.get(id);
  if (!share) return;
  createShareForm(share.path, sharedFolders.get(share.folderId), share);
}

function uploadToSharedFolder(id, mode) {
  const folder = sharedFolders.get(id);
  if (folder) uploadForm('', mode, folder);
}

async function revokeShare(id) {
  await api(`/api/shares/${encodeURIComponent(id)}`, {method: 'DELETE'});
  dialog.close();
  showToast('Share revoked.');
  await navigate();
}

function connectionDetails() {
  const primary = endpointDetails(session.sftp, session.transferUser || session.username, session.filesRoot);
  const direct = session.directSFTP;
  if (!direct) return primary;
  return `<h3>MyBackup member access</h3>${primary}<details><summary>Standalone SFTP access</summary>${endpointDetails(direct, direct.username, direct.folder)}</details>`;
}

function endpointDetails({host, port, fingerprint}, username, folder) {
  if (!host || !port) return '<p>Upstream SFTP is not configured.</p>';
  if (session.standaloneSFTP && !session.transferUser && session.provider !== 'openssh') {
    return `<p>Direct transfers use a separate login on ${escape(host)}. Ask your administrator to assign your SFTP login and folder.</p>`;
  }
  const hostname = host.includes(':') && !host.startsWith('[') ? `[${host}]` : host;
  const command = `sftp -P ${port} ${username}@${hostname}`;
  return `<div class="stack"><dl class="connection-details"><dt>Host</dt><dd>${escape(host)}</dd><dt>Port</dt><dd>${escape(port)}</dd><dt>Username</dt><dd>${escape(username)}</dd>${folder ? `<dt>Library folder</dt><dd>${escape(folder)}</dd>` : ''}<dt>Host key</dt><dd><code>${escape(fingerprint)}</code></dd></dl><code class="command">${escape(command)}</code></div>`;
}

function connection() {
  showDialog('SFTP connection', `<p class="subtle">Use these details in your SFTP client to upload or download backups.</p>${connectionDetails()}`);
}

function duplicateView(signal) {
  const selectedFolder = route.params.get('folder');
  if (scanLocation !== undefined && location.hash !== scanLocation && selectedFolder !== null) {
    lastScan = undefined;
    duplicateResults = undefined;
    selections.clear();
    keepers.clear();
  }
  scanLocation = location.hash;
  const scope = lastScan?.scope || (selectedFolder === null ? 'all' : 'folder');
  main.innerHTML = `${header('Duplicates', 'Find exact matches and move extra copies to Trash.')}
    <section class="surface panel" aria-label="Scan scope">
      <form id="scan-form" class="scope-form">
        <label>Scan scope<select name="scope"><option value="all">All files</option><option value="folder">Folder</option><option value="date">Date range</option></select></label>
        <label id="folder-scope" hidden>Folder path<input name="folder" placeholder="For example, Photos/2025" value="${escape(lastScan?.folder ?? selectedFolder)}" spellcheck="false" autocapitalize="none"></label>
        <div id="date-scope" hidden><label>From<input type="date" name="from" value="${escape(lastScan?.from)}"></label><label>Through<input type="date" name="to" value="${escape(lastScan?.to)}"></label></div>
        <button type="submit" class="button primary">${icon('search')}Scan files</button>
        <p class="form-error" role="alert" hidden></p>
      </form>
      <p id="scope-note" class="quiet scope-note"></p>
    </section>
    <p id="duplicate-move-status" class="subtle" role="status" hidden></p>
    <p id="duplicate-stale" class="subtle" role="status" hidden>Files changed after this scan. Scan again for the latest results.</p>
    <div id="duplicate-results" class="duplicate-results"></div>`;
  el('#scan-form').elements.scope.value = scope;
  updateScope();
  renderDuplicateResults();
  showDuplicateJob(duplicateJob);
  watchChanges(signal, (revision) => {
    el('#duplicate-stale').hidden = !duplicateResults || revision === duplicateResults.revision;
  }, () => !!duplicateResults);
}

function duplicateJobActive(job = duplicateJob) {
  return job?.state === 'queued' || job?.state === 'running' || job?.state === 'canceling';
}

function showDuplicatePanel(open) {
  duplicateJobPanel.hidden = !open;
  duplicateJobToggle.setAttribute('aria-expanded', String(open));
}

function closeDuplicatePanel() {
  duplicatePanelPinned = false;
  showDuplicatePanel(false);
}

function duplicateJobMessage(job) {
  if (!job) return '';
  const moved = `${plural(job.moved, 'file')} moved to Trash.`;
  if (job.state === 'canceled') return `Move canceled. ${moved}`;
  if (!duplicateJobActive(job)) return job.error ? `${moved} ${job.error}` : moved;
  if (job.state === 'queued') return `${plural(job.total, 'file')} waiting in the move queue.`;
  const count = `${numberFormat.format(job.moved)} of ${plural(job.total, 'selected file')} moved to Trash.`;
  if (job.state === 'canceling') return `Stopping the move. ${count}`;
  if (job.phase === 'waiting') return `Waiting for another file operation to finish. ${count}`;
  if (job.phase === 'verifying') {
    return `Checking file contents. ${plural(job.verified, 'copy', 'copies')} verified · ${size(job.bytesRead)} read. ${count}`;
  }
  if (job.phase === 'preparing') return `Writing Trash records. ${count}`;
  return count;
}

function showDuplicateJob(job) {
  duplicateJob = job;
  const active = duplicateJobActive();
  const message = duplicateJobMessage(job);
  duplicateQueue.hidden = !active;
  if (active) {
    const progress = el('#duplicate-job-progress');
    progress.max = job.total;
    progress.value = job.moved;
    const detail = el('#duplicate-job-detail');
    if (detail.textContent !== message) detail.textContent = message;
  } else {
    closeDuplicatePanel();
  }
  duplicateJobCancel.disabled = job?.state === 'canceling' || (active && duplicateCancelID === job.id);
  duplicateJobCancel.textContent = job?.state === 'canceling' ? 'Stopping…' : 'Cancel move';
  const status = el('#duplicate-move-status');
  if (status) {
    status.hidden = !job || active;
    if (!active && status.textContent !== message) status.textContent = message;
    refreshSelections();
  }
}

function applyDuplicateJob(job) {
  const previous = duplicateJob;
  showDuplicateJob(job);
  if (job?.id !== previous?.id || !duplicateJobActive(previous) || duplicateJobActive(job)) return;
  const form = el('#scan-form');
  if (!form) showToast(duplicateJobMessage(job));
  if (!job.moved) return;
  duplicateResults = undefined;
  selections.clear();
  if (!form || form.querySelector('button[type="submit"]').disabled) return;
  renderDuplicateResults();
  if (job.state === 'done' && lastScan) submit(form, () => scanDuplicates(lastScan, viewRequest.signal));
}

async function pollDuplicateJob(signal) {
  const previous = duplicateJob;
  const connection = el('#duplicate-job-connection');
  try {
    const job = await api(DUPLICATE_JOB_URL, {signal: AbortSignal.any([signal, AbortSignal.timeout(10000)])});
    if (signal.aborted || duplicateJob !== previous) return;
    connection.hidden = true;
    if (!job && duplicateJobActive(previous)) {
      showDuplicateJob(undefined);
      showToast('The move queue was reset. Check Trash and scan again for the remaining copies.');
      return;
    }
    applyDuplicateJob(job);
  } catch {
    if (!signal.aborted && duplicateJobActive()) connection.hidden = false;
  }
}

async function cancelDuplicateJob() {
  if (duplicateJobCancel.disabled || !duplicateJobActive()) return;
  const {id} = duplicateJob;
  const account = session;
  const signal = AbortSignal.any([duplicateJobWatch.signal, AbortSignal.timeout(10000)]);
  duplicateCancelID = id;
  showDuplicateJob(duplicateJob);
  try {
    const job = await api(`${DUPLICATE_JOB_URL}/${id}`, {method: 'DELETE', signal});
    if (session === account && duplicateJob?.id === id && duplicateJobActive()) applyDuplicateJob(job);
  } finally {
    if (session === account && duplicateCancelID === id) {
      duplicateCancelID = undefined;
      showDuplicateJob(duplicateJob);
    }
  }
}

function updateScope() {
  const form = el('#scan-form');
  const scope = form.elements.scope.value;
  const folder = scope === 'folder';
  const dates = scope === 'date';
  el('#folder-scope').hidden = !folder;
  el('#date-scope').hidden = !dates;
  form.elements.from.required = dates;
  form.elements.to.required = dates;
  el('#scope-note').textContent = {
    all: 'Search your entire backup library.',
    folder: 'Subfolders are included. Leave the path blank to scan from the root.',
    date: 'Uses file modification dates. Both dates are included in UTC.',
  }[scope];
}

async function scanDuplicates(fields, signal) {
  const output = el('#duplicate-results');
  if (!output) return;
  const {scope, folder, from, to} = fields;
  if (scope === 'date' && from > to) throw new Error('The start date must come before or match the end date.');
  output.innerHTML = '<div class="surface load-state" role="status">Scanning file contents…</div>';
  try {
    const result = await api(withQuery('/api/duplicates', {
      scope, folder: scope === 'folder' ? folder : '', from: scope === 'date' ? from : '', to: scope === 'date' ? to : '',
    }), {signal});
    if (signal.aborted) return;
    duplicateResults = result;
    lastScan = fields;
    selections.clear();
    keepers.clear();
    for (const group of result.groups || []) {
      keepers.set(group.hash, group.files[0].path);
      remember(group.files);
    }
    renderDuplicateResults();
  } catch (error) {
    if (signal.aborted) return;
    renderDuplicateResults();
    throw error;
  }
}

function dupeCopy(group, item) {
  const keep = keepers.get(group.hash) === item.path;
  const selected = selections.has(item.path);
  const preview = item.kind === 'file' ? fileItem(item) : `<button type="button" class="item" data-action="preview" data-value="${escape(item.path)}">${escape(item.name)}</button>`;
  return `<div class="dupe-copy" data-copy="${escape(item.path)}">
    <div class="dupe-file">${item.kind === 'file' ? '' : thumb(item, true)}<div>${preview}<span class="path-label">${escape(item.path)} · ${escape(date(item.modified))}</span></div></div>
    <div class="row">
      <label class="choose-label"><input type="radio" name="keep-${escape(group.hash)}" value="${escape(item.path)}" data-keep="${escape(group.hash)}" aria-label="Keep ${escape(item.path)}"${keep ? ' checked' : ''}>Keep</label>
      <label class="choose-label"><input type="checkbox" value="${escape(item.path)}" data-remove aria-label="Move ${escape(item.path)} to Trash"${keep ? ' disabled' : ''}${selected ? ' checked' : ''}>Move to Trash</label>
    </div>
  </div>`;
}

function renderDuplicateResults() {
  const container = el('#duplicate-results');
  el('#duplicate-stale').hidden = true;
  if (!duplicateResults) {
    container.innerHTML = '';
    return;
  }
  const {groups, filesScanned, reclaimableBytes, skippedFiles} = duplicateResults;
  const matches = groups || [];
  const skipped = skippedFiles ? ` · ${plural(skippedFiles, 'file')} skipped` : '';
  if (!matches.length) {
    container.innerHTML = empty('check', 'No exact duplicates found', `${plural(filesScanned, 'file')} scanned${skipped}.`);
    return;
  }
  for (const group of matches) remember(group.files);
  container.innerHTML = `<div class="row spread review-toolbar"><div><h2>${plural(matches.length, 'duplicate group')}</h2>
    <div class="quiet">${plural(filesScanned, 'file')} scanned · ${size(reclaimableBytes)} in extra copies${skipped}</div>
    <p class="quiet dupe-selection-hint">Select the copies you want to move, or use <strong>Select extra copies</strong>.</p></div>
    <div class="row">${button('Select extra copies', 'select-extras', {appearance: 'secondary small'})}${button('Move to Trash', 'trash-duplicates', {appearance: 'primary small', disabled: true})}</div></div>
    ${matches.map((group) => `<section class="surface dupe-group"><header class="row spread"><h3>${escape(group.files[0].name)}</h3><span class="quiet">${plural(group.files.length, 'copy', 'copies')} · ${size(group.size)} each</span></header>${group.files.map((item) => dupeCopy(group, item)).join('')}</section>`).join('')}`;
  refreshSelections();
}

function refreshSelections() {
  const remove = el('[data-action="trash-duplicates"]');
  if (!remove) return;
  remove.disabled = selections.size === 0 || duplicateJobActive();
  remove.textContent = selections.size ? `Move ${plural(selections.size, 'copy', 'copies')} to Trash` : 'Move to Trash';
}

function selectExtras() {
  for (const input of main.querySelectorAll('[data-remove]:enabled')) {
    input.checked = true;
    selections.add(input.value);
  }
  refreshSelections();
}

function selectKeeper(input) {
  keepers.set(input.dataset.keep, input.value);
  selections.delete(input.value);
  for (const checkbox of input.closest('.dupe-group').querySelectorAll('[data-remove]')) {
    checkbox.disabled = checkbox.value === input.value;
    checkbox.checked = selections.has(checkbox.value);
  }
  refreshSelections();
}

function confirm(title, message, action, value, danger = false) {
  showDialog(title, `<p class="subtle">${message}</p><form id="confirm-form" data-operation="${action}" data-value="${escape(value)}" class="stack">
    <p class="form-error" role="alert" hidden></p>
    <div class="row end">${button('Cancel', 'close', {appearance: 'plain'})}<button type="submit" class="button ${danger ? 'danger' : 'primary'}">${title}</button></div>
  </form>`);
}

function confirmCopies() {
  if (!duplicateResults || duplicateJobActive()) return;
  const groups = duplicateResults.groups.map(({hash, files}) => {
    const keep = keepers.get(hash);
    const remove = files.filter((file) => file.path !== keep && selections.has(file.path)).map((file) => file.path);
    return {hash, keep, remove};
  }).filter((group) => group.remove.length);
  const count = groups.reduce((total, group) => total + group.remove.length, 0);
  if (!count) return;
  confirm('Move to Trash', `Move ${plural(count, 'file')} to Trash? The move continues if you leave this page. You can restore the files from Trash.`, 'copies', '');
  el('#confirm-form').duplicateSelection = groups;
}

async function removeCopies(confirmForm) {
  const account = session;
  const job = await api(DUPLICATE_JOB_URL, {method: 'POST', body: {groups: confirmForm.duplicateSelection}});
  if (session !== account) return;
  if (confirmForm.isConnected && dialog.open) dialog.close();
  showDuplicateJob(job);
}

async function trashView(signal) {
  const search = listingSearch(route.params);
  const [sort, order] = listingSort();
  const refresh = button('Refresh', 'refresh', {glyph: 'refresh'});
  const clear = search.q || search.regex ? button('Clear search', 'clear-trash-filter', {appearance: 'plain small trash-mobile-clear'}) : '';
  main.innerHTML = `${header('Trash', 'Restore files and folders or delete them permanently to free space.', refresh + clear)}
    ${listingSearchControls('trash', search, sort, order)}<div id="items">${loading()}</div>
    <div id="trash-selection-bar" class="row spread share-selection-bar files-selection-bar" hidden>
      <strong id="trash-selection-count" role="status"></strong>
      <div class="row selection-actions" id="selection-actions">
        ${button('Restore', 'restore-selected-trash', {appearance: 'secondary small', glyph: 'refresh', disabled: true})}
        ${button('Delete permanently', 'purge-selected-trash', {appearance: 'danger-text small', glyph: 'trash', disabled: true})}
        ${button('Clear', 'clear-trash-selection', {appearance: 'plain small', disabled: true})}
      </div>
    </div>`;
  const container = el('#items');
  let result;
  try {
    result = await api(withQuery('/api/trash', {...search, sort, order}), {signal});
  } catch (error) {
    if (signal.aborted) return;
    if (error.status !== 400 || !search.q) throw error;
    const form = el('#trash-filter-form');
    errorIn(form, error.message);
    form.elements.q.setAttribute('aria-invalid', 'true');
    container.innerHTML = `<p class="form-error trash-mobile-clear" role="alert">${escape(error.message)}</p>`;
    trashItems.clear();
    clearTrashSelection();
    return;
  }
  if (signal.aborted) return;
  const items = result.items || [];
  const unavailable = result.unavailableItems || 0;
  const warning = unavailable
    ? `<p class="form-error" role="status">${plural(unavailable, 'Trash item')} could not be read.</p>`
    : '';
  trashItems = new Map(items.map((item) => [item.id, item]));
  for (const id of trashSelection) if (!trashItems.has(id)) trashSelection.delete(id);
  if (!items.length) {
    container.innerHTML = warning || (search.q
      ? empty('search', 'No matching items', 'Try a different filename search.')
      : empty('trash', 'Trash is empty', 'Files and folders moved to Trash appear here.'));
    updateTrashSelection();
    return;
  }
  const totalSize = items.some((item) => item.kind === 'folder') ? '' : ` · ${size(result.totalBytes)}`;
  const count = search.q ? plural(items.length, 'match', 'matches') : plural(items.length, 'item');
  const selectLabel = search.q ? 'Select all matching Trash items' : 'Select all Trash items';
  const prefix = `<label class="share-select" title="${selectLabel}"><input type="checkbox" id="trash-select-all" aria-label="${selectLabel}"></label>`;
  const action = 'sort-trash';
  container.innerHTML = `${warning}<div class="toolbar"><p class="muted-text">${count}${totalSize} in Trash</p></div>
    <div class="surface table-panel"><table class="data-table file-table trash-table" role="table" aria-label="Trashed items">
    <thead role="rowgroup"><tr role="row">
      ${listingSortHeader('name', 'Name', sort, order, {prefix, action})}
      ${listingSortHeader('trashed', 'Moved to Trash', sort, order, {className: 'optional-cell', action})}
      ${listingSortHeader('size', 'Size', sort, order, {className: 'secondary-cell', action})}
      <th role="columnheader" scope="col" class="actions">Actions</th>
    </tr></thead>
    <tbody role="rowgroup">${items.map(trashRow).join('')}
    </tbody></table></div>`;
  updateTrashSelection();
  mountRowSwipe(container, signal, () => mobileLayout.matches && !workspace.classList.contains('mobile-selecting'),
    (row) => purge(row.dataset.trashId));
}

function filterTrash(fields) {
  return changeListingView(listingSearchParams(fields), '#trash-name-filter');
}

function trashRow(item) {
  const id = escape(item.id);
  const path = escape(item.path);
  const originalPath = item.path === item.name ? '' : `<span class="path-label">${path}</span>`;
  return `<tr role="row" data-swipe-item data-trash-id="${id}">
    <td role="cell" data-swipe-content><div class="file-select-name">
      <label class="share-select" title="Select ${path}"><input type="checkbox" data-select-trash value="${id}" aria-label="Select ${path}"></label>
      <div class="item">${icon(item.kind)}<div>${escape(item.name)}${originalPath}</div></div>
    </div></td>
    <td role="cell" class="optional-cell file-modified nowrap" data-swipe-content>${escape(date(item.trashed))}</td>
    <td role="cell" class="secondary-cell file-size nowrap" data-swipe-content>${item.kind === 'folder' ? '—' : size(item.size)}</td>
    <td role="cell" class="actions"><div class="row">
      <button type="button" class="button plain small icon-only" data-action="restore" data-value="${id}" aria-label="Restore ${path}" title="Restore">${icon('refresh')}</button>
      <button type="button" class="button danger-text small icon-only" data-action="purge" data-value="${id}" aria-label="Permanently delete ${path}" title="Delete permanently">${icon('trash')}</button>
    </div>
    ${rowSwipeActions('Restore', 'restore', item.id, 'refresh', 'Delete')}</td></tr>`;
}

function updateTrashSelection() {
  updateMobileSelectionCount();
  const bar = el('#trash-selection-bar');
  if (!bar) return;
  const count = trashSelection.size;
  bar.hidden = count === 0;
  bar.querySelector('#trash-selection-count').textContent = `${plural(count, 'item')} selected`;
  for (const control of el('#selection-actions').querySelectorAll('button')) control.disabled = count === 0;
  const all = el('#trash-select-all');
  if (all) {
    all.checked = count === trashItems.size;
    all.indeterminate = count > 0 && !all.checked;
  }
  for (const input of main.querySelectorAll('[data-select-trash]')) input.checked = trashSelection.has(input.value);
}

function clearTrashSelection() {
  trashSelection.clear();
  updateTrashSelection();
}

function confirmTrashSelection(action) {
  const ids = [...trashSelection];
  if (!ids.length) return;
  const restoring = action === 'restore';
  const selected = plural(ids.length, 'selected item');
  const message = restoring
    ? `Restore ${selected} to ${ids.length === 1 ? 'its original location' : 'their original locations'}?`
    : `Permanently delete ${selected} and any folder contents?`;
  confirm(restoring ? 'Restore' : 'Delete permanently', message, `${action}-selected-trash`, '', !restoring);
  el('#confirm-form').trashIDs = ids;
}

async function modifyTrashSelection(form, action) {
  const account = session;
  const {signal} = viewRequest;
  const restoring = action === 'restore';
  const result = await api(restoring ? '/api/trash/restore' : '/api/trash', {
    method: restoring ? 'POST' : 'DELETE',
    body: {ids: form.trashIDs},
  });
  if (session !== account) return;
  const completed = restoring ? result.restored : result.purged;
  for (const id of completed) trashSelection.delete(id);
  if (form.isConnected && dialog.open) dialog.close();
  const summary = `${plural(completed.length, 'item')} ${restoring ? 'restored' : 'deleted permanently'}.`;
  showToast(result.error ? `${summary} ${result.error}` : summary);
  if (!signal.aborted) await navigate();
}

function restore(id) {
  const item = trashItems.get(id);
  if (item) confirm('Restore', `Return <strong>${escape(item.name)}</strong> to ${escape(item.path)}?`, 'restore', id);
}

function purge(id) {
  const item = trashItems.get(id);
  if (!item) return;
  const name = `<strong>${escape(item.name)}</strong>`;
  const message = item.kind === 'folder'
    ? `Delete ${name} and its contents from Trash?`
    : `Delete ${name} from Trash and reclaim ${size(item.size)}?`;
  confirm('Delete permanently', message, 'purge', id, true);
}

async function modifyTrash(id, action) {
  const kind = trashItems.get(id)?.kind === 'folder' ? 'Folder' : 'File';
  if (action === 'restore') await api('/api/trash/restore', {method: 'POST', body: {id}});
  else await api('/api/trash', {method: 'DELETE', body: {id}});
  dialog.close();
  showToast(action === 'restore' ? `${kind} restored.` : `${kind} deleted permanently.`);
  await navigate();
}

function publicKeysLabel(keys = []) {
  return `<label>SSH public keys<textarea name="sshKeys" rows="4" placeholder="ssh-ed25519 …" spellcheck="false" autocapitalize="none" autocomplete="off">${escape(keys.join('\n'))}</textarea></label><p class="quiet">Enter one OpenSSH public key per line.</p>`;
}

function publicKeys(fields) {
  return String(fields.get('sshKeys') || '').split(/\r?\n/).map((line) => line.trim()).filter(Boolean);
}

async function upstreamForm() {
  const {settings, members, hasKey} = await api('/api/admin/upstream');
  function input(name, label, value, attrs = '') {
    return `<label>${label}<input name="${escape(name)}" value="${escape(value)}" autocomplete="off" spellcheck="false" ${attrs}></label>`;
  }
  showDialog('Upstream SFTP', `<form id="upstream-form" class="stack">
    <fieldset class="stack"><legend>Server connection</legend>
    ${input('host', 'Hostname', settings.host, 'required')}
    ${input('port', 'Port', settings.port || 22, 'type="number" min="1" max="65535" required')}
    ${input('fingerprint','Verified SSH host key fingerprint',settings.fingerprint,'placeholder="SHA256:…" required')}
    ${input('username','Storage account username',settings.username,'required')}
    <label>Storage account private key<textarea name="privateKey" rows="3" autocomplete="off" spellcheck="false" ${hasKey ? 'placeholder="Leave blank to keep the saved key"' : 'placeholder="Paste the dedicated SSH private key" required'}></textarea></label></fieldset>
    <fieldset class="stack"><legend>Storage folders</legend>
    ${input('membersRoot','Members directory',settings.membersRoot,'placeholder="/backups/members" required')}
    ${input('stateRoot','Private state directory',settings.stateRoot,'placeholder="/backups/mybackup-private" required')}
    <p class="quiet">Use existing directories on the same filesystem. The state directory must be private to the storage account (0700).</p></fieldset>
    <details><summary>Member libraries and direct transfers</summary><p>Choose existing libraries as seen by the storage account. Members can use their MyBackup password or registered key for camera backup. If a member also has a standalone SFTP login, enter its username and library path here.</p>
    ${members.map(({id, username, folder}) => {
      const client = settings.clients?.[id];
      return `<fieldset class="stack" data-member="${escape(id)}"><legend>${escape(username)}</legend>
        ${folder ? `<p>Library under members directory: ${escape(folder)}</p>` : input('library-' + id, 'Existing library (optional)', settings.libraries?.[id], 'placeholder="Default private folder"')}
        ${input('login-' + id,'Direct SFTP username (optional)',client?.username)}
        ${input('root-' + id,'Library path for this login',client?.folder,'placeholder="/ or /backup"')}</fieldset>`;
    }).join('')}</details>
    <details><summary>OpenSSH administrator sign-in</summary><div class="stack">
    ${input('vaultAdmin','MyBackup administrator to bind (optional)',settings.vaultAdmin)}
    ${input('accountsURL','HTTPS system accounts console (optional)',settings.accountsURL,'type="url"')}
    </div></details>
    <p>Applying signs everyone out and disconnects active MyBackup SFTP transfers. Switching libraries leaves originals in place and starts a separate set of shares.</p>
    <p class="form-error" role="alert" hidden></p><div class="row end">${button('Cancel','close',{appearance:'plain'})}<button type="submit" class="button primary">Verify and apply</button></div>
    </form>`, true);
}

async function saveUpstream(fields, form) {
  const body = {};
  for (const name of ['host','username','fingerprint','membersRoot','stateRoot','vaultAdmin','accountsURL','privateKey']) {
    body[name] = fields.get(name).trim();
  }
  if (body.privateKey) body.privateKey += '\n';
  body.port = Number(fields.get('port'));
  body.libraries = {};
  body.clients = {};
  for (const row of form.querySelectorAll('[data-member]')) {
    const id = row.dataset.member;
    const library = fields.get('library-' + id)?.trim();
    const username = fields.get('login-' + id).trim();
    const folder = fields.get('root-' + id).trim();
    if (library) body.libraries[id] = library;
    if (username || folder) body.clients[id] = {username, folder};
  }
  await api('/api/admin/upstream', {method:'PUT', body});
  location.reload();
}

async function usersView(signal) {
  main.innerHTML = `${header('Users', 'Manage vault accounts and storage.', button('Upstream SFTP', 'upstream-settings') + button('Add user', 'add-user', {appearance: 'primary', glyph: 'plus'}))}<div id="items">${loading()}</div>`;
  const result = await api('/api/users', {signal});
  if (signal.aborted) return;
  const records = result.users || [];
  users = new Map(records.map((user) => [user.username, user]));
  el('#items').innerHTML = `<div class="surface table-panel"><table class="data-table record-table" role="table" aria-label="Users">
    <thead role="rowgroup"><tr role="row"><th role="columnheader" scope="col">Username</th><th role="columnheader" scope="col">Status</th><th role="columnheader" scope="col" class="optional-cell">Role</th><th role="columnheader" scope="col" class="optional-cell">Created</th><th role="columnheader" scope="col" class="actions">Actions</th></tr></thead>
    <tbody role="rowgroup">${records.map((user) => `<tr role="row">
      <td role="cell"><strong class="break">${escape(user.username)}</strong>${user.username === session.username ? '<span class="path-label">Your account</span>' : ''}</td>
      ${recordField('Status', `<span class="pill${user.disabled ? ' disabled' : ''}">${user.disabled ? 'Disabled' : 'Active'}</span>`)}
      ${recordField('Role', user.admin ? 'Admin' : 'Member', 'optional-cell')}
      ${recordField('Created', escape(date(user.createdAt)), 'optional-cell nowrap')}
      <td role="cell" class="actions"><div class="row">${user.username === session.username ? linkButton('Account', '#account', 'secondary small') : `${button('Manage', 'manage-user', {value: user.username, appearance: 'secondary small'})}${button('Remove', 'remove-user', {value: user.username, appearance: 'danger-text small'})}`}</div></td></tr>`).join('')}
    </tbody></table></div>`;
}

function userForm(user) {
  const edit = Boolean(user);
  showDialog(edit ? `Manage ${user.username}` : 'Add user', `<form id="user-form" class="stack" data-username="${escape(user?.username)}">
    ${edit ? '' : '<label>Username<input name="username" autocomplete="off" spellcheck="false" autocapitalize="none" required></label>'}
    ${passwordField('user-password', edit ? 'New password' : 'Password', {autocomplete: 'new-password', placeholder: edit ? 'Leave blank to keep the current password' : undefined})}
    ${session.remoteStorage && !edit ? '<label>SFTP folder (optional)<input name="storageFolder" autocomplete="off" placeholder="New private folder"></label><p class="quiet">Choose a folder under the members directory. This user will have access to its existing contents.</p>' : ''}
    ${publicKeysLabel(user?.sshKeys || [])}
    <div class="row">${session.hostManagedAdmin ? '' : `<label class="choose-label"><input type="checkbox" name="admin"${user?.admin ? ' checked' : ''}>Admin access</label>`}${edit ? `<label class="choose-label"><input type="checkbox" name="disabled"${user.disabled ? ' checked' : ''}>Disable account</label>` : ''}</div>
    <p class="form-error" role="alert" hidden></p>
    <div class="row end">${button('Cancel', 'close', {appearance: 'plain'})}<button type="submit" class="button primary">${edit ? 'Save changes' : 'Add user'}</button></div>
  </form>`);
}

async function saveUser(fields, username) {
  const password = fields.get('password');
  const body = {};
  body.sshKeys = publicKeys(fields);
  if (!session.hostManagedAdmin) body.admin = fields.has('admin');
  if (password) body.password = password;
  if (username) {
    body.disabled = fields.has('disabled');
    await api(`/api/users/${encodeURIComponent(username)}`, {method: 'PATCH', body});
  } else {
    body.username = fields.get('username');
    if (fields.get('storageFolder')) body.storageFolder = fields.get('storageFolder');
    await api('/api/users', {method: 'POST', body});
  }
  dialog.close();
  showToast(username ? 'User updated.' : 'User added.');
  await navigate();
}

function removeUser(username) {
  if (!users.has(username)) return;
  confirm('Remove user', `Remove access for <strong>${escape(username)}</strong>? Their backup files will remain on the server.`, 'remove-user', username, true);
}

async function deleteUser(username) {
  await api(`/api/users/${encodeURIComponent(username)}`, {method: 'DELETE'});
  dialog.close();
  showToast('User removed.');
  await navigate();
}

function accountView(signal) {
  const openssh = session.provider === 'openssh';
  const systemUsers = openssh && session.systemAccountsURL
    ? `<p><a class="button" href="${escape(session.systemAccountsURL)}" target="_blank" rel="noopener noreferrer">Manage system users</a></p>` : '';
  const passwordSettings = `<section class="surface panel preferences"><h3>Password</h3><p class="subtle">Update your MyBackup sign-in password.</p>
      <form id="password-form" class="stack">
        ${passwordField('account-current-password', 'Current password', {name: 'currentPassword'})}
        ${passwordField('account-new-password', 'New password', {autocomplete: 'new-password'})}
        ${passwordField('account-confirm-password', 'Confirm new password', {name: 'confirm', autocomplete: 'new-password', visibilityName: 'password confirmation'})}
        <p class="form-error" role="alert" hidden></p><button type="submit" class="button primary">Change password</button></form>
    </section>`;
  const sshKeySettings = openssh || session.standaloneSFTP ? '' : `<section class="surface panel preferences"><h3>SSH keys</h3><p class="subtle">Use a public key to sign in through your SFTP client.</p>
      <form id="keys-form" class="stack">${publicKeysLabel(session.sshKeys || [])}
        ${passwordField('keys-current-password', 'Current password', {name: 'currentPassword'})}
        <p class="form-error" role="alert" hidden></p><button type="submit" class="button primary">Save SSH keys</button></form>
    </section>`;
  main.innerHTML = `${header('Settings', `Signed in as ${escape(session.username)}.`, button('Sign out', 'signout'))}
    <div class="settings-layout">
      <section class="settings-section" aria-labelledby="account-settings-title">
        <h2 id="account-settings-title">Account</h2>
        ${systemUsers}${openssh ? '' : `<div class="account-grid">${passwordSettings}${sshKeySettings}</div>`}
        <section class="surface panel stack"><h3>SFTP connection</h3>${connectionDetails()}</section>
      </section>
      <section class="settings-section" aria-labelledby="search-settings-title">
        <h2 id="search-settings-title" tabindex="-1">Search settings</h2>
        ${descriptionSettingsPanel()}
      </section>
    </div>`;
  mountDescriptionSettings(signal);
}

function focusSearchSettings() {
  const heading = el('#search-settings-title');
  heading?.focus({preventScroll: true});
  heading?.scrollIntoView({block: mobileLayout.matches ? 'start' : 'nearest'});
}

async function savePassword(form, fields) {
  const password = fields.get('password');
  if (password !== fields.get('confirm')) throw new Error('The new passwords do not match.');
  await api('/api/account', {method: 'PATCH', body: {currentPassword: fields.get('currentPassword'), password}});
  form.reset();
  showToast('Password changed.');
}

async function saveKeys(form, fields) {
  const sshKeys = publicKeys(fields);
  await api('/api/account', {method: 'PATCH', body: {currentPassword: fields.get('currentPassword'), sshKeys}});
  session.sshKeys = sshKeys;
  form.elements.currentPassword.value = '';
  hidePasswords(form);
  showToast('SSH keys saved.');
}

async function signout() {
  await api('/api/logout', {method: 'POST'});
  history.replaceState(null, '', `${location.pathname}${location.search}`);
  showSignin();
}

const views = {media: mediaView, files: filesView, duplicates: duplicateView, shares: sharesView, trash: trashView, users: usersView, account: accountView};

async function navigate({resetScroll = false} = {}) {
  if (!session) return;
  closeActionMenu();
  closeFileSearch();
  viewRequest?.abort();
  stopImageViewer();
  if (resetScroll) window.scrollTo(0, 0);
  viewRequest = new AbortController();
  const {signal} = viewRequest;
  const wasTrash = route.name === 'trash';
  route = readRoute();
  const isTrash = route.name === 'trash';
  const selectionAvailable = route.name === 'files' || route.name === 'media' || isTrash;
  workspace.classList.toggle('selection-available', selectionAvailable);
  if (!selectionAvailable || wasTrash !== isTrash) workspace.classList.remove('mobile-selecting');
  if (wasTrash && !isTrash) trashSelection.clear();
  updateMobileSelectionCount();
  imageListing = undefined;
  mediaImageSource = undefined;
  refreshMedia = undefined;
  fileSelectionScope = undefined;
  entries = new Map();
  el('#current-section').textContent = sections[route.name];
  document.title = `${sections[route.name]} · MyBackup`;
  for (const link of document.querySelectorAll('[data-route], #account-link')) {
    if ((link.dataset.route || 'account') === route.name) link.setAttribute('aria-current', 'page');
    else link.removeAttribute('aria-current');
  }
  main.setAttribute('aria-busy', 'true');
  try {
    await views[route.name](signal);
    if (!signal.aborted && route.name === 'account' && route.params.get('section') === 'search') focusSearchSettings();
  } catch (error) {
    if (signal.aborted) return;
    (el('#items') || main).innerHTML = failed(error);
  } finally {
    if (!signal.aborted) main.setAttribute('aria-busy', 'false');
  }
}

const actions = {
  refresh: () => refreshMedia ? refreshMedia() : navigate(),
  connection,
  preview,
  'previous-image': () => moveImage(-1),
  'next-image': () => moveImage(1),
  'toggle-full-size': toggleViewerFullImage,
  'zoom-full-image': (action) => zoomFullImage(imageViewer, dialog, action),
  'upload-files': (path) => uploadForm(path, 'files'),
  'upload-folder': (path) => uploadForm(path, 'folder'),
  'upload-media': () => uploadForm('', 'media'),
  'new-folder': newFolderForm,
  'create-share': createShareForm,
  'sort-files': (field) => sortListing(field, 'sort-files'),
  'sort-trash': (field) => sortListing(field, 'sort-trash'),
  'clear-file-filter': () => filterFiles(),
  'clear-trash-filter': () => filterTrash(),
  'repeat-file-search': repeatFileSearch,
  'start-selection': () => setMobileSelection(true),
  'cancel-selection': () => setMobileSelection(false),
  'download-selected-files': downloadFileSelection,
  'download-selected-media': (format) => submitSelectionDownload('/api/download', [...shareSelection], {format: format || ''}),
  'trash-file': confirmTrashFiles,
  'trash-selected-files': confirmTrashFiles,
  'clear-share-selection': clearShareSelection,
  'share-selected': shareSelected,
  'new-shared-folder': () => sharedFolderForm(),
  'share-folder-link': shareFolderLink,
  'new-link-from-share': newLinkFromShare,
  'view-share-link': viewShareLink,
  'edit-share-link': editShareLink,
  'upload-shared-files': (id) => uploadToSharedFolder(id, 'files'),
  'upload-shared-folder': (id) => uploadToSharedFolder(id, 'folder'),
  'copy-share': copyShare,
  'toggle-share-qr': toggleShareQRCode,
  'system-share': systemShareLink,
  'revoke-share': confirmRevokeShare,
  'remove-shared-folder': confirmRemoveSharedFolder,
  'remove-shared-item': confirmRemoveSharedItem,
  'restore-shared-folder': restoreSharedFolder,
  close: () => dialog.close(),
  'select-extras': selectExtras,
  'trash-duplicates': confirmCopies,
  'toggle-duplicate-job': () => {
    duplicatePanelPinned = !duplicatePanelPinned;
    showDuplicatePanel(duplicatePanelPinned);
  },
  'cancel-duplicate-job': cancelDuplicateJob,
  restore,
  purge,
  'clear-trash-selection': clearTrashSelection,
  'restore-selected-trash': () => confirmTrashSelection('restore'),
  'purge-selected-trash': () => confirmTrashSelection('purge'),
  'add-user': () => userForm(),
  'upstream-settings': upstreamForm,
  'manage-user': (username) => { if (users.has(username)) userForm(users.get(username)); },
  'remove-user': removeUser,
  signout,
};

const confirmations = {
  'enable-description-search': () => configureDescriptionSettings('enable'),
  'start-description-index': () => configureDescriptionSettings('start'),
  'reindex-description-search': () => configureDescriptionSettings('reindex'),
  'delete-description-index': () => configureDescriptionSettings('delete'),
  copies: (_, form) => removeCopies(form),
  'files-trash': moveFilesToTrash,
  'revoke-share': revokeShare,
  'remove-shared-folder': removeSharedFolder,
  'remove-shared-item': removeSharedItem,
  restore: (id) => modifyTrash(id, 'restore'),
  purge: (id) => modifyTrash(id, 'purge'),
  'restore-selected-trash': (_, form) => modifyTrashSelection(form, 'restore'),
  'purge-selected-trash': (_, form) => modifyTrashSelection(form, 'purge'),
  'remove-user': deleteUser,
};

const forms = {
  'signin-form': async (fields) => {
    const openssh = fields.has('openssh');
    const body = {username: fields.get('username'), password: fields.get('password')};
    if (openssh) body.admin = fields.has('hostAdmin');
    const account = await api(openssh ? '/api/sftp/login' : '/api/login', {method: 'POST', body});
    el('#openssh-admin').hidden = true;
    el('#signin-form').reset();
    showWorkspace(account);
  },
  'scan-form': (fields) => scanDuplicates(Object.fromEntries(fields), viewRequest.signal),
  'upload-form': uploadFiles,
  'folder-form': createFolder,
  'file-filter-form': filterFiles,
  'trash-filter-form': filterTrash,
  'share-form': createShare,
  'edit-share-form': saveShareLink,
  'shared-folder-form': saveSharedFolder,
  'confirm-form': (_, form) => confirmations[form.dataset.operation](form.dataset.value, form),
  'upstream-form': saveUpstream,
  'user-form': (fields, form) => saveUser(fields, form.dataset.username),
  'password-form': (fields, form) => savePassword(form, fields),
  'keys-form': (fields, form) => saveKeys(form, fields),
};

document.addEventListener('click', async (event) => {
  if (!duplicateQueue.contains(event.target)) closeDuplicatePanel();
  if (drawer.open && (event.target === drawer || event.target.closest('#close-drawer, #workspace-navigation a, .sidebar-connection'))) {
    setWorkspaceMenu(false);
  }
  const menuTrigger = event.target.closest('[data-menu-target]');
  if (menuTrigger) {
    toggleActionMenu(menuTrigger);
    return;
  }
  if (event.target.closest('.file-search-launcher')) {
    openFileSearch();
    return;
  }
  if (event.target.closest('#clear-search-history')) {
    saveRecentSearches([]);
    renderRecentSearches();
    el('#file-name-filter').focus({preventScroll: true});
    return;
  }
  const passwordToggle = event.target.closest('[data-password-toggle]');
  if (passwordToggle) {
    const input = passwordToggle.previousElementSibling;
    setPasswordVisibility(input, input.type === 'password');
    return;
  }
  const target = event.target.closest('[data-action]');
  if (actionMenu.contains(event.target) && (target || event.target.closest('a'))) closeActionMenu(true);
  if (searchDialog.open && (event.target === searchDialog || event.target.closest('#close-file-search') ||
      searchDialog.contains(event.target) && target)) closeFileSearch();
  if (!target || !Object.hasOwn(actions, target.dataset.action)) return;
  try {
    await actions[target.dataset.action](target.dataset.value);
  } catch (error) {
    showToast(error.message);
  }
});

document.addEventListener('mousedown', (event) => {
  const toggle = event.target.closest('[data-password-toggle]');
  if (toggle?.previousElementSibling === document.activeElement) event.preventDefault();
});
document.addEventListener('reset', (event) => hidePasswords(event.target));
document.addEventListener('visibilitychange', () => {
  if (document.hidden) hidePasswords(document);
});

document.addEventListener('submit', (event) => {
  const form = event.target;
  if (!Object.hasOwn(forms, form.id)) return;
  event.preventDefault();
  submit(form, (fields) => forms[form.id](fields, form));
});

document.addEventListener('change', (event) => {
  const input = event.target;
  if (input.matches('#scan-form select[name="scope"]')) updateScope();
  if (input.matches('#shared-folder-form select[name="folderId"]')) selectSharedFolder(input);
  if (input.matches('[data-link-settings] select[name="useMode"]')) {
    const maximum = input.form.elements.maxUses;
    maximum.disabled = input.value === 'public';
    maximum.closest('label').hidden = maximum.disabled;
  }
  if (input.matches('[data-link-settings] :is([name="allowUpload"], [name="uploadLimitMode"], [name="totalUploadLimitMode"])')) {
    const {allowUpload, uploadLimitMode, maxUploadMB, totalUploadLimitMode, maxTotalUploadMB} = input.form.elements;
    input.form.querySelector('[data-share-upload-settings]').hidden = !allowUpload.checked;
    for (const [mode, amount] of [[uploadLimitMode, maxUploadMB], [totalUploadLimitMode, maxTotalUploadMB]]) {
      mode.disabled = !allowUpload.checked;
      amount.disabled = !allowUpload.checked || mode.value !== 'limited';
      amount.closest('label').hidden = mode.value !== 'limited';
    }
  }
  if (input.matches('#file-sort, #trash-sort') && !mobileLayout.matches) {
    const [field, order] = input.value.split(':');
    setListingSort(field, order, `#${input.id}`).catch((error) => showToast(error.message));
  }
  if (input.matches('[data-file-folder-select]')) selectFolderItems(input.checked).catch((error) => showToast(error.message));
  if (input.id === 'trash-select-all') {
    trashSelection.clear();
    if (input.checked) for (const id of trashItems.keys()) trashSelection.add(id);
    updateTrashSelection();
  }
  if (input.matches('[data-select-trash]')) {
    if (input.checked) trashSelection.add(input.value);
    else trashSelection.delete(input.value);
    updateTrashSelection();
  }
  if (input.matches('[data-share-select]')) {
    if (input.checked) shareSelection.add(input.value);
    else shareSelection.delete(input.value);
    updateShareSelectionBar(input.checked ? {added: [input.value]} : {removed: [input.value]});
  }
  if (input.matches('[data-keep]')) selectKeeper(input);
  if (input.matches('[data-remove]')) {
    if (input.checked) selections.add(input.value);
    else selections.delete(input.value);
    refreshSelections();
  }
});

document.addEventListener('load', (event) => {
  if (event.target.matches?.('[data-thumb]')) event.target.classList.add('loaded');
}, true);

document.addEventListener('error', (event) => {
  if (event.target.matches?.('[data-thumb]')) event.target.classList.add('failed');
  if (event.target.matches?.('video[data-preview], audio[data-preview]')) showPreviewUnavailable(event.target);
}, true);

bindImageSwipe(dialog, moveImage);
dialog.addEventListener('keydown', (event) => {
  const viewer = imageViewer;
  if (!viewer || event.defaultPrevented || openDownloadOptions(dialog)) return;
  if (handleFullImageEscape(event, viewer, dialog)) return;
  if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
  if (event.target.closest('.full-image-viewport')) return;
  if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
  event.preventDefault();
  moveImage(event.key === 'ArrowLeft' ? -1 : 1);
});
dialog.addEventListener('close', () => {
  if (dialog.open) return;
  stopImageViewer();
  dialog.replaceChildren();
});
window.addEventListener('hashchange', () => {
  setWorkspaceMenu(false);
  closeDuplicatePanel();
  if (dialog.open) dialog.close();
  navigate({resetScroll: true});
  if (session) main.focus({preventScroll: true});
});

workspaceMenu.addEventListener('click', () => setWorkspaceMenu(true));
el('#description-index-link').addEventListener('click', ({currentTarget}) => {
  if (location.hash === currentTarget.hash) focusSearchSettings();
});
duplicateQueue.addEventListener('pointerenter', (event) => {
  if (event.pointerType === 'mouse') showDuplicatePanel(true);
});
duplicateQueue.addEventListener('pointerleave', (event) => {
  if (event.pointerType === 'mouse' && !duplicatePanelPinned && !duplicateJobPanel.contains(document.activeElement)) showDuplicatePanel(false);
});
duplicateQueue.addEventListener('keydown', (event) => {
  if (event.key !== 'Escape' || duplicateJobPanel.hidden) return;
  closeDuplicatePanel();
  duplicateJobToggle.focus();
});
drawer.addEventListener('close', () => {
  if (!drawer.open) setWorkspaceMenu(false);
});
searchDialog.addEventListener('close', () => {
  if (!searchDialog.open) restoreFileSearch();
});
function dismissMenuOutside(event) {
  if (activeMenu && !activeMenu.trigger.contains(event.target) && !actionMenu.contains(event.target)) closeActionMenu();
}
document.addEventListener('pointerdown', dismissMenuOutside);
document.addEventListener('focusin', (event) => {
  // A touch tap can focus the non-tabbable page container before the menu item receives its click.
  if (event.target.tabIndex >= 0) dismissMenuOutside(event);
});
document.addEventListener('keydown', (event) => {
  if (event.key !== 'Escape' || !activeMenu) return;
  event.preventDefault();
  closeActionMenu(true);
});
window.addEventListener('scroll', positionActionMenu, {passive: true});
window.addEventListener('resize', positionActionMenu);
for (const event of ['resize', 'scroll']) {
  visualViewport?.addEventListener(event, positionActionMenu);
  visualViewport?.addEventListener(event, fitFileSearch);
}
mobileLayout.addEventListener('change', ({matches}) => {
  updateFileSelection();
  if (matches) return;
  workspace.classList.remove('mobile-selecting');
  setWorkspaceMenu(false);
  closeActionMenu();
  closeFileSearch();
});

for (const node of document.querySelectorAll('[data-icon]')) node.innerHTML = svg(node.dataset.icon);
fetch('/api/sftp/service').then(async response => {
  if (response.ok && (await response.json()).fingerprint) el('#sftp-login-options').hidden = false;
}).catch(() => {});
el('#signin-form').elements.openssh.addEventListener('change', event => {
  el('#openssh-admin').hidden = !event.target.checked;
});
api('/api/session').then(showWorkspace).catch(() => showSignin());
