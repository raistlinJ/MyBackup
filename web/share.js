// Copyright © 2026 Jaime C. Acosta

'use strict';

const claim = document.querySelector('#share-claim');
const claimForm = document.querySelector('#claim-form');
const content = document.querySelector('#share-content');
const shareAppLink = document.querySelector('#share-app-link');
const replaceDialog = document.querySelector('#share-replace');
const replaceForm = document.querySelector('#replace-form');
const cancelReplace = document.querySelector('#cancel-replace');
const mediaDialog = document.querySelector('#share-media-preview');
const mediaActions = document.querySelector('#share-media-actions');
const holdSave = mediaActions.querySelector('[data-hold-save]');
const holdDownload = mediaActions.querySelector('[data-track-download]');
const shareToast = document.querySelector('#share-toast');
const mediaPreview = mediaDialog.querySelector('.preview');
const mediaNavigation = mediaDialog.querySelector('.image-navigation');
const previousMedia = mediaNavigation.querySelector('[data-media-step="-1"]');
const nextMedia = mediaNavigation.querySelector('[data-media-step="1"]');
const fullSizeButton = mediaDialog.querySelector('[data-action="toggle-full-size"]');
const saveToPhotosButton = mediaDialog.querySelector('[data-action="save-to-photos"]');
const saveToPhotosStatus = mediaDialog.querySelector('[data-save-to-photos-status]');
const saveToPhotosProgress = mediaDialog.querySelector('[data-save-to-photos-progress]');
const appleMobile = /iPhone|iPad|iPod/.test(navigator.userAgent) || (/Mac/.test(navigator.userAgent) && navigator.maxTouchPoints > 1);
const canSaveToPhotos = appleMobile && typeof navigator.share === 'function' && typeof navigator.canShare === 'function';
const canOpenNativeVideo = appleMobile && location.protocol === 'https:';
const mediaLabels = {image: 'Photo', video: 'Video', audio: 'Audio'};
const dates = new Intl.DateTimeFormat(undefined, {dateStyle: 'medium', timeStyle: 'short'});
const sizes = new Intl.NumberFormat(undefined, {maximumFractionDigits: 1});
const names = new Intl.Collator(undefined, {numeric: true, sensitivity: 'base'});
const shareSortOptions = {
  'name-asc': 'Name (A–Z)', 'name-desc': 'Name (Z–A)',
  'modified-desc': 'Modified (newest)', 'modified-asc': 'Modified (oldest)',
  'size-desc': 'Size (largest)', 'size-asc': 'Size (smallest)',
};
const mediaFilterOptions = {all: 'All media', image: 'Photos', video: 'Videos'};
const escapes = {'&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'};
const guestPreviewCacheAge = 60_000;
// iOS Web Share buffers and copies entire originals. Route larger saves through native Downloads.
const photoShareBudget = 256 * 1024 ** 2;
const saveVideoFromFiles = 'Open the original in Files → Downloads, then tap Share → Save Video.';
const appStoreURL = 'https://apps.apple.com/app/id6845248187';
const directPhotoSaveHelp = `Saving directly to Photos requires the <a href="${appStoreURL}">MyBackup app</a>.`;
let shareId = '';
let shareSessionExpiresAt = Infinity;
let currentPath = '';
let currentView = '';
let shareSort = 'name-asc';
let mediaFilter = 'all';
let currentFiles = new Map();
const selectedPaths = new Set();
const selectedMedia = new Set();
let selectingMedia = false;
let batchPhotoSave;
let listingRequest;
let mediaViewer;
let replacementPath;
let uploading = false;
let toastTimeout;
let mediaPress;
let contextItem;
let contextHandoff;

