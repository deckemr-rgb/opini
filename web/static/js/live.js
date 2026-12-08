// Pencarian live: SATU EventSource via htmx-ext-sse (sse-connect di halaman hasil).
// Event JSON (stats/progress/channel_error/done) ditangkap di htmx:sseBeforeMessage, diproses
// dengan DOM aman (textContent/setAttribute) dan tidak pernah dimasukkan lewat innerHTML.
// Event HTML dari server (items-<kanal>, snapshot-<kanal>, baru) di-swap htmx; card-update
// (kartu ber-hx-swap-oob="outerHTML") diganti di sini dengan node hasil parse <template>.
//
// Bentuk payload (dibuat internal/search/sse.go):
//   stats    : PROMPT §7 + {"kpi":{"total","sources","engagement"}}
//   progress : {"status","label","channels":[{"channel","count","target","status","error"}]}
//   channel_error : {"channel","status","message","title"}
//   done     : {"status","total"}
(function () {
  'use strict';
  var MAKS_KARTU = 24;
  var IKON = { selesai: '✓', gagal: '⚠', ratelimit: '⏸', jeda: '⏸' };
  var TEKS = { selesai: 'selesai', gagal: 'gagal', ratelimit: 'batas laju', jeda: 'dijeda', antri: 'antre' };
  var KANAL = {
    news: 'Berita', youtube: 'YouTube', x: 'X', threads: 'Threads', tiktok: 'TikTok', instagram: 'Instagram',
    facebook: 'Facebook', telegram: 'Telegram', kaskus: 'Kaskus', playstore: 'Play Store'
  };
  var reduce = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  var statsTerakhir = null;
  var statusSesi = '';

  function parse(data) {
    try { return JSON.parse(data); } catch (e) { console.warn('live: JSON tidak valid'); return null; }
  }
  function cssEsc(s) { return String(s).replace(/[^a-z0-9_-]/gi, ''); }
  function q(sel) { return document.querySelector(sel); }
  function setText(sel, txt) {
    var el = q(sel);
    if (el) el.textContent = txt == null ? '' : String(txt);
  }
  function ringkas(n) { return window.OpiniFormat ? window.OpiniFormat.formatRingkas(Number(n) || 0) : String(n); }
  function penuh(n) { return window.OpiniFormat ? window.OpiniFormat.formatPenuh(Number(n) || 0) : String(n); }
  function umumkan(txt) {
    var r = document.getElementById('live-announcer');
    if (r) r.textContent = txt;
  }

  // ---- progress ----
  function satuKanal(p) {
    if (!p || !p.channel) return;
    var k = cssEsc(p.channel);
    setText('[data-progress-count="' + k + '"]', p.count);
    if (p.target > 0) setText('[data-progress-target="' + k + '"]', p.target);
    setText('[data-progress-icon="' + k + '"]', IKON[p.status] || '⏳');
    setText('[data-progress-status="' + k + '"]', TEKS[p.status] || 'berjalan');
    if (p.status === 'selesai') {
      var chip = q('[data-channel-error="' + k + '"]');
      if (chip) { chip.hidden = true; chip.textContent = ''; chip.title = ''; }
      var track = document.getElementById('track-' + k);
      if (track && Number(p.count) === 0 && !track.querySelector('article')) {
        var empty = document.createElement('div');
        empty.className = 'empty';
        empty.setAttribute('data-track-empty', '');
        empty.textContent = 'Pencarian selesai tanpa hasil.';
        track.replaceChildren(empty);
      }
    }
    var bar = q('[data-progress-bar="' + k + '"]');
    var fill = q('[data-progress-fill="' + k + '"]');
    if (bar && p.target > 0) {
      var pct = Math.max(0, Math.min(100, Math.round((p.count / p.target) * 100)));
      if (p.status === 'selesai') pct = 100;
      if (fill) fill.style.width = pct + '%';
      bar.setAttribute('aria-valuenow', String(pct));
    }
  }
  function onProgress(p) {
    if (!p) return;
    if (Array.isArray(p.channels)) p.channels.forEach(satuKanal); else satuKanal(p);
    if (p.label) setText('[data-search-status]', p.label);
    if (p.status) statusSesi = p.status;
  }

  // ---- channel_error → chip di strip + kartu notifikasi rail (DOM aman) ----
  function onChannelError(p) {
    if (!p || !p.channel) return;
    var k = cssEsc(p.channel);
    var el = q('[data-channel-error="' + k + '"]');
    if (el) { el.textContent = p.status === 'ratelimit' ? 'batas laju' : 'gagal'; el.title = p.message || ''; el.hidden = false; }
    var stack = document.getElementById('notif-kanal');
    if (!stack || document.getElementById('notif-kanal-' + k) || document.getElementById('notif-kanal-' + k + '-srv')) return;
    var kosong = stack.querySelector('.hint');
    if (kosong) kosong.remove();
    var box = document.createElement('div');
    box.className = 'notif surface';
    box.id = 'notif-kanal-' + k;
    box.setAttribute('role', 'status');
    var main = document.createElement('div');
    main.className = 'notif-main';
    var t = document.createElement('div'); t.className = 'notif-title'; t.textContent = (p.title || 'Kanal') + (p.status === 'ratelimit' ? ' — batas laju' : ' — gagal');
    var b = document.createElement('div'); b.className = 'notif-body'; b.textContent = p.message || '';
    main.appendChild(t); main.appendChild(b);
    box.appendChild(main);
    stack.prepend(box);
  }

  function onDone(p) {
    statusSesi = (p && p.status) || 'selesai';
    setText('[data-search-status]', statusSesi === 'selesai' ? 'Selesai' : statusSesi);
    umumkan('Pencarian selesai' + (p && p.total != null ? ', ' + penuh(p.total) + ' hasil.' : '.'));
  }

  // ---- stats → KPI + jumlah "Lihat semua" + Charts ----
  function countUp(el, to) {
    var txt = ringkas(to);
    var from = Number(el.getAttribute('data-n'));
    el.setAttribute('data-n', String(to));
    if (reduce || !window.requestAnimationFrame || isNaN(from) || from === to) { el.textContent = txt; return; }
    var t0 = null;
    function step(ts) {
      if (t0 === null) t0 = ts;
      var k = Math.min(1, (ts - t0) / 400);
      el.textContent = k < 1 ? ringkas(Math.round(from + (to - from) * k)) : txt;
      if (k < 1) window.requestAnimationFrame(step);
    }
    window.requestAnimationFrame(step);
  }
  function sentimen(s) {
    var st = s.sentiment || {};
    var p = Number(st.pos) || 0, n = Number(st.neu) || 0, g = Number(st.neg) || 0;
    var sum = p + n + g;
    if (sum <= 0) return null;
    if (sum > 1.5) { p /= sum; n /= sum; g /= sum; }
    return { pos: Math.round(p * 100), neu: Math.round(n * 100), neg: Math.round(g * 100) };
  }
  function onStats(s) {
    if (!s || typeof s !== 'object') return;
    statsTerakhir = s;
    var k = s.kpi || {};
    var el = document.getElementById('kpi-total'); if (el) countUp(el, Number(k.total != null ? k.total : s.total) || 0);
    el = document.getElementById('kpi-sources'); if (el && k.sources != null) countUp(el, Number(k.sources) || 0);
    el = document.getElementById('kpi-eng'); if (el && k.engagement != null) countUp(el, Number(k.engagement) || 0);
    var sn = sentimen(s);
    el = document.getElementById('kpi-sent');
    if (el) el.textContent = sn ? ((sn.pos - sn.neg > 0 ? '+' : '') + (sn.pos - sn.neg)) : 'menyusul';
    var donut = q('[data-kpi-donut]');
    if (donut && sn) {
      var a = sn.pos, b = a + sn.neu, c = b + sn.neg;
      donut.style.background = 'conic-gradient(var(--pos) 0 ' + a + '%,var(--neu) 0 ' + b + '%,var(--neg) 0 ' + c + '%,var(--muted) 0 100%)';
    }
    var by = s.by_channel || {};
    Object.keys(by).forEach(function (ch) { setText('[data-lihat-count="' + cssEsc(ch) + '"]', penuh(by[ch])); });
    if (window.Charts) window.Charts.update(s);
    if (window.Peta) window.Peta.update(s);
  }

  // ---- card-update: ganti kartu terkirim (id card-{pk}) ----
  function onCardUpdate(html) {
    var tpl = document.createElement('template');
    tpl.innerHTML = html; // HTML kartu dari server (templ ter-escape), bukan data JSON
    Array.prototype.slice.call(tpl.content.querySelectorAll('article[id^="card-"]')).forEach(function (baru) {
      baru.removeAttribute('hx-swap-oob');
      // kartu yang sama bisa tampil dua kali (galeri + panel filter provinsi M3) → ganti semua
      if (!/^card-\d+$/.test(baru.id)) return;
      Array.prototype.slice.call(document.querySelectorAll('article[id="' + baru.id + '"]')).forEach(function (lama, i) {
        var el = i === 0 ? baru : baru.cloneNode(true);
        lama.replaceWith(el);
        if (window.htmx) window.htmx.process(el);
      });
    });
  }

  document.addEventListener('htmx:sseBeforeMessage', function (e) {
    var msg = e.detail || {};
    var type = msg.type;
    if (type === 'stats') { e.preventDefault(); onStats(parse(msg.data)); }
    else if (type === 'progress') { e.preventDefault(); onProgress(parse(msg.data)); }
    else if (type === 'channel_error') { e.preventDefault(); onChannelError(parse(msg.data)); }
    else if (type === 'done') { e.preventDefault(); onDone(parse(msg.data)); }
    else if (type === 'card-update') { e.preventDefault(); onCardUpdate(msg.data); }
    else if (type && type.indexOf('items-') === 0) {
      // kerangka/keadaan kosong dibuang saat kartu pertama tiba
      var t = e.target;
      if (t && t.querySelectorAll) t.querySelectorAll('[data-track-empty]').forEach(function (x) { x.remove(); });
      if (!t || !t.id || t.id.indexOf('track-') !== 0) return;
      var m = String(msg.data || '').match(/id="card-/g);
      var jumlah = m ? m.length : 0;
      // Track penuh (24 kartu): JANGAN menyisipkan/memangkas (menggeser layout → CLS); cukup hitung
      // kartu baru di pill "+N baru" (tautan ke Explorer terfilter).
      if (t.querySelectorAll('article[id^="card-"]').length >= MAKS_KARTU) {
        e.preventDefault();
        tambahBaru(t.id.slice(6), jumlah);
        return;
      }
      // Kartu baru masuk di AWAL track (hx-swap="afterbegin": terbaru/terbaik di depan, sama dengan snapshot).
      // Catat posisi visual kartu pertama agar setelah swap scroll dikompensasi: kartu yang sedang dilihat
      // tidak bergeser (bukan layout shift), kartu baru menunggu di kiri dan dihitung di pill.
      // Kompensasi butuh ruang scroll: selama track BELUM meluap (slot kosong masih terlihat), kartu diisi
      // dari belakang (beforeend) — kartu yang sudah tampil tidak bergerak.
      var pertama = t.querySelector('article[id^="card-"]');
      var meluap = !!pertama && t.scrollWidth > t.clientWidth + 1;
      t.setAttribute('hx-swap', meluap ? 'afterbegin' : 'beforeend');
      t.__jangkar = meluap ? { el: pertama, x: pertama.getBoundingClientRect().left, n: jumlah } : null;
    }
  });

  // Setelah swap kartu inkremen: kompensasi scroll lalu pangkas ekor track (maks 24 kartu di DOM).
  function kompensasi(track) {
    var j = track.__jangkar;
    track.__jangkar = null;
    if (!j || !j.el.isConnected) return;
    // Posisi VISUAL jangkar: scroll-snap mandatory Chrome sudah menjaga elemen yang di-snap di tempatnya
    // (re-snap saat layout); kompensasi hanya sisa pergeseran agar tidak dobel.
    var dx = j.el.getBoundingClientRect().left - j.x;
    if (Math.abs(dx) > 1) track.scrollTo({ left: track.scrollLeft + dx, behavior: 'instant' });
    if (track.scrollLeft > 8) {
      track.__kiri = (track.__kiri || 0) + j.n;
      tambahBaru(track.id.slice(6), j.n);
    }
  }
  // Pangkas track carousel: maksimal 24 kartu; yang dibuang kartu di EKOR (terlama/peringkat terbawah).
  function pangkas(track) {
    if (!track || !track.id || track.id.indexOf('track-') !== 0) return;
    while (track.children.length > MAKS_KARTU) track.removeChild(track.lastElementChild);
  }
  // Pill "+N baru": kartu baru yang belum terlihat (menunggu di kiri track, atau tidak disisipkan karena penuh).
  function tambahBaru(ch, jumlah) {
    if (!jumlah) return;
    var pill = q('[data-baru-pill="' + cssEsc(ch) + '"]');
    var n = q('[data-baru-n="' + cssEsc(ch) + '"]');
    if (pill && n) {
      var v = Math.max(0, (Number(n.textContent) || 0) + jumlah);
      n.textContent = String(v);
      pill.classList.toggle('invisible', v === 0);
    }
  }
  document.addEventListener('htmx:sseMessage', function (e) {
    var t = e.target;
    if (t && t.id && t.id.indexOf('track-') === 0) { kompensasi(t); pangkas(t); return; }
    // Snapshot (sambung/sambung ulang) mengganti isi track: hitungan pill dimulai ulang.
    var ty = e.detail && e.detail.type;
    if (ty && ty.indexOf('snapshot-') === 0) {
      var ch = cssEsc(ty.slice(9));
      var tr = document.getElementById('track-' + ch);
      if (tr) tr.__kiri = 0;
      var n = q('[data-baru-n="' + ch + '"]');
      if (n) tambahBaru(ch, -(Number(n.textContent) || 0));
    }
  });
  // Pengguna menggeser track sampai awal → kartu baru di kiri sudah terlihat; kurangi pill.
  document.addEventListener('scroll', function (e) {
    var t = e.target;
    if (!t || !t.id || t.id.indexOf('track-') !== 0 || !t.__kiri || t.scrollLeft > 8) return;
    tambahBaru(t.id.slice(6), -t.__kiri);
    t.__kiri = 0;
  }, true);

  // 501 (fitur menyusul, mis. Simpan sebagai Survei) tetap ditampilkan pesannya.
  document.addEventListener('htmx:beforeSwap', function (e) {
    var d = e.detail || {};
    if (d.xhr && d.xhr.status === 501) { d.shouldSwap = true; d.isError = false; }
  });

  // ---- Tab hasil (Galeri / Tautan & Media / Daftar padat / Timeline) ----
  document.addEventListener('click', function (e) {
    var btn = e.target && e.target.closest ? e.target.closest('[data-tab]') : null;
    if (!btn) return;
    var list = btn.closest('[role="tablist"]');
    if (!list) return;
    list.querySelectorAll('[data-tab]').forEach(function (b) {
      var on = b === btn;
      b.setAttribute('aria-selected', on ? 'true' : 'false');
      var panel = document.getElementById(b.getAttribute('aria-controls'));
      if (panel) panel.hidden = !on;
    });
  });
  document.addEventListener('keydown', function (e) {
    var t = e.target;
    if (!t || !t.matches || !t.matches('[data-tab]') || (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight')) return;
    var tabs = Array.prototype.slice.call(t.closest('[role="tablist"]').querySelectorAll('[data-tab]'));
    var i = tabs.indexOf(t) + (e.key === 'ArrowRight' ? 1 : -1);
    var next = tabs[(i + tabs.length) % tabs.length];
    next.focus();
    next.click();
  });

  // Daftar padat: maksimal 500 baris DOM (baris tertua dibuang bila lewat).
  document.addEventListener('htmx:afterSwap', function (e) {
    var body = document.getElementById('tab-daftar-body');
    if (!body || !(body === e.target || body.contains(e.target))) return;
    while (body.querySelectorAll('tr[id^="row-"]').length > 500) body.removeChild(body.firstElementChild);
  });

  // ---- Ringkasan aria-live tiap 15 detik selama berjalan ----
  function ringkasan() {
    var s = statsTerakhir;
    if (!s || statusSesi === 'selesai') return;
    var by = s.by_channel || {};
    var bagian = Object.keys(by).map(function (k) { return (KANAL[k] || k) + ' ' + penuh(by[k]); });
    umumkan('Pencarian berjalan: ' + penuh(s.total || 0) + ' hasil' + (bagian.length ? ' (' + bagian.join(', ') + ').' : '.'));
  }
  function mulai() {
    if (q('[sse-connect]')) window.setInterval(ringkasan, 15000);
    var awal = document.getElementById('stats-awal');
    if (awal && q('[sse-connect]')) { try { statsTerakhir = JSON.parse(awal.textContent); } catch (e) { /* abaikan */ } }
  }
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', mulai); else mulai();

  window.OpiniLive = { pangkas: pangkas, tambahBaru: tambahBaru, MAKS_KARTU: MAKS_KARTU };
})();
