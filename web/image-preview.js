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
const imagePreviewCache = new Map();
const imagePreviewTransfers = new Map();
const imagePreviewCacheBytes = 48 * 1024 * 1024;
const imagePreviewPrefetchBytes = 12 * 1024 * 1024;
const imagePreviewCacheEntries = 10;
const imagePreviewCacheAge = 60_000;
let imagePreviewBytes = 0;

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

async function loadPhotoPreview(image, loading, signal, sources, messages) {
  const status = loading.querySelector('[role="status"]');
  const progress = loading.querySelector('progress');
  const percent = loading.querySelector('[data-preview-percent]');
  async function open(src) {
    progress.removeAttribute('value');
    percent.hidden = true;
    const blob = await readImagePreview(src, signal, sources.expiresAt, (event) => {
      if (messages.downloading && event.loaded > 0 && status.textContent !== messages.downloading) {
        status.textContent = messages.downloading;
      }
      if (!event.lengthComputable || event.total <= 0) return;
      progress.max = event.total;
      progress.value = event.loaded;
      percent.textContent = `${Math.min(100, Math.floor(event.loaded * 100 / event.total))}%`;
      percent.hidden = false;
    });
    signal.throwIfAborted();
    status.textContent = messages.opening;
    try {
      await showPreviewBlob(image, blob, signal);
    } catch (error) {
      if (!signal.aborted && imagePreviewCache.get(src)?.blob === blob) removeImagePreview(src);
      throw error;
    }
  }

  if (sources.original && await supportsNativeHEIC()) {
    try {
      await open(sources.original);
      return true;
    } catch {
      signal.throwIfAborted();
      // Support for the format does not guarantee every file can be decoded.
    }
  }
  signal.throwIfAborted();
  if (sources.original) status.textContent = messages.preparing;
  await open(sources.fallback);
  return false;
}

function removeImagePreview(src) {
  const entry = imagePreviewCache.get(src);
  if (!entry) return;
  imagePreviewBytes -= entry.blob.size;
  imagePreviewCache.delete(src);
}

function clearImagePreviewCache() {
  imagePreviewCache.clear();
  imagePreviewBytes = 0;
  for (const transfer of imagePreviewTransfers.values()) transfer.controller.abort();
  imagePreviewTransfers.clear();
}

function rememberImagePreview(src, blob, expiresAt) {
  if (blob.size > imagePreviewCacheBytes || expiresAt <= Date.now()) return;
  removeImagePreview(src);
  while (imagePreviewCache.size >= imagePreviewCacheEntries || imagePreviewBytes + blob.size > imagePreviewCacheBytes) {
    removeImagePreview(imagePreviewCache.keys().next().value);
  }
  imagePreviewCache.set(src, {blob, expiresAt});
  imagePreviewBytes += blob.size;
}

function cachedImagePreview(src, expiresAt = Infinity) {
  const entry = imagePreviewCache.get(src);
  if (entry && Math.min(entry.expiresAt, expiresAt) > Date.now()) return entry;
  if (entry) removeImagePreview(src);
}

function hasCachedPhotoPreview({original, fallback, expiresAt}) {
  return !!(cachedImagePreview(original, expiresAt) || cachedImagePreview(fallback, expiresAt));
}

function readImagePreview(src, signal, expiresAt = Infinity, progress) {
  signal.throwIfAborted();
  const cached = cachedImagePreview(src, expiresAt);
  if (cached) {
    rememberImagePreview(src, cached.blob, cached.expiresAt);
    return Promise.resolve(cached.blob);
  }

  let transfer = imagePreviewTransfers.get(src);
  if (!transfer || transfer.controller.signal.aborted) {
    const controller = new AbortController();
    const readers = new Set();
    const result = downloadImagePreview(src, controller.signal, (event) => {
      for (const reader of readers) reader.progress?.(event);
    }).then((blob) => {
      controller.signal.throwIfAborted();
      rememberImagePreview(src, blob, Math.min(expiresAt, Date.now() + imagePreviewCacheAge));
      return blob;
    }).finally(() => {
      if (imagePreviewTransfers.get(src)?.controller === controller) imagePreviewTransfers.delete(src);
    });
    transfer = {controller, readers, result};
    imagePreviewTransfers.set(src, transfer);
  }

  const reader = {progress};
  transfer.readers.add(reader);
  return new Promise((resolve, reject) => {
    const release = () => {
      signal.removeEventListener('abort', abort);
      transfer.readers.delete(reader);
    };
    const abort = () => {
      release();
      reject(signal.reason);
      // Navigation can adopt a prefetch as the previous photo closes.
      setTimeout(() => {
        if (!transfer.readers.size && imagePreviewTransfers.get(src) === transfer) transfer.controller.abort();
      }, 0);
    };
    signal.addEventListener('abort', abort, {once: true});
    transfer.result.then((blob) => {
      release();
      resolve(blob);
    }, (error) => {
      release();
      reject(error);
    });
  });
}

async function prefetchPhotoPreviews(neighbor, sourcesFor, signal) {
  if (navigator.connection?.saveData) return;
  for (const direction of [1, -1]) {
    try {
      signal.throwIfAborted();
      const item = await neighbor(direction);
      if (!item || !item.size || item.size > imagePreviewPrefetchBytes) continue;
      const sources = sourcesFor(item);
      if (!sources || sources.expiresAt <= Date.now()) continue;
      if (sources.original && await supportsNativeHEIC()) {
        try {
          await readImagePreview(sources.original, signal, sources.expiresAt);
          continue;
        } catch {
          signal.throwIfAborted();
        }
      }
      await readImagePreview(sources.fallback, signal, sources.expiresAt);
    } catch {
      if (signal.aborted) return;
    }
  }
}

function downloadImagePreview(src, signal, onProgress) {
  return new Promise((resolve, reject) => {
    signal.throwIfAborted();
    const request = new XMLHttpRequest();
    const abort = () => {
      request.abort();
      reject(signal.reason);
    };
    signal.addEventListener('abort', abort, {once: true});
    request.addEventListener('progress', onProgress, {signal});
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
