// Copyright © 2026 Jaime C. Acosta

'use strict';

const supportsDownloadPopover = typeof HTMLElement.prototype.showPopover === 'function';
let downloadOptionsID = 0;
const jpgDownloads = new Map();
let jpgDownloadPanel;
let activeJPGDownload;
let downloadBatch;
const jpgDownloadDialogs = new MutationObserver(mountJPGDownloadPanel);

function photoDownloadButton(item, url, {appearance, label = 'Download original', glyph = '', iconOnly = false, track = false} = {}) {
  const accessibleName = iconOnly || label === 'Download' ? ` aria-label="Download ${escape(item.name)}"` : '';
  const tooltip = iconOnly ? ` title="Download ${escape(item.name)}"` : '';
  const tracking = track ? ` data-track-download="${escape(item.name)}"` : '';
  const original = `<a class="button ${appearance}" href="${escape(url)}"${accessibleName}${tooltip}${tracking}>${glyph}${iconOnly ? '' : `<span class="download-label">${label}</span>`}</a>`;
  if (!isHEIF(item)) return original;

  const jpeg = new URL(url, location.href);
  jpeg.searchParams.set('format', 'jpg');
  const jpegName = item.name.replace(/\.hei[cf]$/i, '') + '.jpg';
  const format = /\.heif$/i.test(item.name) ? 'HEIF' : 'HEIC';
  const options = `<a href="${escape(url)}" aria-label="Download ${format}"${tracking}>${format}</a>
    <a href="${escape(jpeg.pathname + jpeg.search)}" aria-label="Download JPG" data-jpg-name="${escape(jpegName)}">JPG</a>`;
  return splitDownloadButton(original, options, appearance, `Download formats for ${item.name}`);
}

