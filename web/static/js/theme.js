// Dimuat SINKRON di <head> sebelum CSS: set tema & efek kaca tanpa flash.
// localStorage.tema = "gelap" | "terang"; localStorage.kaca = "hemat" | "penuh"; localStorage.sidebar = "ciut".
(function () {
  'use strict';
  var d = document.documentElement;
  function get(k) { try { return window.localStorage.getItem(k); } catch (e) { return null; } }
  function mq(q) { try { return window.matchMedia(q).matches; } catch (e) { return false; } }
  var tema = get('tema');
  if (tema === 'gelap' || (tema !== 'terang' && mq('(prefers-color-scheme: dark)'))) d.classList.add('dark');
  var kaca = get('kaca');
  if (kaca === 'hemat' || (kaca !== 'penuh' && (mq('(prefers-reduced-transparency: reduce)') || mq('(prefers-reduced-motion: reduce)')))) {
    d.classList.add('glass-lite');
  }
  if (get('sidebar') === 'ciut') d.classList.add('sidebar-ciut');
})();
