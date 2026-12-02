// Grafik ECharts Opini. Tema dibangun dari token CSS (getComputedStyle), init setelah document.fonts.ready.
// Keamanan: SEMUA formatter tooltip (HTML) memakai echarts.format.encodeHTML. Label sumbu/legend
// digambar di canvas (bukan HTML) sehingga tidak di-escape — encodeHTML di sana justru menampilkan
// entitas mentah (&lt;b&gt;). Tabel dibangun via DOM (textContent).
// Performa: chart yang tidak terlihat (IntersectionObserver) tidak di-update; update tertunda
// diterapkan saat chart terlihat.
(function () {
  'use strict';
  if (!window.echarts) return;
  var echarts = window.echarts;
  var enc = echarts.format.encodeHTML;
  var root = document.documentElement;
  var KANAL = {
    news: 'Berita', youtube: 'YouTube', x: 'X', threads: 'Threads', tiktok: 'TikTok', instagram: 'Instagram',
    facebook: 'Facebook', telegram: 'Telegram', kaskus: 'Kaskus', playstore: 'Play Store'
  };
  var HARI = ['Sen', 'Sel', 'Rab', 'Kam', 'Jum', 'Sab', 'Min'];
  // Tipe entitas NER (model cahya, label NERGrit/OntoNotes) → nama tampilan.
  var TIPE_ENTITAS = {
    PER: 'Orang', ORG: 'Organisasi', NOR: 'Lembaga/politik', GPE: 'Wilayah', LOC: 'Lokasi', FAC: 'Fasilitas',
    EVT: 'Peristiwa', LAW: 'Hukum/aturan', PRD: 'Produk', WOA: 'Karya', REG: 'Agama'
  };
  // Plugin UMD echarts-wordcloud mendaftarkan diri sebagai window['echarts-wordcloud'].
  var awanKata = !!window['echarts-wordcloud'];
  var reduce = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;

  var items = {};   // id -> {el, chart, visible, pending}
  var last = null;  // stats terakhir
  var ready = false;

  function tok(name) { return getComputedStyle(root).getPropertyValue(name).trim(); }
  // Ubah #rgb/#rrggbb/#rrggbbaa → rgba() agar aman untuk semua parser warna.
  function rgba(c) {
    if (!c || c.charAt(0) !== '#') return c;
    var h = c.slice(1);
    if (h.length === 3 || h.length === 4) h = h.split('').map(function (x) { return x + x; }).join('');
    var r = parseInt(h.slice(0, 2), 16), g = parseInt(h.slice(2, 4), 16), b = parseInt(h.slice(4, 6), 16);
    var a = h.length === 8 ? parseInt(h.slice(6, 8), 16) / 255 : 1;
    return 'rgba(' + r + ',' + g + ',' + b + ',' + a.toFixed(3) + ')';
  }
  function themeName() { return root.classList.contains('dark') ? 'opini-dark' : 'opini-light'; }
  function palette() {
    return ['--chart-1', '--chart-2', '--chart-3', '--chart-4', '--chart-5'].map(function (n) { return rgba(tok(n)); });
  }

  function buildTheme() {
    var fg = rgba(tok('--foreground')), muted = rgba(tok('--muted-foreground')), border = rgba(tok('--border'));
    var font = getComputedStyle(document.body).fontFamily;
    var axis = {
      axisLine: { lineStyle: { color: border } }, axisTick: { lineStyle: { color: border } },
      axisLabel: { color: muted, fontFamily: font }, splitLine: { lineStyle: { color: border } }
    };
    return {
      color: palette(),
      backgroundColor: 'transparent',
      textStyle: { fontFamily: font, color: fg },
      legend: { textStyle: { color: muted, fontFamily: font } },
      tooltip: {
        backgroundColor: rgba(tok('--glass-bg-strong')),
        borderColor: rgba(tok('--glass-border')),
        borderWidth: 1,
        textStyle: { color: fg, fontFamily: font, fontSize: 12 },
        extraCssText: 'backdrop-filter:blur(16px) saturate(160%);-webkit-backdrop-filter:blur(16px) saturate(160%);border-radius:12px;box-shadow:0 8px 32px rgba(15,23,42,.12);'
      },
      categoryAxis: axis, valueAxis: axis, timeAxis: axis
    };
  }
  function registerTheme() { echarts.registerTheme(themeName(), buildTheme()); }

  function fmt(n) { return window.OpiniFormat ? window.OpiniFormat.formatPenuh(n) : String(n); }
  function label(k) { return KANAL[k] || String(k); }
  function pairs(a) { return Array.isArray(a) ? a.filter(function (p) { return Array.isArray(p) && p.length >= 2; }) : []; }
  function jam(t) { var s = String(t); return s.length >= 16 ? s.slice(5, 10).replace('-', '/') + ' ' + s.slice(11, 16) : s; }
  function pct(v) { return Math.round((Number(v) || 0) * 100); }

  // Tooltip bar/line generik: semua label di-escape.
  function tipAxis(ps) {
    if (!Array.isArray(ps)) ps = [ps];
    var out = '<b>' + enc(String(ps[0] ? ps[0].axisValueLabel || ps[0].name : '')) + '</b>';
    ps.forEach(function (p) {
      out += '<br/>' + p.marker + enc(String(p.seriesName || '')) + ': <b>' + enc(fmt(Array.isArray(p.value) ? p.value[p.value.length - 1] : p.value)) + '</b>';
    });
    return out;
  }
  function barH(rows, name) {
    rows = rows.slice(0, 15).reverse();
    return {
      grid: { left: 8, right: 16, top: 8, bottom: 8, containLabel: true },
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' }, formatter: tipAxis },
      xAxis: { type: 'value', axisLabel: { formatter: function (v) { return window.OpiniFormat ? window.OpiniFormat.formatRingkas(v) : String(v); } } },
      yAxis: { type: 'category', data: rows.map(function (r) { return String(r[0]); }), axisLabel: { formatter: function (v) { return String(v); } } },
      series: [{ name: name, type: 'bar', data: rows.map(function (r) { return Number(r[1]) || 0; }), barMaxWidth: 16, itemStyle: { borderRadius: [0, 6, 6, 0] } }]
    };
  }

  // Pembangun opsi + baris tabel per chart.
  var builders = {
    volume: function (s) {
      var by = s.timeline_by_channel;
      var series = [], xs = [];
      if (by && typeof by === 'object' && Object.keys(by).length) {
        var set = {};
        Object.keys(by).forEach(function (k) { pairs(by[k]).forEach(function (p) { set[p[0]] = 1; }); });
        xs = Object.keys(set).sort();
        Object.keys(by).forEach(function (k) {
          var m = {}; pairs(by[k]).forEach(function (p) { m[p[0]] = Number(p[1]) || 0; });
          series.push({ name: label(k), type: 'line', stack: 'total', areaStyle: { opacity: 0.35 }, smooth: true, showSymbol: false, data: xs.map(function (x) { return m[x] || 0; }) });
        });
      } else {
        var tl = pairs(s.timeline);
        xs = tl.map(function (p) { return p[0]; });
        series.push({ name: 'Total', type: 'line', areaStyle: { opacity: 0.35 }, smooth: true, showSymbol: false, data: tl.map(function (p) { return Number(p[1]) || 0; }) });
      }
      return {
        option: {
          grid: { left: 8, right: 16, top: 32, bottom: 8, containLabel: true },
          legend: { top: 0, type: 'scroll', formatter: function (n) { return String(n); } },
          tooltip: { trigger: 'axis', formatter: tipAxis },
          xAxis: { type: 'category', boundaryGap: false, data: xs.map(jam), axisLabel: { formatter: function (v) { return String(v); } } },
          yAxis: { type: 'value' },
          series: series
        },
        table: { head: ['Waktu'].concat(series.map(function (x) { return x.name; })), rows: xs.map(function (x, i) { return [jam(x)].concat(series.map(function (se) { return fmt(se.data[i]); })); }) }
      };
    },
    sentimen: function (s) {
      var st = s.sentiment || {};
      var c = palette();
      var warna = { pos: '#10b981', neu: '#94a3b8', neg: c[0] };
      var nama = { pos: 'Positif', neu: 'Netral', neg: 'Negatif' };
      var pie = ['pos', 'neu', 'neg'].map(function (k) { return { name: nama[k], value: pct(st[k]), itemStyle: { color: warna[k] } }; });
      var by = s.sentiment_by_channel || {};
      var ks = Object.keys(by);
      var series = [{
        name: 'Sentimen', type: 'pie', radius: ['45%', '70%'], center: ks.length ? ['22%', '55%'] : ['50%', '55%'],
        label: { show: false }, data: pie,
        tooltip: { formatter: function (p) { return p.marker + enc(String(p.name)) + ': <b>' + enc(String(p.value)) + '%</b>'; } }
      }];
      ['pos', 'neu', 'neg'].forEach(function (k) {
        if (!ks.length) return;
        series.push({ name: nama[k], type: 'bar', stack: 's', xAxisIndex: 0, yAxisIndex: 0, barMaxWidth: 14, itemStyle: { color: warna[k] }, data: ks.map(function (ch) { return pct(by[ch][k]); }) });
      });
      var opt = {
        legend: { top: 0, data: ['Positif', 'Netral', 'Negatif'], formatter: function (n) { return String(n); } },
        tooltip: { trigger: 'item', formatter: function (p) { return p.marker + enc(String(p.seriesName === 'Sentimen' ? p.name : p.name + ' · ' + p.seriesName)) + ': <b>' + enc(String(p.value)) + '%</b>'; } },
        series: series
      };
      if (ks.length) {
        opt.grid = { left: '45%', right: 12, top: 32, bottom: 8, containLabel: true };
        opt.xAxis = { type: 'value', max: 100, axisLabel: { formatter: function (v) { return String(v) + '%'; } } };
        opt.yAxis = { type: 'category', data: ks.map(label), axisLabel: { formatter: function (v) { return String(v); } } };
      }
      var rows = [['Semua', pct(st.pos) + '%', pct(st.neu) + '%', pct(st.neg) + '%']];
      ks.forEach(function (ch) { rows.push([label(ch), pct(by[ch].pos) + '%', pct(by[ch].neu) + '%', pct(by[ch].neg) + '%']); });
      if (st.pending) rows.push(['Menunggu analisis', fmt(st.pending), '', '']);
      return { option: opt, table: { head: ['Kanal', 'Positif', 'Netral', 'Negatif'], rows: rows } };
    },
    // Emosi (M3): selama model multihead belum dipasang (status belum_tersedia) atau label masih antre
    // (menunggu), kanvas menampilkan keterangan, bukan grafik kosong. setOption tanpa notMerge: opsi
    // bar menyembunyikan judul keterangan secara eksplisit.
    emosi: function (s) {
      var e = s.emotion || {};
      var nama = { anger: 'Marah', fear: 'Takut', happy: 'Senang', love: 'Cinta', sadness: 'Sedih' };
      var status = e.status || 'belum_tersedia';
      if (status !== 'tersedia') {
        var teks = status === 'menunggu' ? 'Emosi sedang dianalisis' : 'Emosi belum tersedia';
        var sub = status === 'menunggu' ? fmt(Number(e.pending) || 0) + ' post menunggu analisis' : 'Model fine-tune emosi belum dipasang';
        return {
          option: { title: { show: true, text: teks, subtext: sub, left: 'center', top: 'middle', textStyle: { fontSize: 14 } } },
          table: { head: ['Emosi', 'Status'], rows: [['Semua', teks + ' — ' + sub]] }
        };
      }
      var counts = e.counts && typeof e.counts === 'object' ? e.counts : {};
      var share = e.share && typeof e.share === 'object' ? e.share : {};
      var ks = Object.keys(counts).sort(function (a, b) { return (Number(counts[b]) || 0) - (Number(counts[a]) || 0); });
      var opt = barH(ks.map(function (k) { return [nama[k] || String(k), Number(counts[k]) || 0]; }), 'Post');
      opt.title = { show: false };
      var rows = ks.map(function (k) { return [nama[k] || String(k), fmt(Number(counts[k]) || 0), pct(share[k]) + '%']; });
      if (e.pending) rows.push(['Menunggu analisis', fmt(Number(e.pending) || 0), '']);
      return { option: opt, table: { head: ['Emosi', 'Post', 'Porsi'], rows: rows } };
    },
    kanal: function (s) {
      var by = s.by_channel || {};
      var rows = Object.keys(by).map(function (k) { return [label(k), Number(by[k]) || 0]; }).sort(function (a, b) { return b[1] - a[1]; });
      return { option: barH(rows, 'Hasil'), table: { head: ['Kanal', 'Hasil'], rows: rows.map(function (r) { return [r[0], fmt(r[1])]; }) } };
    },
    // Kata/frasa: word cloud (echarts-wordcloud 2.1.0, teruji dengan ECharts 6.1.0) di kiri + bar n-gram
    // 10 teratas di kanan. Tanpa plugin → bar saja (lebar penuh).
    kata: function (s) {
      var r = pairs(s.top_terms);
      var tabel = { head: ['Kata', 'Frekuensi'], rows: r.map(function (x) { return [String(x[0]), fmt(x[1])]; }) };
      if (!awanKata || !r.length) return { option: barH(r, 'Frekuensi'), table: tabel };
      var opt = barH(r.slice(0, 10), 'Frekuensi');
      var c = palette();
      opt.grid.left = '52%';
      opt.tooltip = { trigger: 'item', formatter: function (p) { return p.marker + enc(String(p.name)) + ': <b>' + enc(fmt(p.value)) + '</b>'; } };
      opt.series.push({
        name: 'Awan kata', type: 'wordCloud', left: 0, top: 0, width: '50%', height: '100%',
        shape: 'circle', sizeRange: [11, 30], rotationRange: [0, 0], gridSize: 6, drawOutOfBound: false,
        layoutAnimation: !reduce,
        textStyle: { fontFamily: getComputedStyle(document.body).fontFamily, fontWeight: 700, color: function (p) { return c[p.dataIndex % c.length]; } },
        emphasis: { focus: 'self' },
        // nama digambar di canvas (bukan HTML); tooltip di-escape lewat formatter di atas
        data: r.slice(0, 60).map(function (x) { return { name: String(x[0]), value: Number(x[1]) || 0 }; })
      });
      return { option: opt, table: tabel };
    },
    // Klaster isu (M4): bar horizontal isu teratas sesi; klik batang → event chart:klik (isu.js memfilter kartu).
    klaster: function (s) {
      var is = Array.isArray(s.issues) ? s.issues.filter(function (x) { return x && typeof x === 'object'; }) : [];
      var rows = is.slice(0, 12).map(function (x) { return [String(x.label || ''), Number(x.n) || 0, Number(x.id) || 0]; });
      var opt = barH(rows, 'Post');
      var rev = rows.slice(0, 15).reverse();
      opt.series[0].data = rev.map(function (r) { return { value: r[1], isu: r[2] }; });
      opt.series[0].cursor = 'pointer';
      return { option: opt, table: { head: ['Isu', 'Post'], rows: rows.map(function (r) { return [r[0], fmt(r[1])]; }) } };
    },
    hashtag: function (s) { var r = pairs(s.top_hashtags); return { option: barH(r, 'Frekuensi'), table: { head: ['Hashtag', 'Frekuensi'], rows: r.map(function (x) { return [String(x[0]), fmt(x[1])]; }) } }; },
    // Entitas teratas (M3, NER): bar diwarnai per tipe; tabel Entitas/Tipe/Post. Tanpa top_entities_typed
    // (stats lama) → bar polos dari top_entities.
    entitas: function (s) {
      var typed = Array.isArray(s.top_entities_typed) ? s.top_entities_typed.filter(function (e) { return e && typeof e === 'object'; }) : [];
      if (!typed.length) {
        var r = pairs(s.top_entities);
        return { option: barH(r, 'Post'), table: { head: ['Entitas', 'Post'], rows: r.map(function (x) { return [String(x[0]), fmt(x[1])]; }) } };
      }
      var c = palette();
      var tipe = [];
      typed.forEach(function (e) { var t = String(e.type || ''); if (tipe.indexOf(t) < 0) tipe.push(t); });
      var rows = typed.slice(0, 15).reverse();
      var opt = barH(rows.map(function (e) { return [String(e.name || ''), Number(e.n) || 0]; }), 'Post');
      opt.series[0].data = rows.map(function (e) {
        return { value: Number(e.n) || 0, itemStyle: { color: c[tipe.indexOf(String(e.type || '')) % c.length] } };
      });
      opt.tooltip = {
        trigger: 'axis', axisPointer: { type: 'shadow' },
        formatter: function (ps) {
          var p = Array.isArray(ps) ? ps[0] : ps;
          var e = rows[p ? p.dataIndex : -1] || {};
          return '<b>' + enc(String(e.name || '')) + '</b><br/>' + enc(TIPE_ENTITAS[e.type] || String(e.type || '')) + ': <b>' + enc(fmt(e.n)) + '</b> post';
        }
      };
      var cak = Number(s.entity_coverage);
      var tabel = { head: ['Entitas', 'Tipe', 'Post'], rows: typed.map(function (e) { return [String(e.name || ''), TIPE_ENTITAS[e.type] || String(e.type || ''), fmt(e.n)]; }) };
      if (cak > 0 && cak < 1) tabel.rows.push(['Post sudah dianalisis NER', '', pct(cak) + '%']);
      return { option: opt, table: tabel };
    },
    domain: function (s) { var r = pairs(s.top_domains); return { option: barH(r, 'Post'), table: { head: ['Domain', 'Post'], rows: r.map(function (x) { return [String(x[0]), fmt(x[1])]; }) } }; },
    jam: function (s) {
      var h = Array.isArray(s.hours) ? s.hours.filter(function (x) { return Array.isArray(x) && x.length >= 3; }) : [];
      var max = h.reduce(function (m, x) { return Math.max(m, Number(x[2]) || 0); }, 1);
      var c = palette();
      return {
        option: {
          grid: { left: 8, right: 8, top: 8, bottom: 40, containLabel: true },
          tooltip: { formatter: function (p) { var v = p.value || []; return enc(HARI[v[1]] || '') + ' ' + enc(String(v[0])) + '.00: <b>' + enc(fmt(v[2])) + '</b>'; } },
          xAxis: { type: 'category', data: Array.from({ length: 24 }, function (_, i) { return String(i); }), splitArea: { show: true } },
          yAxis: { type: 'category', data: HARI, splitArea: { show: true } },
          visualMap: { min: 0, max: max, calculable: false, orient: 'horizontal', left: 'center', bottom: 0, itemHeight: 80, inRange: { color: [rgba(tok('--accent')), c[0]] }, textStyle: { color: rgba(tok('--muted-foreground')) } },
          series: [{ name: 'Post', type: 'heatmap', data: h.map(function (x) { return [Number(x[1]), Number(x[0]), Number(x[2]) || 0]; }) }]
        },
        table: { head: ['Hari', 'Jam', 'Post'], rows: h.map(function (x) { return [HARI[x[0]] || String(x[0]), String(x[1]) + '.00', fmt(x[2])]; }) }
      };
    }
  };

  function build(id, s) {
    var b = builders[id];
    if (!b || !s) return null;
    try { return b(s); } catch (e) { console.warn('chart ' + id + ': data tidak valid'); return null; }
  }

  function apply(id) {
    var it = items[id];
    if (!it || !last) return;
    var r = build(id, last);
    it.pending = false;
    if (!r) return;
    it.table = r.table;
    // Data sama dengan render terakhir → lewati setOption (hemat CPU; word cloud tidak ditata ulang).
    var sig = JSON.stringify(r.table);
    if (sig === it.sig) return;
    it.sig = sig;
    it.chart.setOption(r.option, { lazyUpdate: true });
    var wrap = document.querySelector('[data-chart-table-for="' + id + '"]');
    if (wrap && !wrap.hidden) renderTable(wrap, r.table);
  }

  function renderTable(wrap, t) {
    var table = document.createElement('table');
    table.className = 'chart-table';
    var thead = document.createElement('thead');
    var tr = document.createElement('tr');
    (t ? t.head : []).forEach(function (h) { var th = document.createElement('th'); th.scope = 'col'; th.textContent = String(h); tr.appendChild(th); });
    thead.appendChild(tr);
    table.appendChild(thead);
    var tbody = document.createElement('tbody');
    (t ? t.rows : []).forEach(function (row) {
      var r = document.createElement('tr');
      row.forEach(function (c) { var td = document.createElement('td'); td.textContent = c == null ? '' : String(c); r.appendChild(td); });
      tbody.appendChild(r);
    });
    table.appendChild(tbody);
    wrap.replaceChildren(table);
  }

  var io = 'IntersectionObserver' in window ? new IntersectionObserver(function (entries) {
    entries.forEach(function (en) {
      var id = en.target.getAttribute('data-chart');
      var it = items[id];
      if (!it) return;
      it.visible = en.isIntersecting;
      if (it.visible && it.pending) apply(id);
    });
  }, { rootMargin: '100px' }) : null;

  var ro = 'ResizeObserver' in window ? new ResizeObserver(function (entries) {
    entries.forEach(function (en) { var it = items[en.target.getAttribute('data-chart')]; if (it) it.chart.resize(); });
  }) : null;

  function init() {
    registerTheme();
    document.querySelectorAll('[data-chart]').forEach(function (el) {
      var id = el.getAttribute('data-chart');
      if (items[id]) return;
      items[id] = { el: el, chart: echarts.init(el, themeName(), { renderer: 'canvas' }), visible: !io, pending: true };
      items[id].chart.on('click', function (p) {
        el.dispatchEvent(new CustomEvent('chart:klik', { bubbles: true, detail: { id: id, name: p.name, data: p.data } }));
      });
      if (io) io.observe(el);
      if (ro) ro.observe(el);
    });
    ready = true;
    var awal = document.getElementById('stats-awal');
    if (awal) {
      try { update(JSON.parse(awal.textContent)); } catch (e) { console.warn('stats awal tidak valid'); }
    } else if (last) {
      update(last);
    }
  }

  // update(stats): simpan, terapkan ke chart yang terlihat, tandai sisanya tertunda.
  // normalisasi bentuk stats backend (w2-kontrak) ke bentuk yang dipakai builder:
  // - timeline boleh {"series":{"news":[[ts,n]]}} → timeline_by_channel (+ timeline total)
  // - sentiment boleh hitungan (pos/neu/neg > 1) → pecahan
  // - hours boleh memakai ISODOW 1..7 (Sen=1) → indeks 0..6
  function normalize(s) {
    var out = {};
    Object.keys(s).forEach(function (k) { out[k] = s[k]; });
    var tl = s.timeline;
    if (tl && !Array.isArray(tl) && typeof tl === 'object') {
      var ser = tl.series && typeof tl.series === 'object' ? tl.series : tl;
      out.timeline_by_channel = ser;
      var tot = {};
      Object.keys(ser).forEach(function (k) { pairs(ser[k]).forEach(function (p) { tot[p[0]] = (tot[p[0]] || 0) + (Number(p[1]) || 0); }); });
      out.timeline = Object.keys(tot).sort().map(function (t) { return [t, tot[t]]; });
    }
    var st = s.sentiment;
    if (st && typeof st === 'object') {
      var p = Number(st.pos) || 0, n = Number(st.neu) || 0, g = Number(st.neg) || 0, sum = p + n + g;
      if (sum > 1.5) out.sentiment = { pos: p / sum, neu: n / sum, neg: g / sum, pending: st.pending };
    }
    if (Array.isArray(s.hours) && s.hours.length) {
      var iso = s.hours.some(function (x) { return Array.isArray(x) && Number(x[0]) === 7; }) ||
        !s.hours.some(function (x) { return Array.isArray(x) && Number(x[0]) === 0; });
      if (iso) out.hours = s.hours.map(function (x) { return Array.isArray(x) ? [Number(x[0]) - 1, x[1], x[2]] : x; });
    }
    return out;
  }

  // update(stats): simpan (setelah normalisasi), terapkan ke chart yang terlihat, tandai sisanya tertunda.
  function update(stats) {
    if (!stats || typeof stats !== 'object') return;
    last = normalize(stats);
    document.dispatchEvent(new CustomEvent('charts:stats', { detail: last }));
    if (!ready) return;
    Object.keys(items).forEach(function (id) {
      var it = items[id];
      if (it.visible) apply(id); else it.pending = true;
    });
  }

  // Tombol "Lihat tabel".
  document.addEventListener('click', function (e) {
    var btn = e.target && e.target.closest ? e.target.closest('[data-chart-table]') : null;
    if (!btn) return;
    var id = btn.getAttribute('data-chart-table');
    var wrap = document.querySelector('[data-chart-table-for="' + id + '"]');
    var box = document.querySelector('[data-chart="' + id + '"]');
    if (!wrap || !box) return;
    var show = wrap.hidden;
    if (show) {
      var it = items[id];
      var t = it && it.table ? it.table : (last ? (build(id, last) || {}).table : null);
      renderTable(wrap, t || { head: [], rows: [] });
    }
    wrap.hidden = !show;
    box.hidden = show;
    btn.setAttribute('aria-expanded', show ? 'true' : 'false');
    btn.lastChild.textContent = show ? ' Lihat grafik' : ' Lihat tabel';
    if (!show && items[id]) items[id].chart.resize();
  });

  // Ganti tema → re-register tema dari token terbaru + setTheme.
  document.addEventListener('tema:ganti', function () {
    registerTheme();
    Object.keys(items).forEach(function (id) {
      var it = items[id];
      it.chart.setTheme(themeName());
      it.sig = null;
      if (last) { if (it.visible) apply(id); else it.pending = true; }
    });
  });

  window.Charts = { update: update, buildTheme: buildTheme };

  var mulai = function () {
    if (document.fonts && document.fonts.ready) document.fonts.ready.then(init, init);
    else init();
  };
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', mulai);
  else mulai();
})();