function escape(value) {
  return String(value ?? '').replace(/[&<>"']/g, (character) => escapes[character]);
}

function pathAttribute(path) {
  return escape(path).replaceAll('\r', '&#13;');
}

function date(value) {
  const timestamp = new Date(value);
  return Number.isFinite(timestamp.getTime()) ? dates.format(timestamp) : '—';
}

function size(bytes) {
  const units = ['B', 'KiB', 'MiB', 'GiB'];
  const index = Math.max(0, Math.min(units.length - 1, Math.floor(Math.log2(bytes || 1) / 10)));
  return `${sizes.format(bytes / 1024 ** index)} ${units[index]}`;
}

function sortedShareItems(items) {
  const [field, order] = shareSort.split('-');
  const sortValue = field === 'modified' ? (item) => Date.parse(item.modified) || 0 : (item) => item.size;
  return [...items].sort((a, b) => {
    const foldersFirst = Number(b.kind === 'folder') - Number(a.kind === 'folder');
    if (foldersFirst) return foldersFirst;
    const byName = names.compare(a.name, b.name) || a.name.localeCompare(b.name);
    const compared = field === 'name' ? byName : sortValue(a) - sortValue(b);
    return (order === 'desc' ? -compared : compared) || byName;
  });
}

function sortShare(value) {
  if (!Object.hasOwn(shareSortOptions, value)) return;
  shareSort = value;
  const files = sortedShareItems(currentFiles.values());
  currentFiles = new Map(files.map((item) => [item.path, item]));
  for (const container of content.querySelectorAll('[data-share-order]')) {
    const entries = new Map(Array.from(container.children, (entry) => [entry.dataset.sharePath, entry]));
    for (const {path} of files) {
      const entry = entries.get(path);
      if (entry) container.append(entry);
    }
  }
}

function address(path = '', view = currentView) {
  const parameters = new URLSearchParams({id: shareId});
  if (path) parameters.set('path', path);
  if (view) parameters.set('view', view);
  return `/share?${parameters}`;
}

function setShareId(id) {
  if (id !== shareId) {
    selectedPaths.clear();
    shareSort = 'name-asc';
    mediaFilter = 'all';
    clearImagePreviewCache();
    clearJPGDownloads();
    shareSessionExpiresAt = Infinity;
  }
  shareId = id;
}

function endpoint(path, file = false, replace = false) {
  const parameters = new URLSearchParams({path});
  if (replace) parameters.set('replace', '1');
  return `/api/public/shares/${encodeURIComponent(shareId)}${file ? '/file' : ''}?${parameters}`;
}

function originalDownloadURL(path) {
  return endpoint(path, true);
}

function openAppOrStore(url, signal) {
  const attempt = new AbortController();
  const listeners = {signal: attempt.signal};
  let fallback;
  const cancel = () => {
    clearTimeout(fallback);
    attempt.abort();
  };
  const scheduleFallback = () => {
    clearTimeout(fallback);
    fallback = setTimeout(() => {
      cancel();
      if (!document.hidden && !signal.aborted) location.href = appStoreURL;
    }, 1800);
  };
  signal.addEventListener('abort', cancel, listeners);
  window.addEventListener('pagehide', cancel, listeners);
  document.addEventListener('visibilitychange', () => {
    if (document.hidden) cancel();
  }, listeners);
  // Safari can show a confirmation or an error before the navigation finishes.
  window.addEventListener('blur', () => clearTimeout(fallback), listeners);
  window.addEventListener('focus', scheduleFallback, listeners);
  scheduleFallback();
  location.href = url;
  return cancel;
}

function configureNativeVideo(dialog, item, signal) {
  const button = dialog.querySelector('[data-native-video]');
  const status = dialog.querySelector('[data-native-video-status]');
  const help = dialog.querySelector('[data-native-video-help]');
  button.hidden = !canOpenNativeVideo || item.media !== 'video' || !needsFilesDownload([item]);
  help.hidden = button.hidden;
  button.onclick = null;
  feedback(status, '');
  if (button.hidden) return;
  help.innerHTML = directPhotoSaveHelp;

  let preparing = false;
  let waitingForLink = false;
  let handoffURL;
  let validUntil = 0;
  let cancelLaunch;
  async function prepare() {
    if (preparing || signal.aborted) return;
    preparing = true;
    handoffURL = undefined;
    button.setAttribute('aria-busy', 'true');
    try {
      const {token, expiresAt} = await request(`/api/public/shares/${encodeURIComponent(shareId)}/video-handoff`, {
        method: 'POST', headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({path: item.path}), signal,
      });
      if (signal.aborted) return;
      validUntil = Date.parse(expiresAt);
      if (!/^[a-f0-9]{64}$/.test(token) || !Number.isFinite(validUntil)) throw new Error('Invalid video handoff');
      const params = new URLSearchParams({server: location.origin, id: shareId, token});
      handoffURL = `com.jcacosta.mybackup://shared-video?${params}`;
      feedback(status, waitingForLink ? 'Video ready. Tap Save to Photos.' : '');
    } catch {
      if (!signal.aborted) feedback(status, 'Couldn’t prepare the video. Try again or download the original.');
    } finally {
      preparing = false;
      if (!signal.aborted) button.removeAttribute('aria-busy');
    }
  }

  button.onclick = () => {
    if (handoffURL && validUntil > Date.now()) {
      cancelLaunch?.();
      cancelLaunch = openAppOrStore(handoffURL, signal);
      return;
    }
    waitingForLink = true;
    feedback(status, 'Preparing the video…');
    prepare();
  };
  signal.addEventListener('abort', () => button.removeAttribute('aria-busy'), {once: true});
  prepare();
}

function shareArchiveURL() {
  return `/api/public/shares/${encodeURIComponent(shareId)}/archive`;
}

function needsFilesDownload(items) {
  return appleMobile && items.reduce((total, item) => total + (item.size || 0), 0) >= photoShareBudget;
}

function selectedMediaItems() {
  return [...selectedMedia].map((path) => currentFiles.get(path)).filter(Boolean);
}

function trackShareAttachment(source, name, archive = false) {
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  const id = Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('');
  const url = new URL(source, location.href);
  url.searchParams.set('progress', id);
  trackNativeDownload(`/api/public/shares/${encodeURIComponent(shareId)}/downloads/${id}`, name, archive);
  return url.href;
}

function mediaEndpoint(path, view) {
  return `${endpoint(path, true)}&view=${view}`;
}

function feedback(output, message) {
  if (!output) return;
  output.textContent = message;
  output.hidden = !message;
}

function showShareToast(message) {
  const host = [...document.querySelectorAll('dialog[open]')].at(-1) || document.body;
  if (shareToast.parentElement !== host) host.append(shareToast);
  feedback(shareToast, message);
  clearTimeout(toastTimeout);
  toastTimeout = setTimeout(() => feedback(shareToast, ''), 4000);
}

async function request(url, options = {}) {
  const response = await fetch(url, {cache: 'no-store', ...options});
  if (response.ok) return response.status === 204 ? null : response.json();
  const problem = await response.json().catch(() => ({}));
  const error = new Error(problem.error || 'The share request failed. Try again.');
  error.status = response.status;
  throw error;
}

function unavailable(title, message) {
  clearImagePreviewCache();
  clearJPGDownloads();
  shareAppLink.hidden = true;
  content.setAttribute('aria-busy', 'false');
  content.innerHTML = `<div class="surface panel stack share-claim">
    <h1>${escape(title)}</h1><p class="subtle" role="status">${escape(message)}</p>
    ${currentPath ? `<div><a class="button secondary" data-share-folder-link href="${escape(address())}">Back to shared folder</a></div>` : ''}
  </div>`;
}

function breadcrumbs(name, path) {
  if (!path) return '';
  const parts = path.split('/');
  const crumbs = [`<a data-share-folder-link href="${escape(address())}">${escape(name)}</a>`];
  for (const [index, part] of parts.entries()) {
    const label = escape(part);
    crumbs.push(index === parts.length - 1
      ? `<span aria-current="location">${label}</span>`
      : `<a data-share-folder-link href="${escape(address(parts.slice(0, index + 1).join('/')))}">${label}</a>`);
  }
  return `<nav class="breadcrumbs" aria-label="Folder">${crumbs.join('<span aria-hidden="true">/</span>')}</nav>`;
}

function fileRow(item, canReplace, selectable) {
  const folder = item.kind === 'folder';
  const path = pathAttribute(item.path);
  const checkbox = selectable ? `<label class="share-select"><input type="checkbox" data-select-shared-path
    value="${path}" aria-label="Select ${escape(item.name)}"${selectedPaths.has(item.path) ? ' checked' : ''}></label>` : '';
  let name = `<strong class="break">${escape(item.name)}</strong>`;
  if (folder) {
    name = `<a class="item break" data-share-folder-link href="${escape(address(item.path))}">${escape(item.name)}</a><span class="path-label">Folder</span>`;
  } else if (item.media) {
    name = `<button type="button" class="item break" data-preview-path="${path}">${escape(item.name)}</button>`;
  }
  const modified = escape(date(item.modified));
  return `<tr role="row" data-share-path="${path}"${folder ? ' class="guest-folder-row"' : ''}>
    <td role="cell" class="guest-file-name"><div class="file-select-name">${checkbox}<div>${name}</div></div></td>
    <td role="cell" class="guest-file-modified secondary-cell nowrap">${modified}</td>
    <td role="cell" class="guest-file-size secondary-cell">${folder ? '—' : `<span class="nowrap">${size(item.size)}</span>`}
      <span class="guest-file-date-mobile">${modified}</span></td>
    <td role="cell" class="actions">${folder ? '' : `<div class="row">
      ${photoDownloadButton(item, originalDownloadURL(item.path), {appearance: 'secondary small', label: 'Download', track: true})}
      ${canReplace ? `<button type="button" class="button plain small" data-replace-path="${escape(item.path)}" aria-label="Replace ${escape(item.name)}">Replace</button>` : ''}
    </div>`}</td>
  </tr>`;
}

function selectionBar() {
  return `<form id="share-archive-form" class="row spread share-selection-bar" method="post"
      action="${shareArchiveURL()}" hidden>
    <strong id="share-selection-count" role="status"></strong>
    <div class="row">
      <button type="button" class="button plain small" id="clear-share-selection">Clear</button>
      <button type="submit" class="button primary small" id="download-selected" aria-label="Download selected as ZIP">Download selected</button>
    </div>
    <input type="hidden" name="paths">
  </form>`;
}

function updateShareSelection() {
  const selectAll = document.querySelector('#select-shared-folder');
  if (selectAll) {
    const rows = Array.from(content.querySelectorAll('[data-select-shared-path]'));
    const checked = rows.filter((input) => input.checked).length;
    selectAll.checked = checked === rows.length;
    selectAll.indeterminate = checked > 0 && checked < rows.length;
  }
  const form = document.querySelector('#share-archive-form');
  if (form) {
    const count = selectedPaths.size;
    form.hidden = count === 0;
    form.querySelector('#share-selection-count').textContent = `${count} ${count === 1 ? 'item' : 'items'} selected`;
  }
}

function setVisibleSelection(checked) {
  for (const input of content.querySelectorAll('[data-select-shared-path]')) {
    input.checked = checked;
    if (checked) selectedPaths.add(input.value);
    else selectedPaths.delete(input.value);
  }
  updateShareSelection();
}

function showShareView(view) {
  if (view !== 'media' && selectingMedia) setMediaSelection(false);
  currentView = view;
  const selectMedia = content.querySelector('[data-toggle-media-selection]');
  if (selectMedia) selectMedia.hidden = view !== 'media';
  const filter = content.querySelector('[data-media-filter-control]');
  filter.hidden = view !== 'media';
  if (filter.hidden) filter.open = false;
  for (const link of content.querySelectorAll('[data-share-view]')) {
    if (link.dataset.shareView === view) link.setAttribute('aria-current', 'page');
    else link.removeAttribute('aria-current');
  }
  for (const panel of content.querySelectorAll('[data-share-panel]')) {
    panel.hidden = panel.dataset.sharePanel !== view;
  }
  for (const link of content.querySelectorAll('[data-share-folder-link]')) {
    const url = new URL(link.href);
    url.searchParams.set('view', view);
    link.href = url;
  }
}

function resetBatchPhotoSave() {
  batchPhotoSave?.controller.abort();
  batchPhotoSave = undefined;
  feedback(content.querySelector('[data-batch-save-status]'), '');
  const progress = content.querySelector('[data-batch-save-progress]');
  if (progress) progress.hidden = true;
}

function visibleMediaInputs() {
  return content.querySelectorAll('.share-media-entry:not([hidden]) [data-select-media]');
}

function updateMediaFilter(value) {
  mediaFilter = value;
  const filter = content.querySelector('[data-media-filter-control]');
  filter.toggleAttribute('data-filter-active', value !== 'all');
  const trigger = filter.querySelector('summary');
  trigger.setAttribute('aria-label', `Filter media · ${mediaFilterOptions[value]}`);
  trigger.title = `Filter media · ${mediaFilterOptions[value]}`;
  for (const option of filter.querySelectorAll('[data-media-filter]')) {
    option.setAttribute('aria-pressed', String(option.dataset.mediaFilter === value));
  }
  let visible = 0;
  let selectionChanged = false;
  for (const entry of content.querySelectorAll('.share-media-entry')) {
    entry.hidden = value !== 'all' && value !== entry.dataset.mediaKind;
    if (!entry.hidden) visible++;
    else if (selectedMedia.delete(entry.dataset.sharePath)) {
      entry.querySelector('[data-select-media]').checked = false;
      selectionChanged = true;
    }
  }
  const empty = content.querySelector('[data-empty-media]');
  empty.hidden = visible > 0;
  empty.querySelector('h2').textContent = {all: 'No media in this folder', image: 'No photos in this folder', video: 'No videos in this folder'}[value];
  const select = content.querySelector('[data-toggle-media-selection]');
  if (select) select.disabled = visibleMediaInputs().length === 0 && !selectingMedia;
  if (selectionChanged) resetBatchPhotoSave();
  updateMediaSelection();
}

function updateMediaSelection() {
  const bar = content.querySelector('[data-media-selection-bar]');
  if (!bar) return;
  const all = content.querySelector('[data-select-all-media]');
  const count = selectedMedia.size;
  const visible = visibleMediaInputs().length;
  all.textContent = visible > 0 && count === visible ? 'Clear Selection' : 'Select All';
  all.disabled = visible === 0;
  bar.hidden = !count;
  const items = selectedMediaItems();
  const totalSize = items.reduce((total, item) => total + (item.size || 0), 0);
  bar.querySelector('[data-media-selection-count]').textContent = `${count} selected · ${size(totalSize)}`;
  const photoLibraryMedia = items.length > 0 && items.every((item) => item.mediaType);
  const useFiles = photoLibraryMedia && needsFilesDownload(items);
  const save = bar.querySelector('[data-save-selected-media]');
  save.disabled = !count;
  save.hidden = !canSaveToPhotos || !photoLibraryMedia || useFiles;
  const original = bar.querySelector('[data-media-download-one]');
  original.hidden = items.length !== 1;
  if (!original.hidden) {
    original.href = originalDownloadURL(items[0].path);
    original.dataset.trackDownload = items[0].name;
  }
  bar.querySelector('#share-media-archive-form').hidden = items.length < 2;
  const help = bar.querySelector('[data-media-files-help]');
  help.hidden = !useFiles;
  if (useFiles && items.length === 1 && items[0].media === 'video') {
    if (canOpenNativeVideo) help.innerHTML = `${directPhotoSaveHelp} Open the video preview to continue.`;
    else help.textContent = saveVideoFromFiles;
  } else {
    help.textContent = 'Open the download in Files. For a ZIP, extract it first, then use Share to save the media.';
  }
}

function selectAllMedia(checked) {
  selectedMedia.clear();
  for (const input of visibleMediaInputs()) {
    input.checked = checked;
    if (checked) selectedMedia.add(input.value);
  }
  resetBatchPhotoSave();
  updateMediaSelection();
}

function setMediaSelection(enabled) {
  if (selectingMedia === enabled) return;
  selectingMedia = enabled;
  if (!enabled) selectAllMedia(false);
  const toggle = content.querySelector('[data-toggle-media-selection]');
  if (!toggle) return;
  toggle.textContent = enabled ? 'Done' : 'Select';
  toggle.disabled = !enabled && visibleMediaInputs().length === 0;
  content.querySelector('[data-select-all-media]').hidden = !enabled;
  for (const input of content.querySelectorAll('[data-select-media]')) {
    input.parentElement.hidden = !enabled;
    input.parentElement.previousElementSibling.tabIndex = enabled ? -1 : 0;
  }
  if (enabled) updateMediaSelection();
}

function mediaGallery(files) {
  const folders = files.filter((item) => item.kind === 'folder');
  const media = files.filter((item) => item.media);
  const tiles = media.map((item) => {
    const path = pathAttribute(item.path);
    const label = mediaLabels[item.media] || 'Media';
    const hasThumbnail = item.media === 'image' || item.media === 'video';
    const thumbnail = hasThumbnail
      ? `<span class="share-thumbnail-loading" data-thumbnail-loading>Loading…</span>
        <img data-share-thumbnail src="${escape(mediaEndpoint(item.path, 'thumbnail'))}" alt="" loading="lazy" decoding="async">` : '';
    return `<div class="share-media-entry" data-share-path="${path}" data-media-kind="${escape(item.media)}">
      <button type="button" class="surface share-media-tile" data-preview-path="${path}">
        <span class="share-media-art" aria-hidden="true"><span data-thumbnail-fallback${hasThumbnail ? ' hidden' : ''}>${label}</span>
          ${thumbnail}${item.media === 'video' ? '<span class="share-play">▶</span>' : ''}</span>
        <span class="share-media-name break">${escape(item.name)}</span>
      </button>
      <label class="share-select share-media-checkbox" hidden><input type="checkbox" data-select-media
        value="${path}" aria-label="Select ${escape(item.name)}"></label>
    </div>`;
  });
  return `
    ${folders.length ? `<nav class="row share-media-folders" aria-label="Shared folders" data-share-order>${folders.map((item) =>
      `<a class="button secondary small break" data-share-path="${pathAttribute(item.path)}" data-share-folder-link href="${escape(address(item.path))}">${escape(item.name)}</a>`).join('')}</nav>` : ''}
    <div class="share-media-grid" data-share-order>${tiles.join('')}</div>
    <div class="surface empty" data-empty-media hidden><h2>No media in this folder</h2></div>
    ${media.length ? `<div class="row spread share-selection-bar" data-media-selection-bar hidden>
      <strong data-media-selection-count role="status"></strong>
      <div class="row">
        <button type="button" class="button plain small" data-clear-selected-media>Clear</button>
        <button type="button" class="button secondary small" data-save-selected-media hidden>Save to Photos</button>
        <a class="button primary small" data-media-download-one data-track-download hidden>Download</a>
        <form id="share-media-archive-form" method="post" action="${shareArchiveURL()}" hidden>
          <input type="hidden" name="paths">
          <button type="submit" class="button primary small">Download ZIP</button>
        </form>
      </div>
      <p class="quiet share-batch-status share-native-video-help" data-media-files-help hidden></p>
      <p class="quiet share-batch-status" data-batch-save-status role="status" hidden></p>
      <progress class="share-photo-progress" data-batch-save-progress aria-label="Save selected originals progress" hidden></progress>
    </div>` : ''}`;
}

function sharedImageSources(item, full = false) {
  if (item.media !== 'image') return;
  const preview = `${mediaEndpoint(item.path, 'preview')}&v=${encodeURIComponent(item.version || `${item.modified}-${item.size}`)}`;
  return {
    original: isHEIF(item) ? `${preview}&size=full&original=1` : undefined,
    fallback: full ? `${preview}&size=full` : preview,
    converted: item.convertedPreview,
    expiresAt: Math.min(shareSessionExpiresAt, Date.now() + guestPreviewCacheAge),
  };
}

async function openSharedImage(item, viewer, signal, direction) {
  mediaPreview.innerHTML = `<div class="image-preview">
    <img alt="${escape(item.name)}" data-preview hidden>
    <img alt="${escape(item.name)}" data-preview-thumbnail hidden>
    ${imagePreviewLoading('Loading preview…')}
  </div>`;
  const image = mediaPreview.querySelector('[data-preview]');
  const placeholder = mediaPreview.querySelector('[data-preview-thumbnail]');
  const loading = mediaPreview.querySelector('[data-preview-loading]');
  const sources = sharedImageSources(item);
  const ready = showCachedPhotoPreview(image, sources, signal);
  const tile = content.querySelector(`[data-preview-path="${CSS.escape(item.path)}"] img[data-share-thumbnail]`);
  const thumbnail = ready ? placeholder : showPhotoThumbnail(placeholder, tile, mediaEndpoint(item.path, 'thumbnail'), signal);
  const currentPhoto = ready ? null : loadPhotoPreview(image, loading, signal, sources, {
    preparing: 'Preparing preview…',
    downloading: 'Downloading preview…',
    opening: 'Opening preview…',
  });
  prefetchPhotoPreviews((step) => viewer.items[viewer.index + step], sharedImageSources, signal, direction, currentPhoto);

  try {
    if (currentPhoto) {
      const native = await currentPhoto;
      if (signal.aborted) return;
      if (native) image.dataset.nativePreview = '';
      image.hidden = false;
    }
    loading.remove();
    thumbnail.remove();
  } catch {
    if (signal.aborted) return;
    loading.querySelector('[role="status"]').textContent = 'Preview unavailable. You can download the original.';
    loading.querySelector('progress').hidden = true;
    loading.querySelector('[data-preview-percent]').hidden = true;
  }
}

function openMedia(path) {
  const items = [...currentFiles.values()].filter((item) => item.media &&
    (currentView !== 'media' || mediaFilter === 'all' || item.media === mediaFilter));
  const index = items.findIndex((item) => item.path === path);
  if (index < 0) return;
  stopMediaViewer();
  mediaViewer = {items, index};
  renderMedia();
  mediaDialog.showModal();
}

function stopMediaViewer() {
  if (!mediaViewer) return;
  stopFullImagePreview(mediaViewer);
  mediaViewer.previewRequest?.abort();
  mediaViewer = undefined;
}

function moveMedia(direction) {
  const viewer = mediaViewer;
  if (!viewer || !mediaDialog.open || !viewer.items[viewer.index + direction]) return;
  viewer.index += direction;
  renderMedia(direction);
}

async function saveOriginalsToPhotos(items, job, button, {output, progress, fromSelection = false}) {
  if (!items.length || button.disabled) return;
  const {signal} = job.controller;
  const alreadyPrepared = !!job.files;
  const multiple = items.length > 1;
  const video = !fromSelection && items[0].media === 'video';
  const ready = `${multiple ? 'Originals' : 'Original'} ready. Tap ${button.textContent} again.${video ? ' Then choose Save Video in the share sheet.' : ''}`;
  const fallback = video ? `Download the original. ${saveVideoFromFiles}`
    : fromSelection ? 'Try a different selection or download the originals from Files.' : 'Use Download to get the original.';
  if (needsFilesDownload(items)) {
    feedback(output, fallback);
    return;
  }
  button.disabled = true;
  feedback(output, '');
  try {
    if (!alreadyPrepared) {
      const files = [];
      let preparedBytes = 0;
      for (const [index, item] of items.entries()) {
        const message = multiple ? `Downloading ${index + 1} of ${items.length}` : 'Downloading original for the share sheet';
        feedback(output, `${message}…`);
        progress.hidden = false;
        progress.removeAttribute('value');
        const response = await fetch(originalDownloadURL(item.path), {cache: 'no-store', signal});
        if (!response.ok) {
          const problem = await response.json().catch(() => ({}));
          if (!signal.aborted) feedback(output, `${multiple ? `${item.name} · ` : ''}${problem.error || 'Couldn’t load the original. Try again.'}`);
          return;
        }
        const partial = response.status !== 200 || response.headers.has('Content-Range');
        const length = response.headers.has('Content-Encoding') ? null : response.headers.get('Content-Length');
        const total = length !== null && Number(length) > 0 ? Number(length) : 0;
        const remaining = photoShareBudget - preparedBytes;
        if (!partial && total >= remaining) {
          await response.body?.cancel();
          if (!signal.aborted) feedback(output, fallback);
          return;
        }
        const blob = partial ? null : await readPhotoOriginal(response, remaining, (received) => {
          if (signal.aborted) return;
          const detail = total ? `${Math.min(100, Math.floor(received * 100 / total))}% · ${size(received)} of ${size(total)}` : size(received);
          const next = `${message} · ${detail}`;
          if (output.textContent !== next) feedback(output, next);
          if (total) progress.value = Math.min(1, received / total);
        });
        signal.throwIfAborted();
        if (!blob || (length !== null && blob.size !== Number(length))) {
          if (partial) await response.body?.cancel();
          if (!signal.aborted) feedback(output, `${item.name} · The original download was incomplete. Try again.`);
          return;
        }
        files.push(new File([blob], item.name, {type: item.mediaType, lastModified: Date.parse(item.modified)}));
        preparedBytes += blob.size;
      }
      job.files = files;
    }
    progress.hidden = true;
    const data = {files: job.files};
    if (!navigator.canShare(data)) {
      job.files = undefined;
      feedback(output, `Your browser can’t share ${multiple ? 'this selection' : 'this file'}. ${fallback}`);
      return;
    }
    // Safari can require a fresh tap if downloading the original outlasts the gesture.
    if (navigator.userActivation?.isActive === false) {
      feedback(output, ready);
      return;
    }
    feedback(output, video ? 'Choose Save Video in the share sheet to add the original to Apple Photos.' : 'Opening share sheet…');
    await navigator.share(data);
    job.files = undefined;
    if (!signal.aborted) {
      feedback(output, '');
      showShareToast(multiple ? 'All originals shared.' : 'Original shared.');
    }
  } catch (error) {
    if (signal.aborted) return;
    if (error.name === 'NotAllowedError' && job.files && !alreadyPrepared) {
      feedback(output, ready);
    } else {
      const message = job.files ? 'Sharing didn’t finish.' : 'Couldn’t prepare the original download.';
      job.files = undefined;
      feedback(output, `${message} ${fallback}`);
    }
  } finally {
    if (!signal.aborted) {
      button.disabled = false;
      progress.hidden = true;
    }
  }
}

function readPhotoOriginal(response, remaining, progress) {
  if (!response.body || typeof TransformStream !== 'function') {
    if (response.headers.has('Content-Encoding') || !response.headers.has('Content-Length')) {
      throw new Error('The original size could not be determined.');
    }
    return response.blob();
  }
  let received = 0;
  const stream = response.body.pipeThrough(new TransformStream({
    transform(chunk, controller) {
      received += chunk.byteLength;
      if (received >= remaining) throw new Error('The original is too large for the share sheet.');
      progress(received);
      controller.enqueue(chunk);
    },
  }));
  return new Response(stream).blob();
}

function saveMediaToPhotos() {
  const viewer = mediaViewer;
  if (!viewer || saveToPhotosButton.hidden) return;
  saveOriginalsToPhotos([viewer.items[viewer.index]], viewer.photoSave, saveToPhotosButton,
    {output: saveToPhotosStatus, progress: saveToPhotosProgress});
}

function saveSelectedMedia(button) {
  const items = [...currentFiles.values()].filter((item) => selectedMedia.has(item.path));
  batchPhotoSave ??= {controller: new AbortController()};
  saveOriginalsToPhotos(items, batchPhotoSave, button, {
    output: content.querySelector('[data-batch-save-status]'), progress: content.querySelector('[data-batch-save-progress]'), fromSelection: true,
  });
}

function renderMedia(direction = 1) {
  const viewer = mediaViewer;
  const item = viewer.items[viewer.index];
  const useFiles = needsFilesDownload([item]);
  const useApp = useFiles && canOpenNativeVideo && item.media === 'video';
  const focused = document.activeElement;
  stopFullImagePreview(viewer);
  viewer.previewRequest?.abort();
  viewer.previewRequest = new AbortController();
  viewer.photoSave = {controller: viewer.previewRequest};
  const {signal} = viewer.previewRequest;

  mediaDialog.classList.toggle('media-viewer', item.media === 'image' || item.media === 'video');
  mediaDialog.querySelector('h2').textContent = item.name;
  mediaDialog.querySelector('[data-photo-download]').innerHTML = photoDownloadButton(item, originalDownloadURL(item.path), {
    appearance: useFiles && !useApp ? 'primary' : 'secondary', label: useFiles ? 'Download to Files' : 'Download', track: true,
    glyph: useFiles ? '' : '<svg class="share-download-icon" aria-hidden="true" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3v12m-5-5 5 5 5-5M4 15v5h16v-5"/></svg>',
  });
  mediaDialog.querySelector('[data-media-details]').textContent = `${size(item.size)} · Modified ${date(item.modified)}`;
  mediaDialog.querySelector('[data-image-error]').hidden = true;
  saveToPhotosButton.textContent = item.media === 'video' ? 'Save Video' : 'Save to Photos';
  saveToPhotosButton.hidden = !canSaveToPhotos || !item.mediaType || useFiles;
  saveToPhotosButton.disabled = false;
  configureNativeVideo(mediaDialog, item, signal);
  const saveHelp = item.media === 'video'
    ? saveVideoFromFiles
    : 'Open the original in Files → Downloads to save it to Photos.';
  feedback(saveToPhotosStatus, useFiles && !useApp ? saveHelp : '');
  saveToPhotosProgress.hidden = true;
  mediaNavigation.hidden = viewer.items.length < 2;
  previousMedia.disabled = viewer.index === 0;
  nextMedia.disabled = viewer.index === viewer.items.length - 1;
  mediaNavigation.querySelector('.image-announcement').textContent = `${item.name}, ${viewer.index + 1} of ${viewer.items.length}`;
  const heic = item.media === 'image' && isHEIF(item);
  fullSizeButton.hidden = !heic;
  if (focused === previousMedia && previousMedia.disabled) nextMedia.focus({preventScroll: true});
  if (focused === nextMedia && nextMedia.disabled) previousMedia.focus({preventScroll: true});
  if ((focused === fullSizeButton && !heic) || (focused === saveToPhotosButton && saveToPhotosButton.hidden) ||
      mediaPreview.contains(focused) || !focused.isConnected) {
    (heic ? fullSizeButton : mediaDialog.querySelector('.dialog-close')).focus({preventScroll: true});
  }

  if (item.media === 'image') {
    openSharedImage(item, viewer, signal, direction);
    return;
  }

  const player = document.createElement(item.media);
  const status = document.createElement('p');
  status.className = 'preview-loading';
  status.setAttribute('role', 'status');
  status.textContent = 'Loading preview…';
  player.controls = true;
  player.preload = 'metadata';
  if (item.media === 'video') {
    player.playsInline = true;
    player.poster = mediaEndpoint(item.path, 'thumbnail');
  }
  signal.addEventListener('abort', () => {
    player.pause();
    player.removeAttribute('src');
    player.load();
  }, {once: true});
  player.addEventListener('loadedmetadata', () => {
    status.hidden = true;
    player.hidden = false;
  }, {once: true, signal});
  player.addEventListener('error', () => {
    player.hidden = true;
    status.hidden = false;
    status.textContent = 'Preview unavailable. You can download the original.';
  }, {once: true, signal});
  mediaPreview.replaceChildren(status, player);
  player.src = mediaEndpoint(item.path, 'preview');
}

function listing(share) {
  setMediaSelection(false);
  const sessionExpires = Date.parse(share.expiresAt);
  shareSessionExpiresAt = !share.sessionNeverExpires && sessionExpires > 0 ? sessionExpires : Infinity;
  let expiration = `Browser access ends ${date(share.expiresAt)}.`;
  if (share.neverExpires) expiration = 'Link never expires.';
  else if (share.linkExpiresAt) expiration = `Link expires ${date(share.linkExpiresAt)}.`;
  const writable = share.mode === 'write';
  const collection = share.kind === 'collection';
  const selectable = collection || share.kind === 'folder';
  shareAppLink.href = appStoreURL;
  shareAppLink.hidden = !selectable;
  const canUpload = writable && (share.kind === 'folder' || (collection && !share.path));
  const files = sortedShareItems(share.items || []);
  const canSelectMedia = files.some((item) => item.media);
  currentPath = share.path;
  currentView ||= share.mediaOnly ? 'media' : 'files';
  currentFiles = new Map(files.map((item) => [item.path, item]));
  content.innerHTML = `<header class="page-header">
      <div><h1 class="break" tabindex="-1">${escape(share.name)}</h1><p class="subtle">${escape(expiration)}</p></div>
      <span class="pill">${writable ? (selectable ? 'Uploads allowed' : 'Replacement allowed') : 'Read-only'}</span>
    </header>
    <div class="row spread share-controls">
      <nav class="share-tabs" aria-label="Share views">
        <a data-share-view="media" href="${escape(address(share.path, 'media'))}">Media</a>
        <a data-share-view="files" href="${escape(address(share.path, 'files'))}">Files</a>
      </nav>
      <div class="share-list-actions">
        ${canSelectMedia ? '<button type="button" class="button secondary small" data-toggle-media-selection hidden>Select</button>' : ''}
        <div class="share-sort">
          <label for="share-sort-order">Sort by</label>
          <select id="share-sort-order" data-share-sort>${Object.entries(shareSortOptions).map(([value, label]) =>
            `<option value="${value}"${shareSort === value ? ' selected' : ''}>${label}</option>`).join('')}</select>
        </div>
        <details class="share-media-filter" data-media-filter-control hidden>
          <summary class="button secondary small icon-only" aria-label="Filter media">
            <svg viewBox="0 0 24 24" width="19" height="19" fill="none" stroke="currentColor" stroke-width="1.7"
              stroke-linecap="round" aria-hidden="true"><path d="M4 6h16M4 12h16M4 18h16"/></svg>
          </summary>
          <div class="surface share-filter-options" role="group" aria-label="Media type">
            ${Object.entries(mediaFilterOptions).map(([value, label]) =>
              `<button type="button" class="button plain small" data-media-filter="${value}">${label}</button>`).join('')}
          </div>
        </details>
        ${canSelectMedia ? '<button type="button" class="button plain small" data-select-all-media hidden>Select All</button>' : ''}
      </div>
    </div>
    ${breadcrumbs(share.name, share.path)}
    <p class="share-feedback" id="upload-feedback" role="status" hidden></p>
    ${canUpload ? `<details class="surface panel share-contributions" aria-label="Upload to share">
      <summary>Upload to share</summary>
      <div class="stack">
        ${share.maxUploadMB ? `<p class="subtle">Maximum ${share.maxUploadMB.toLocaleString()} MB per file.</p>` : ''}
        ${share.maxTotalUploadMB ? `<p class="subtle">${share.maxTotalUploadMB.toLocaleString()} MB total through this link · ${size(share.remainingUploadBytes)} remaining.</p>` : ''}
        <form id="share-upload-files" class="share-upload" data-limit-mb="${share.maxUploadMB ?? 0}">
          <label>Choose files<input name="files" type="file" multiple required></label>
          <button type="submit" class="button primary">Upload files</button>
          ${uploadPhotoFormatHelp()}
          <p class="form-error" role="alert" hidden></p>
        </form>
        ${collection ? `<form id="share-upload-folder" class="share-upload" data-limit-mb="${share.maxUploadMB ?? 0}">
          <label>Choose a folder<input name="files" type="file" webkitdirectory multiple required></label>
          <button type="submit" class="button secondary">Upload folder</button>
          <p class="form-error" role="alert" hidden></p>
        </form>` : ''}
      </div>
    </details>` : ''}
    <section data-share-panel="media" aria-label="Shared media"${currentView === 'media' ? '' : ' hidden'}>${mediaGallery(files)}</section>
    <section data-share-panel="files" aria-label="Shared files"${currentView === 'files' ? '' : ' hidden'}>
    <div class="share-list">
      ${files.length ? `<div class="surface table-panel"><table class="data-table guest-file-table" role="table" aria-label="Shared files">
        <thead role="rowgroup"><tr role="row"><th scope="col" role="columnheader">${selectable ? `<div class="file-select-name"><label class="share-select" title="Select all in this folder">
          <input type="checkbox" id="select-shared-folder" aria-label="Select all in this folder"></label>Name</div>` : 'Name'}</th>
          <th scope="col" role="columnheader" class="secondary-cell">Modified</th>
          <th scope="col" role="columnheader" class="secondary-cell">Size</th><th scope="col" role="columnheader" class="actions">Actions</th></tr></thead>
        <tbody role="rowgroup" data-share-order>${files.map((item) => fileRow(item, writable && !selectable, selectable)).join('')}</tbody>
      </table></div>` : '<div class="surface empty"><h2>This folder is empty</h2></div>'}
    </div>
    ${selectable ? selectionBar() : ''}
    </section>
    ${selectable ? `<aside class="share-app-promo">
      <span>Back up your photos and videos to your own SFTP server.</span>
      <a href="${appStoreURL}">Get MyBackup on the App Store</a>
    </aside>` : ''}`;
  showShareView(currentView);
  updateMediaFilter(mediaFilter);
  updateShareSelection();
}

async function load(focusHeading = false) {
  listingRequest?.abort();
  if (!/^[a-zA-Z0-9_-]{1,128}$/.test(shareId)) {
    unavailable('Open a share link', 'Use the link you received to access shared files.');
    return;
  }
  const controller = new AbortController();
  listingRequest = controller;
  const {signal} = controller;
  const source = location.href;
  content.setAttribute('aria-busy', 'true');
  try {
    const classify = !currentPath && !currentView ? '&classify=1' : '';
    const share = await request(`${endpoint(currentPath)}${classify}`, {signal});
    if (!signal.aborted && location.href === source) {
      listing(share);
      if (focusHeading) content.querySelector('h1').focus();
    }
  } catch (error) {
    if (!signal.aborted && location.href === source) {
      setMediaSelection(false);
      unavailable('Share unavailable', error.message);
    }
  } finally {
    if (listingRequest === controller) {
      listingRequest = undefined;
      if (location.href === source) content.setAttribute('aria-busy', 'false');
    }
  }
}

async function replaceFile(form, target) {
  if (uploading) return;
  const file = form.elements.file.files[0];
  if (!file) return;
  const output = form.querySelector('.form-error');
  const send = form.querySelector('button[type="submit"]');
  const label = send.textContent;
  uploading = true;
  send.disabled = true;
  send.textContent = 'Uploading…';
  cancelReplace.disabled = true;
  feedback(output, '');
  try {
    await request(endpoint(target, true, true), {
      method: 'PUT',
      headers: {'Content-Type': 'application/octet-stream'},
      body: file,
    });
    if (replaceDialog.open) replaceDialog.close();
    await load();
    const status = document.querySelector('#upload-feedback');
    if (status) feedback(status, 'File replaced.');
  } catch (error) {
    feedback(output, error.message);
  } finally {
    uploading = false;
    send.disabled = false;
    send.textContent = label;
    cancelReplace.disabled = false;
  }
}

async function uploadFiles(form) {
  if (uploading) return;
  const directory = form.id === 'share-upload-folder';
  const files = Array.from(form.elements.files.files);
  if (!files.length) return;
  const output = form.querySelector('.form-error');
  feedback(output, '');
  if (directory && files.some((file) => !file.webkitRelativePath?.includes('/'))) {
    feedback(output, 'Your browser did not provide the folder structure. Use Upload files to add individual files.');
    return;
  }
  const limitMB = Number(form.dataset.limitMb);
  const destination = currentPath;
  const controls = content.querySelectorAll('.share-upload input, .share-upload button');
  const send = form.querySelector('button[type="submit"]');
  const status = content.querySelector('#upload-feedback');
  let uploaded = 0;
  let failed = 0;
  let firstError = '';
  uploading = true;
  for (const control of controls) control.disabled = true;
  send.setAttribute('aria-busy', 'true');
  try {
    for (const [index, file] of files.entries()) {
      const path = [destination, directory ? file.webkitRelativePath : file.name].filter(Boolean).join('/');
      feedback(status, `Uploading file ${index + 1} of ${files.length}…`);
      try {
        if (limitMB > 0 && file.size > limitMB * 1_000_000) {
          throw new Error(`Uploads through this link are limited to ${limitMB.toLocaleString()} MB per file.`);
        }
        await request(endpoint(path, true), {
          method: 'PUT',
          headers: {'Content-Type': 'application/octet-stream'},
          body: file,
        });
        uploaded++;
      } catch (error) {
        failed++;
        if (!firstError) firstError = `${path} — ${error.message}`;
        if ([401, 403, 404].includes(error.status)) break;
      }
    }
    if (uploaded) await load();
    feedback(content.querySelector('#upload-feedback'), `${uploaded} of ${files.length} files uploaded.`);
    const errorOutput = document.getElementById(form.id)?.querySelector('.form-error');
    if (failed && errorOutput) {
      errorOutput.closest('details').open = true;
      feedback(errorOutput, firstError);
    }
  } finally {
    uploading = false;
    send.removeAttribute('aria-busy');
    for (const control of controls) control.disabled = false;
  }
}

claimForm.addEventListener('submit', async (event) => {
  event.preventDefault();
  const token = location.hash.slice(1);
  const send = claimForm.querySelector('button[type="submit"]');
  if (!token || send.disabled) return;
  const output = document.querySelector('#claim-error');
  send.disabled = true;
  feedback(output, '');
  try {
    const options = {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify({token}),
    };
    const {id} = await request('/api/public/shares/resolve', options);
    if (location.hash.slice(1) !== token) return;
    const result = await request(`/api/public/shares/${encodeURIComponent(id)}/claim`, options);
    if (location.hash.slice(1) !== token) return;
    setShareId(result.id);
    currentPath = '';
    currentView = '';
    history.replaceState(null, '', address());
    claim.hidden = true;
    content.hidden = false;
    await load();
  } catch (error) {
    if (location.hash.slice(1) === token) feedback(output, error.message);
  } finally {
    send.disabled = false;
  }
});

content.addEventListener('submit', (event) => {
  const form = event.target;
  if (form.id === 'share-archive-form' || form.id === 'share-media-archive-form') {
    const paths = form.id === 'share-media-archive-form' ? selectedMedia : selectedPaths;
    if (!paths.size) {
      event.preventDefault();
      return;
    }
    form.elements.paths.value = JSON.stringify([...paths]);
    const action = form.action;
    form.action = trackShareAttachment(action, 'Selected files.zip', true);
    setTimeout(() => { form.action = action; }, 0);
  } else if (form.id === 'share-upload-files' || form.id === 'share-upload-folder') {
    event.preventDefault();
    uploadFiles(form);
  }
});

content.addEventListener('change', (event) => {
  const input = event.target;
  if (input.matches('[data-share-sort]')) {
    sortShare(input.value);
  } else if (input.matches('[data-select-media]')) {
    if (input.checked) selectedMedia.add(input.value);
    else selectedMedia.delete(input.value);
    resetBatchPhotoSave();
    updateMediaSelection();
  } else if (input.id === 'select-shared-folder') {
    setVisibleSelection(input.checked);
  } else if (input.matches('[data-select-shared-path]')) {
    if (input.checked) selectedPaths.add(input.value);
    else selectedPaths.delete(input.value);
    updateShareSelection();
  }
});

content.addEventListener('click', (event) => {
  const mediaOption = event.target.closest('[data-media-filter]');
  if (mediaOption) {
    updateMediaFilter(mediaOption.dataset.mediaFilter);
    const filter = mediaOption.closest('[data-media-filter-control]');
    filter.open = false;
    filter.querySelector('summary').focus({preventScroll: true});
    return;
  }
  const tab = event.target.closest('[data-share-view]');
  const folder = event.target.closest('[data-share-folder-link]');
  if ((tab || folder) && event.button === 0 && !event.ctrlKey && !event.metaKey && !event.shiftKey && !event.altKey) {
    event.preventDefault();
    if (tab && tab.dataset.shareView !== currentView && !listingRequest) {
      history.pushState(null, '', tab.href);
      showShareView(tab.dataset.shareView);
    } else if (folder && !uploading) {
      history.pushState(null, '', folder.href);
      window.scrollTo(0, 0);
      openLocation(true);
    }
    return;
  }
  if (event.target.closest('[data-toggle-media-selection]')) {
    setMediaSelection(!selectingMedia);
    return;
  }
  if (event.target.closest('[data-select-all-media]')) {
    selectAllMedia(selectedMedia.size < visibleMediaInputs().length);
    return;
  }
  if (event.target.closest('[data-clear-selected-media]')) {
    selectAllMedia(false);
    content.querySelector('[data-select-all-media]').focus({preventScroll: true});
    return;
  }
  const save = event.target.closest('[data-save-selected-media]');
  if (save) {
    saveSelectedMedia(save);
    return;
  }
  const preview = event.target.closest('[data-preview-path]');
  if (preview) {
    const selection = selectingMedia && preview.parentElement.querySelector('[data-select-media]');
    if (selection) selection.click();
    else openMedia(preview.dataset.previewPath);
    return;
  }
  if (event.target.closest('#clear-share-selection')) {
    selectedPaths.clear();
    setVisibleSelection(false);
    (content.querySelector('#select-shared-folder') || content.querySelector('h1'))?.focus();
    return;
  }
  const control = event.target.closest('[data-replace-path]');
  if (!control || uploading) return;
  const item = currentFiles.get(control.dataset.replacePath);
  if (!item) return;
  replacementPath = item.path;
  replaceForm.reset();
  feedback(replaceForm.querySelector('.form-error'), '');
  document.querySelector('#replace-name').textContent = `The replacement will keep the name ${item.name}.`;
  replaceDialog.showModal();
});

content.addEventListener('keydown', (event) => {
  if (event.key !== 'Escape') return;
  const filter = event.target.closest('[data-media-filter-control][open]');
  if (!filter) return;
  event.preventDefault();
  filter.open = false;
  filter.querySelector('summary').focus({preventScroll: true});
});

document.addEventListener('click', (event) => {
  const filter = content.querySelector('[data-media-filter-control][open]');
  if (filter && !filter.contains(event.target)) filter.open = false;
  const link = event.target.closest('a[data-track-download]');
  if (!link || event.defaultPrevented || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
  const href = link.href;
  link.href = trackShareAttachment(href, link.dataset.trackDownload);
  setTimeout(() => { link.href = href; }, 0);
});

function mediaActionItem(target) {
  if (selectingMedia) return;
  const tile = target.closest('[data-preview-path]');
  if (tile) return currentFiles.get(tile.dataset.previewPath);
}

function showMediaActions(item) {
  if (mediaActions.open || !item) return;
  contextItem = item;
  const useFiles = needsFilesDownload([item]);
  const showVideoHelp = useFiles && item.media === 'video';
  const useApp = showVideoHelp && canOpenNativeVideo;
  mediaActions.querySelector('h2').textContent = item.name;
  holdSave.textContent = item.media === 'video' ? 'Save Video' : 'Save to Photos';
  holdSave.hidden = !canSaveToPhotos || !item.mediaType || useFiles;
  contextHandoff?.abort();
  contextHandoff = new AbortController();
  configureNativeVideo(mediaActions, item, contextHandoff.signal);
  feedback(mediaActions.querySelector('[data-video-save-help]'), showVideoHelp && !useApp ? saveVideoFromFiles : '');
  holdDownload.classList.toggle('primary', useFiles && !useApp);
  holdDownload.classList.toggle('secondary', !useFiles || useApp);
  holdDownload.textContent = useFiles ? 'Download to Files' : 'Download original';
  holdDownload.href = originalDownloadURL(item.path);
  holdDownload.dataset.trackDownload = item.name;
  mediaActions.showModal();
}

function cancelMediaPress() {
  if (mediaPress) clearTimeout(mediaPress.timer);
  mediaPress = undefined;
}

document.addEventListener('pointerdown', (event) => {
  if (event.pointerType !== 'touch') return;
  cancelMediaPress();
  const item = event.isPrimary && mediaActionItem(event.target);
  if (!item) return;
  const timer = setTimeout(() => showMediaActions(item), 500);
  mediaPress = {id: event.pointerId, x: event.clientX, y: event.clientY, timer};
});

document.addEventListener('pointermove', (event) => {
  if (mediaPress?.id === event.pointerId && Math.hypot(event.clientX - mediaPress.x, event.clientY - mediaPress.y) > 10) {
    cancelMediaPress();
  }
});

for (const type of ['pointerup', 'pointercancel']) {
  document.addEventListener(type, (event) => {
    if (mediaPress?.id === event.pointerId) cancelMediaPress();
  });
}

document.addEventListener('click', (event) => {
  if (!mediaActions.open || !mediaActionItem(event.target)) return;
  event.preventDefault();
  event.stopPropagation();
}, true);

document.addEventListener('contextmenu', (event) => {
  if (mediaPreview.contains(event.target)) {
    event.preventDefault();
    return;
  }
  const item = mediaActionItem(event.target);
  if (!item) return;
  event.preventDefault();
  cancelMediaPress();
  showMediaActions(item);
});

mediaActions.querySelector('.dialog-close').addEventListener('click', () => mediaActions.close());
mediaActions.addEventListener('close', () => {
  if (!mediaActions.open) contextHandoff?.abort();
});
holdDownload.addEventListener('click', () => mediaActions.close());
holdSave.addEventListener('click', () => {
  const item = contextItem;
  mediaActions.close();
  if (!item) return;
  if (!mediaDialog.open || mediaViewer?.items[mediaViewer.index]?.path !== item.path) openMedia(item.path);
  saveMediaToPhotos();
});

document.addEventListener('mybackup-downloads-complete', () => {
  showShareToast(appleMobile ? 'All downloads sent to your browser. Check Files → Downloads.' : 'All downloads sent to your browser.');
});

function showThumbnailResult(event) {
  const image = event.target;
  if (!image.matches('[data-share-thumbnail]')) return;
  const loaded = event.type === 'load';
  image.toggleAttribute('data-thumbnail-ready', loaded);
  image.hidden = !loaded;
  image.parentElement.querySelector('[data-thumbnail-loading]').hidden = true;
  image.parentElement.querySelector('[data-thumbnail-fallback]').hidden = loaded;
}

content.addEventListener('load', showThumbnailResult, true);
content.addEventListener('error', showThumbnailResult, true);

bindImageSwipe(mediaDialog, moveMedia);
mediaDialog.querySelector('.dialog-close').addEventListener('click', () => mediaDialog.close());
saveToPhotosButton.addEventListener('click', saveMediaToPhotos);
mediaNavigation.addEventListener('click', (event) => {
  const button = event.target.closest('[data-media-step]');
  if (button) moveMedia(Number(button.dataset.mediaStep));
});
fullSizeButton.addEventListener('click', () => {
  const viewer = mediaViewer;
  const item = viewer.items[viewer.index];
  toggleFullImagePreview(viewer, mediaDialog, item.name, sharedImageSources(item, true),
    mediaPreview.querySelector('[data-native-preview]'));
});
mediaPreview.addEventListener('click', (event) => {
  const button = event.target.closest('[data-action="zoom-full-image"]');
  if (button) zoomFullImage(mediaViewer, mediaDialog, button.dataset.value);
});
mediaDialog.addEventListener('keydown', (event) => {
  if (!mediaViewer || event.defaultPrevented || openDownloadOptions(mediaDialog) || handleFullImageEscape(event, mediaViewer, mediaDialog)) return;
  if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
  if (event.target.closest('audio, video, .full-image-viewport')) return;
  if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
  event.preventDefault();
  moveMedia(event.key === 'ArrowLeft' ? -1 : 1);
});
mediaDialog.addEventListener('close', () => {
  if (mediaDialog.open) return;
  stopMediaViewer();
  mediaPreview.replaceChildren();
});

replaceForm.addEventListener('submit', (event) => {
  event.preventDefault();
  replaceFile(replaceForm, replacementPath);
});

cancelReplace.addEventListener('click', () => replaceDialog.close());
replaceDialog.addEventListener('cancel', (event) => { if (uploading) event.preventDefault(); });

function openLocation(focusHeading = false) {
  cancelMediaPress();
  if (mediaActions.open) mediaActions.close();
  setMediaSelection(false);
  const parameters = new URLSearchParams(location.search);
  setShareId(parameters.get('id') || '');
  currentPath = parameters.get('path') || '';
  const view = parameters.get('view');
  currentView = view === 'media' || view === 'files' ? view : '';
  if (mediaDialog.open) mediaDialog.close();
  const awaitingClaim = location.hash.length > 1;
  content.hidden = awaitingClaim;
  claim.hidden = !awaitingClaim;
  if (awaitingClaim) {
    shareAppLink.hidden = true;
    listingRequest?.abort();
    selectedPaths.clear();
    feedback(document.querySelector('#claim-error'), '');
  } else {
    currentFiles = new Map();
    content.innerHTML = '<p class="surface load-state" role="status">Loading share…</p>';
    load(focusHeading);
  }
}

window.addEventListener('hashchange', () => openLocation());
window.addEventListener('popstate', () => openLocation());
openLocation();
