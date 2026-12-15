// Copyright © 2026 Jaime C. Acosta

'use strict';

function uploadPhotoFormatHelp() {
  const agent = navigator.userAgent;
  const appleMobile = /iPhone|iPad|iPod/.test(agent) ||
    (agent.includes('Macintosh') && navigator.maxTouchPoints > 1);
  const desktopSafari = agent.includes('Macintosh') && agent.includes('Version/') && agent.includes('Safari/');
  if (!appleMobile && !desktopSafari) return '';
  const location = appleMobile ? 'Files' : 'Finder';
  return `<p class="quiet upload-photo-format">The Photo Library picker can send JPEG copies. To keep HEIC originals, choose the .heic files from ${location}.</p>
    <p class="quiet upload-photo-format" data-upload-photo-formats role="status" hidden></p>`;
}

document.addEventListener('change', (event) => {
  const picker = event.target;
  if (!picker.matches('input[type="file"]')) return;
  const summary = picker.form?.querySelector('[data-upload-photo-formats]');
  if (!summary) return;
  let jpeg = 0;
  let heic = 0;
  for (const file of picker.files) {
    const genericType = !file.type || file.type === 'application/octet-stream';
    if (file.type === 'image/jpeg' || (genericType && /\.jpe?g$/i.test(file.name))) jpeg++;
    else if (/^image\/hei[cf](?:-sequence)?$/.test(file.type) || (genericType && /\.hei[cf]$/i.test(file.name))) heic++;
  }
  const counts = [jpeg && `${jpeg} JPEG`, heic && `${heic} HEIC`].filter(Boolean);
  summary.textContent = counts.length ? `Selected ${counts.join(', ')}.` : '';
  summary.hidden = !counts.length;
});
