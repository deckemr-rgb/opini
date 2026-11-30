// Formatter angka & tanggal Indonesia — port 1:1 dari internal/web/format.go.
// Diuji bersama Go dengan testdata/format_cases.json (tests/js/format.test.mjs).
// Rentang aman: |n| ≤ Number.MAX_SAFE_INTEGER.
(function (root) {
  'use strict';
  var BULAN = ['Jan', 'Feb', 'Mar', 'Apr', 'Mei', 'Jun', 'Jul', 'Agu', 'Sep', 'Okt', 'Nov', 'Des'];
  var WIB_MS = 7 * 3600 * 1000;

  function pad2(n) { return n < 10 ? '0' + n : String(n); }

  function toMs(t) {
    if (t instanceof Date) return t.getTime();
    if (typeof t === 'number') return t;
    return new Date(t).getTime();
  }

  // FormatPenuh: 1834 → "1.834".
  function formatPenuh(n) {
    n = Math.trunc(Number(n) || 0);
    var neg = n < 0;
    var d = String(Math.abs(n));
    var out = neg ? '-' : '';
    for (var i = 0; i < d.length; i++) {
      if (i > 0 && (d.length - i) % 3 === 0) out += '.';
      out += d.charAt(i);
    }
    return out;
  }

  // FormatRingkas: 999 → "999", 3400 → "3,4rb", 1,2jt, 1,2M. Desimal dipotong (truncate).
  function formatRingkas(n) {
    n = Math.trunc(Number(n) || 0);
    if (n < 0) return '-' + formatRingkas(-n);
    var unit, suf;
    if (n < 1e3) return String(n);
    else if (n < 1e6) { unit = 1e3; suf = 'rb'; }
    else if (n < 1e9) { unit = 1e6; suf = 'jt'; }
    else { unit = 1e9; suf = 'M'; }
    var whole = Math.floor(n / unit);
    var tenth = Math.floor((n % unit) / (unit / 10));
    var s = formatPenuh(whole);
    if (tenth > 0) s += ',' + tenth;
    return s + suf;
  }

  // FormatTanggalBadge → "1 Okt 26" (WIB).
  function formatTanggalBadge(t) {
    var d = new Date(toMs(t) + WIB_MS);
    return d.getUTCDate() + ' ' + BULAN[d.getUTCMonth()] + ' ' + pad2(d.getUTCFullYear() % 100);
  }

  function hariKalender(ms) { return Math.floor((ms + WIB_MS) / 86400000); }

  // FormatRelatif → "baru saja", "5 mnt", "2 jam", "kemarin", "3 hari", lalu tanggal badge.
  function formatRelatif(t, now) {
    var tm = toMs(t), nm = now === undefined ? Date.now() : toMs(now);
    var d = nm - tm;
    if (d < 60000) return 'baru saja';
    if (d < 3600000) return Math.floor(d / 60000) + ' mnt';
    if (d < 86400000) return Math.floor(d / 3600000) + ' jam';
    var days = hariKalender(nm) - hariKalender(tm);
    if (days <= 1) return 'kemarin';
    if (days < 7) return days + ' hari';
    return formatTanggalBadge(tm);
  }

  // FormatDurasi detik → "12:03" / "1:02:03".
  function formatDurasi(detik) {
    detik = Math.trunc(Number(detik) || 0);
    if (detik < 0) detik = 0;
    var h = Math.floor(detik / 3600), m = Math.floor((detik % 3600) / 60), s = detik % 60;
    if (h > 0) return h + ':' + pad2(m) + ':' + pad2(s);
    return m + ':' + pad2(s);
  }

  var api = {
    formatRingkas: formatRingkas,
    formatPenuh: formatPenuh,
    formatTanggalBadge: formatTanggalBadge,
    formatRelatif: formatRelatif,
    formatDurasi: formatDurasi
  };
  root.OpiniFormat = api;
  if (typeof module === 'object' && module && module.exports) module.exports = api;
})(typeof window !== 'undefined' ? window : globalThis);
