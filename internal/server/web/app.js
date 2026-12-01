'use strict';
const $ = id => document.getElementById(id);
const el = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text != null) e.textContent = text; return e; };
let items = [], shown = [], cur = 0, timer = 0, wasActive = false, limit = 150, counts = [], sites = [], taste = null, base = null, conf = null, last = null, toastTimer = 0, view = '';
const openText = new Map(), scroll = {}, picked = new Set();

// what this browser remembers; the page works without
const mem = (() => { try { return JSON.parse(localStorage.getItem('view')) || {}; } catch { return {}; } })();
function remember(k, v) { mem[k] = v; try { localStorage.setItem('view', JSON.stringify(mem)); } catch { /* not kept */ } }
const FILTERS = ['new', 'all', 'love', 'rated', 'owned'];
let filter = FILTERS.includes(mem.filter) ? mem.filter : 'new';
if (['fit', 'source', 'artist'].includes(mem.sort)) $('sort').value = mem.sort;

async function api(method, path, body, raw) {
  const r = await fetch(path, { method, headers: { 'X-Trueffel': '1' }, body: raw || (body === undefined ? undefined : JSON.stringify(body)) })
    .catch(() => { throw new Error('trüffel does not answer. Is it running?'); });
  let v;
  try { v = await r.json(); } catch { throw new Error(r.status + ' ' + r.statusText); }
  if (!r.ok) throw new Error(v.error || r.statusText);
  return v;
}
function fail(e) { $('error').firstChild.textContent = e ? e.message || String(e) : ''; $('error').hidden = !e; }
const run = f => async (...a) => { fail(); try { await f(...a); } catch (e) { fail(e); } };
$('errClose').onclick = () => fail();

// Best fits: the top 15 % of an issue, and everything hand-picked.
const best = i => i.picked || i.fit >= 0.85;
const pct = i => i.fit < 0 ? (i.picked ? 'pick' : '') : Math.round(i.fit * 100);
const in_ = {
  new: i => best(i) && !i.rating && !i.owns, all: () => true, love: i => i.rating === 'love',
  rated: i => !!i.rating, owned: i => i.owns,
};
const bySource = (a, b) => a.startsWith('Picks') - b.startsWith('Picks') || b.localeCompare(a, 'en', { numeric: true });

// Karma searches and keeps wishes; choosing and downloading is done there.
const karma = { on: false, url: '', error: '', wishes: new Set() };
async function loadKarma() {
  const k = await api('GET', 'api/karma');
  Object.assign(karma, k, { wishes: new Set(k.wishes) });
  $('karmaKeys').hidden = !karma.on;
}
function toast(t) {
  last = null;
  $('undo').hidden = true;
  $('toast').firstChild.textContent = t;
  $('toast').hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { $('toast').hidden = true; }, 5000);
}
const karmaSearch = run(async i => {
  // opened at once, later the browser would block it
  const tab = open('about:blank');
  try {
    const { url } = await api('POST', `api/items/${i.id}/karma/search`);
    if (!tab) { location.href = url; return; }
    tab.opener = null;
    tab.location.replace(url);
  } catch (e) { tab?.close(); throw e; }
});
const karmaWish = run(async i => {
  const { query } = await api('POST', `api/items/${i.id}/karma/wish`);
  karma.wishes.add(query);
  draw(true);
  toast(`${i.name}: on Karma's wishlist`);
});

async function load() {
  [items] = await Promise.all([api('GET', 'api/items'), loadKarma()]);
  const sources = [...new Set(items.map(i => i.source))].sort(bySource);
  const withText = new Set(items.filter(i => i.hasText).map(i => i.source));
  for (const [id, keep] of [['source', () => true], ['scoreSource', s => withText.has(s)]]) {
    const old = $(id).value || (id === 'source' ? mem.source : '');
    $(id).replaceChildren(new Option('All sources', ''), ...sources.filter(keep).map(s => new Option(s, s)));
    if ([...$(id).options].some(o => o.value === old)) $(id).value = old;
  }
  also.clear();
  for (const i of items) also.set(i.key, [...(also.get(i.key) || []), i.source]);
  draw(true);
  drawLinks();
  if (conf) drawSites();
}

function pick(f) {
  const q = $('q').value.trim().toLowerCase(), src = $('source').value;
  let r = items.filter(i => (!src || i.source === src) && in_[f](i) &&
    (!q || (i.name + ' ' + i.artist + ' ' + i.album + ' ' + i.blurb).toLowerCase().includes(q)));
  if (!src && f !== 'all') { const seen = new Set(); r = r.filter(i => !seen.has(i.key) && seen.add(i.key)); }
  return r;
}

