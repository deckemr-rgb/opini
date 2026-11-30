// Interaksi umum Opini. CSP: script-src 'self' — tanpa eval, tanpa atribut event inline.
(function () {
  'use strict';
  var d = document.documentElement;

  if (window.htmx) {
    window.htmx.config.allowEval = false;
    window.htmx.config.allowScriptTags = false;
    window.htmx.config.includeIndicatorStyles = false;
  }

  function simpan(k, v) { try { window.localStorage.setItem(k, v); } catch (e) { /* mode privat */ } }

  // ---- Alpine (build CSP): semua komponen didaftarkan di sini; atribut hanya berisi nama. ----
  document.addEventListener('alpine:init', function () {
    var Alpine = window.Alpine;
    // Rentang tanggal: tampilkan input since/until hanya saat "Kustom".
    Alpine.data('rentangTanggal', function () {
      return {
        kustom: false,
        pilih: function () {
          this.kustom = this.$el.value === 'custom';
          var span = this.$root.querySelector('[data-range-custom]');
          if (span) span.hidden = !this.kustom;
        }
      };
    });
    // Panel lipat (buka/tutup) untuk gelombang berikutnya.
    Alpine.data('lipat', function () {
      return {
        buka: false,
        toggle: function () { this.buka = !this.buka; }
      };
    });
  });

  // ---- Tema, efek kaca, sidebar ----
  function gantiTema() {
    var gelap = !d.classList.contains('dark');
    d.classList.toggle('dark', gelap);
    simpan('tema', gelap ? 'gelap' : 'terang');
    document.dispatchEvent(new CustomEvent('tema:ganti', { detail: { gelap: gelap } }));
  }
  function gantiKaca() {
    var hemat = !d.classList.contains('glass-lite');
    d.classList.toggle('glass-lite', hemat);
    simpan('kaca', hemat ? 'hemat' : 'penuh');
  }
  function ciut(btn) {
    var c = !d.classList.contains('sidebar-ciut');
    d.classList.toggle('sidebar-ciut', c);
    simpan('sidebar', c ? 'ciut' : 'buka');
    if (btn) btn.setAttribute('aria-pressed', c ? 'true' : 'false');
  }

  // ---- Lightbox YouTube (facade): iframe dibuat HANYA setelah klik. ----
  var YT_ID = /^[A-Za-z0-9_-]{6,20}$/;
  var lastFocus = null;
  function bukaYouTube(id, asli) {
    var box = document.getElementById('yt-lightbox');
    var frame = document.getElementById('yt-frame');
    if (!box || !frame || !YT_ID.test(id)) return false;
    var f = document.createElement('iframe');
    f.setAttribute('referrerpolicy', 'strict-origin-when-cross-origin');
    f.setAttribute('allow', 'autoplay; encrypted-media; picture-in-picture');
    f.setAttribute('allowfullscreen', '');
    f.title = 'Video YouTube';
    f.src = 'https://www.youtube-nocookie.com/embed/' + encodeURIComponent(id) + '?autoplay=1&rel=0';
    frame.replaceChildren(f);
    var a = document.getElementById('yt-asli');
    if (a && /^https?:\/\//.test(asli)) a.href = asli;
    lastFocus = document.activeElement;
    box.hidden = false;
    var tutup = box.querySelector('[data-action="tutup-lightbox"]');
    if (tutup) tutup.focus();
    return true;
  }
  function tutupYouTube() {
    var box = document.getElementById('yt-lightbox');
    var frame = document.getElementById('yt-frame');
    if (!box || box.hidden) return;
    if (frame) frame.replaceChildren();
    box.hidden = true;
    if (lastFocus && lastFocus.focus) lastFocus.focus();
  }

  function geser(trackId, arah) {
    var t = document.getElementById(trackId);
    if (!t) return;
    t.scrollBy({ left: arah * Math.max(180, t.clientWidth * 0.8), behavior: 'smooth' });
  }

  var SEL = '[data-action],[data-yt-id],[data-carousel-prev],[data-carousel-next]';
  document.addEventListener('click', function (e) {
    var el = e.target && e.target.closest ? e.target.closest(SEL) : null;
    if (!el) {
      var box = document.getElementById('yt-lightbox');
      if (box && !box.hidden && e.target === box) tutupYouTube();
      return;
    }
    if (el.hasAttribute('data-yt-id')) {
      if (bukaYouTube(el.getAttribute('data-yt-id'), el.getAttribute('href') || '')) e.preventDefault();
      return;
    }
    if (el.hasAttribute('data-carousel-prev')) { geser(el.getAttribute('data-carousel-prev'), -1); return; }
    if (el.hasAttribute('data-carousel-next')) { geser(el.getAttribute('data-carousel-next'), 1); return; }
    var aksi = el.getAttribute('data-action');
    if (aksi === 'tema') gantiTema();
    else if (aksi === 'kaca') gantiKaca();
    else if (aksi === 'ciut') ciut(el);
    else if (aksi === 'refresh') window.location.reload();
    else if (aksi === 'tutup-lightbox') tutupYouTube();
    else if (aksi === 'tutup-notif') {
      var n = el.closest('.notif');
      if (n) n.remove();
    } else if (aksi === 'simpan' || aksi === 'catatan') {
      // Diteruskan sebagai event agar fitur Koleksi/Catatan (gelombang berikutnya) bisa menangani.
      el.dispatchEvent(new CustomEvent('opini:' + aksi, { bubbles: true, detail: { post: el.getAttribute('data-post') } }));
    }
  });

  document.addEventListener('keydown', function (e) {
    if (e.key === 'Escape') { tutupYouTube(); return; }
    var t = e.target;
    if (t && t.classList && t.classList.contains('carousel-track') && (e.key === 'ArrowLeft' || e.key === 'ArrowRight')) {
      e.preventDefault();
      geser(t.id, e.key === 'ArrowLeft' ? -1 : 1);
    }
  });

  // Slider target per kanal → tampilkan nilai.
  document.addEventListener('input', function (e) {
    var t = e.target;
    if (!t || t.type !== 'range' || !t.name) return;
    var out = document.querySelector('output[data-for="' + t.name.replace(/[^a-z0-9_]/gi, '') + '"]');
    if (out) out.textContent = t.value;
  });

  // Sinkronkan aria-pressed tombol ciut dengan state awal dari theme.js.
  function awal() {
    var b = document.querySelector('[data-action="ciut"]');
    if (b) b.setAttribute('aria-pressed', d.classList.contains('sidebar-ciut') ? 'true' : 'false');
  }
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', awal);
  else awal();
})();
