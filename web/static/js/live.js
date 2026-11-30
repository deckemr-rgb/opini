// Kerangka live pencarian: SATU EventSource via htmx-ext-sse (sse-connect di halaman hasil).
// Event JSON (stats/progress/channel_error/done) ditangkap di htmx:sseBeforeMessage, diproses
// dengan DOM aman (textContent) dan tidak pernah dimasukkan lewat innerHTML.
(function () {
  'use strict';
  var MAKS_KARTU = 24;

  function parse(data) {
    try { return JSON.parse(data); } catch (e) { console.warn('live: JSON tidak valid'); return null; }
  }
  function cssEsc(s) { return String(s).replace(/[^a-z0-9_-]/gi, ''); }
  function setText(sel, txt) {
    var el = document.querySelector(sel);
    if (el) el.textContent = txt == null ? '' : String(txt);
  }
  function umumkan(txt) {
    var r = document.getElementById('live-announcer');
    if (r) r.textContent = txt;
  }

  // progress: {channel, count, target, status}
  function onProgress(p) {
    if (!p || !p.channel) return;
    var k = cssEsc(p.channel);
    setText('[data-progress-count="' + k + '"]', p.count);
    setText('[data-progress-status="' + k + '"]', p.status);
    var bar = document.querySelector('[data-progress-bar="' + k + '"]');
    if (bar && p.target > 0) {
      var pct = Math.max(0, Math.min(100, Math.round((p.count / p.target) * 100)));
      bar.style.width = pct + '%';
      bar.setAttribute('aria-valuenow', String(pct));
    }
  }
  // channel_error: {channel, message}
  function onChannelError(p) {
    if (!p || !p.channel) return;
    var el = document.querySelector('[data-channel-error="' + cssEsc(p.channel) + '"]');
    if (el) { el.textContent = p.message || 'Kanal gagal'; el.hidden = false; }
  }
  // done: {total}
  function onDone(p) {
    setText('[data-search-status]', 'Selesai');
    var total = p && p.total != null && window.OpiniFormat ? window.OpiniFormat.formatPenuh(p.total) : '';
    umumkan('Pencarian selesai' + (total ? ', ' + total + ' hasil.' : '.'));
  }

  document.addEventListener('htmx:sseBeforeMessage', function (e) {
    var msg = e.detail || {};
    var type = msg.type;
    if (type === 'stats') {
      e.preventDefault();
      var s = parse(msg.data);
      if (s && window.Charts) window.Charts.update(s);
    } else if (type === 'progress') {
      e.preventDefault();
      onProgress(parse(msg.data));
    } else if (type === 'channel_error') {
      e.preventDefault();
      onChannelError(parse(msg.data));
    } else if (type === 'done') {
      e.preventDefault();
      onDone(parse(msg.data));
    }
  });

  // Pangkas track carousel: maksimal 24 kartu di DOM (yang terlama dibuang).
  function pangkas(track) {
    if (!track || !track.id || track.id.indexOf('track-') !== 0) return;
    while (track.children.length > MAKS_KARTU) track.removeChild(track.firstElementChild);
  }
  document.addEventListener('htmx:sseMessage', function (e) { pangkas(e.target); });

  window.OpiniLive = { pangkas: pangkas, MAKS_KARTU: MAKS_KARTU };
})();
