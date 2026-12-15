// Copyright © 2026 Jaime C. Acosta

'use strict';

const claim = document.querySelector('#share-claim');
const claimForm = document.querySelector('#claim-form');
const content = document.querySelector('#share-content');
const replaceDialog = document.querySelector('#share-replace');
const replaceForm = document.querySelector('#replace-form');
const cancelReplace = document.querySelector('#cancel-replace');
const mediaDialog = document.querySelector('#share-media-preview');
const mediaPreview = mediaDialog.querySelector('.preview');
const mediaNavigation = mediaDialog.querySelector('.image-navigation');
const previousMedia = mediaNavigation.querySelector('[data-media-step="-1"]');
const nextMedia = mediaNavigation.querySelector('[data-media-step="1"]');
const fullSizeButton = mediaDialog.querySelector('[data-action="toggle-full-size"]');
const mediaLabels = {image: 'Photo', video: 'Video', audio: 'Audio'};
const dates = new Intl.DateTimeFormat(undefined, {dateStyle: 'medium', timeStyle: 'short'});
const sizes = new Intl.NumberFormat(undefined, {maximumFractionDigits: 1});
const escapes = {'&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'};
const guestPreviewCacheAge = 60_000;
let shareId = '';
let shareExpiresAt = Infinity;
let currentPath = '';
let currentView = '';
let currentFiles = new Map();
const selectedPaths = new Set();
let listingRequest;
let mediaViewer;
let replacementPath;
let uploading = false;

