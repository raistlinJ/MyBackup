// Copyright © 2026 Jaime C. Acosta

'use strict';

function isHEIF(item) {
  return /\.hei[cf]$/i.test(item.path || item.name);
}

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

function imagePreviewLoading(message) {
  return `<div class="preview-loading" data-preview-loading>
    <div class="row spread"><span role="status">${escape(message)}</span><span data-preview-percent aria-hidden="true" hidden></span></div>
    <progress aria-label="Image preview progress"></progress>
  </div>`;
}

function loadPreviewThumbnail(image, src, signal) {
  signal.addEventListener('abort', () => image.removeAttribute('src'), {once: true});
  image.addEventListener('load', () => { image.hidden = false; }, {once: true, signal});
  image.addEventListener('error', () => image.remove(), {once: true, signal});
  image.src = src;
}

async function loadHEICImage(image, loading, signal, sources, messages) {
  const status = loading.querySelector('[role="status"]');
  async function open(src) {
    const blob = await downloadImagePreview(src, loading, signal, messages.downloading);
    signal.throwIfAborted();
    status.textContent = messages.opening;
    await showPreviewBlob(image, blob, signal);
  }

  if (await supportsNativeHEIC()) {
    try {
      await open(sources.original);
      return true;
    } catch {
      signal.throwIfAborted();
      // Support for the format does not guarantee every file can be decoded.
    }
  }
  signal.throwIfAborted();
  status.textContent = messages.preparing;
  await open(sources.fallback);
  return false;
}

function downloadImagePreview(src, loading, signal, downloadMessage) {
  const status = loading.querySelector('[role="status"]');
  const progress = loading.querySelector('progress');
  const percent = loading.querySelector('[data-preview-percent]');
  progress.removeAttribute('value');
  percent.hidden = true;
  return new Promise((resolve, reject) => {
    signal.throwIfAborted();
    const request = new XMLHttpRequest();
    const abort = () => {
      request.abort();
      reject(signal.reason);
    };
    signal.addEventListener('abort', abort, {once: true});
    request.addEventListener('progress', (event) => {
      if (downloadMessage && event.loaded > 0 && status.textContent !== downloadMessage) {
        status.textContent = downloadMessage;
      }
      if (!event.lengthComputable || event.total <= 0) return;
      progress.max = event.total;
      progress.value = event.loaded;
      percent.textContent = `${Math.min(100, Math.floor(event.loaded * 100 / event.total))}%`;
      percent.hidden = false;
    }, {signal});
    request.addEventListener('loadend', () => {
      signal.removeEventListener('abort', abort);
      if (signal.aborted) reject(signal.reason);
      else if (request.status >= 200 && request.status < 300 && request.response?.size) resolve(request.response);
      else reject(new Error('Image preview unavailable.'));
    }, {once: true});
    request.open('GET', src);
    request.responseType = 'blob';
    request.send();
  });
}

async function showPreviewBlob(image, blob, signal) {
  signal.throwIfAborted();
  const url = URL.createObjectURL(blob);
  const release = () => URL.revokeObjectURL(url);
  signal.addEventListener('abort', release, {once: true});
  image.src = url;
  try {
    await image.decode();
  } catch (error) {
    signal.removeEventListener('abort', release);
    release();
    throw error;
  }
}

function bindImageSwipe(viewer, move) {
  let start;
  viewer.addEventListener('pointerdown', (event) => {
    if (event.pointerType !== 'touch') return;
    start = event.isPrimary && event.target.closest('.image-preview')
      ? {id: event.pointerId, x: event.clientX, y: event.clientY} : undefined;
  });
  viewer.addEventListener('pointercancel', () => { start = undefined; });
  viewer.addEventListener('pointerup', (event) => {
    if (start?.id !== event.pointerId) return;
    const x = event.clientX - start.x;
    const y = event.clientY - start.y;
    start = undefined;
    if (Math.abs(x) >= 48 && Math.abs(x) > Math.abs(y) * 1.5) move(x < 0 ? 1 : -1);
  });
}
