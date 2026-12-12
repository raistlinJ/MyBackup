// Copyright © 2026 Jaime C. Acosta

'use strict';

// A generated 16×16 gray HEIC tests native decoding without fetching a photo.
const heicDecodeProbe = 'data:image/heic;base64,' +
  'AAAAJGZ0eXBoZWljAAAAAG1pZjFNaVBybWlhZk1pSEJoZWljAAABhm1ldGEAAAAAAAAAIWhkbHIA' +
  'AAAAAAAAAHBpY3QAAAAAAAAAAAAAAAAAAAAAJGRpbmYAAAAcZHJlZgAAAAAAAAABAAAADHVybCAA' +
  'AAABAAAADnBpdG0AAAAAAAEAAAAjaWluZgAAAAAAAQAAABVpbmZlAgAAAAABAABodmMxAAAAAOZp' +
  'cHJwAAAAxWlwY28AAAATY29scm5jbHgAAgACAAaAAAAADGNsbGkAywBAAAAAFGlzcGUAAAAAAAAA' +
  'EAAAABAAAAAJaXJvdAAAAAAQcGl4aQAAAAADCAgIAAAAcWh2Y0MBA3AAAACwAAAAAAAe8AD8/fj4' +
  'AAALA6AAAQAXQAEMAf//A3AAAAMAsAAAAwAAAwAecCShAAEAI0IBAQNwAAADALAAAAMAAAMAHqAU' +
  'IEHAkwziHuRZVNwICBgCogABAAlEAcBhcshEU2QAAAAZaXBtYQAAAAAAAAABAAEGgQIDBYaEAAAA' +
  'Hmlsb2MAAAAARAAAAQABAAAAAQAAAboAAAAmAAAAAW1kYXQAAAAAAAAANgAAACIoAa+idEfrWH/4' +
  'Y0TH9563HMr+gCI7tn6wP/D0y5cFQj+b';
let nativeHEICSupport;

function supportsNativeHEIC() {
  if (!nativeHEICSupport) {
    const image = new Image();
    image.src = heicDecodeProbe;
    nativeHEICSupport = image.decode().then(() => true, () => false);
  }
  return nativeHEICSupport;
}

function fullImagePreview(item) {
  return `<div class="full-image-preview">
    ${imagePreviewLoading('Loading full-size image…')}
    <div class="full-image-viewport" tabindex="0" aria-label="Full-size photo, scroll to pan" hidden>
      <div class="full-image-canvas"><img alt="${escape(item.name)}" data-preview></div>
    </div>
    <div class="full-image-tools row" aria-label="Zoom controls" hidden>
      <button type="button" class="button secondary small icon-only" data-action="zoom-full-image" data-value="out" aria-label="Zoom out">−</button>
      <span data-full-image-scale role="status"></span>
      <button type="button" class="button secondary small icon-only" data-action="zoom-full-image" data-value="in" aria-label="Zoom in">+</button>
      ${button('Fit', 'zoom-full-image', {value: 'fit', appearance: 'secondary small'})}
      ${button('100%', 'zoom-full-image', {value: 'actual', appearance: 'secondary small'})}
    </div>
  </div>`;
}

function stopFullImagePreview(viewer) {
  viewer.fullPreviewRequest?.abort();
  viewer.fullPreviewRequest = undefined;
}

async function toggleFullImagePreview() {
  const viewer = imageViewer;
  if (!viewer || viewer.loading) return;
  if (viewer.fullPreviewRequest) {
    stopFullImagePreview(viewer);
    return;
  }
  const item = viewer.mediaSource ? viewer.position.item : viewer.images[viewer.index];
  if (!isHEIF(item)) return;

  viewer.zoom = undefined;
  viewer.fullPreviewRequest = new AbortController();
  const {signal} = viewer.fullPreviewRequest;
  const toggle = dialog.querySelector('[data-action="toggle-full-size"]');
  const notice = dialog.querySelector('[data-image-error]');
  notice.hidden = true;
  toggle.textContent = 'Cancel';
  const preview = dialog.querySelector('.preview');
  preview.insertAdjacentHTML('beforeend', fullImagePreview(item));
  const full = preview.lastElementChild;
  const loading = full.querySelector('[data-preview-loading]');
  signal.addEventListener('abort', () => {
    full.remove();
    toggle.textContent = 'View full size';
  }, {once: true});

  try {
    await loadFullImagePreview(item, full.querySelector('img'), loading, signal);
    if (signal.aborted) return;
    loading.remove();
    showFullImagePreview(signal);
    toggle.textContent = 'Back to preview';
  } catch {
    if (signal.aborted) return;
    stopFullImagePreview(viewer);
    notice.textContent = 'Full-size preview unavailable. You can download the original.';
    notice.hidden = false;
  }
}

async function loadFullImagePreview(item, image, loading, signal) {
  const params = {v: previewVersion(item), size: 'full'};
  const status = loading.querySelector('[role="status"]');

  async function openFullSize(sourceParams) {
    const source = endpoint('preview', item.path, sourceParams);
    const blob = await downloadImagePreview(source, loading, signal, 'Downloading full-size image…');
    signal.throwIfAborted();
    status.textContent = 'Opening full-size image…';
    await showPreviewBlob(image, blob, signal);
  }

  if (await supportsNativeHEIC()) {
    try {
      await openFullSize({...params, original: '1'});
      return;
    } catch {
      signal.throwIfAborted();
      // An individual file can fail to decode even in a browser that supports HEIC.
    }
  }
  signal.throwIfAborted();
  status.textContent = 'Preparing full-size image…';
  await openFullSize(params);
}

function showFullImagePreview(signal) {
  dialog.querySelector('.full-image-viewport').hidden = false;
  dialog.querySelector('.full-image-tools').hidden = false;
  zoomFullImage('fit');
  window.addEventListener('resize', () => zoomFullImage('current'), {signal});
}

function zoomFullImage(action) {
  const viewport = dialog.querySelector('.full-image-viewport:not([hidden])');
  if (!viewport) return;
  const image = viewport.querySelector('img');
  const viewportBox = viewport.getBoundingClientRect();
  const imageBox = image.getBoundingClientRect();
  const width = viewport.clientWidth;
  const height = viewport.clientHeight;
  const centerX = (viewportBox.left + width / 2 - imageBox.left) / imageBox.width;
  const centerY = (viewportBox.top + height / 2 - imageBox.top) / imageBox.height;
  const fit = Math.min(1, width / image.naturalWidth, height / image.naturalHeight);
  const current = imageViewer.zoom ?? fit;
  const limit = 2;
  const requested = {fit, actual: 1, in: current * 1.5, out: current / 1.5, current}[action];
  const zoom = Math.max(fit, Math.min(limit, requested));
  imageViewer.zoom = zoom === fit ? undefined : zoom;
  image.style.width = `${image.naturalWidth * zoom}px`;
  image.style.height = `${image.naturalHeight * zoom}px`;
  viewport.scrollLeft = image.offsetLeft + centerX * image.offsetWidth - width / 2;
  viewport.scrollTop = image.offsetTop + centerY * image.offsetHeight - height / 2;

  const tools = dialog.querySelector('.full-image-tools');
  tools.querySelector('[data-full-image-scale]').textContent = `${Math.round(zoom * 100)}%`;
  tools.querySelector('[data-value="in"]').disabled = zoom >= limit;
  tools.querySelector('[data-value="out"]').disabled = zoom <= fit;
}
