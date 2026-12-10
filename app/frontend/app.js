'use strict';
// Listwright window. Plain JS, no framework. All data comes from the Go side
// (window.go.ui.App.*); nothing here touches a drive. Text from music tags
// and file names is only ever put in the page with textContent (see h()).

const backend = () => window.go && window.go.ui && window.go.ui.App;

// Screens pass optional parts as `cond ? el : null`. The DOM's own append and
// replaceChildren would print those as the text "null", so drop them first.
for (const name of ['append', 'prepend', 'replaceChildren']) {
  const orig = Element.prototype[name];
  Element.prototype[name] = function (...nodes) {
    return orig.apply(this, nodes.filter(n => n != null && n !== false));
  };
}

// Wails attaches window.go shortly after the page loads, so the first calls
// wait for it instead of failing straight away.
let backendReady = null;
function waitBackend(timeoutMs = 5000) {
  if (backend()) return Promise.resolve(backend());
  if (!backendReady) {
    backendReady = new Promise((resolve, reject) => {
      const t0 = Date.now();
      const tick = () => {
        if (backend()) return resolve(backend());
        if (Date.now() - t0 > timeoutMs) {
          backendReady = null;
          return reject('The Listwright backend is not running (open this page through the app).');
        }
        setTimeout(tick, 50);
      };
      tick();
    });
  }
  return backendReady;
}

async function call(name, ...args) {
  const b = await waitBackend();
  return b[name](...args);
}

// h builds an element: h('div', {class:'x', onclick:fn}, child, 'text', ...).
function h(tag, attrs, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === false || v == null) continue;
    if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else if (k === 'class') el.className = v;
    else if (k === 'value') el.value = v;
    else if (k === 'checked' || k === 'disabled' || k === 'hidden' || k === 'selected') el[k] = !!v;
    else el.setAttribute(k, v === true ? '' : v);
  }
  for (const kid of kids.flat()) {
    if (kid == null || kid === false) continue;
    el.append(kid.nodeType ? kid : document.createTextNode(String(kid)));
  }
  return el;
}

const fmt = n => Number(n || 0).toLocaleString('en-US');
function bytes(n) {
  if (!n) return '0 GB';
  const gb = n / 1e9;
  return gb >= 100 ? Math.round(gb) + ' GB' : gb >= 1 ? gb.toFixed(1) + ' GB' : Math.round(n / 1e6) + ' MB';
}
const msg = e => (e && e.message) || String(e);

const state = {
  screen: 'device',
  storages: [],
  root: localStorage.getItem('root') || '',
  info: null,
  settings: null,
  styleSet: false,
  edit: null,     // smart playlist editor: {file, idx, saved}
  plan: null,     // last reviewed plan
  wrote: null,    // result of the last write
  probe: { step: 1, ticks: {}, variants: null, choice: null, saved: false, removed: null },
};

let renderId = 0; // a screen render that finds a newer renderId stops

const SCREENS = [
  ['device', 'Device'],
  ['library', 'Library'],
  ['pclib', 'Library manager'],
  ['smart', 'Smart playlists'],
  ['manual', 'Manual playlists'],
  ['taste', 'From your taste'],
  ['sync', 'Sync music'],
  ['extras', 'Lyrics & art'],
  ['write', 'Write to player'],
  ['mods', 'Mods'],
  ['probe', 'Format probe'],
  ['settings', 'Settings'],
];

function storageName(s) {
  if (s.kind === 'internal') return 'Internal memory';
  if (s.kind === 'microsd') return 'microSD card';
  return s.label || s.root;
}
const current = () => state.storages.find(s => s.root === state.root) || null;

function renderNav() {
  const nav = document.getElementById('nav');
  nav.replaceChildren(...SCREENS.map(([id, label]) =>
    h('button', { class: 'nav' + (state.screen === id ? ' on' : ''), type: 'button', onclick: () => showScreen(id) },
      label,
      id === 'library' && current() ? h('span', { class: 'n' }, fmt(current().tracks)) : null,
      id === 'smart' && state.edit ? h('span', { class: 'n' }, state.edit.file.playlists.length) : null)));
  const c = current();
  const d = deviceFor(c);
  document.getElementById('devsm').replaceChildren(deviceSVG(c ? d.body : 'none', d.colour));
  document.getElementById('cur').textContent = c ? storageName(c) + (c.label ? ' (' + c.label + ')' : '') + '  ' + c.root : (state.root || 'No storage chosen');
}

function showScreen(screen) {
  state.screen = screen;
  renderNav();
  const main = document.getElementById('main');
  const my = ++renderId;
  main.replaceChildren();
  const fn = { device: viewDevice, library: viewLibrary, pclib: viewLibraryManager, smart: viewSmart, manual: viewManual, taste: viewTaste, sync: viewSync, extras: viewExtras, write: viewWrite, mods: viewMods, probe: viewProbe, settings: viewSettings }[screen];
  fn(main, () => my === renderId).catch(e => {
    if (my === renderId) main.replaceChildren(h('div', { class: 'content' }, h('div', { class: 'err', role: 'alert' }, msg(e))));
  });
}

// frame lays out head + content (+ foot) in main and returns the parts.
function frame(main, title, ...headExtras) {
  const head = h('div', { class: 'head' }, h('h2', null, title), h('span', { class: 'sp' }), ...headExtras);
  const content = h('div', { class: 'content' });
  main.replaceChildren(head, content);
  return { head, content };
}

function busy(text) { return h('div', { class: 'busy', role: 'status' }, h('i'), text); }