function draw(keep) {
  const at = keep && shown[cur] ? shown[cur].id : 0, src = $('source').value;
  for (const b of $('filter').children) {
    const f = b.dataset.f, on = f === filter, r = pick(f);
    b.classList.toggle('on', on);
    b.setAttribute('aria-pressed', on);
    b.lastElementChild.textContent = r.length;
    if (on) shown = r;
  }
  if ($('sort').value === 'artist') shown.sort((a, b) => a.name.localeCompare(b.name) || a.album.localeCompare(b.album));
  if ($('sort').value === 'source') shown.sort((a, b) => bySource(a.source, b.source));
  $('rescore').hidden = !!src && !items.some(i => i.source === src && i.hasText);
  const k = shown.findIndex(i => i.id === at);
  cur = k >= 0 ? k : Math.max(0, Math.min(keep ? cur : 0, shown.length - 1));
  if (!keep) limit = 150;
  limit = Math.max(limit, cur + 20);
  const rows = shown.slice(0, limit).flatMap((i, n) => !wall ? [row(i, n)] : wallOpen && n === cur ? [tile(i, n), row(i, n)] : [tile(i, n)]);
  $('rows').className = wall ? 'wall' : '';
  document.body.classList.toggle('wide', wall && view === 'releases');
  $('layout').textContent = wall ? 'list' : 'covers';
  if (!rows.length) rows.push(empty());
  if (shown.length > limit) {
    const b = el('button', 'more', `Show more (${shown.length - limit} left)`);
    b.onclick = () => { limit += 150; draw(true); };
    rows.push(b);
  }
  $('rows').replaceChildren(...rows);
  glow();
}
function empty() {
  const p = el('p', 'empty');
  if (!items.length) {
    const a = el('a', '', 'Update');
    a.href = '#update';
    p.append('No reviews yet. Get some under ', a, '.');
  } else if ($('q').value.trim()) p.append('Nothing found.');
  else p.append({ new: 'No best fits left. Score a source or rate less harshly.', love: 'Nothing loved yet.', rated: 'Nothing rated yet.', owned: 'Nothing here is in the collection.', all: 'Nothing here.' }[filter]);
  return p;
}

// Covers. The server looks them up once and keeps them.
const noCover = new Set(), tints = new Map(), also = new Map();
const hue = i => { let h = 0; for (const c of i.key) h = (h * 31 + c.charCodeAt(0)) % 360; return h; };
function art(i, box) {
  const a = el('div', 'art');
  a.style.setProperty('--ph', `oklch(0.6 0.09 ${hue(i)})`);
  const blank = () => {
    a.classList.add('none');
    a.querySelector('img')?.remove();
    a.prepend(el('span', '', i.name.replace(/^the /i, '').split(/[\s\/-]+/).map(w => (/[\p{L}\d]/u.exec(w) || [''])[0]).join('').slice(0, 2).toUpperCase()));
    box.style.setProperty('--tint', `oklch(0.6 0.09 ${hue(i)})`);
  };
  if (noCover.has(i.key)) { blank(); return a; }
  const m = el('img');
  m.alt = '';
  m.loading = 'lazy';
  m.decoding = 'async';
  m.onload = () => {
    m.className = 'ok';
    if (!tints.has(i.key)) tints.set(i.key, tint(m));
    box.style.setProperty('--tint', tints.get(i.key));
    if (shown[cur] === i) glow();
  };
  m.onerror = () => { noCover.add(i.key); blank(); };
  if (tints.has(i.key)) box.style.setProperty('--tint', tints.get(i.key));
  m.src = `api/items/${i.id}/cover`;
  a.append(m);
  return a;
}
// tint is the colour of the cover that has the most saturated pixels.
function tint(img) {
  const n = 24, c = el('canvas'), g = c.getContext('2d', { willReadFrequently: true });
  c.width = c.height = n;
  g.drawImage(img, 0, 0, n, n);
  const d = g.getImageData(0, 0, n, n).data, bins = Array.from({ length: 12 }, () => [0, 0, 0, 0]);
  let r = 0, gr = 0, b = 0;
  for (let k = 0; k < d.length; k += 4) {
    const x = d[k], y = d[k + 1], z = d[k + 2], hi = Math.max(x, y, z), lo = Math.min(x, y, z), s = hi - lo;
    r += x; gr += y; b += z;
    if (s < 25) continue;
    const h = hi === x ? ((y - z) / s + 6) % 6 : hi === y ? (z - x) / s + 2 : (x - y) / s + 4;
    const q = bins[Math.floor(h * 2) % 12];
    q[0] += s; q[1] += x * s; q[2] += y * s; q[3] += z * s;
  }
  const q = bins.reduce((a, o) => o[0] > a[0] ? o : a);
  const t = d.length / 4;
  const v = q[0] > 25 * t * 0.06 ? [q[1] / q[0], q[2] / q[0], q[3] / q[0]] : [r / t, gr / t, b / t];
  return `rgb(${v.map(Math.round).join(' ')})`;
}
function glow() {
  const i = shown[cur];
  document.documentElement.style.setProperty('--glow', view === 'releases' && i && (tints.get(i.key) || (noCover.has(i.key) && `oklch(0.6 0.09 ${hue(i)})`)) || 'transparent');
}
function fitOf(i) {
  const f = el('div', 'fit' + (i.fit >= 0.97 ? ' max' : best(i) ? ' hi' : '') + (i.fit < 0 ? ' word' : ''), pct(i));
  f.title = ranksOf(i).join('\n') || (i.fit >= 0 ? 'Matched by rating and tags, no AI' : '');
  return f;
}
const ranksOf = i => Object.entries(i.ranks).sort().map(([b, k]) => `${b}: rank ${k}, score ${i.scores[b]}`);

