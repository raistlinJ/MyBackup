// Copyright © 2026 Jaime C. Acosta

'use strict';

function mountMediaDragSelection(container, signal) {
  const gallery = container.querySelector('.media-months');
  const marquee = document.createElement('div');
  marquee.className = 'media-selection-marquee';
  marquee.setAttribute('aria-hidden', 'true');
  const observer = new MutationObserver(scheduleFrame);
  let drag;
  let frame;
  let suppressClick = false;

  function intersects(first, second) {
    return first.left < second.right && first.right > second.left &&
      first.top < second.bottom && first.bottom > second.top;
  }

  function updateSelection() {
    if (drag.epoch !== shareSelectionEpoch) {
      finish(false);
      return;
    }
    const {x, y, startX, startY, tiles, added} = drag;
    const {scrollX, scrollY, innerWidth, innerHeight} = window;
    const box = {
      left: Math.min(startX, x + scrollX),
      right: Math.max(startX, x + scrollX),
      top: Math.min(startY, y + scrollY),
      bottom: Math.max(startY, y + scrollY),
    };
    const viewport = {left: 0, right: innerWidth, top: 0, bottom: innerHeight};
    // Measure the rendered grids near the viewport. Remember their paths and
    // positions in case an older grid is unloaded while the pointer scrolls.
    for (const grid of gallery.querySelectorAll('.gallery-grid:not([aria-hidden])')) {
      if (!intersects(grid.getBoundingClientRect(), viewport)) continue;
      for (const input of grid.querySelectorAll('[data-share-select]')) {
        const {left, right, top, bottom} = input.closest('.media-tile').getBoundingClientRect();
        tiles.set(input.value, {input, left: left + scrollX, right: right + scrollX, top: top + scrollY, bottom: bottom + scrollY});
      }
    }
    const addedPaths = [];
    const removedPaths = [];
    for (const [path, tile] of tiles) {
      if (intersects(box, tile)) {
        if (shareSelection.has(path)) continue;
        shareSelection.add(path);
        added.add(path);
        tile.input.checked = true;
        addedPaths.push(path);
      } else if (added.delete(path)) {
        shareSelection.delete(path);
        tile.input.checked = false;
        removedPaths.push(path);
      }
    }
    Object.assign(marquee.style, {
      left: `${box.left - scrollX}px`, top: `${box.top - scrollY}px`,
      width: `${box.right - box.left}px`, height: `${box.bottom - box.top}px`,
    });
    if (addedPaths.length || removedPaths.length) updateShareSelectionBar({added: addedPaths, removed: removedPaths});
  }

  function scheduleFrame() {
    if (!drag?.tiles || frame !== undefined) return;
    frame = requestAnimationFrame(() => {
      frame = undefined;
      const edge = Math.min(60, window.innerHeight / 4);
      const y = Math.max(0, Math.min(drag.y, window.innerHeight));
      const step = (Math.max(0, y - window.innerHeight + edge) - Math.max(0, edge - y)) / 2;
      const before = window.scrollY;
      if (step) window.scrollBy({top: step, behavior: 'instant'});
      updateSelection();
      if (window.scrollY !== before) scheduleFrame();
    });
  }

  function finish(cancelled) {
    if (!drag) return;
    const {id, tiles, added, epoch} = drag;
    drag = undefined;
    if (!tiles) return;
    cancelAnimationFrame(frame);
    frame = undefined;
    observer.disconnect();
    marquee.remove();
    gallery.classList.remove('media-dragging');
    if (gallery.hasPointerCapture(id)) gallery.releasePointerCapture(id);
    if (cancelled && epoch === shareSelectionEpoch) {
      for (const path of added) {
        shareSelection.delete(path);
        tiles.get(path).input.checked = false;
      }
      updateShareSelectionBar({removed: [...added]});
    }
  }

  window.addEventListener('pointerdown', (event) => {
    if (drag) return;
    suppressClick = false;
    if (!event.isPrimary || event.button !== 0) return;
    if (mobileLayout.matches ? !workspace.classList.contains('mobile-selecting') : event.pointerType !== 'mouse') return;
    const target = event.target;
    if (event.ctrlKey || !gallery.contains(target) || !target.closest('.media-month-chunks') ||
        target.closest('input, label, a, button:not(.media-card)')) return;
    const {pointerId: id, clientX: x, clientY: y} = event;
    drag = {id, x, y, startX: x + window.scrollX, startY: y + window.scrollY,
      epoch: shareSelectionEpoch, directTouch: event.pointerType !== 'mouse'};
  }, {signal});

  window.addEventListener('pointermove', (event) => {
    if (event.pointerId !== drag?.id) return;
    drag.x = event.clientX;
    drag.y = event.clientY;
    if (!drag.tiles) {
      const dx = drag.x + window.scrollX - drag.startX;
      const dy = drag.y + window.scrollY - drag.startY;
      if (Math.hypot(dx, dy) < (drag.directTouch ? 10 : 5)) return;
      if (drag.directTouch && Math.abs(dx) < Math.abs(dy) * 1.3) {
        finish(false);
        return;
      }
      drag.tiles = new Map();
      drag.added = new Set();
      suppressClick = true;
      gallery.setPointerCapture(drag.id);
      gallery.classList.add('media-dragging');
      document.body.append(marquee);
      observer.observe(gallery, {childList: true, subtree: true});
    }
    scheduleFrame();
  }, {signal});

  window.addEventListener('pointerup', (event) => {
    if (event.pointerId !== drag?.id) return;
    if (drag.tiles) {
      drag.x = event.clientX;
      drag.y = event.clientY;
      updateSelection();
    }
    finish(false);
  }, {signal});
  window.addEventListener('click', (event) => {
    if (!suppressClick || !event.detail || !gallery.contains(event.target)) return;
    suppressClick = false;
    event.preventDefault();
    event.stopImmediatePropagation();
  }, {signal, capture: true});
  gallery.addEventListener('dragstart', (event) => {
    if (event.target.closest('.media-tile')) event.preventDefault();
  }, {signal});
  window.addEventListener('scroll', scheduleFrame, {signal, passive: true});
  window.addEventListener('pointercancel', (event) => {
    if (event.pointerId === drag?.id) finish(true);
  }, {signal});
  gallery.addEventListener('lostpointercapture', (event) => {
    if (event.target === gallery && event.pointerId === drag?.id) finish(true);
  }, {signal});
  window.addEventListener('blur', () => finish(true), {signal});
  window.addEventListener('resize', () => finish(true), {signal});
  window.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && drag?.tiles) finish(true);
  }, {signal});
  signal.addEventListener('abort', () => finish(true), {once: true});
}