function needStorage(content) {
  if (current()) return false;
  content.replaceChildren(h('div', { class: 'empty' },
    'No storage chosen. ',
    h('button', { class: 'btn', type: 'button', onclick: () => showScreen('device') }, 'Go to Device')));
  return true;
}

function storagePicker(onchange) {
  if (state.storages.length < 2) return null;
  return h('div', { class: 'seg', role: 'group', 'aria-label': 'Storage' },
    state.storages.map(s => h('button', { type: 'button', class: s.root === state.root ? 'on' : '', onclick: () => { chooseStorage(s.root); onchange(); } }, storageName(s))));
}

function chooseStorage(root) {
  state.root = root;
  try { localStorage.setItem('root', root); } catch (e) { /* storage may be unavailable */ }
  state.plan = null; state.wrote = null;
  renderNav();
}

async function refreshStorages() {
  state.storages = (await call('Storages')) || [];
  if (!state.storages.some(s => s.root === state.root)) state.root = state.storages.length ? state.storages[0].root : '';
  const rv = await call('Rules');
  state.settings = await call('Settings');
  state.styleSet = !!(rv.file && rv.file.style);
  if (!state.edit) state.edit = { file: rv.file, idx: rv.file.playlists.length ? 0 : -1, saved: JSON.stringify(rv.file) };
  renderNav();
}

/* ---------------------------------------------------------------- Device */

async function viewDevice(main, live) {
  const rescan = h('button', { class: 'btn', type: 'button', onclick: () => showScreen('device') }, 'Rescan');
  const pick = h('button', { class: 'btn', type: 'button', onclick: async () => {
    try { const s = await call('PickFolder'); if (s) { await refreshStorages(); chooseStorage(s.root); showScreen('device'); } } catch (e) { alert(msg(e)); }
  } }, 'Pick folder…');
  const { head, content } = frame(main, 'Looking for players…', rescan, pick);
  content.append(busy('Reading the drives'));
  await refreshStorages();
  if (!live()) return;
  const ss = state.storages;
  head.querySelector('h2').textContent = ss.length ? (ss.length === 1 ? 'A player is connected' : ss.length + ' storages are connected') : 'No player found';
  if (ss.length) head.insertBefore(h('span', { class: 'pill' }, h('span', { class: 'led' }), 'Detected'), head.querySelector('.sp'));

  const grid = h('div', { class: 'stores' },
    h('div', { class: 'devcard' }, h('div', { class: 'dev-big' }, deviceSVG(deviceFor(current()).body, deviceFor(current()).colour)), h('b', { class: 'dn' }, deviceFor(current()).name)),
    ss.map(storeCard));
  content.replaceChildren(
    ss.length ? grid : h('div', { class: 'empty' },
      h('div', { class: 'dev-big', style: 'margin:0 auto 16px' }, deviceSVG('none', 'black')),
      h('p', null, 'Connect the player over USB (as a drive), or pick its folder by hand.'),
      h('p', { class: 'note' }, 'Listwright looks for a drive with a MUSIC folder: drive letters on Windows, /Volumes on macOS, /media/$USER and /run/media/$USER on Linux.')),
    h('p', { class: 'note' }, 'A playlist can only list tracks from its own storage, so Listwright builds each storage separately. Playlists marked foreign were not written by Listwright and are never changed.'),
    playerStatusCard(),
    ss.length ? styleCta() : null,
    ss.length ? await scrobbleCards() : null);
}

function storeCard(s) {
  const used = s.totalBytes ? Math.round(100 * (s.totalBytes - s.freeBytes) / s.totalBytes) : 0;
  const mine = s.playlists.filter(p => p.owned).length;
  return h('div', { class: 'card store' + (s.root === state.root ? ' sel' : '') },
    h('div', { style: 'display:flex;align-items:center;gap:10px;flex-wrap:wrap' },
      h('h3', null, storageName(s)),
      h('span', { class: 'pill mute' }, (s.label ? s.label + ' · ' : '') + s.root),
      s.kind === 'unknown' ? h('span', { class: 'pill warn', title: 'Listwright guesses internal memory from the volume label WALKMAN' }, 'Not sure which') : null),
    s.error ? h('div', { class: 'err' }, s.error) : null,
    !s.musicDir ? h('div', { class: 'note', style: 'margin:0' }, 'This folder has no MUSIC folder.') : null,
    h('div', { class: 'stats' },
      h('div', null, h('span', { class: 'label' }, 'Tracks'), h('b', null, fmt(s.tracks))),
      h('div', null, h('span', { class: 'label' }, 'Free'), h('b', null, bytes(s.freeBytes))),
      h('div', null, h('span', { class: 'label' }, 'Of'), h('b', null, bytes(s.totalBytes)))),
    storageBar(s),
    h('div', null,
      h('span', { class: 'label' }, 'Playlists on this storage · ' + s.playlists.length + (mine ? ' · ' + mine + ' by Listwright' : '')),
      s.playlists.length ? s.playlists.map(p => h('div', { class: 'pl', title: p.rel },
        h('span', { class: 'pill' + (p.owned ? '' : ' mute') }, p.owned ? 'Listwright' : 'Foreign'),
        h('span', null, p.name), h('span', { class: 'num' }, fmt(p.tracks)))) : h('div', { class: 'note' }, 'None yet.')),
    learningCard(s),
    s.root === state.root
      ? h('span', { class: 'pill' }, 'In use')
      : h('button', { class: 'btn', type: 'button', onclick: () => { chooseStorage(s.root); showScreen('device'); } }, 'Use this storage'));
}

