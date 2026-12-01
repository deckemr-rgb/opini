package e2e

// injectJS dipasang lewat Page.addScriptToEvaluateOnNewDocument (CDP, tidak terkena CSP halaman) sehingga
// aktif sebelum skrip halaman: pelanggaran CSP, layout-shift, long task, waktu kartu pertama, sampler rAF.
const injectJS = `(function(){
if (window.__e2e) return;
var M = window.__e2e = {csp: [], shifts: [], tasks: [], frames: [], sampling: false, firstCard: 0};
document.addEventListener('securitypolicyviolation', function (e) {
  M.csp.push((e.violatedDirective || '') + ' ' + (e.blockedURI || '') + ' ' + (e.sourceFile || '') + ':' + (e.lineNumber || 0));
}, true);
try { new PerformanceObserver(function (l) { l.getEntries().forEach(function (e) {
  if (!e.hadRecentInput) M.shifts.push({t: e.startTime, v: e.value, s: (e.sources || []).map(function (x) { var n = x.node; if (!n || !n.tagName) return "?"; return n.tagName.toLowerCase() + (n.id ? "#" + n.id : "") + (typeof n.className === "string" && n.className ? "." + n.className.trim().split(/s+/).slice(0, 3).join(".") : "") + " dy=" + Math.round(x.currentRect.y - x.previousRect.y) + " dh=" + Math.round(x.currentRect.height - x.previousRect.height); }).join(" | ")}); }); }).observe({type: 'layout-shift', buffered: true}); } catch (_) {}
try { new PerformanceObserver(function (l) { l.getEntries().forEach(function (e) {
  M.tasks.push({t: e.startTime, d: e.duration}); }); }).observe({type: 'longtask', buffered: true}); } catch (_) {}
var mo = new MutationObserver(function () {
  if (!M.firstCard && document.querySelector('article[id^="card-"]')) { M.firstCard = performance.timeOrigin + performance.now(); mo.disconnect(); }
});
mo.observe(document, {childList: true, subtree: true});
M.startFrames = function () { M.frames = []; M.sampling = true; var last = 0;
  function f(t) { if (!M.sampling) return; if (last) M.frames.push(t - last); last = t; requestAnimationFrame(f); }
  requestAnimationFrame(f); return performance.now(); };
M.stopFrames = function () { M.sampling = false; return performance.now(); };
})();`

// scrollJS menggulir kontainer utama naik-turun selama %d ms sambil mengambil sampel frame.
const scrollJS = `new Promise(function (ok) {
  var M = window.__e2e; var from = M.startFrames();
  var c = [document.scrollingElement].concat([].slice.call(document.querySelectorAll('main, .main, .content, [data-scroll]')));
  var el = c.filter(function (x) { return x && x.scrollHeight > x.clientHeight + 20; })[0] || document.scrollingElement;
  var dir = 1, end = performance.now() + %d;
  function step() {
    if (performance.now() >= end) { var to = M.stopFrames(); el.scrollTop = 0; ok({from: from, to: to, frames: M.frames.slice(0)}); return; }
    el.scrollTop += dir * 24;
    if (el.scrollTop + el.clientHeight >= el.scrollHeight - 2) dir = -1; else if (el.scrollTop <= 0) dir = 1;
    requestAnimationFrame(step);
  }
  requestAnimationFrame(step);
})`

// chartsJS daftar ChartCard aktif ([data-chart]) beserta jumlah seri ECharts (-1 = belum diinisialisasi).
const chartsJS = `(function () { var out = [];
  document.querySelectorAll('[data-chart]').forEach(function (el) {
    var n = -1, t = ''; var c = window.echarts && window.echarts.getInstanceByDom(el);
    if (c) { var o = c.getOption(); n = (o && o.series) ? o.series.length : 0;
      var ti = o && o.title && o.title[0]; if (ti && ti.show !== false && ti.text) t = String(ti.text); }
    out.push({id: el.getAttribute('data-chart'), n: n, title: t}); });
  return out; })()`

// chartsVisitJS menggulir tiap chart ke viewport (IntersectionObserver menerapkan update tertunda).
const chartsVisitJS = `new Promise(function (ok) {
  var els = [].slice.call(document.querySelectorAll('[data-chart]')); var i = 0;
  (function step() { if (i >= els.length) { window.scrollTo(0, 0); var m = document.querySelector('main'); if (m) m.scrollTop = 0; setTimeout(function () { ok(true); }, 500); return; }
    els[i++].scrollIntoView({block: 'center'}); setTimeout(step, 300); })(); })`

