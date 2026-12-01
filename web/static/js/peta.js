// Peta provinsi aktif (M3). Tampilan awal dirender server (SVG inline, tanpa JS). Skrip ini:
//  - klik provinsi (peta, daftar teratas, atau tabel) → htmx GET <api>/wilayah?prov=XX ke
//    #wilayah-panel (kartu post provinsi itu + kartu entitas terfilter lewat hx-swap-oob); klik ulang
//    provinsi aktif / "Hapus filter" → filter dihapus. URL halaman ikut (?prov=) via replaceState.
//  - Peta.update(stats) dari live.js: warna choropleth, label aksesibel, daftar teratas, tabel,
//    persentase terpetakan. Teks hanya lewat textContent/setAttribute (tanpa innerHTML).
//  - "Lihat tabel" menukar peta ↔ tabel provinsi.
// level(n, max) = 0 bila n ≤ 0, selain itu ceil(5·ln(1+n)/ln(1+max)) dibatasi 1..5 (skala log) — port
// 1:1 views.PetaLevel.
(function () {
  'use strict';
  var LEVELS = 5;

  function level(n, max) {
    n = Number(n) || 0; max = Number(max) || 0;
    if (n <= 0 || max <= 0) return 0;
    if (n > max) n = max;
    var l = Math.ceil(LEVELS * Math.log1p(n) / Math.log1p(max) - 1e-9);
    return Math.max(1, Math.min(LEVELS, l));
  }

  function fmt(n) { return window.OpiniFormat ? window.OpiniFormat.formatPenuh(n) : String(n); }

  // Ekspor untuk test node (tests/js/peta.test.mjs) sebelum bagian yang butuh DOM.
  if (typeof module !== 'undefined' && module.exports) { module.exports = { level: level }; }
  if (typeof document === 'undefined') return;

  function card() { return document.querySelector('[data-peta]'); }

  function setAktif(root, kode) {
    root.setAttribute('data-peta-aktif', kode || '');
    root.querySelectorAll('[data-prov]').forEach(function (a) {
      var on = !!kode && a.getAttribute('data-prov') === kode;
      if (a.classList && a.closest('svg')) a.classList.toggle('aktif', on);
      if (on) a.setAttribute('aria-current', 'true'); else a.removeAttribute('aria-current');
    });
  }

  function syncURL(root, kode) {
    try {
      var u = new URL(location.href);
      if (kode) u.searchParams.set('prov', kode); else u.searchParams.delete('prov');
      history.replaceState(history.state, '', u.pathname + u.search + u.hash);
    } catch (e) { /* abaikan */ }
  }

  function pilih(kode) {
    var root = card();
    if (!root || !window.htmx) return false;
    var api = root.getAttribute('data-peta-api');
    if (!api) return false;
    if (kode && kode === root.getAttribute('data-peta-aktif')) kode = '';
    setAktif(root, kode);
    syncURL(root, kode);
    window.htmx.ajax('GET', api + '/wilayah?prov=' + encodeURIComponent(kode || ''), { target: '#wilayah-panel', swap: 'innerHTML' });
    return true;
  }

  document.addEventListener('click', function (e) {
    var t = e.target && e.target.closest ? e.target : null;
    if (!t) return;
    var root = card();
    if (!root) return;
    var hapus = t.closest('[data-peta-hapus]');
    if (hapus && root.contains(hapus)) { e.preventDefault(); pilih(''); return; }
    var tbl = t.closest('[data-peta-tabel]');
    if (tbl && root.contains(tbl)) {
      e.preventDefault();
      var wrap = root.querySelector('#peta-tabel'), graf = root.querySelector('[data-peta-grafik]');
      if (!wrap || !graf) return;
      var show = wrap.hidden;
      wrap.hidden = !show; graf.hidden = show;
      tbl.setAttribute('aria-expanded', show ? 'true' : 'false');
      var lbl = tbl.querySelector('span'); if (lbl) lbl.textContent = show ? 'Lihat peta' : 'Lihat tabel';
      return;
    }
    var a = t.closest('[data-prov]');
    if (a && root.contains(a) && !e.ctrlKey && !e.metaKey && !e.shiftKey && e.button === 0) {
      if (pilih(a.getAttribute('data-prov'))) e.preventDefault();
    }
  });

  // Data stats terakhir yang diterapkan (hindari kerja DOM bila sama).
  var sig = '';

  function update(stats) {
    var root = card();
    if (!root || !stats || typeof stats !== 'object') return;
    var reg = stats.regions && typeof stats.regions === 'object' ? stats.regions : {};
    var s = JSON.stringify(reg) + '|' + stats.geo_coverage;
    if (s === sig) return;
    sig = s;
    var max = 0;
    Object.keys(reg).forEach(function (k) { var n = Number(reg[k]) || 0; if (n > max) max = n; });
    var rows = [];
    var aktif = root.getAttribute('data-peta-aktif') || '';
    root.querySelectorAll('svg [data-prov]').forEach(function (a) {
      var kode = a.getAttribute('data-prov'), nama = a.getAttribute('data-nama') || kode;
      var n = Number(reg[kode]) || 0;
      rows.push({ kode: kode, nama: nama, n: n });
      if (String(n) === a.getAttribute('data-n')) return;
      a.setAttribute('data-n', String(n));
      var lab = nama + ': ' + fmt(n) + ' post';
      a.setAttribute('aria-label', lab);
      var ti = a.querySelector('title'); if (ti) ti.textContent = lab;
    });
    root.querySelectorAll('svg [data-prov]').forEach(function (a) {
      var l = level(a.getAttribute('data-n'), max);
      var cls = 'prov lvl-' + l + (a.getAttribute('data-prov') === aktif ? ' aktif' : '');
      if (a.getAttribute('class') !== cls) a.setAttribute('class', cls);
    });
    var cak = root.querySelector('[data-peta-cakupan]');
    if (cak && stats.geo_coverage != null) cak.textContent = Math.round((Number(stats.geo_coverage) || 0) * 100) + '%';
    rows.sort(function (x, y) { return y.n - x.n || (x.kode < y.kode ? -1 : 1); });
    renderTop(root, rows, aktif);
    renderTable(root, rows);
  }

  function renderTop(root, rows, aktif) {
    var ol = root.querySelector('[data-peta-top]');
    if (!ol) return;
    var top = rows.filter(function (r) { return r.n > 0; }).slice(0, 5);
    var items = [];
    if (!top.length) {
      var li0 = document.createElement('li'); li0.className = 'hint'; li0.textContent = 'Belum ada post yang menyebut wilayah.';
      items.push(li0);
    }
    var page = root.getAttribute('data-peta-page') || '';
    top.forEach(function (r) {
      var li = document.createElement('li'), a = document.createElement('a');
      a.href = page + '?prov=' + encodeURIComponent(r.kode) + '#peta';
      a.setAttribute('data-prov', r.kode);
      if (r.kode === aktif) a.setAttribute('aria-current', 'true');
      var nm = document.createElement('span'); nm.className = 'truncate'; nm.textContent = r.nama;
      var b = document.createElement('b'); b.className = 'tabular-nums'; b.textContent = fmt(r.n);
      a.appendChild(nm); a.appendChild(b); li.appendChild(a); items.push(li);
    });
    ol.replaceChildren.apply(ol, items);
  }

  function renderTable(root, rows) {
    var tb = root.querySelector('[data-peta-tbody]');
    if (!tb) return;
    var byKode = {};
    tb.querySelectorAll('tr[data-prov-row]').forEach(function (tr) { byKode[tr.getAttribute('data-prov-row')] = tr; });
    rows.forEach(function (r) {
      var tr = byKode[r.kode];
      if (!tr) return;
      var td = tr.querySelector('[data-prov-n]'); if (td) td.textContent = fmt(r.n);
      tb.appendChild(tr); // urut ulang: jumlah menurun
    });
  }

  window.Peta = { update: update, level: level, pilih: pilih };
})();