function styleCta() {
  if (state.styleSet) {
    return h('div', { class: 'cta ok' }, h('span', { class: 'led' }),
      h('div', null, h('b', null, 'Playlist format set'), h('p', null, 'The spelling found by the probe is saved and used for every build.')),
      h('button', { class: 'btn', type: 'button', onclick: () => showScreen('probe') }, 'Run the probe again'));
  }
  return h('div', { class: 'cta' }, h('span', { class: 'led warn' }),
    h('div', null, h('b', null, 'Playlist format not verified on this player'),
      h('p', null, 'The firmware’s accepted spelling (extension, BOM, slashes, paths) is not known yet. Listwright writes ten test playlists and asks which ones play.')),
    h('button', { class: 'btn pri', type: 'button', onclick: () => showScreen('probe') }, 'Run format probe'));
}

/* --------------------------------------------------------------- Library */

async function viewLibrary(main, live) {
  const search = h('input', { type: 'search', placeholder: 'Search artist, album or track', 'aria-label': 'Search', style: 'width:300px' });
  const { content } = frame(main, 'Library', storagePicker(() => showScreen('library')), search);
  if (needStorage(content)) return;
  content.classList.add('fill');
  content.append(busy('Reading tags from ' + fmt(current().tracks) + ' tracks. A big library takes a minute the first time.'));
  const sum = await call('ScanLibrary', state.root, false);
  if (!live()) return;
  const tree = h('div', { class: 'tree', id: 'tree' });
  const info = h('span', { class: 'note', style: 'margin:0' });
  content.replaceChildren(
    h('div', { style: 'display:flex;gap:12px;align-items:center;margin-bottom:12px' },
      h('span', { class: 'pill mute' }, fmt(sum.tracks) + ' tracks'),
      sum.problems ? h('span', { class: 'pill warn', title: 'Listed by file name' }, sum.problems + ' without readable tags') : null,
      info, h('span', { class: 'sp' }),
      h('button', { class: 'btn', type: 'button', onclick: async () => { content.replaceChildren(busy('Scanning again')); await call('ScanLibrary', state.root, true); showScreen('library'); } }, 'Rescan library')),
    h('div', { class: 'card lib' }, tree));

  let timer = 0;
  const run = async () => {
    const q = search.value.trim();
    const artists = (await call('Library', state.root, q)) || [];
    if (!live()) return;
    info.textContent = q ? artists.length + ' artists match' : artists.length + ' artists';
    tree.replaceChildren(...(artists.length ? artists.map(a => artistNode(a, q && artists.length <= 12)) : [h('div', { class: 'empty' }, q ? 'Nothing matches.' : 'No music found.')]));
  };
  search.addEventListener('input', () => { clearTimeout(timer); timer = setTimeout(run, 200); });
  await run();
}

function artistNode(a, open) {
  const body = h('div', { hidden: !open });
  const arrow = h('span', { class: 'tw' }, open ? '▾' : '▸');
  let built = false;
  const build = () => {
    if (built) return;
    built = true;
    body.append(...a.albums.map(albumNode));
  };
  if (open) build();
  const row = h('button', { class: 't', type: 'button', 'aria-expanded': String(!!open), onclick: () => {
    const show = body.hidden;
    if (show) build();
    body.hidden = !show; arrow.textContent = show ? '▾' : '▸'; row.setAttribute('aria-expanded', String(show));
  } }, arrow, h('b', { class: 'grow' }, a.name), studyBtn(() => a.albums.flatMap(al => al.tracks.map(t => t.path)), 'Send ' + a.name + ' to Language Study'), h('span', { class: 'tw' }, a.albums.length + (a.albums.length === 1 ? ' album' : ' albums') + ' · ' + a.trackCount));
  return h('div', null, row, body);
}

function albumNode(al) {
  const body = h('div', { hidden: true });
  const arrow = h('span', { class: 'tw' }, '▸');
  let built = false;
  const row = h('button', { class: 't l1', type: 'button', onclick: () => {
    if (!built) { built = true; body.append(...al.tracks.map((t, i) => h('div', { class: 't l2', title: t.path },
      Preview.button(t, al.tracks, i, al.name),
      h('span', { class: 'tw num', style: 'width:24px' }, t.trackNo || ''), h('span', { class: 'grow' }, t.title),
      studyBtn(() => [t.path], 'Send ' + t.title + ' to Language Study'), h('span', { class: 'tw' }, (t.format || '').toUpperCase())))); }
    const show = body.hidden; body.hidden = !show; arrow.textContent = show ? '▾' : '▸';
  } }, arrow, h('span', { class: 'grow' }, al.name), studyBtn(() => al.tracks.map(t => t.path), 'Send ' + al.name + ' to Language Study'), h('span', { class: 'tw' }, (al.year || '') + ' · ' + al.tracks.length));
  return h('div', null, row, body);
}

/* ------------------------------------------------------- Smart playlists */

const SORTS = [
  ['album', 'album (album artist, album, disc, track)'],
  ['path', 'path'],
  ['added', 'added (newest first)'],
  ['year', 'year (oldest first)'],
  ['shuffle', 'shuffle'],
];
let fieldSpecs = null;

function blankRule(file) {
  let n = 1, name;
  do { name = 'New playlist' + (n > 1 ? ' ' + n : ''); n++; } while (file.playlists.some(p => p.name === name));
  return { name, match: 'all', conditions: [], sort: 'album' };
}

