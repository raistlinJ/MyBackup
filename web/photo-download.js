// Copyright © 2026 Jaime C. Acosta

'use strict';

const supportsDownloadPopover = typeof HTMLElement.prototype.showPopover === 'function';
let downloadOptionsID = 0;

function photoDownloadButton(item, url, {appearance, label = 'Download original', glyph = '', iconOnly = false} = {}) {
  const accessibleName = iconOnly || label === 'Download' ? ` aria-label="Download ${escape(item.name)}"` : '';
  const tooltip = iconOnly ? ` title="Download ${escape(item.name)}"` : '';
  const original = `<a class="button ${appearance}" href="${escape(url)}"${accessibleName}${tooltip}>${glyph}${iconOnly ? '' : label}</a>`;
  if (!isHEIF(item)) return original;

  const jpeg = new URL(url, location.href);
  jpeg.searchParams.set('format', 'jpg');
  const format = /\.heif$/i.test(item.name) ? 'HEIF' : 'HEIC';
  const options = `<a href="${escape(url)}" aria-label="Download ${format}">${format}</a>
    <a href="${escape(jpeg.pathname + jpeg.search)}" aria-label="Download JPG">JPG</a>`;
  const toggle = `class="button ${appearance} download-format-toggle" aria-label="Download formats for ${escape(item.name)}"`;
  const chevron = '<span class="download-format-chevron" aria-hidden="true"></span>';
  if (!supportsDownloadPopover) {
    return `<div class="download-split">${original}<details><summary ${toggle}>${chevron}</summary>
      <div class="download-options">${options}</div></details></div>`;
  }
  const id = `photo-download-options-${++downloadOptionsID}`;
  return `<div class="download-split">${original}
    <button type="button" ${toggle} popovertarget="${id}">${chevron}</button>
    <div id="${id}" class="download-options" popover>${options}</div>
  </div>`;
}

function openDownloadOptions(container) {
  return container.querySelector(supportsDownloadPopover ? '.download-options:popover-open' : '.download-split details[open] .download-options');
}

function closeDownloadOptions(menu) {
  if (supportsDownloadPopover) menu.hidePopover();
  else menu.closest('details').open = false;
  menu.previousElementSibling.focus({preventScroll: true});
}

function positionDownloadOptions(menu) {
  const trigger = menu.previousElementSibling.getBoundingClientRect();
  const viewport = document.documentElement;
  const below = viewport.clientHeight - trigger.bottom;
  const above = trigger.top;
  const openAbove = below < 104 && above > below;
  menu.style.right = `${Math.max(8, viewport.clientWidth - trigger.right)}px`;
  menu.style.top = openAbove ? 'auto' : `${trigger.bottom + 4}px`;
  menu.style.bottom = openAbove ? `${viewport.clientHeight - trigger.top + 4}px` : 'auto';
}

if (supportsDownloadPopover) {
  document.addEventListener('beforetoggle', (event) => {
    if (event.newState === 'open' && event.target.matches('.download-options[popover]')) {
      positionDownloadOptions(event.target);
    }
  }, true);
  const reposition = () => {
    const menu = openDownloadOptions(document);
    if (menu) positionDownloadOptions(menu);
  };
  document.addEventListener('scroll', reposition, true);
  window.addEventListener('resize', reposition);
}

document.addEventListener('keydown', (event) => {
  if (event.key !== 'Escape') return;
  const menu = openDownloadOptions(event.target.closest('dialog') || document);
  if (!menu) return;
  event.preventDefault();
  closeDownloadOptions(menu);
}, true);

document.addEventListener('click', (event) => {
  const menu = event.target.closest('.download-options a')?.parentElement;
  if (menu) closeDownloadOptions(menu);
});