function splitDownloadButton(mainButton, options, appearance, label, {selection = false, showFormats = true} = {}) {
  const split = `class="download-split"${selection ? ' data-selection-download' : ''}`;
  const toggle = `class="button ${appearance} download-format-toggle" aria-label="${escape(label)}"`;
  const chevron = '<span class="download-format-chevron" aria-hidden="true"></span>';
  const hidden = showFormats ? '' : ' hidden';
  if (!supportsDownloadPopover) {
    return `<div ${split}>${mainButton}<details${hidden}><summary ${toggle}>${chevron}</summary>
      <div class="download-options">${options}</div></details></div>`;
  }
  const id = `photo-download-options-${++downloadOptionsID}`;
  return `<div ${split}>${mainButton}
    <button type="button" ${toggle} popovertarget="${id}"${hidden}>${chevron}</button>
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
  const {width, height} = menu.getBoundingClientRect();
  const openAbove = below < Math.max(104, height + 4) && above > below;
  const right = Math.min(Math.max(8, viewport.clientWidth - trigger.right), Math.max(8, viewport.clientWidth - width - 8));
  menu.style.right = `${right}px`;
  menu.style.top = openAbove ? 'auto' : `${trigger.bottom + 4}px`;
  menu.style.bottom = openAbove ? `${viewport.clientHeight - trigger.top + 4}px` : 'auto';
}

function mountJPGDownloadPanel() {
  if (!jpgDownloadPanel) return;
  const host = [...document.querySelectorAll('dialog[open]')].at(-1) || document.body;
  if (jpgDownloadPanel.parentElement !== host) host.append(jpgDownloadPanel);
  if (supportsDownloadPopover && !jpgDownloadPanel.matches(':popover-open')) jpgDownloadPanel.showPopover();
}

function openJPGDownloadPanel() {
  if (!jpgDownloadPanel) {
    jpgDownloadPanel = document.createElement('details');
    jpgDownloadPanel.className = 'jpg-download-panel';
    if (supportsDownloadPopover) jpgDownloadPanel.setAttribute('popover', 'manual');
    jpgDownloadPanel.innerHTML = '<summary><span data-download-title>JPG downloads</span> <span data-download-count></span></summary><ol></ol>';
    for (const dialog of document.querySelectorAll('dialog')) {
      jpgDownloadDialogs.observe(dialog, {childList: true, attributes: true, attributeFilter: ['open']});
    }
  }
  jpgDownloadPanel.open = true;
  mountJPGDownloadPanel();
}

function updateJPGDownloadCount() {
  const count = [...jpgDownloads.values()].filter((job) => job.state === 'queued' || job.state === 'downloading' || job === activeJPGDownload).length;
  jpgDownloadPanel.querySelector('[data-download-title]').textContent = [...jpgDownloads.values()].some((job) => job.native) ? 'Downloads' : 'JPG downloads';
  jpgDownloadPanel.querySelector('[data-download-count]').textContent = count ? `(${count})` : '';
}

function enqueueJPGDownload(source, name, archive) {
  const key = archive ? Symbol() : source;
  const previous = jpgDownloads.get(key);
  if (previous?.state === 'failed') removeJPGDownload(previous);
  openJPGDownloadPanel();
  if (previous?.state === 'ready') {
    previous.save.click();
    return;
  }
  if (previous && previous.state !== 'failed') return;

  const job = createDownloadRow(key, name, 'Queued');
  Object.assign(job, {source, archive, state: 'queued'});
  updateJPGDownloadCount();
  processJPGDownloads();
}

function createDownloadRow(key, name, message) {
  const row = document.createElement('li');
  row.innerHTML = `<strong data-download-name></strong>
    <div class="row spread"><p role="status" aria-atomic="true">Queued</p><span data-download-percent aria-hidden="true"></span></div>
    <progress max="100" hidden></progress>
    <div class="row"><a class="button secondary small" hidden>Save JPG</a>
    <button type="button" class="button plain small">Cancel</button></div>`;
  row.querySelector('[data-download-name]').textContent = name;
  const job = {
    key, name, row,
    status: row.querySelector('[role="status"]'),
    percent: row.querySelector('[data-download-percent]'),
    progress: row.querySelector('progress'),
    save: row.querySelector('a'),
    dismiss: row.querySelector('button'),
  };
  downloadBatch ??= {pending: 0, failed: false};
  job.batch = downloadBatch;
  job.batch.pending++;
  job.status.textContent = message;
  job.progress.setAttribute('aria-label', `Download progress for ${name}`);
  job.dismiss.setAttribute('aria-label', `Cancel ${name}`);
  job.dismiss.addEventListener('click', () => removeJPGDownload(job));
  jpgDownloads.set(key, job);
  jpgDownloadPanel.querySelector('ol').append(row);
  return job;
}

function finishDownloadRow(job, completed) {
  const batch = job.batch;
  if (!batch) return;
  job.batch = undefined;
  batch.failed ||= !completed;
  if (--batch.pending > 0) return;
  downloadBatch = undefined;
  if (!batch.failed) document.dispatchEvent(new Event('mybackup-downloads-complete'));
}

async function trackNativeDownload(statusURL, name, archive) {
  openJPGDownloadPanel();
  const job = createDownloadRow(Symbol(), name, archive ? 'Preparing ZIP…' : 'Starting download…');
  job.native = true;
  job.state = 'downloading';
  job.controller = new AbortController();
  job.dismiss.textContent = 'Hide';
  job.dismiss.setAttribute('aria-label', `Hide progress for ${name}`);
  job.progress.hidden = false;
  job.progress.removeAttribute('value');
  updateJPGDownloadCount();

  const {signal} = job.controller;
  const start = Date.now();
  let seen = false;
  let completed = false;
  try {
    while (!signal.aborted) {
      const response = await fetch(statusURL, {cache: 'no-store', signal});
      if (response.status === 404 && !seen && Date.now() - start < 15_000) {
        await new Promise((resolve) => setTimeout(resolve, 450));
        continue;
      }
      if (!response.ok) throw new Error();
      const result = await response.json();
      seen = true;
      if (result.state === 'completed') {
        job.status.textContent = 'Sent to browser';
        completed = true;
        break;
      }
      if (result.state === 'failed' || result.state === 'canceled') {
        job.status.textContent = result.state === 'failed' ? 'Download failed. Try again.' : 'Download canceled.';
        break;
      }
      if (result.state === 'downloading') {
        const sent = result.bytesSent || 0;
        const total = result.totalBytes || 0;
        const message = `${archive ? 'Downloading ZIP' : 'Downloading'} · ${size(sent)}${total ? ` of ${size(total)}` : ' sent'}`;
        if (job.status.textContent !== message) job.status.textContent = message;
        if (total) {
          job.progress.value = Math.min(100, Math.floor(sent * 100 / total));
          job.percent.textContent = `${job.progress.value}%`;
        }
      }
      await new Promise((resolve) => setTimeout(resolve, 450));
    }
  } catch {
    if (!signal.aborted) job.status.textContent = 'Check your browser’s Downloads for status.';
  } finally {
    if (!signal.aborted) {
      job.state = 'ready';
      job.progress.hidden = true;
      job.percent.textContent = '';
      job.dismiss.textContent = 'Dismiss';
      job.dismiss.setAttribute('aria-label', `Dismiss ${name}`);
      job.expiry = setTimeout(() => removeJPGDownload(job), 60_000);
      updateJPGDownloadCount();
      finishDownloadRow(job, completed);
    }
  }
}

function removeJPGDownload(job) {
  job.controller?.abort();
  finishDownloadRow(job, false);
  releaseZIPProgress(job);
  clearTimeout(job.expiry);
  if (job.url) URL.revokeObjectURL(job.url);
  job.row.remove();
  jpgDownloads.delete(job.key);
  if (jpgDownloads.size) {
    updateJPGDownloadCount();
  } else {
    jpgDownloadPanel.remove();
    jpgDownloadPanel = undefined;
    jpgDownloadDialogs.disconnect();
  }
}

function clearJPGDownloads() {
  for (const job of jpgDownloads.values()) removeJPGDownload(job);
}

async function readJPGDownload(response, job) {
  const total = Number(response.headers.get('Content-Length'));
  job.status.textContent = 'Downloading JPG…';
  if (!response.body || !Number.isSafeInteger(total) || total <= 0 || response.headers.has('Content-Encoding')) {
    return response.blob();
  }

  const reader = response.body.getReader();
  const chunks = [];
  let received = 0;
  job.progress.value = 0;
  job.percent.textContent = '0%';
  while (true) {
    const {done, value} = await reader.read();
    if (done) break;
    chunks.push(value);
    received += value.byteLength;
    const percent = Math.min(100, Math.floor(received * 100 / total));
    if (job.progress.value !== percent) {
      job.progress.value = percent;
      job.percent.textContent = `${percent}%`;
    }
  }
  return new Blob(chunks, {type: 'image/jpeg'});
}

function releaseZIPProgress(job) {
  if (!job.progressURL) return;
  fetch(job.progressURL, {method: 'DELETE', keepalive: true}).catch(() => {});
  job.progressURL = '';
}

async function streamJPGArchive(job) {
  const {signal} = job.controller;
  const {id} = await api('/api/download/progress', {method: 'POST', signal});
  job.progressURL = `/api/download/progress/${encodeURIComponent(id)}`;
  signal.throwIfAborted();
  const url = new URL(job.source, location.href);
  url.searchParams.set('progress', id);
  submitSelectionDownloadForm(url.href, job.archive.paths, job.archive.fields);

  let failedPolls = 0;
  while (!signal.aborted) {
    let status;
    try {
      status = await api(job.progressURL, {signal});
      failedPolls = 0;
    } catch (error) {
      if (signal.aborted || !(error instanceof TypeError) || ++failedPolls >= 3) throw error;
    }
    if (status?.state === 'completed') {
      if (!status.originals) return 'ZIP sent to browser';
      const label = status.originals === 1 ? 'photo kept as an original' : 'photos kept as originals';
      return `ZIP sent to browser · ${status.originals} ${label}`;
    }
    if (status?.state === 'failed') throw new Error('The server could not create the ZIP. Try again.');
    if (status?.state === 'canceled') throw new Error('The ZIP download was canceled.');
    if (status) showZIPConversionProgress(job, status);
    await new Promise((resolve) => setTimeout(resolve, 450));
  }
  signal.throwIfAborted();
}

function showZIPConversionProgress(job, {state, total, processed, current}) {
  const measuring = state === 'archiving' && total > 0 && processed < total;
  const percent = measuring ? Math.floor(processed * 100 / total) : 0;
  let message = 'Finding HEIC photos…';
  if (state === 'archiving') {
    if (measuring) message = `Processed ${processed} of ${total} HEIC photos`;
    else message = total ? 'Finishing ZIP…' : 'Building ZIP…';
    if (current) message += ` · Converting ${current}`;
  }
  if (job.status.textContent !== message) job.status.textContent = message;
  job.percent.textContent = measuring ? `${percent}%` : '';
  if (measuring) job.progress.value = percent;
  else job.progress.removeAttribute('value');
}

async function prepareSingleJPG(job) {
  const response = await fetch(job.source, {cache: 'no-store', signal: job.controller.signal});
  if (!response.ok) {
    const problem = await response.json().catch(() => null);
    throw new Error(problem?.error || 'Could not download the JPG. Try again.');
  }
  if (response.headers.get('Content-Type')?.split(';')[0] !== 'image/jpeg') {
    throw new Error('The server did not return a JPG.');
  }
  const blob = await readJPGDownload(response, job);
  if (!blob.size) throw new Error('The server returned an empty JPG.');
  job.controller.signal.throwIfAborted();
  job.url = URL.createObjectURL(blob);
  job.save.href = job.url;
  job.save.download = job.name;
  job.save.hidden = false;
  mountJPGDownloadPanel();
  job.save.click();
  return 'Ready to save';
}

async function processJPGDownloads() {
  if (activeJPGDownload) return;
  const job = [...jpgDownloads.values()].find((entry) => entry.state === 'queued');
  if (!job) return;
  activeJPGDownload = job;
  job.state = 'preparing';
  job.controller = new AbortController();
  job.status.textContent = job.archive ? 'Finding HEIC photos…' : 'Preparing JPG on server…';
  job.progress.hidden = false;

  try {
    const message = await (job.archive ? streamJPGArchive(job) : prepareSingleJPG(job));
    job.controller.signal.throwIfAborted();
    job.state = 'ready';
    job.status.textContent = message;
    job.expiry = setTimeout(() => removeJPGDownload(job), 60_000);
  } catch (error) {
    if (!job.controller.signal.aborted) {
      job.state = 'failed';
      job.status.textContent = error instanceof TypeError ? 'Could not reach the server. Try again.' : error.message;
    }
  } finally {
    releaseZIPProgress(job);
    job.progress.hidden = true;
    job.percent.textContent = '';
    job.dismiss.textContent = 'Dismiss';
    job.dismiss.setAttribute('aria-label', `Dismiss ${job.name}`);
    activeJPGDownload = undefined;
    finishDownloadRow(job, job.state === 'ready');
    if (jpgDownloadPanel) updateJPGDownloadCount();
    processJPGDownloads();
  }
}

if (supportsDownloadPopover) {
  document.addEventListener('beforetoggle', (event) => {
    if (event.newState === 'open' && event.target.matches('.download-options[popover]')) {
      positionDownloadOptions(event.target);
    }
  }, true);
  document.addEventListener('toggle', (event) => {
    if (event.newState === 'open' && event.target.matches('.download-options[popover]')) positionDownloadOptions(event.target);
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
  const link = event.target.closest('.download-options :is(a, button)');
  if (!link || event.defaultPrevented) return;
  const menu = link.parentElement;
  if (link.hasAttribute('data-jpg-name')) {
    event.preventDefault();
    closeDownloadOptions(menu);
    enqueueJPGDownload(link.href, link.dataset.jpgName);
    return;
  }
  setTimeout(() => {
    if (openDownloadOptions(document) === menu) closeDownloadOptions(menu);
  }, 0);
});