async function viewSmart(main, live) {
  if (!fieldSpecs) fieldSpecs = await call('Fields');
  if (!state.edit) await refreshStorages();
  if (!live()) return;
  const ed = state.edit;

  const revert = h('button', { class: 'btn', type: 'button' }, 'Revert');
  const save = h('button', { class: 'btn pri', type: 'button' }, 'Save rule');
  const { head, content } = frame(main, 'Smart playlist', storagePicker(() => showScreen('smart')), revert, save);
  content.classList.add('fill');

  // The rule being edited is a copy; Save writes it into the file and the file to disk.
  let rule = ed.idx >= 0 ? JSON.parse(JSON.stringify(ed.file.playlists[ed.idx])) : null;
  const status = h('span', { class: 'note', style: 'margin:0', role: 'status' });
  head.insertBefore(status, head.querySelector('.sp'));
  const saveable = () => ed.file;

  const left = h('div', { class: 'col scroll' });
  const right = h('div', { class: 'col' });
  content.append(h('div', { class: 'two' }, left, right));

  function listRow() {
    const sel = h('select', { 'aria-label': 'Playlist', onchange: e => { pickRule(+e.target.value); } },
      ed.file.playlists.map((p, i) => h('option', { value: i, selected: i === ed.idx }, p.name || '(no name)')),
      ed.file.playlists.length ? null : h('option', { value: -1 }, '(no rules yet)'));
    return h('div', { class: 'plist' }, sel,
      h('button', { class: 'btn', type: 'button', onclick: () => { ed.file.playlists.push(blankRule(ed.file)); pickRule(ed.file.playlists.length - 1); } }, '+ New'),
      h('button', { class: 'btn', type: 'button', disabled: !rule, onclick: async () => {
        if (!confirm('Delete the rule “' + rule.name + '”?')) return;
        ed.file.playlists.splice(ed.idx, 1);
        ed.idx = Math.min(ed.idx, ed.file.playlists.length - 1);
        try { await call('SaveRules', ed.file); ed.saved = JSON.stringify(ed.file); } catch (e) { status.textContent = msg(e); }
        showScreen('smart');
      } }, 'Delete'));
  }

  // Switching rules keeps unsaved edits in memory (Save writes them, Revert drops them).
  function pickRule(i) { if (rule && ed.idx >= 0) ed.file.playlists[ed.idx] = normalize(rule); ed.idx = i; showScreen('smart'); }

  function form() {
    if (!rule) {
      left.replaceChildren(h('div', { class: 'field' }, h('span', { class: 'label' }, 'Playlist'), listRow()),
        h('div', { class: 'empty' }, 'No smart playlists yet. Make one with + New.'));
      right.replaceChildren();
      save.disabled = revert.disabled = true;
      return;
    }
    const nameIn = h('input', { type: 'text', id: 'pn', value: rule.name, oninput: e => { rule.name = e.target.value; changed(); } });
    const seg = h('div', { class: 'seg', role: 'group', 'aria-label': 'Match mode' },
      ['all', 'any'].map(m => h('button', { type: 'button', class: (rule.match || 'all') === m ? 'on' : '', onclick: () => { rule.match = m; form(); changed(); } }, m)));
    const rows = h('div', null, rule.conditions.map((c, i) => condRow(c, i)));
    const sortSel = h('select', { id: 'so', onchange: e => { rule.sort = e.target.value; changed(); } },
      SORTS.map(([v, l]) => h('option', { value: v, selected: (rule.sort || 'album') === v }, l)));
    const limit = h('input', { type: 'number', id: 'li', min: 1, max: 999, placeholder: 'no limit', value: rule.limit || '', oninput: e => { rule.limit = parseInt(e.target.value, 10) || 0; changed(); } });
    left.replaceChildren(
      h('div', { class: 'field' }, h('span', { class: 'label' }, 'Playlist'), listRow()),
      h('div', { class: 'field' }, h('label', { class: 'label', for: 'pn' }, 'Name'), nameIn),
      h('div', { class: 'field' }, h('span', { class: 'label' }, 'Match'),
        h('div', { style: 'display:flex;align-items:center;gap:10px' }, seg, h('span', { style: 'color:var(--ink2)' }, 'of these conditions'))),
      h('div', { class: 'field' }, h('span', { class: 'label' }, 'Conditions'), rows,
        h('div', null, h('button', { class: 'btn', type: 'button', onclick: () => { rule.conditions.push({ field: 'genre', op: 'is', value: '' }); form(); changed(); } }, '+ Add condition')),
        h('div', { class: 'note', style: 'margin:0' }, 'Text fields take is, is_not, contains, not_contains (case and accents are ignored: bjork finds Björk). year takes is, gte, lte. added takes within_days (copied to the player in the last N days).')),
      h('div', { style: 'display:grid;grid-template-columns:1fr 1fr;gap:14px' },
        h('div', { class: 'field' }, h('label', { class: 'label', for: 'so' }, 'Sort'), sortSel),
        h('div', { class: 'field' }, h('label', { class: 'label', for: 'li' }, 'Limit (max 999)'), limit)));
    save.disabled = revert.disabled = false;
    right.replaceChildren(h('div', { id: 'pv', class: 'col' }));
    preview();
  }

  function condRow(c, i) {
    const spec = fieldSpecs.find(f => f.name === c.field) || fieldSpecs[0];
    const field = h('select', { 'aria-label': 'field ' + (i + 1), onchange: e => {
      c.field = e.target.value;
      const s = fieldSpecs.find(f => f.name === c.field);
      if (!s.ops.includes(c.op)) c.op = s.ops[0];
      form(); changed();
    } }, fieldSpecs.map(f => h('option', { value: f.name, selected: f.name === c.field }, f.name)));
    const op = h('select', { 'aria-label': 'op ' + (i + 1), onchange: e => { c.op = e.target.value; changed(); } },
      spec.ops.map(o => h('option', { value: o, selected: o === c.op }, o)));
    const val = h('input', { type: spec.numeric ? 'number' : 'text', 'aria-label': 'value ' + (i + 1), value: c.value, oninput: e => { c.value = e.target.value; changed(); } });
    return h('div', { class: 'crow' }, field, op, val,
      h('button', { class: 'x', type: 'button', 'aria-label': 'Remove condition ' + (i + 1), onclick: () => { rule.conditions.splice(i, 1); form(); changed(); } }, '×'));
  }

  let timer = 0;
  function changed() {
    status.textContent = 'Unsaved changes';
    clearTimeout(timer); timer = setTimeout(preview, 250);
  }

  async function preview() {
    const box = document.getElementById('pv');
    if (!box || !rule) return;
    if (!current()) {
      box.replaceChildren(h('div', { class: 'empty' }, 'Choose a storage on the Device screen to see how many tracks match.'));
      return;
    }
    let pv;
    try { pv = await call('PreviewRule', state.root, normalize(rule)); } catch (e) {
      if (document.getElementById('pv') === box) box.replaceChildren(h('div', { class: 'warnbox' }, h('span', { class: 'led warn', style: 'margin-top:6px' }), h('div', null, msg(e))));
      return;
    }
    if (document.getElementById('pv') !== box) return; // the form was rebuilt meanwhile
    const max = state.info ? state.info.maxTracks : 999;
    box.replaceChildren(
      h('div', { style: 'display:flex;align-items:end;gap:14px' },
        h('div', { class: 'count num', id: 'cnt' }, fmt(pv.kept)),
        h('div', { style: 'padding-bottom:4px' }, h('b', null, pv.kept === 1 ? 'track matches' : 'tracks match'),
          h('div', { class: 'note', style: 'margin:0', id: 'cnt2' },
            pv.over ? 'Too many for one playlist.'
              : pv.total > pv.kept ? fmt(pv.total) + ' match; the limit keeps ' + fmt(pv.kept) + '.'
              : 'Fits on the player (limit ' + max + ').')),
        pv.kept ? h('span', { style: 'margin:0 0 4px auto' }, Preview.listButton(() => call('RulePlaylist', state.root, normalize(rule)), rule.name)) : null),
      pv.over ? h('div', { class: 'warnbox', id: 'wb', role: 'alert' }, h('span', { class: 'led warn', style: 'margin-top:6px' }),
        h('div', null, h('b', null, fmt(pv.kept) + ' tracks match, the player holds ' + max + '.'),
          h('div', { style: 'color:var(--ink2)' }, 'Only the first ' + max + ' in this sort order will be written. Set a limit or narrow the conditions to choose which ones.'))) : null,
      h('div', { class: 'card preview' }, h('table', null,
        h('thead', null, h('tr', null, ['', 'Artist', 'Title', 'Album', 'Year'].map(c => h('th', null, c)))),
        h('tbody', null, pv.sample.map((t, i) => h('tr', null,
          h('td', { style: 'width:34px;padding-right:0' }, Preview.button(t, pv.sample, i, rule.name)),
          h('td', null, t.artist || t.albumArtist), h('td', null, t.title), h('td', null, t.album), h('td', { class: 'num' }, t.year || '')))))),
      pv.kept > pv.sample.length ? h('div', { class: 'note', style: 'margin:0' }, 'Showing the first ' + pv.sample.length + '.') : null);
  }

  revert.addEventListener('click', () => {
    ed.file = JSON.parse(ed.saved); ed.idx = Math.min(ed.idx, ed.file.playlists.length - 1); showScreen('smart');
  });
  save.addEventListener('click', async () => {
    ed.file.playlists[ed.idx] = normalize(rule);
    try {
      await call('SaveRules', saveable());
      ed.saved = JSON.stringify(ed.file);
      status.textContent = 'Saved to ' + (state.rulesPath || 'rules.json');
      listRebuild();
    } catch (e) { status.textContent = ''; alert(msg(e)); }
  });
  function listRebuild() { const sel = left.querySelector('.plist select'); if (sel) sel.options[ed.idx].textContent = rule.name || '(no name)'; renderNav(); }

  form();
  const rv = await call('Rules');
  state.rulesPath = rv.path;
  if (!status.textContent) status.textContent = 'Rules saved in your Listwright settings folder.';
}

