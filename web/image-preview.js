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
const decodedPhotoPreviews = new Map();
const imagePreviewCacheBytes = 48 * 1024 * 1024;
const imagePreviewPrefetchBytes = 12 * 1024 * 1024;
const imagePreviewCacheEntries = 10;
const imagePreviewCacheAge = 60_000;
const decodedPhotoCacheBytes = 96 * 1024 * 1024;
const decodedPhotoCacheEntries = 3;
let imagePreviewBytes = 0;
let decodedPhotoBytes = 0;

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

async function loadPhotoPreview(image, loading, signal, sources, {preparing, downloading, opening, retainDecoded = true}) {
  const status = loading.querySelector('[role="status"]');
  const progress = loading.querySelector('progress');
  const percent = loading.querySelector('[data-preview-percent]');
  async function open(src) {
    progress.removeAttribute('value');
    percent.hidden = true;
    const blob = await readImagePreview(src, signal, sources.expiresAt, (event) => {
      if (downloading && event.loaded > 0 && status.textContent !== downloading) {
        status.textContent = downloading;
      }
      if (!event.lengthComputable || event.total <= 0) return;
      progress.max = event.total;
      progress.value = event.loaded;
      percent.textContent = `${Math.min(100, Math.floor(event.loaded * 100 / event.total))}%`;
      percent.hidden = false;
    });
    signal.throwIfAborted();
    status.textContent = opening;
    try {
      await showPreviewBlob(image, blob, signal, retainDecoded ? src : undefined);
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
  if (sources.original) status.textContent = preparing;
  await open(sources.fallback);
  return false;
}

function removeImagePreview(src) {
  const entry = imagePreviewCache.get(src);
  if (!entry) return;
  imagePreviewBytes -= entry.blob.size;
  imagePreviewCache.delete(src);
  removeDecodedPhotoPreview(src);
}

function clearImagePreviewCache() {
  for (const src of decodedPhotoPreviews.keys()) removeDecodedPhotoPreview(src);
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

function removeDecodedPhotoPreview(src) {
  const entry = decodedPhotoPreviews.get(src);
  if (!entry) return;
  decodedPhotoPreviews.delete(src);
  decodedPhotoBytes -= entry.bytes;
  if (!entry.inUse) URL.revokeObjectURL(entry.url);
}

function holdDecodedPhotoPreview(entry, signal) {
  entry.inUse = true;
  signal.addEventListener('abort', () => {
    entry.inUse = false;
    if (decodedPhotoPreviews.get(entry.src) !== entry) URL.revokeObjectURL(entry.url);
  }, {once: true});
}

function rememberDecodedPhotoPreview(src, blob, image, url, signal) {
  const bytes = image.naturalWidth * image.naturalHeight * 4;
  if (!bytes || bytes > decodedPhotoCacheBytes || decodedPhotoPreviews.has(src) ||
      cachedImagePreview(src)?.blob !== blob) return false;
  const visible = image.isConnected;
  while (decodedPhotoPreviews.size >= decodedPhotoCacheEntries || decodedPhotoBytes + bytes > decodedPhotoCacheBytes) {
    if (!visible) return false;
    const oldest = [...decodedPhotoPreviews.values()].find((entry) => !entry.inUse);
    if (!oldest) return false;
    removeDecodedPhotoPreview(oldest.src);
  }
  const entry = {src, image, url, bytes, inUse: false};
  decodedPhotoPreviews.set(src, entry);
  decodedPhotoBytes += bytes;
  if (visible) holdDecodedPhotoPreview(entry, signal);
  return true;
}

function showCachedPhotoPreview(placeholder, {original, fallback, expiresAt}, signal) {
  for (const src of [original, fallback]) {
    const cached = cachedImagePreview(src, expiresAt);
    if (!cached) continue;
    const entry = decodedPhotoPreviews.get(src);
    if (!entry || entry.inUse) continue;
    decodedPhotoPreviews.delete(src);
    decodedPhotoPreviews.set(src, entry);
    imagePreviewCache.delete(src);
    imagePreviewCache.set(src, cached);
    const {image} = entry;
    image.alt = placeholder.alt;
    image.dataset.preview = '';
    image.toggleAttribute('data-native-preview', src === original);
    image.hidden = false;
    holdDecodedPhotoPreview(entry, signal);
    placeholder.replaceWith(image);
    return true;
  }
  return false;
}

function readImagePreview(src, signal, expiresAt = Infinity, progress) {
  signal.throwIfAborted();
  const cached = cachedImagePreview(src, expiresAt);
  if (cached) {
    imagePreviewCache.delete(src);
    imagePreviewCache.set(src, cached);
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
          await warmPhotoPreview(sources.original, signal, sources.expiresAt);
          continue;
        } catch {
          signal.throwIfAborted();
        }
      }
      await warmPhotoPreview(sources.fallback, signal, sources.expiresAt);
    } catch {
      if (signal.aborted) return;
    }
  }
}

async function warmPhotoPreview(src, signal, expiresAt) {
  const blob = await readImagePreview(src, signal, expiresAt);
  if (decodedPhotoPreviews.has(src) || decodedPhotoPreviews.size >= decodedPhotoCacheEntries) return;
  try {
    await showPreviewBlob(new Image(), blob, signal, src);
  } catch (error) {
    if (!signal.aborted && imagePreviewCache.get(src)?.blob === blob) removeImagePreview(src);
    throw error;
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

async function showPreviewBlob(image, blob, signal, src) {
  signal.throwIfAborted();
  const url = URL.createObjectURL(blob);
  const release = () => URL.revokeObjectURL(url);
  signal.addEventListener('abort', release, {once: true});
  image.src = url;
  try {
    await image.decode();
    signal.throwIfAborted();
  } catch (error) {
    signal.removeEventListener('abort', release);
    release();
    throw error;
  }
  if (src && rememberDecodedPhotoPreview(src, blob, image, url, signal)) {
    signal.removeEventListener('abort', release);
  } else if (!image.isConnected) {
    signal.removeEventListener('abort', release);
    release();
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