// cardsJS kartu di DOM: id, kanal, nama sumber (.author-name), judul (.mtitle), tombol utama (href +
// label), teks, dan HTML luar.
const cardsJS = `[].slice.call(document.querySelectorAll('article[id^="card-"]')).map(function (a) {
  var b = null; [].slice.call(a.querySelectorAll('a')).forEach(function (x) {
    var t = (x.textContent || '').trim(); if (!b && (t.indexOf('Buka Sumber') === 0 || t.indexOf('Tonton') === 0)) b = x; });
  var an = a.querySelector('.author-name'), ti = a.querySelector('.mtitle');
  return {id: a.id, platform: a.getAttribute('data-platform') || '', author: an ? (an.textContent || '').trim() : '',
    title: ti ? (ti.textContent || '').replace(/\s+/g, ' ').trim() : '',
    href: b ? b.getAttribute('href') : '', label: b ? (b.textContent || '').replace(/\s+/g, ' ').trim() : '',
    text: a.textContent || '', html: a.outerHTML}; })`

// axeRunJS menjalankan axe-core (sudah disuntik via CDP) dan mengembalikan pelanggaran serius/kritis.
const axeRunJS = `axe.run(document, {resultTypes: ['violations']}).then(function (r) {
  return r.violations.filter(function (v) { return v.impact === 'serious' || v.impact === 'critical'; })
    .map(function (v) { return v.impact + ':' + v.id + '(' + v.nodes.length + ') ' + v.nodes.slice(0, 2).map(function (n) { return n.target.join(' '); }).join(' | '); }); })`

// sentPollJS (mode --gpu) dipasang setelah kartu pertama: tiap 200 ms mencatat (Date.now) kapan pertama kali
// (a) ≥80% kartu tampil punya chip sentimen pos/neu/neg (bukan "sentimen menyusul"), (b) KPI #kpi-sent bukan
// "menyusul", (c) chart [data-chart="sentimen"] punya ≥1 seri dengan nilai > 0.
const sentPollJS = `(function () {
  var M = window.__e2e = window.__e2e || {}; if (M.sentTimer) return true;
  var S = M.sent = {chips: 0, kpi: 0, chart: 0, n: 0, ok: 0, kpiText: '', chipsAt: [0, 0]};
  function val(d) { return (d && typeof d === 'object') ? d.value : d; }
  function chk() {
    var now = Date.now(), cs = document.querySelectorAll('article[id^="card-"]'), ok = 0;
    cs.forEach(function (c) { if (c.querySelector('.sent-pos, .sent-neu, .sent-neg')) ok++; });
    S.n = cs.length; S.ok = ok;
    if (!S.chips && cs.length > 0 && ok / cs.length >= 0.8) { S.chips = now; S.chipsAt = [ok, cs.length]; }
    var k = document.getElementById('kpi-sent'); S.kpiText = k ? k.textContent.trim() : '';
    if (!S.kpi && S.kpiText && S.kpiText.toLowerCase().indexOf('menyusul') < 0) S.kpi = now;
    var el = document.querySelector('[data-chart="sentimen"]'), c = el && window.echarts && window.echarts.getInstanceByDom(el);
    if (!S.chart && c) { var o = c.getOption() || {};
      if ((o.series || []).some(function (s) { return (s.data || []).some(function (d) { return Number(val(d)) > 0; }); })) S.chart = now; }
  }
  M.sentTimer = setInterval(chk, 200); chk(); return true; })()`

// sentShowJS menggulir chart sentimen ke viewport (update chart tak terlihat ditunda IntersectionObserver).
const sentShowJS = `(function () { var el = document.querySelector('[data-chart="sentimen"]'); if (el) el.scrollIntoView({block: 'center'}); return !!el; })()`

// sentState status poller sentimen (epoch ms; 0 = belum).
type sentState struct {
	Chips   float64 `json:"chips"`
	KPI     float64 `json:"kpi"`
	Chart   float64 `json:"chart"`
	N       int     `json:"n"`
	OK      int     `json:"ok"`
	KPIText string  `json:"kpiText"`
	ChipsAt [2]int  `json:"chipsAt"`
}