function tile(i, n) {
  const t = el('button', 'tile ' + i.rating + (n === cur ? ' cur' : '')), a = art(i, t);
  a.append(fitOf(i));
  t.title = i.blurb;
  t.append(a, el('span', 'name', i.name), el('span', 'album', i.album));
  t.onclick = () => { wallOpen = !(wallOpen && cur === n); cur = n; draw(true); document.querySelector('.tile.cur')?.focus({ preventScroll: true }); };
  return t;
}

function row(i, n) {
  const r = el('div', 'row ' + i.rating + (n === cur ? ' cur' : ''));
  const ranks = ranksOf(i);
  const t = el('div', 'body'), head = el('div');
  const more = (also.get(i.key) || []).filter(s => s !== i.source);
  const meta = [i.source + (i.page ? ' p.' + i.page : '') + (more.length ? `, +${more.length} ${more.length === 1 ? 'review' : 'reviews'}` : ''), i.match, i.plays && i.plays + (i.plays === 1 ? ' play' : ' plays'), i.label.split(' • ')[0]];
  head.append(el('span', 'name', i.name), el('span', 'album', i.album));
  if (i.top) head.append(el('span', 'badge top', 'Top of the Ox'));
  if (i.owns || i.owned) head.append(el('span', 'badge', i.owns ? 'in collection' : i.owned + ' owned'));
  const m = el('div', 'meta', meta.filter(Boolean).join(' · '));
  if (more.length) m.title = 'Also in ' + more.join(', ');
  t.append(head, m);
  if (i.blurb) t.append(el('div', 'blurb', i.blurb));
  const ls = el('div', 'links');
  for (const [kind, name] of [['bandcamp', 'Bandcamp'], ['youtube', 'YouTube'], ['review', 'Review']]) {
    const l = i.links[kind];
    if (!l || !/^https?:\/\//.test(l[0])) continue;
    ls.append(anchor(l[0], name + (kind !== 'review' && l[1] && l[1] !== 'album' ? ' ' + l[1] : '')));
  }
  if (!i.links.youtube) ls.append(anchor('https://www.youtube.com/results?search_query=' + encodeURIComponent(i.name + ' ' + i.album), 'search YouTube'));
  if (karma.on) {
    const b = el('button', 'act', 'Karma'), wished = karma.wishes.has(i.query), a = el('button', 'act', wished ? 'on wishlist' : 'wish');
    b.title = 'Search in Karma (key: s)';
    b.onclick = ev => { ev.stopPropagation(); cur = n; mark(); karmaSearch(i); };
    a.title = 'Karma keeps searching for it (key: a)';
    a.disabled = wished;
    a.onclick = ev => { ev.stopPropagation(); cur = n; karmaWish(i); };
    ls.append(b, a);
  }
  if (i.hasText) {
    const b = el('button', '', openText.has(i.id) ? 'hide review' : i.open ? (i.source.startsWith('Visions') ? 'read opening' : 'read (cut off)') : 'read');
    b.setAttribute('aria-expanded', openText.has(i.id));
    b.onclick = ev => { ev.stopPropagation(); cur = n; toggleText(i); };
    ls.append(b);
  }
  t.append(ls);
  const rate = el('div', 'rate');
  for (const v of ['love', 'meh', 'no', 'heard']) {
    const b = el('button', i.rating === v ? 'on' : '', v);
    b.setAttribute('aria-pressed', i.rating === v);
    b.title = 'Key: ' + v[0];
    b.onclick = ev => { ev.stopPropagation(); cur = n; setRating(i, i.rating === v ? '' : v); };
    rate.append(b);
  }
  const side = el('div', 'side');
  side.append(fitOf(i), rate);
  r.append(art(i, r), t, side);
  if (openText.has(i.id)) {
    const x = el('div', 'text', openText.get(i.id));
    if (ranks.length) x.append(el('span', 'ranks', ranks.join(' · ')));
    r.append(x);
  }
  r.onclick = ev => { if (!ev.target.closest('a')) { cur = n; mark(); } };
  return r;
}
function anchor(href, text) { const a = el('a', '', text); a.href = href; a.target = '_blank'; a.rel = 'noopener noreferrer'; return a; }
const firstLink = i => row(i, cur).querySelector('.links a');
function mark(into) {
  if (wall && wallOpen) draw(true);
  [...document.querySelectorAll(wall ? '.tile' : '.row')].forEach((r, n) => r.classList.toggle('cur', n === cur));
  if (into) document.querySelector(wall ? '.tile.cur' : '.row.cur')?.scrollIntoView({ block: 'nearest' });
  glow();
}
let wall = mem.layout === 'wall', wallOpen = false;
function setLayout(w) { wall = w; wallOpen = false; remember('layout', w ? 'wall' : 'list'); draw(true); mark(true); }
$('layout').onclick = () => setLayout(!wall);
async function putRating(i, v) {
  await api('PUT', `api/items/${i.id}/rating`, { rating: v });
  for (const o of items) if (o.key === i.key) o.rating = v;
  draw(true);
  mark(true);
}
const setRating = run(async (i, v) => {
  const old = i.rating;
  if (old === v) return;
  await putRating(i, v);
  last = { i, old };
  $('undo').hidden = false;
  $('toast').firstChild.textContent = `${i.name}: ${v || 'rating cleared'}`;
  $('toast').hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { $('toast').hidden = true; }, 7000);
});
const undo = run(async () => {
  if (!last) return;
  const { i, old } = last;
  last = null;
  $('toast').hidden = true;
  await putRating(i, old);
  const k = shown.findIndex(o => o.id === i.id);
  if (k >= 0) { cur = k; mark(true); }
});
$('undo').onclick = undo;
const toggleText = run(async i => {
  if (openText.has(i.id)) openText.delete(i.id);
  else openText.set(i.id, (await api('GET', `api/items/${i.id}/text`)).text);
  draw(true);
});

