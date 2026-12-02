// Jalankan: node --test tests/js/isu.test.mjs
// isu.js (klaster isu halaman Pencarian) di DOM tiruan minimal: render chip dari stats.issues (textContent,
// tanpa innerHTML), klik isu memanggil htmx.ajax ke /api/search/{sid}/isu/{id}, klik ulang menghapus filter.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';

const src = readFileSync(new URL('../../web/static/js/isu.js', import.meta.url), 'utf8');

class El {
  constructor(tag) { this.tagName = tag; this.attrs = {}; this.children = []; this.textContent = ''; this.hidden = false; this.className = ''; }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  getAttribute(k) { return k in this.attrs ? this.attrs[k] : null; }
  appendChild(c) { if (c.isFrag) { this.children.push(...c.children); } else { this.children.push(c); } c.parent = this; return c; }
  replaceChildren(...cs) { this.children = []; cs.forEach((c) => this.appendChild(c)); }
  set innerHTML(_) { throw new Error('innerHTML tidak boleh dipakai'); }
  all() { return this.children.flatMap((c) => [c, ...c.all()]); }
  closest(sel) {
    const m = /^\[([a-z-]+)\]$/.exec(sel);
    for (let e = this; e; e = e.parent) if (m && e.getAttribute(m[1]) !== null) return e;
    return null;
  }
}

function env(sid) {
  const card = new El('section'); card.setAttribute('data-isu-card', ''); card.setAttribute('data-sid', sid);
  const list = new El('ul'); list.setAttribute('data-isu-list', '');
  const sub = new El('p'); sub.setAttribute('data-isu-sub', '');
  const panel = new El('section'); panel.hidden = true;
  const cards = new El('div'); cards.appendChild(new El('div'));
  const listeners = {};
  const calls = [];
  const byAttr = { '[data-isu-card]': card, '[data-isu-list]': list, '[data-isu-sub]': sub };
  const document = {
    querySelector: (s) => byAttr[s] || null,
    querySelectorAll: (s) => (s === '[data-isu-id]' ? list.all().filter((e) => e.getAttribute('data-isu-id') !== null) : []),
    getElementById: (id) => ({ 'isu-filter': panel, 'isu-cards': cards }[id] || null),
    createElement: (t) => new El(t),
    createDocumentFragment: () => { const f = new El('#frag'); f.isFrag = true; return f; },
    addEventListener: (n, f) => { listeners[n] = f; },
  };
  const window = { htmx: { ajax: (m, url, o) => { calls.push([m, url, o.target]); return Promise.resolve(); } } };
  vm.runInNewContext(src, { window, document, JSON, Number, String, Array });
  return { window, list, sub, panel, cards, listeners, calls };
}

const SID = '6f1c2c0e-1111-4a2b-9c3d-0123456789ab';

test('render chip dari stats.issues memakai textContent', () => {
  const e = env(SID);
  e.window.OpiniIsu.render({ issues: [{ id: 5, label: '<img src=x onerror=alert(1)>', n: 12 }, { id: 9, label: 'Banjir', n: 3 }, null], issues_pending: 4, issues_active: true });
  const btns = e.list.all().filter((x) => x.tagName === 'button');
  assert.equal(btns.length, 2);
  assert.equal(btns[0].getAttribute('data-isu-id'), '5');
  assert.equal(btns[0].children[0].textContent, '<img src=x onerror=alert(1)>');
  assert.equal(btns[0].children[1].textContent, '12');
  assert.match(e.sub.textContent, /4 post menunggu embedding/);
});

test('klik isu memfilter kartu; klik ulang menghapus filter', () => {
  const e = env(SID);
  e.window.OpiniIsu.render({ issues: [{ id: 5, label: 'PPN', n: 2 }], issues_active: true });
  const btn = e.list.all().find((x) => x.tagName === 'button');
  e.listeners.click({ target: btn.children[0] });
  assert.deepEqual(e.calls, [['GET', `/api/search/${SID}/isu/5`, '#isu-cards']]);
  assert.equal(e.panel.hidden, false);
  assert.equal(btn.getAttribute('aria-pressed'), 'true');
  e.listeners.click({ target: btn });
  assert.equal(e.calls.length, 1);
  assert.equal(e.panel.hidden, true);
  assert.equal(e.cards.children.length, 0);
  assert.equal(btn.getAttribute('aria-pressed'), 'false');
});

test('klik batang chart klaster memakai data.isu', () => {
  const e = env(SID);
  e.listeners['chart:klik']({ detail: { id: 'klaster', data: { value: 3, isu: 7 } } });
  e.listeners['chart:klik']({ detail: { id: 'domain', data: { isu: 8 } } });
  assert.deepEqual(e.calls.map((c) => c[1]), [`/api/search/${SID}/isu/7`]);
});

test('sid tidak valid tidak memanggil server', () => {
  const e = env('../../etc');
  e.window.OpiniIsu.pilih(3);
  assert.equal(e.calls.length, 0);
});
