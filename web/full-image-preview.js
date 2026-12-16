// Copyright © 2026 Jaime C. Acosta

'use strict';

function fullImagePreview(name) {
  return `<div class="full-image-preview">
    ${imagePreviewLoading('Loading full-size image…')}
    <div class="full-image-viewport" tabindex="0" aria-label="Full-size photo, scroll to pan" hidden>
      <div class="full-image-canvas"><img alt="${escape(name)}" data-preview></div>
    </div>
    <div class="full-image-tools row" aria-label="Zoom controls" hidden>
      <button type="button" class="button secondary small icon-only" data-action="zoom-full-image" data-value="out" aria-label="Zoom out">−</button>
      <span data-full-image-scale role="status"></span>
      <button type="button" class="button secondary small icon-only" data-action="zoom-full-image" data-value="in" aria-label="Zoom in">+</button>
      <button type="button" class="button secondary small" data-action="zoom-full-image" data-value="fit">Fit</button>
      <button type="button" class="button secondary small" data-action="zoom-full-image" data-value="actual">100%</button>
    </div>
  </div>`;
}

function stopFullImagePreview(viewer) {
  viewer.fullPreviewRequest?.abort();
  viewer.fullPreviewRequest = undefined;
}

function handleFullImageEscape(event, viewer, dialog) {
  if (event.key !== 'Escape' || (!viewer.fullPreviewRequest && !event.repeat)) return false;
  event.preventDefault();
  if (!event.repeat) {
    const fullSizeHadFocus = event.target.closest('.full-image-preview');
    stopFullImagePreview(viewer);
    if (fullSizeHadFocus) dialog.querySelector('[data-action="toggle-full-size"]').focus({preventScroll: true});
  }
  return true;
}

async function toggleFullImagePreview(viewer, dialog, name, sources, originalImage) {
  if (viewer.fullPreviewRequest) {
    stopFullImagePreview(viewer);
    return;
  }
  viewer.zoom = undefined;
  viewer.fullPreviewRequest = new AbortController();
  const {signal} = viewer.fullPreviewRequest;
  const toggle = dialog.querySelector('[data-action="toggle-full-size"]');
  const defaultLabel = toggle.textContent;
  const notice = dialog.querySelector('[data-image-error]');
  notice.hidden = true;
  toggle.textContent = 'Cancel';
  const preview = dialog.querySelector('.preview');
  preview.insertAdjacentHTML('beforeend', fullImagePreview(name));
  const full = preview.lastElementChild;
  const loading = full.querySelector('[data-preview-loading]');
  signal.addEventListener('abort', () => {
    full.remove();
    toggle.textContent = defaultLabel;
  }, {once: true});

  try {
    const image = full.querySelector('img');
    if (originalImage) {
      loading.querySelector('[role="status"]').textContent = 'Opening full-size image…';
      image.src = originalImage.src;
      await image.decode();
    } else {
      await loadPhotoPreview(image, loading, signal, sources, {
        preparing: 'Preparing full-size image…',
        downloading: 'Downloading full-size image…',
        opening: 'Opening full-size image…',
        retainDecoded: false,
      });
    }
    if (signal.aborted) return;
    loading.remove();
    const viewport = full.querySelector('.full-image-viewport');
    viewport.hidden = false;
    full.querySelector('.full-image-tools').hidden = false;
    toggle.textContent = toggle.dataset.previewLabel || 'Back to preview';
    zoomFullImage(viewer, dialog, 'fit');
    const resize = new ResizeObserver(() => zoomFullImage(viewer, dialog, 'current'));
    resize.observe(viewport, {box: 'border-box'});
    signal.addEventListener('abort', () => resize.disconnect(), {once: true});
  } catch {
    if (signal.aborted) return;
    stopFullImagePreview(viewer);
    notice.textContent = 'Full-size preview unavailable. You can download the original.';
    notice.hidden = false;
  }
}

function zoomFullImage(viewer, dialog, action) {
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
  const current = viewer.zoom ?? fit;
  const limit = 2;
  const requested = {fit, actual: 1, in: current * 1.5, out: current / 1.5, current}[action];
  const zoom = Math.max(fit, Math.min(limit, requested));
  viewer.zoom = zoom === fit ? undefined : zoom;
  image.style.width = `${image.naturalWidth * zoom}px`;
  image.style.height = `${image.naturalHeight * zoom}px`;
  viewport.scrollLeft = image.offsetLeft + centerX * image.offsetWidth - width / 2;
  viewport.scrollTop = image.offsetTop + centerY * image.offsetHeight - height / 2;

  const tools = dialog.querySelector('.full-image-tools');
  tools.querySelector('[data-full-image-scale]').textContent = `${Math.round(zoom * 100)}%`;
  tools.querySelector('[data-value="in"]').disabled = zoom >= limit;
  tools.querySelector('[data-value="out"]').disabled = zoom <= fit;
}