document.addEventListener('keydown', ev => {
  if (ev.ctrlKey || ev.altKey || ev.metaKey || view !== 'releases' || /^(INPUT|TEXTAREA|SELECT)$/.test(ev.target.tagName)) return;
  const i = shown[cur];
  if (ev.key === 'Enter' && /^(BUTTON|A)$/.test(ev.target.tagName)) return;
  const rate = { l: 'love', m: 'meh', n: 'no', h: 'heard', u: '' };
  if (ev.key === 'j' || ev.key === 'k') {
    cur = Math.max(0, Math.min(shown.length - 1, cur + (ev.key === 'j' ? 1 : -1)));
    if (cur >= limit) draw(true);
    mark(true);
  } else if (i && Object.hasOwn(rate, ev.key)) setRating(i, rate[ev.key]);
  else if (ev.key === 'z') undo();
  else if (i && karma.on && ev.key === 's') karmaSearch(i);
  else if (i && karma.on && ev.key === 'a') { if (!karma.wishes.has(i.query)) karmaWish(i); }
  else if (ev.key === 'w') setLayout(!wall);
  else if (i && ev.key === 'o') (document.querySelector('.row.cur .links a') || wall && firstLink(i))?.click();
  else if (wall && ev.key === 'Enter') { wallOpen = !wallOpen; draw(true); } else if (i && ev.key === 'Enter' && i.hasText) toggleText(i);
  else if (ev.key === '/') $('q').focus();
  else return;
  ev.preventDefault();
});
$('q').oninput = () => draw();
$('q').onkeydown = ev => { if (ev.key === 'Escape') { $('q').value = ''; draw(); $('q').blur(); } else if (ev.key === 'Enter') $('q').blur(); };
$('source').onchange = () => { remember('source', $('source').value); draw(); };
$('sort').onchange = () => { remember('sort', $('sort').value); draw(); };
$('filter').onclick = ev => { const b = ev.target.closest('button'); if (b) { filter = b.dataset.f; remember('filter', filter); draw(); scrollTo(0, 0); } };

const VIEWS = ['releases', 'update', 'settings'];
const show = run(async () => {
  const v = VIEWS.includes(location.hash.slice(1)) ? location.hash.slice(1) : 'releases';
  if (v === view) return;
  if (view) scroll[view] = oldY;
  view = v;
  for (const x of VIEWS) $('view-' + x).hidden = x !== v;
  for (const a of $('tabs').children) {
    const on = a.hash === '#' + v;
    a.classList.toggle('on', on);
    if (on) a.setAttribute('aria-current', 'page'); else a.removeAttribute('aria-current');
  }
  $('toast').hidden = true;
  document.body.classList.toggle('wide', wall && v === 'releases');
  glow();
  if (v !== 'releases') await loadConf();
  scrollTo(0, scroll[v] || 0);
});
// the browser scrolls before hashchange, so the position is kept while scrolling
let oldY = 0;
addEventListener('scrollend', () => { oldY = scrollY; });
$('tabs').addEventListener('click', () => { oldY = scrollY; });
addEventListener('hashchange', show);

async function loadConf() {
  [conf, counts, sites, taste] = await Promise.all(['settings', 'score', 'sites', 'taste'].map(x => api('GET', 'api/' + x)));
  drawTaste();
  drawSources();
  drawKarma();
  if (!dirty()) $('profile').value = base = conf.settings.profile;
  markDirty();
  drawModels();
  drawTools();
  drawSites();
  drawPrograms();
}