// normalize turns the form's rule into the file format (see examples/rules.json).
function normalize(r) {
  const out = { name: r.name.trim(), conditions: r.conditions.map(c => ({ field: c.field, op: c.op, value: String(c.value) })) };
  if (r.match === 'any') out.match = 'any';
  if (r.sort && r.sort !== 'album') out.sort = r.sort;
  if (r.limit > 0) out.limit = r.limit;
  return out;
}

/* ----------------------------------------------------------------- Write */

async function viewWrite(main, live) {
  const again = h('button', { class: 'btn', type: 'button', onclick: () => showScreen('write') }, 'Review again');
  const c = current();
  const { content } = frame(main, c ? 'Review changes to ' + storageName(c) : 'Review changes', storagePicker(() => showScreen('write')), again);
  if (needStorage(content)) return;
  content.append(busy('Comparing your rules with the player. Reading tags the first time can take a minute.'));
  const p = await call('ReviewPlan', state.root);
  if (!live()) return;
  state.plan = p;
  state.wrote = null;
  const groups = [
    ['new', 'New', '', '+', 'add-c'], ['updated', 'Updated', 'warn', '~', 'upd-c'], ['unchanged', 'Unchanged', 'mute', '=', 'same-c'],
    ['blocked', 'Not written: name taken', 'warn', '≠', 'same-c'], ['clash', 'Not written: two rules, one file', 'warn', '≠', 'same-c'], ['empty', 'Skipped: no track matches', 'mute', '–', 'same-c'],
  ];
  const left = h('div', null);
  for (const [st, label, cls, sym, symCls] of groups) {
    const its = p.items.filter(i => i.status === st);
    if (!its.length) continue;
    left.append(h('div', { class: 'card grp' },
      h('div', { class: 'gh' }, h('span', { class: 'pill ' + cls }, label), h('b', null, its.length + (its.length === 1 ? ' file' : ' files'))),
      its.map(i => h('div', { class: 'dl' }, h('span', { class: 'sym ' + symCls }, sym), h('span', { class: 'nm', title: i.rel }, i.rel.split('/').pop()), h('span', { class: 'sp' }),
        i.kind && i.kind !== 'smart' ? h('span', { class: 'pill mute' }, i.kind === 'taste' ? 'from taste' : 'manual') : null,
        i.missing ? h('span', { class: 'pill warn', title: 'Tracks in the list that are no longer on the drive are left out' }, i.missing + ' not on drive') : null,
        st === 'empty' ? null : h('span', { class: 'num' }, fmt(i.tracks) + ' tracks'),
        i.cut ? h('span', { class: 'pill warn' }, 'Cut at 999 (' + fmt(i.matched) + ')') : null))));
  }
  if (!p.items.length) left.append(h('div', { class: 'empty' }, 'No playlists to write. Make one on the Smart playlists or Manual playlists screen.'));

  const pending = p.items.filter(i => i.status === 'new' || i.status === 'updated').length;
  const where = p.dir ? p.dir + '/' : '(drive root)';
  const s = p.style;
  const styleText = [s.ext, s.bom ? 'BOM' : 'no BOM', s.fromRoot ? 'paths from root' : 'relative', s.backslash ? '\\' : '/', s.extended ? 'extended' : 'plain', s.crlf ? 'CRLF' : 'LF'].join(', ');
  const right = h('div', null,
    h('div', { class: 'card grp', style: 'border-color:var(--tape)' },
      h('div', { class: 'gh' }, h('span', { class: 'pill warn' }, 'Not touched'), h('b', null, p.foreign.length + ' foreign playlist' + (p.foreign.length === 1 ? '' : 's'))),
      p.foreign.map(f => h('div', { class: 'dl' }, h('span', { class: 'sym same-c' }, '≠'), h('span', { class: 'nm', title: f.rel }, f.name), h('span', { class: 'sp' }), h('span', { class: 'note', style: 'margin:0' }, 'not in .listwright.json'))),
      h('div', { class: 'dl', style: 'color:var(--ink2)' }, 'Listwright did not write these, so it leaves them alone. A playlist of yours with the same name as one of them is not written.')),
    h('div', { class: 'card', style: 'padding:14px' }, h('span', { class: 'label' }, 'Summary'),
      h('div', { class: 'kv mono', style: 'margin-top:10px' },
        h('span', null, 'writes'), h('span', null, pending + ' file' + (pending === 1 ? '' : 's') + ' in ' + where),
        h('span', null, 'record'), h('span', null, '.listwright.json updated'),
        h('span', null, 'style'), h('span', null, styleText + (state.styleSet ? '' : ' (default, not verified)')),
        h('span', null, 'music files'), h('span', null, 'never modified'))));

  const status = h('span', null, 'Nothing has been written yet.');
  const led = h('span', { class: 'led' });
  const write = h('button', { class: 'btn led', type: 'button', disabled: pending === 0 }, pending ? 'Write ' + pending + ' playlist' + (pending === 1 ? '' : 's') : 'Nothing to write');
  const foot = h('div', { class: 'foot2' }, led, status, h('span', { class: 'sp' }), write);
  write.addEventListener('click', async () => {
    write.disabled = true;
    status.textContent = 'Writing…';
    try {
      const r = await call('WritePlan', p.id);
      state.wrote = r;
      status.textContent = 'Wrote ' + r.written.length + ' playlist' + (r.written.length === 1 ? '' : 's') + '. Eject the player and let it rebuild its database.';
      write.textContent = 'Written';
      state.plan = null;
    } catch (e) {
      led.classList.add('warn');
      status.textContent = msg(e);
    }
  });
  content.replaceChildren(
    !state.styleSet ? h('div', { class: 'cta', style: 'margin:0 0 16px' }, h('span', { class: 'led warn' }),
      h('div', null, h('b', null, 'Playlist format not verified'), h('p', null, 'These playlists use the best-guess spelling. Run the format probe once to find what your player accepts.')),
      h('button', { class: 'btn', type: 'button', onclick: () => showScreen('probe') }, 'Run format probe')) : null,
    h('div', { class: 'review' }, left, right));
  main.append(foot);
}

