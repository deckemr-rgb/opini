// Klaster isu di halaman hasil pencarian (M4). Daftar isu diperbarui dari stats.issues (event
// charts:stats dari charts.js); klik isu (chip atau batang chart) memuat kartu sesi yang termasuk isu
// itu ke #isu-cards lewat htmx.ajax. Semua teks lewat textContent (tanpa innerHTML); CSP script-src 'self'.
(function () {
  'use strict';
  var aktif = 0;   // id isu terpilih (0 = tanpa filter)
  var sig = '';

  function kartu() { return document.querySelector('[data-isu-card]'); }
  function sid() { var c = kartu(); return c ? c.getAttribute('data-sid') || '' : ''; }

  function tandai() {
    document.querySelectorAll('[data-isu-id]').forEach(function (b) {
      b.setAttribute('aria-pressed', Number(b.getAttribute('data-isu-id')) === aktif ? 'true' : 'false');
    });
  }

  function hapus() {
    aktif = 0;
    var panel = document.getElementById('isu-filter');
    var isi = document.getElementById('isu-cards');
    if (isi) isi.replaceChildren();
    if (panel) panel.hidden = true;
    tandai();
  }

  function pilih(id) {
    id = Number(id) || 0;
    var s = sid();
    if (!id || !s || !/^[0-9a-fA-F-]{36}$/.test(s)) return;
    if (id === aktif) { hapus(); return; }
    aktif = id;
    tandai();
    var panel = document.getElementById('isu-filter');
    if (panel) panel.hidden = false;
    if (window.htmx) {
      window.htmx.ajax('GET', '/api/search/' + s + '/isu/' + id, { target: '#isu-cards', swap: 'innerHTML' }).then(function () {
        if (panel && panel.scrollIntoView) panel.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
      });
    }
  }

  function render(stats) {
    var list = document.querySelector('[data-isu-list]');
    if (!list || !stats) return;
    var is = Array.isArray(stats.issues) ? stats.issues.filter(function (x) { return x && typeof x === 'object'; }) : [];
    var s = JSON.stringify(is) + '|' + stats.issues_pending + '|' + stats.issues_active;
    if (s === sig) return;
    sig = s;
    var sub = document.querySelector('[data-isu-sub]');
    if (sub && stats.issues_active) {
      var p = Number(stats.issues_pending) || 0;
      sub.textContent = 'Klik isu untuk memfilter kartu' + (p > 0 ? ' · ' + p + ' post menunggu embedding' : '');
    }
    var frag = document.createDocumentFragment();
    is.slice(0, 12).forEach(function (x) {
      var li = document.createElement('li');
      var b = document.createElement('button');
      b.type = 'button';
      b.className = 'fchip isu-chip';
      b.setAttribute('data-isu-id', String(Number(x.id) || 0));
      b.setAttribute('aria-pressed', Number(x.id) === aktif ? 'true' : 'false');
      var l = document.createElement('span');
      l.className = 'isu-chip-label';
      l.textContent = String(x.label || '');
      var n = document.createElement('span');
      n.className = 'isu-chip-n tabular-nums';
      n.textContent = window.OpiniFormat ? window.OpiniFormat.formatPenuh(Number(x.n) || 0) : String(Number(x.n) || 0);
      b.appendChild(l);
      b.appendChild(n);
      li.appendChild(b);
      frag.appendChild(li);
    });
    list.replaceChildren(frag);
  }

  document.addEventListener('charts:stats', function (e) { render(e.detail); });
  document.addEventListener('chart:klik', function (e) {
    var d = e.detail || {};
    if (d.id === 'klaster' && d.data && d.data.isu) pilih(d.data.isu);
  });
  document.addEventListener('click', function (e) {
    var t = e.target && e.target.closest ? e.target : null;
    if (!t) return;
    var b = t.closest('[data-isu-id]');
    if (b) { pilih(b.getAttribute('data-isu-id')); return; }
    if (t.closest('[data-isu-clear]')) hapus();
  });

  window.OpiniIsu = { pilih: pilih, hapus: hapus, render: render };
})();