// Update
const PROGRAMS = { pdftohtml: 'Ox PDFs, package poppler', 'yt-dlp': 'YouTube links' };
const usable = b => conf.programs[b] && (b !== 'ollama' || conf.settings['model.ollama']);
const usual = () => conf.settings.tools.split(',').filter(usable);
function drawTools() {
  if (!picked.size) for (const b of usual()) picked.add(b);
  $('tools').replaceChildren(...conf.backends.map(b => {
    const l = el('div', 'line'), lab = el('label'), c = el('input');
    c.type = 'checkbox'; c.value = b; c.disabled = !usable(b); c.checked = picked.has(b) && !c.disabled;
    c.onchange = () => { if (c.checked) picked.add(b); else picked.delete(b); drawCounts(); };
    lab.append(c, ' ' + b);
    l.append(lab, el('span', 'note'));
    return l;
  }));
  drawCounts();
}
function drawCounts() {
  if (!conf) return;
  const src = $('scoreSource').value, mode = $('mode').value;
  let n = 0, used = 0;
  for (const l of $('tools').children) {
    const c = l.querySelector('input'), t = { all: 0, missing: 0, outdated: 0 };
    for (const x of counts) if (x.backend === c.value && (!src || x.source === src)) for (const k in t) t[k] += x[k];
    const old = t.outdated - t.missing;
    l.lastChild.textContent = c.disabled ? (c.value !== 'ollama' ? 'not installed' : conf.programs.ollama ? 'choose a model under Settings' : 'not running') : t.missing === t.all ? 'not used yet' : [t.missing ? t.missing + ' new' : 'nothing new', old && old + ' outdated'].filter(Boolean).join(', ');
    if (c.checked) { n += t[mode]; used++; }
  }
  $('doScore').textContent = !used ? 'Choose a tool' : n ? `Score ${n.toLocaleString('en')} ${n === 1 ? 'review' : 'reviews'}` + (used > 1 ? ` with ${used} tools` : '') : 'Nothing to score';
  $('doScore').disabled = !n;
}
function todoLinks() { return items.filter(i => best(i) && !i.linked); }
function drawLinks() {
  const n = todoLinks().length;
  $('linkSection').hidden = !n;
  $('doLinks').textContent = `Find links for ${Math.min(n, 80)} best ${n === 1 ? 'fit' : 'fits'}`;
}
$('scoreSource').onchange = $('mode').onchange = () => drawCounts();
$('rescore').onclick = run(async () => {
  $('scoreSource').value = $('source').value;
  $('mode').value = 'all';
  oldY = scrollY;
  location.hash = 'update';
  await show();
  $('doScore').focus();
});
$('pdf').onchange = () => {
  const f = $('pdf').files[0];
  $('pdfPick').hidden = !f;
  if (!f) return;
  $('pdfName').textContent = f.name;
  $('issue').value = (/(\d{2,4})/.exec(f.name) || [])[1] || '';
  if (!$('issue').value) $('issue').focus();
};
const start = (b, f) => { b.onclick = run(async () => { b.disabled = true; try { await f(); } finally { b.disabled = false; } await poll(); }); };
start($('doImport'), async () => {
  const f = $('pdf').files[0];
  if (!f) throw new Error('Choose a PDF file first.');
  if (!/^\d{1,4}$/.test($('issue').value.trim())) throw new Error('Enter the issue number.');
  await api('POST', 'api/import?issue=' + encodeURIComponent($('issue').value.trim()), undefined, f);
  $('pdf').value = '';
  $('pdfPick').hidden = true;
});
start($('doRead'), () => api('POST', 'api/fetch', {}));
// Adding a site: look at it, show what was understood, add it.
const probe = run(async titles => {
  const url = $('siteUrl').value.trim();
  if (!url) return;
  const b = $('probe').querySelector('button');
  b.disabled = true;
  $('probeNote').textContent = 'looking for reviews';
  try { drawPreview(await api('POST', 'api/sites/probe', { url, titles })); } finally { b.disabled = false; $('probeNote').textContent = ''; }
});
$('probe').onsubmit = ev => { ev.preventDefault(); $('preview').hidden = true; probe([]); };
function drawPreview(p) {
  const f = p.feed, box = $('preview'), form = el('div', 'setup'), list = el('ul'), acts = el('div', 'line');
  const pair = (label, value) => {
    const l = el('label', 'pair'), t = el('input');
    t.type = 'text'; t.value = value; t.spellcheck = false;
    l.append(el('span', '', label), t);
    form.append(l);
    return t;
  };
  const name = pair('Name', f.name), title = pair('Titles look like', (f.titles || []).join('  ;  '));
  title.title = '{artist} and {album} stand for the names, {*} for any text. Several forms are separated by ;';
  const forms = () => title.value.split(';').map(s => s.trim()).filter(Boolean);
  title.onchange = () => probe(forms());
  for (const r of p.rows.slice(0, 8)) {
    const li = el('li', r.artist ? '' : 'no');
    if (r.artist) li.append(el('b', '', r.artist), r.album); else li.textContent = r.title;
    list.append(li);
  }
  const add = el('button', 'main', 'Add');
  add.type = 'button';
  add.disabled = !p.found || !f.noAI && p.chars < 300;
  add.onclick = run(async () => {
    await api('POST', 'api/sites', { ...f, name: name.value.trim(), titles: forms() });
    box.hidden = true;
    $('siteUrl').value = '';
    await loadConf();
    await poll();
  });
  const swap = el('button', '', 'Swap artist and album'), no = el('button', '', 'Cancel');
  swap.onclick = () => probe(forms().map(t => t.replace(/\{(artist|album)\}/g, (_, k) => k === 'artist' ? '{album}' : '{artist}')));
  swap.hidden = !p.found;
  no.onclick = () => { box.hidden = true; };
  acts.append(add, swap, no, el('span', 'note', `${p.found} of ${p.rows.length} recognised`));
  box.replaceChildren(form, list);
  if (p.note) box.append(el('p', 'hint', p.note));
  box.append(acts);
  box.hidden = false;
}
const when = t => {
  const d = new Date(t), days = Math.round((new Date().setHours(0, 0, 0, 0) - new Date(d).setHours(0, 0, 0, 0)) / 864e5);
  const time = d.toLocaleTimeString('de-DE', { hour: '2-digit', minute: '2-digit' });
  return days === 0 ? 'today ' + time : days === 1 ? 'yesterday ' + time : d.toLocaleDateString('de-DE');
};
function drawSites() {
  const out = sites.map(x => {
    const lab = el('label'), c = el('input');
    c.type = 'checkbox'; c.checked = x.on;
    c.onchange = run(async () => {
      x.on = c.checked;
      await save({ 'sites.off': sites.filter(s => !s.on).map(s => s.id).join(',') });
    });
    const n = items.filter(i => i.source === x.name || i.source.startsWith(x.name + ' ')).length;
    lab.title = [x.id !== 'ox' && n + ' reviews', x.last ? 'read ' + when(x.last) : 'not read yet', x.note].filter(Boolean).join(', ');
    lab.append(c, ' ' + x.name);
    if (!x.own) return lab;
    const d = el('div', 'own'), b = el('button', '', '×');
    b.title = `Remove ${x.name}. Its reviews stay.`;
    b.setAttribute('aria-label', 'Remove ' + x.name);
    b.onclick = run(async () => { await api('DELETE', 'api/sites/' + x.id); await loadConf(); });
    d.append(lab, b);
    return d;
  });
  for (const x of sites) if (x.on && x.error) out.push(el('div', 'note warn bad', x.name + ': ' + x.error));
  $('siteList').replaceChildren(...out);
  const last = sites.filter(x => x.on && x.last).map(x => x.last).sort().pop();
  $('readNote').textContent = last ? 'last read ' + when(last) : 'not read yet';
  $('daily').checked = conf.settings['sites.daily'] !== 'off';
}
$('daily').onchange = run(async () => { await save({ 'sites.daily': $('daily').checked ? '' : 'off' }); });
start($('doScore'), () => api('POST', 'api/score', { source: $('scoreSource').value, backends: [...$('tools').querySelectorAll('input:checked')].map(c => c.value), mode: $('mode').value }));
start($('doLinks'), () => api('POST', 'api/links', { ids: todoLinks().slice(0, 80).map(i => i.id) }));