/* ----------------------------------------------------------------- Probe */

async function viewProbe(main, live) {
  const pr = state.probe;
  const c = current();
  const { content } = frame(main, 'Format probe', storagePicker(() => { resetProbe(); showScreen('probe'); }));
  if (needStorage(content)) return;
  if (!pr.variants) pr.variants = await call('ProbeVariants', state.root);
  if (!live()) return;
  const names = ['Write probes', 'Eject and rebuild', 'Tick what worked', 'Result'];
  const steps = h('div', { class: 'steps' }, names.map((n, i) => h('div', { class: 'step' + (pr.step > i + 1 ? ' done' : pr.step === i + 1 ? ' cur' : '') }, h('span', { class: 'n' }, i + 1), n)));
  const body = h('div', { class: 'col' });
  content.replaceChildren(steps, body);
  const next = n => () => { pr.step = n; showScreen('probe'); };
  const err = h('div', { class: 'err', role: 'alert', hidden: true });
  const fail = e => { err.hidden = false; err.textContent = msg(e); };

  if (pr.step === 1) {
    body.append(
      h('p', { style: 'margin:0;color:var(--ink2);max-width:70ch' }, 'The player’s firmware does not say which playlist spelling it accepts. Listwright writes ten small test playlists to ' + storageName(c) + ', each spelled differently and all listing the same three tracks (one with an accented path, the deepest folder, the first track). You then see which ones play on the player.'),
      h('div', { class: 'card' }, pr.variants.map(v => h('div', { class: 'pr', style: 'grid-template-columns:48px 1fr' }, h('b', { class: 'num' }, v.id), h('span', null, v.about)))),
      err,
      h('div', { style: 'display:flex;gap:10px;align-items:center' },
        h('button', { class: 'btn led', type: 'button', onclick: async e => {
          e.target.disabled = true; err.hidden = true;
          try { await call('ProbeWrite', state.root); pr.step = 2; showScreen('probe'); } catch (x) { e.target.disabled = false; fail(x); }
        } }, 'Write ' + pr.variants.length + ' probes to ' + storageName(c)),
        h('button', { class: 'btn', type: 'button', onclick: next(3) }, 'I already did this'),
        h('span', { class: 'note', style: 'margin:0' }, 'Only the probe files and an answer sheet are written, and they are recorded in .listwright.json so they can be removed.')));
  } else if (pr.step === 2) {
    body.append(
      h('p', { style: 'margin:0;max-width:70ch' }, 'Probes and LISTWRIGHT PROBE KEY.txt are on the player. Now:'),
      h('ol', { style: 'margin:0;color:var(--ink2);line-height:1.8' },
        h('li', null, 'Eject the player and unplug it.'),
        h('li', null, 'Let the player rebuild its database (it does this when it starts after a USB connection).'),
        h('li', null, 'On the player, open Playlists. For each probe, note whether it appears and whether its tracks play.')),
      h('div', { style: 'display:flex;gap:10px' }, h('button', { class: 'btn', type: 'button', onclick: next(1) }, 'Back'), h('button', { class: 'btn pri', type: 'button', onclick: next(3) }, 'I have looked at the player')));
  } else if (pr.step === 3) {
    const rows = pr.variants.map(v => {
      const t = pr.ticks[v.id] || (pr.ticks[v.id] = { appeared: false, played: false });
      const ap = h('input', { type: 'checkbox', 'aria-label': v.id + ' appeared', checked: t.appeared });
      const pl = h('input', { type: 'checkbox', 'aria-label': v.id + ' played', checked: t.played });
      ap.addEventListener('change', () => { t.appeared = ap.checked; if (!ap.checked) { t.played = false; pl.checked = false; } });
      pl.addEventListener('change', () => { t.played = pl.checked; if (pl.checked) { t.appeared = true; ap.checked = true; } });
      return h('div', { class: 'pr' }, h('b', { class: 'num' }, v.id), h('span', null, v.about), h('label', { class: 'chk' }, ap), h('label', { class: 'chk' }, pl));
    });
    body.append(
      h('div', { style: 'color:var(--ink2);max-width:80ch' }, 'For each probe tick whether it appeared in the player’s Playlists and whether its tracks played.'),
      h('div', { class: 'card', style: 'overflow:auto' },
        h('div', { class: 'pr label' }, h('span', null, 'Probe'), h('span', null, 'Spelling'), h('span', { style: 'text-align:center' }, 'Appeared'), h('span', { style: 'text-align:center' }, 'Played')), rows),
      err,
      h('div', { style: 'display:flex;gap:10px' }, h('button', { class: 'btn', type: 'button', onclick: next(2) }, 'Back'), h('span', { class: 'sp' }),
        h('button', { class: 'btn pri', type: 'button', onclick: async () => {
          err.hidden = true;
          try { pr.choice = await call('ProbeChoose', state.root, probeResults()); pr.saved = false; pr.step = 4; showScreen('probe'); } catch (x) { fail(x); }
        } }, 'See result')));
  } else {
    const ch = pr.choice, s = ch.style;
    const saveBtn = h('button', { class: 'btn led', type: 'button', disabled: pr.saved }, pr.saved ? 'Saved' : 'Save as default style');
    saveBtn.addEventListener('click', async () => {
      try { await call('ProbeSave', state.root, probeResults()); pr.saved = true; state.styleSet = true; showScreen('probe'); } catch (x) { fail(x); }
    });
    const dirText = ch.dir === '' ? 'the MUSIC folder' : ch.dir === '.' ? 'the drive root' : ch.dir;
    body.append(h('div', { class: 'card result', style: 'max-width:560px' },
      h('span', { class: 'label' }, 'Probe ' + ch.id + ' is the one to use'),
      h('div', null, h('span', { class: pr.saved ? 'pill' : 'pill warn' }, h('span', { class: pr.saved ? 'led' : 'led warn' }), pr.saved ? 'Format set' : 'Not saved yet')),
      h('div', { class: 'kv mono' },
        ...[['ext', s.ext], ['bom', s.bom], ['backslash', s.backslash], ['fromRoot', s.fromRoot], ['extended', s.extended], ['crlf', s.crlf], ['playlist folder', dirText]]
          .flatMap(([k, v]) => [h('span', null, k), h('span', null, String(v))])),
      ch.notes.map(n => h('div', { class: 'note', style: 'margin:0' }, n)),
      err,
      saveBtn,
      pr.saved ? h('div', { style: 'display:flex;flex-direction:column;gap:8px' },
        h('div', { class: 'note', style: 'margin:0' }, 'Saved in the Listwright config folder; every build now uses it.' + (pr.removed ? '' : ' The probe playlists are still on the player.')),
        pr.removed ? h('div', { class: 'note', style: 'margin:0' }, 'Removed ' + pr.removed.length + ' probe files.')
          : h('button', { class: 'btn', type: 'button', onclick: async () => { try { pr.removed = await call('ProbeRemove', state.root); showScreen('probe'); } catch (x) { fail(x); } } }, 'Remove the probes from the player')) : null,
      h('button', { class: 'btn', type: 'button', onclick: next(3) }, 'Back')));
  }
}

