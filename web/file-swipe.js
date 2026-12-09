// Copyright © 2026 Jaime C. Acosta

'use strict';

function mountRowSwipe(container, signal, enabled, confirmRemoval) {
  let gesture;
  let revealed;
  let suppressClick;
  const rowSelector = '[data-swipe-item]';
  const revealSelector = '.row-swipe-reveal';
  const revealWidth = 88;

  function reset(row) {
    row.style.removeProperty('--row-swipe-offset');
    delete row.dataset.swipe;
    row.classList.remove('swiping');
    row.querySelector(revealSelector).hidden = true;
  }

  function dismissReveal() {
    if (!revealed) return;
    reset(revealed);
    revealed = undefined;
  }

  document.addEventListener('pointerdown', (event) => {
    suppressClick = undefined;
    if (!event.target.closest(revealSelector)) dismissReveal();
  }, {capture: true, signal});

  container.addEventListener('pointerdown', (event) => {
    if (!enabled() || !event.isPrimary || event.pointerType !== 'touch' || event.target.closest('.row-swipe-reveal, .share-select')) return;
    const row = event.target.closest(rowSelector);
    if (row) gesture = {id: event.pointerId, row, startX: event.clientX, startY: event.clientY, offset: 0, active: false};
  }, {signal});

  container.addEventListener('pointermove', (event) => {
    if (!gesture || gesture.id !== event.pointerId) return;
    const x = event.clientX - gesture.startX;
    const y = event.clientY - gesture.startY;
    if (!gesture.active) {
      if (Math.max(Math.abs(x), Math.abs(y)) < 10) return;
      if (Math.abs(x) < Math.abs(y) * 1.3) {
        gesture = undefined;
        return;
      }
      gesture.active = true;
      gesture.row.setPointerCapture(event.pointerId);
      gesture.row.classList.add('swiping');
    }
    const {row} = gesture;
    gesture.offset = x;
    row.dataset.swipe = x < 0 ? 'reveal' : 'remove';
    row.querySelector(revealSelector).hidden = x >= 0;
    row.style.setProperty('--row-swipe-offset', `${Math.max(-revealWidth, Math.min(revealWidth, x))}px`);
  }, {signal});

  function finish(event) {
    if (!gesture || gesture.id !== event.pointerId) return;
    if (event.type === 'lostpointercapture' && event.target !== gesture.row) return;
    const {row, active, offset} = gesture;
    gesture = undefined;
    if (!active) return;
    suppressClick = row;
    if (event.type === 'pointerup' && enabled() && row.isConnected) {
      if (offset < -52) {
        row.classList.remove('swiping');
        row.style.setProperty('--row-swipe-offset', `-${revealWidth}px`);
        revealed = row;
        return;
      }
      if (offset > 64) confirmRemoval(row);
    }
    reset(row);
  }

  container.addEventListener('pointerup', finish, {signal});
  container.addEventListener('pointercancel', finish, {signal});
  container.addEventListener('lostpointercapture', finish, {signal});
  container.addEventListener('click', (event) => {
    if (event.detail > 0 && event.target.closest(rowSelector) === suppressClick) {
      event.preventDefault();
      event.stopImmediatePropagation();
      suppressClick = undefined;
      return;
    }
    if (event.target.closest(revealSelector)) dismissReveal();
  }, {capture: true, signal});
}