function escape(value) {
  return String(value ?? '').replace(/[&<>"']/g, (character) => escapes[character]);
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

function address(path = '', view = currentView) {
  const parameters = new URLSearchParams({id: shareId});
  if (path) parameters.set('path', path);
  if (view) parameters.set('view', view);
  return `/share?${parameters}`;
}

function setShareId(id) {
  if (id !== shareId) {
    selectedPaths.clear();
    clearImagePreviewCache();
    clearJPGDownloads();
    shareExpiresAt = Infinity;
  }
  shareId = id;
}

function endpoint(path, file = false, replace = false) {
  const parameters = new URLSearchParams({path});
  if (replace) parameters.set('replace', '1');
  return `/api/public/shares/${encodeURIComponent(shareId)}${file ? '/file' : ''}?${parameters}`;
}

function mediaEndpoint(path, view) {
  return `${endpoint(path, true)}&view=${view}`;
}

function feedback(output, message) {
  if (!output) return;
  output.textContent = message;
  output.hidden = !message;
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
  const checkbox = selectable ? `<label class="share-select"><input type="checkbox" data-select-shared-path
    value="${escape(item.path).replaceAll('\r', '&#13;')}" aria-label="Select ${escape(item.name)}"${selectedPaths.has(item.path) ? ' checked' : ''}></label>` : '';
  const name = folder
    ? `<a class="item break" data-share-folder-link href="${escape(address(item.path))}">${escape(item.name)}</a><span class="path-label">Folder</span>`
    : `<strong class="break">${escape(item.name)}</strong>`;
  return `<tr role="row"${folder ? ' class="guest-folder-row"' : ''}>
    <td role="cell" class="guest-file-name"><div class="file-select-name">${checkbox}<div>${name}</div></div></td>
    <td role="cell" class="guest-file-size secondary-cell nowrap">${folder ? '—' : size(item.size)}</td>
    <td role="cell" class="actions">${folder ? '' : `<div class="row">
      ${photoDownloadButton(item, endpoint(item.path, true), {appearance: 'secondary small', label: 'Download'})}
      ${canReplace ? `<button type="button" class="button plain small" data-replace-path="${escape(item.path)}" aria-label="Replace ${escape(item.name)}">Replace</button>` : ''}
    </div>`}</td>
  </tr>`;
}

function selectionBar() {
  return `<form id="share-archive-form" class="row spread share-selection-bar" method="post"
      action="/api/public/shares/${encodeURIComponent(shareId)}/archive" hidden>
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
  currentView = view;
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

function mediaGallery(files) {
  const folders = files.filter((item) => item.kind === 'folder');
  const media = files.filter((item) => item.media);
  const tiles = media.map((item) => {
    const label = mediaLabels[item.media] || 'Media';
    const thumbnail = item.media === 'image' || item.media === 'video'
      ? `<img data-share-thumbnail src="${escape(mediaEndpoint(item.path, 'thumbnail'))}" alt="" loading="lazy" decoding="async">` : '';
    return `<button type="button" class="surface share-media-tile" data-preview-path="${escape(item.path).replaceAll('\r', '&#13;')}">
      <span class="share-media-art" aria-hidden="true">${label}${thumbnail}${item.media === 'video' ? '<span class="share-play">▶</span>' : ''}</span>
      <span class="share-media-name break">${escape(item.name)}</span>
    </button>`;
  });
  return `
    ${folders.length ? `<nav class="row share-media-folders" aria-label="Shared folders">${folders.map((item) =>
      `<a class="button secondary small break" data-share-folder-link href="${escape(address(item.path))}">${escape(item.name)}</a>`).join('')}</nav>` : ''}
    ${tiles.length ? `<div class="share-media-grid">${tiles.join('')}</div>` :
      '<div class="surface empty"><h2>No media in this folder</h2></div>'}`;
}

function sharedImageSources(item, full = false) {
  if (item.media !== 'image') return;
  const preview = `${mediaEndpoint(item.path, 'preview')}&v=${encodeURIComponent(item.version || `${item.modified}-${item.size}`)}`;
  return {
    original: isHEIF(item) ? `${preview}&size=full&original=1` : undefined,
    fallback: full ? `${preview}&size=full` : preview,
    converted: item.convertedPreview,
    expiresAt: Math.min(shareExpiresAt, Date.now() + guestPreviewCacheAge),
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
  const items = [...currentFiles.values()].filter((item) => item.media);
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

function renderMedia(direction = 1) {
  const viewer = mediaViewer;
  const item = viewer.items[viewer.index];
  const focused = document.activeElement;
  stopFullImagePreview(viewer);
  viewer.previewRequest?.abort();
  viewer.previewRequest = new AbortController();
  const {signal} = viewer.previewRequest;

  mediaDialog.querySelector('h2').textContent = item.name;
  mediaDialog.querySelector('[data-photo-download]').innerHTML = photoDownloadButton(item, endpoint(item.path, true), {appearance: 'secondary'});
  mediaDialog.querySelector('[data-media-details]').textContent = `${size(item.size)} · Modified ${date(item.modified)}`;
  mediaDialog.querySelector('[data-image-error]').hidden = true;
  mediaNavigation.hidden = viewer.items.length < 2;
  previousMedia.disabled = viewer.index === 0;
  nextMedia.disabled = viewer.index === viewer.items.length - 1;
  mediaNavigation.querySelector('.image-announcement').textContent = `${item.name}, ${viewer.index + 1} of ${viewer.items.length}`;
  const heic = item.media === 'image' && isHEIF(item);
  fullSizeButton.hidden = !heic;
  if (focused === previousMedia && previousMedia.disabled) nextMedia.focus({preventScroll: true});
  if (focused === nextMedia && nextMedia.disabled) previousMedia.focus({preventScroll: true});
  if ((focused === fullSizeButton && !heic) || mediaPreview.contains(focused) || !focused.isConnected) {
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
  if (item.media === 'video') player.playsInline = true;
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
  const expires = Date.parse(share.expiresAt);
  shareExpiresAt = expires > 0 ? expires : Infinity;
  const writable = share.mode === 'write';
  const collection = share.kind === 'collection';
  const selectable = collection || share.kind === 'folder';
  const canUpload = writable && (share.kind === 'folder' || (collection && !share.path));
  const files = share.items || [];
  currentPath = share.path;
  currentView ||= share.mediaOnly ? 'media' : 'files';
  currentFiles = new Map(files.map((item) => [item.path, item]));
  content.innerHTML = `<header class="page-header">
      <div><h1 class="break" tabindex="-1">${escape(share.name)}</h1><p class="subtle">Access ends ${escape(date(share.expiresAt))}.</p></div>
      <span class="pill">${writable ? (selectable ? 'Uploads allowed' : 'Replacement allowed') : 'Read-only'}</span>
    </header>
    <nav class="share-tabs" aria-label="Share views">
      <a data-share-view="media" href="${escape(address(share.path, 'media'))}">Media</a>
      <a data-share-view="files" href="${escape(address(share.path, 'files'))}">Files</a>
    </nav>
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
          <th scope="col" role="columnheader" class="secondary-cell">Size</th><th scope="col" role="columnheader" class="actions">Actions</th></tr></thead>
        <tbody role="rowgroup">${files.map((item) => fileRow(item, writable && !selectable, selectable)).join('')}</tbody>
      </table></div>` : '<div class="surface empty"><h2>This folder is empty</h2></div>'}
    </div>
    ${selectable ? selectionBar() : ''}
    </section>
    ${selectable ? `<aside class="share-app-promo">
      <span>Back up your photos and videos to your own SFTP server.</span>
      <a href="https://apps.apple.com/app/id6845248187">Get MyBackup on the App Store</a>
    </aside>` : ''}`;
  showShareView(currentView);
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
    if (!signal.aborted && location.href === source) unavailable('Share unavailable', error.message);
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
    const result = await request('/api/public/shares/claim', {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify({token}),
    });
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
  if (form.id === 'share-archive-form') {
    if (!selectedPaths.size) {
      event.preventDefault();
      return;
    }
    form.elements.paths.value = JSON.stringify([...selectedPaths]);
  } else if (form.id === 'share-upload-files' || form.id === 'share-upload-folder') {
    event.preventDefault();
    uploadFiles(form);
  }
});

content.addEventListener('change', (event) => {
  const input = event.target;
  if (input.id === 'select-shared-folder') {
    setVisibleSelection(input.checked);
  } else if (input.matches('[data-select-shared-path]')) {
    if (input.checked) selectedPaths.add(input.value);
    else selectedPaths.delete(input.value);
    updateShareSelection();
  }
});

content.addEventListener('click', (event) => {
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
  const preview = event.target.closest('[data-preview-path]');
  if (preview) {
    openMedia(preview.dataset.previewPath);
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

content.addEventListener('error', (event) => {
  if (event.target.matches('[data-share-thumbnail]')) event.target.hidden = true;
}, true);

bindImageSwipe(mediaDialog, moveMedia);
mediaDialog.querySelector('.dialog-close').addEventListener('click', () => mediaDialog.close());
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