function probeResults() {
  return Object.entries(state.probe.ticks).map(([id, t]) => ({ id, appeared: t.appeared, played: t.played }));
}
function resetProbe() { state.probe = { step: 1, ticks: {}, variants: null, choice: null, saved: false, removed: null }; }

/* ------------------------------------------------------------------ Boot */

function applyTheme(mode) {
  const root = document.documentElement;
  if (mode === 'light' || mode === 'dark') root.setAttribute('data-theme', mode); else root.removeAttribute('data-theme');
  document.getElementById('theme').textContent = 'Theme: ' + mode;
}

(async function boot() {
  let mode = 'auto';
  try { mode = localStorage.getItem('theme') || 'auto'; } catch (e) { /* ignore */ }
  applyTheme(mode);
  document.getElementById('theme').addEventListener('click', () => {
    mode = { auto: 'light', light: 'dark', dark: 'auto' }[mode];
    try { localStorage.setItem('theme', mode); } catch (e) { /* ignore */ }
    applyTheme(mode);
  });
  try { state.info = await call('Info'); document.getElementById('ver').textContent = 'v' + state.info.version; } catch (e) { /* shown by the first screen */ }
  showScreen('device');
  try { const sv = await call('Settings'); state.settings = sv; if (!sv.onboarded) await openWizard(); } catch (e) { /* Settings shows its own error */ }
})();