// Settings
const SOURCES = [
  ['lastfm', 'Last.fm', [['lastfm.user', 'User']], 'API key'],
  ['melody', 'melody', [['melody.addr', 'Address']], 'Password'],
  ['mpd', 'MPD', [['mpd.addr', 'Address']], 'Password'],
  ['subsonic', 'Subsonic', [['subsonic.url', 'URL'], ['subsonic.user', 'User']], 'Password'],
];
const opened = new Set();
const save = async o => { await api('PUT', 'api/settings', o); Object.assign(conf.settings, o); };
function input(k, empty) {
  const t = el('input'), env = conf.env[k];
  t.type = 'text'; t.spellcheck = false;
  t.value = conf.settings[k] || '';
  t.placeholder = env ? `${env[1]} (from ${env[0]})` : empty || '';
  t.onchange = run(async () => { await save({ [k]: t.value.trim() }); });
  return t;
}
function drawTaste() {
  const t = $('taste'), f = el('div', 'facts');
  const fact = (n, what) => { const s = el('span'); s.append(el('b', '', n.toLocaleString('en')), what); f.append(s); };
  t.replaceChildren();
  if (!taste.artists) { t.append(el('p', 'hint', 'Nothing known yet. Connect a music source below, or describe your taste in the notes.')); return; }
  fact(taste.artists, 'artists');
  if (taste.plays) fact(taste.plays, 'plays');
  if (taste.albums) fact(taste.albums, 'albums owned');
  const b = el('div', 'bars'), max = Math.max(...taste.top.map(x => x.n));
  for (const x of taste.top) {
    const d = el('div');
    d.style.setProperty('--w', 100 * x.n / max + '%');
    d.append(el('span', '', x.name), el('span', 'n', x.n.toLocaleString('en')));
    b.append(d);
  }
  t.append(f, b);
}
function drawSources() {
  $('sources').replaceChildren(...SOURCES.map(([id, name, fields, kind]) => {
    const box = el('div', 'source'), top = el('div', 'top'), acts = el('div', 'line');
    const synced = conf.settings['synced.' + id], has = k => conf.settings[k] || conf.env[k];
    const ready = fields.every(([k]) => has(k)), from = conf.secrets[id];
    const scripted = id === 'lastfm' && !from;
    if (ready && !scripted) {
      const s = el('button', '', synced ? 'Sync' : 'Connect');
      start(s, () => api('POST', 'api/sync', { source: id }));
      acts.append(s);
    }
    const e = el('button', '', opened.has(id) ? 'Close' : ready ? 'Edit' : 'Set up');
    e.setAttribute('aria-expanded', opened.has(id));
    e.onclick = () => { if (!opened.delete(id)) opened.add(id); drawSources(); };
    acts.append(e);
    top.append(el('span', 'what' + (synced ? '' : ' off'), name), el('span', 'note', synced || 'not connected'), acts);
    box.append(top);
    if (!opened.has(id)) return box;
    const form = el('div', 'setup');
    const pair = (label, t, ...more) => { const l = el('label', 'pair'); l.append(el('span', '', label), t, ...more); form.append(l); };
    for (const [k, label] of fields) pair(label, input(k));
    const p = el('input');
    p.type = 'password'; p.autocomplete = 'off';
    p.disabled = from.startsWith('$');
    p.placeholder = p.disabled ? 'from ' + from.slice(1) : from ? 'saved' : id === 'lastfm' ? 'only with Last.fm Pro' : 'none';
    p.title = from && !p.disabled ? 'Saved in ' + from : 'Kept in a file only you can read: ' + conf.configDir;
    p.onchange = run(async () => { if (p.value) { await api('PUT', 'api/secret/' + id, { value: p.value }); p.value = ''; await loadConf(); } });
    const rm = [];
    if (conf.ownSecret[id]) {
      const b = el('button', '', 'remove');
      b.onclick = run(async () => { await api('DELETE', 'api/secret/' + id); await loadConf(); });
      rm.push(b);
    }
    pair(kind, p, ...rm);
    if (id === 'lastfm') {
      const h = el('div', 'hint'), a = el('a', '', 'userscript'), u = conf.settings['lastfm.user'];
      a.href = 'trueffel.user.js';
      h.append('Without Pro: install the ', a, ' (needs Violentmonkey or Tampermonkey), then open the pages of ', u ? anchor('https://www.last.fm/user/' + encodeURIComponent(u) + '/library/artists', 'your library') : 'your library', '. trüffel reads each page you look at.');
      form.append(h);
    }
    if (synced) {
      const l = el('div', 'line'), b = el('button', '', 'Remove its data from trüffel');
      b.onclick = run(async () => { await api('DELETE', 'api/history/' + id); await load(); await loadConf(); });
      l.append(b);
      form.append(l);
    }
    box.append(form);
    return box;
  }));
}
let karmaOpen = false;
function drawKarma() {
  const box = el('div', 'source'), top = el('div', 'top'), acts = el('div', 'line'), from = conf.secrets.karma;
  const flip = async m => { await api(m, 'api/karma'); await loadKarma(); drawKarma(); draw(true); };
  if (!karma.on) {
    const b = el('button', '', 'Connect');
    b.onclick = run(() => flip('POST'));
    acts.append(b);
  }
  const e = el('button', '', karmaOpen ? 'Close' : 'Edit');
  e.setAttribute('aria-expanded', karmaOpen);
  e.onclick = () => { karmaOpen = !karmaOpen; drawKarma(); };
  acts.append(e);
  top.append(el('span', 'what' + (karma.on ? '' : ' off'), 'Karma'), el('span', 'note' + (karma.error ? ' warn' : ''), karma.error || (karma.on ? 'connected' : 'not connected')), acts);
  box.append(top);
  if (karmaOpen) {
    const form = el('div', 'setup');
    const pair = (label, t, ...more) => { const l = el('label', 'pair'); l.append(el('span', '', label), t, ...more); form.append(l); };
    pair('Address', input('karma.url', karma.url));
    const p = el('input'), rm = [];
    p.type = 'password'; p.autocomplete = 'off';
    p.disabled = from.startsWith('$');
    p.placeholder = p.disabled ? 'from ' + from.slice(1) : from ? 'saved' : 'asks karmad on this machine';
    p.title = 'karmad token prints it';
    p.onchange = run(async () => { if (p.value) { await api('PUT', 'api/secret/karma', { value: p.value }); p.value = ''; await loadConf(); } });
    if (conf.ownSecret.karma) {
      const b = el('button', '', 'remove');
      b.onclick = run(async () => { await api('DELETE', 'api/secret/karma'); await loadConf(); });
      rm.push(b);
    }
    pair('Token', p, ...rm);
    const lab = el('label', 'line'), c = el('input');
    c.type = 'checkbox'; c.checked = conf.settings['karma.lossless'] === 'on';
    c.onchange = run(async () => { await save({ 'karma.lossless': c.checked ? 'on' : '' }); });
    lab.append(c, 'wish for lossless files only');
    form.append(lab);
    if (karma.on) {
      const l = el('div', 'line'), b = el('button', '', 'Disconnect');
      b.onclick = run(() => flip('DELETE'));
      l.append(b);
      form.append(l);
    }
    box.append(form);
  }
  $('karma').replaceChildren(box);
}
const dirty = () => base !== null && $('profile').value !== base;
function markDirty() { $('profileBar').hidden = !dirty(); }
$('profile').oninput = markDirty;
$('resetProfile').onclick = () => { $('profile').value = base; markDirty(); };
$('saveProfile').onclick = run(async () => {
  await save({ profile: $('profile').value });
  base = $('profile').value;
  markDirty();
  counts = await api('GET', 'api/score');
  drawCounts();
});
addEventListener('beforeunload', ev => { if (dirty()) ev.preventDefault(); });
function drawModels() {
  $('models').replaceChildren(...conf.backends.map(b => {
    const f = el('div', 'field'), box = el('div'), l = el('div', 'line'), local = b === 'ollama';
    box.append(l);
    f.append(el('span', 'what', b), box);
    if (local && conf.programs[b]) {
      const t = el('select'), v = conf.settings['model.ollama'];
      t.setAttribute('aria-label', 'Ollama model');
      t.append(new Option('choose a model', ''), ...conf.ollamaModels.map(m => new Option(m, m)));
      if (v && !conf.ollamaModels.includes(v)) t.append(new Option(v + ' (not installed)', v));
      t.value = v;
      t.onchange = run(async () => { await save({ 'model.ollama': t.value }); drawModels(); drawTools(); });
      l.append(t);
    } else if (!local && conf.programs[b]) {
      const t = input('model.' + b, 'default model');
      t.size = 28;
      t.setAttribute('aria-label', b + ' model');
      l.append(t);
    } else l.append(el('span', 'note', local ? 'not running' : 'not installed'));
    if (usable(b)) {
      const lab = el('label'), c = el('input');
      c.type = 'checkbox'; c.value = b; c.checked = conf.settings.tools.split(',').includes(b);
      c.onchange = run(async () => {
        await save({ tools: [...$('models').querySelectorAll('input:checked')].map(x => x.value).join(',') });
        picked.clear();
        drawTools();
      });
      lab.append(c, ' use by default');
      l.append(lab);
    }
    if (local) {
      const t = input('ollama.url', conf.ollamaURL), save1 = t.onchange;
      t.size = 28;
      t.setAttribute('aria-label', 'Ollama address');
      t.onchange = async () => { await save1(); await run(loadConf)(); };
      l.append(t);
      box.append(el('div', 'hint', 'Reviews and taste stay on the Ollama server.'));
    }
    return f;
  }));
}
function drawPrograms() {
  const gone = Object.entries(PROGRAMS).filter(([p]) => !conf.programs[p]);
  $('missing').hidden = !gone.length;
  $('programs').replaceChildren(...gone.map(([p, use]) => {
    const f = el('div', 'field');
    f.append(el('span', 'what', p), el('span', 'note warn', 'needed for ' + use));
    return f;
  }));
}

// Jobs
let active = false;
$('stop').onclick = run(async () => { await api('DELETE', 'api/job'); await poll(); });
async function poll() {
  clearTimeout(timer);
  let j;
  try { j = await api('GET', 'api/job'); } catch (e) { fail(e); timer = setTimeout(poll, 5000); return; }
  active = j.active;
  $('jobbar').hidden = !j.name;
  $('jobbar').classList.toggle('bad', !j.active && !!j.error);
  $('stop').textContent = j.active ? 'stop' : 'dismiss';
  $('progress').hidden = !j.active;
  if (j.total) { $('progress').max = j.total; $('progress').value = j.done; } else $('progress').removeAttribute('value');
  $('job').textContent = j.active ? [j.name, j.total ? `${j.done}/${j.total}` : '', j.status].filter(Boolean).join(' ') : `${j.name}: ${j.error || j.status || 'done'}`;
  if (j.active) {
    wasActive = true;
    timer = setTimeout(poll, 1500);
  } else if (wasActive) {
    wasActive = false;
    run(async () => { await load(); if (view !== 'releases') await loadConf(); })();
  }
}
show();
run(load)();
poll();