/* ------------------------------------------- Storage bar and player status */

// storageBar draws used/free for a storage, split into music, playlists,
// Language Study (LEARNING), other and free.
function storageBar(s) {
  const b = s.breakdown;
  if (!b || !b.total) return h('div', { class: 'meter', 'aria-label': 'Space unknown' }, h('i', { style: 'width:0%' }));
  const parts = [['Music', b.music, 'var(--led,#5fd0a0)'], ['Playlists', b.playlists, '#6fa3d8'], ['LEARNING', b.learning, '#c8a24a'], ['Other', b.other, '#8d9ba0'], ['Free', b.free, 'transparent']];
  const pct = n => Math.max(0, 100 * n / b.total);
  const used = Math.round(100 * (b.total - b.free) / b.total);
  return h('div', { class: 'sbar', 'aria-label': used + '% used' },
    h('div', { class: 'sbar-track', style: 'display:flex;height:10px;border-radius:5px;overflow:hidden;background:var(--line)' },
      parts.filter(p => p[0] !== 'Free').map(p => h('i', { title: p[0] + ' ' + bytes(p[1]), style: 'display:block;height:100%;width:' + pct(p[1]) + '%;background:' + p[2] }))),
    h('div', { class: 'sbar-key', style: 'display:flex;flex-wrap:wrap;gap:4px 14px;margin-top:6px;font-size:12px;color:var(--ink2)' },
      parts.map(p => h('span', null, p[0] !== 'Free' ? h('i', { style: 'display:inline-block;width:8px;height:8px;border-radius:2px;margin-right:5px;background:' + p[2] }) : null, p[0] + ' ' + bytes(p[1])))));
}

// playerStatusCard shows the firmware tag and battery. They are read in the
// background (Windows asks the system; other systems say unknown) so the page
// does not wait for them; in MTP mode there is no drive, and this still shows.
function playerStatusCard() {
  const body = h('div', { class: 'col', style: 'gap:6px' }, h('div', { class: 'note', style: 'margin:0' }, 'Reading the player’s USB details…'));
  const card = h('div', { class: 'card', id: 'player-status', style: 'padding:14px;display:flex;flex-direction:column;gap:8px' },
    h('span', { class: 'label' }, 'Player status'), body);
  call('DeviceHardware').then(st => {
    body.replaceChildren(
      h('div', { id: 'ps-firmware' }, st.firmwareText),
      h('div', { id: 'ps-battery' }, st.batteryKnown ? h('span', null, h('b', null, st.batteryText)) : st.batteryText),
      st.notes.map(n => h('div', { class: 'note', style: 'margin:0' }, n)),
      h('div', { class: 'note', style: 'margin:0' }, st.unverified + ' Over USB storage mode neither value is a file on the drive.'));
  }).catch(e => body.replaceChildren(h('div', { class: 'note' }, 'Unknown: ' + msg(e))));
  return card;
}
