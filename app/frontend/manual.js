'use strict';
// Manual playlists: library on the left, one playlist on the right. Drag
// tracks, albums or artists across to add; drag rows to reorder. Every change
// is saved by the Go side at once (internal/manual enforces the 999 limit and
// the one-storage rule); this file only draws what comes back.

let dragPayload = null; // {paths:[...]} from the library, or {move:index} inside the playlist

function dragSet(e, payload) {
  dragPayload = payload;
  e.dataTransfer.effectAllowed = 'copyMove';
  try { e.dataTransfer.setData('text/plain', 'listwright'); } catch (x) { /* some engines refuse */ }
}

// Library tree with an add button and a drag handle on every artist, album and track.
function libRow(depth, label, meta, paths, extra) {
  const row = h('div', { class: 'trow', draggable: 'true', 'data-paths': String(paths.length) });
  row.addEventListener('dragstart', e => dragSet(e, { paths }));
  row.addEventListener('dragend', () => { dragPayload = null; });
  return row;
}

function libArtist(a, open, add) {
  const body = h('div', { hidden: !open });
  const arrow = h('span', { class: 'tw' }, open ? '▾' : '▸');
  let built = false;
  const build = () => { if (!built) { built = true; body.append(...a.albums.map(al => libAlbum(al, add))); } };
  if (open) build();
  const all = a.albums.flatMap(al => al.tracks.map(t => t.path));
  const row = libRow(0, a.name, '', all);
  row.append(
    h('button', { class: 't grow-btn', type: 'button', 'aria-expanded': String(!!open), onclick: () => {
      const show = body.hidden; if (show) build();
      body.hidden = !show; arrow.textContent = show ? '▾' : '▸';
    } }, arrow, h('b', { class: 'grow' }, a.name), h('span', { class: 'tw' }, a.albums.length + (a.albums.length === 1 ? ' album' : ' albums') + ' · ' + a.trackCount)),
    h('button', { class: 'add', type: 'button', title: 'Add every track by ' + a.name, 'aria-label': 'Add every track by ' + a.name, onclick: () => add(all) }, '+'));
  return h('div', null, row, body);
}

function libAlbum(al, add) {
  const body = h('div', { hidden: true });
  const arrow = h('span', { class: 'tw' }, '▸');
  let built = false;
  const paths = al.tracks.map(t => t.path);
  const row = libRow(1, al.name, '', paths);
  row.classList.add('l1');
  row.append(
    h('button', { class: 't grow-btn', type: 'button', onclick: () => {
      if (!built) {
        built = true;
        body.append(...al.tracks.map((t, i) => {
          const r = libRow(2, t.title, '', [t.path]);
          r.classList.add('l2');
          r.title = t.path;
          r.append(Preview.button(t, al.tracks, i, al.name), h('span', { class: 'tw num', style: 'width:24px' }, t.trackNo || ''), h('span', { class: 'grow' }, t.title),
            h('span', { class: 'tw' }, (t.format || '').toUpperCase()),
            h('button', { class: 'add', type: 'button', 'aria-label': 'Add ' + t.title, onclick: () => add([t.path]) }, '+'));
          return r;
        }));
      }
      const show = body.hidden; body.hidden = !show; arrow.textContent = show ? '▾' : '▸';
    } }, arrow, h('span', { class: 'grow' }, al.name), h('span', { class: 'tw' }, (al.year || '') + ' · ' + al.tracks.length)),
    h('button', { class: 'add', type: 'button', title: 'Add the album ' + al.name, 'aria-label': 'Add the album ' + al.name, onclick: () => add(paths) }, '+'));
  return h('div', null, row, body);
}

async function viewManual(main, live) {
  const c0 = current();
  const wr = h('button', { class: 'btn led', type: 'button', onclick: () => showScreen('write') }, 'Review and write…');
  const { content } = frame(main, 'Manual playlists', storagePicker(() => showScreen('manual')), wr);
  if (needStorage(content)) return;
  content.classList.add('fill');
  content.append(busy('Reading tags from ' + fmt(c0.tracks) + ' tracks.'));
  await call('ScanLibrary', state.root, false);
  let list = (await call('ManualList', state.root)) || [];
  if (!live()) return;
  if (!list.some(p => p.id === state.manualId)) state.manualId = list.length ? list[0].id : '';
  let view = state.manualId ? await call('ManualGet', state.root, state.manualId) : null;
  if (!live()) return;

  const notice = h('div', { class: 'note', style: 'margin:0', role: 'status', id: 'mnotice' });
  const warn = e => { notice.className = 'err'; notice.style.margin = '0'; notice.setAttribute('role', 'alert'); notice.textContent = msg(e); };
  const info = t => { notice.className = 'note'; notice.style.margin = '0'; notice.setAttribute('role', 'status'); notice.textContent = t; };

  const search = h('input', { type: 'search', placeholder: 'Search artist, album or track', 'aria-label': 'Search the library', style: 'width:100%' });
  const tree = h('div', { class: 'tree', id: 'mtree' });
  const left = h('div', { class: 'col', style: 'min-width:0' },
    h('span', { class: 'label' }, 'Library · ' + storageName(c0)), search, h('div', { class: 'card lib' }, tree));
  const right = h('div', { class: 'col', style: 'min-width:0' });
  content.replaceChildren(h('div', { class: 'two', style: 'grid-template-columns:1fr 1fr' }, left, right));

  const guard = async fn => { try { return await fn(); } catch (e) { warn(e); return null; } };
  const refreshList = async () => { list = (await call('ManualList', state.root)) || []; };
  const apply = v => { view = v; state.manualId = v.id; };

  async function add(paths, at) {
    if (!view) { warn('Make a playlist first (+ New), then add tracks to it.'); return; }
    const r = await guard(() => call('ManualAdd', state.root, view.id, at == null ? -1 : at, paths));
    if (!r) return;
    apply(r.view); await refreshList();
    info(r.added + (r.added === 1 ? ' track' : ' tracks') + ' added' + (r.dup ? ', ' + r.dup + ' already in the playlist' : '') + '. Saved.');
    drawRight();
  }

  let timer = 0;
  async function runSearch() {
    const q = search.value.trim();
    const artists = (await call('Library', state.root, q)) || [];
    if (!live()) return;
    tree.replaceChildren(...(artists.length ? artists.map(a => libArtist(a, q && artists.length <= 8, p => add(p))) : [h('div', { class: 'empty' }, q ? 'Nothing matches.' : 'No music found.')]));
  }
  search.addEventListener('input', () => { clearTimeout(timer); timer = setTimeout(runSearch, 200); });

  function drawRight() {
    const sel = h('select', { id: 'mpick', 'aria-label': 'Playlist', onchange: async e => {
      state.manualId = e.target.value; view = await guard(() => call('ManualGet', state.root, state.manualId)); drawRight();
    } }, list.length ? list.map(p => h('option', { value: p.id, selected: p.id === state.manualId }, p.name)) : [h('option', { value: '' }, '(no playlists yet)')]);
    const newBtn = h('button', { class: 'btn', type: 'button', id: 'mnew', onclick: async () => {
      const name = prompt('Name of the new playlist');
      if (!name) return;
      const v = await guard(() => call('ManualCreate', state.root, name));
      if (v) { apply(v); await refreshList(); info('Created “' + v.name + '”.'); drawRight(); }
    } }, '+ New');
    const studyAll = view ? studyBtn(() => view.entries.filter(e => e.path && !e.missing).map(e => e.path), 'Send this playlist to Language Study') : null;
    const renameBtn = h('button', { class: 'btn', type: 'button', disabled: !view, onclick: async () => {
      const name = prompt('New name', view.name);
      if (!name || name === view.name) return;
      const v = await guard(() => call('ManualRename', state.root, view.id, name));
      if (v) { apply(v); await refreshList(); info('Renamed. The file on the player is renamed when you write.'); drawRight(); }
    } }, 'Rename');
    const delBtn = h('button', { class: 'btn', type: 'button', disabled: !view, onclick: async () => {
      if (!confirm('Delete the playlist “' + view.name + '”? A copy already written to the player stays there.')) return;
      const ok = await guard(async () => { await call('ManualDelete', view.id); return true; });
      if (ok) { await refreshList(); state.manualId = list.length ? list[0].id : ''; view = state.manualId ? await call('ManualGet', state.root, state.manualId) : null; info('Deleted.'); drawRight(); }
    } }, 'Delete');
    const importBtn = h('button', { class: 'btn', type: 'button', id: 'mimport', onclick: () => showImport() }, 'Import from player…');

    const n = view ? view.count : 0, max = view ? view.max : 999;
    const counter = h('span', { class: 'pill' + (n >= max ? ' warn' : ' mute'), id: 'mcount', 'aria-live': 'polite' }, n + ' / ' + max);
    const rowsBox = h('div', { class: 'mlist', id: 'mlist' });
    const card = h('div', { class: 'card mcard' },
      h('div', { class: 'gh' }, h('b', null, view ? view.name : 'No playlist'), view && view.origin ? h('span', { class: 'pill mute' }, view.origin === 'import' ? 'imported copy' : 'from taste') : null, h('span', { class: 'sp' }),
        view && playable().length ? Preview.listButton(() => playable(), view.name) : null, counter), rowsBox);

    if (!view) rowsBox.append(h('div', { class: 'empty' }, 'Make a playlist with + New, then drag tracks or albums here.'));
    else if (!view.entries.length) rowsBox.append(h('div', { class: 'empty', id: 'mempty' }, 'Drag tracks, albums or artists from the library, or press + beside them.'));
    if (view) view.entries.forEach((e, i) => rowsBox.append(entryRow(e, i)));

    const place = (ev, rowEl) => { // insertion index for a drop on rowEl
      const r = rowEl.getBoundingClientRect();
      return Number(rowEl.dataset.i) + (ev.clientY > r.top + r.height / 2 ? 1 : 0);
    };
    const clearMarks = () => rowsBox.querySelectorAll('.mrow').forEach(r => r.classList.remove('over-top', 'over-bot'));
    rowsBox.addEventListener('dragover', ev => {
      if (!dragPayload || !view) return;
      ev.preventDefault();
      clearMarks();
      const row = ev.target.closest && ev.target.closest('.mrow');
      if (row) { const ins = place(ev, row); row.classList.add(ins > Number(row.dataset.i) ? 'over-bot' : 'over-top'); }
    });
    rowsBox.addEventListener('dragleave', ev => { if (!rowsBox.contains(ev.relatedTarget)) clearMarks(); });
    rowsBox.addEventListener('drop', async ev => {
      ev.preventDefault(); clearMarks();
      const p = dragPayload; dragPayload = null;
      if (!p || !view) return;
      const row = ev.target.closest && ev.target.closest('.mrow');
      const ins = row ? place(ev, row) : view.entries.length;
      if (p.move != null) {
        const to = ins > p.move ? ins - 1 : ins;
        if (to === p.move) return;
        const v = await guard(() => call('ManualMove', state.root, view.id, p.move, to));
        if (v) { apply(v); info('Moved. Saved.'); drawRight(); }
      } else if (p.paths) add(p.paths, ins);
    });

    right.replaceChildren(...[
      h('span', { class: 'label' }, 'Playlist · ' + storageName(c0)),
      h('div', { class: 'plist' }, sel, newBtn, renameBtn, delBtn, importBtn, studyAll),
      h('div', { id: 'mimp' }),
      card,
      view && view.unresolved ? h('div', { class: 'warnbox', role: 'status' }, h('span', { class: 'led warn', style: 'margin-top:6px' }),
        h('div', null, h('b', null, view.unresolved + ' line' + (view.unresolved === 1 ? '' : 's') + ' of the original could not be found on this storage.'),
          h('div', { style: 'color:var(--ink2)' }, 'They stay in the list, marked in red, and are not written. Remove them with × when you have looked at them.'))) : null,
      n >= max ? h('div', { class: 'warnbox', role: 'alert' }, h('span', { class: 'led warn', style: 'margin-top:6px' }), h('div', null, 'The player holds ' + max + ' tracks per playlist. Remove some before adding more.')) : null,
      notice].filter(Boolean));
  }

  // Entries that can be previewed: a file on the drive, not an unmatched line.
  const playable = () => (view ? view.entries.filter(e => e.path && !e.missing) : []);

  function entryRow(e, i) {
    const row = h('div', { class: 'mrow' + (e.missing ? ' lost' : ''), draggable: 'true', 'data-i': String(i) });
    row.addEventListener('dragstart', ev => dragSet(ev, { move: i }));
    row.addEventListener('dragend', () => { dragPayload = null; });
    const act = async (fn, okText) => { const v = await guard(fn); if (v) { apply(v); await refreshList(); if (okText) info(okText); drawRight(); } };
    row.append(
      h('span', { class: 'g', 'aria-hidden': 'true' }, '⋮⋮'),
      h('span', { class: 'num', style: 'color:var(--ink2);width:30px' }, i + 1),
      e.path === '' || e.missing ? null : Preview.button(e, playable(), playable().indexOf(e), view.name),
      e.path === '' ? h('span', { class: 'tt', title: e.raw }, h('b', null, e.raw), ' ', h('span', { class: 'pill warn' }, 'Not found'))
        : h('span', { class: 'tt', title: e.path }, h('b', null, e.title), ' ', h('span', { style: 'color:var(--ink2)' }, [e.artist, e.album].filter(Boolean).join(' · ')), e.missing ? h('span', { class: 'pill warn', style: 'margin-left:6px' }, 'Not on drive') : null),
      h('button', { class: 'x mv', type: 'button', 'aria-label': 'Move ' + (i + 1) + ' up', disabled: i === 0, onclick: () => act(() => call('ManualMove', state.root, view.id, i, i - 1)) }, '↑'),
      h('button', { class: 'x mv', type: 'button', 'aria-label': 'Move ' + (i + 1) + ' down', disabled: i === view.entries.length - 1, onclick: () => act(() => call('ManualMove', state.root, view.id, i, i + 1)) }, '↓'),
      h('button', { class: 'x', type: 'button', 'aria-label': 'Remove ' + (i + 1), onclick: () => act(() => call('ManualRemove', state.root, view.id, i), 'Removed. Saved.') }, '×'));
    return row;
  }

  async function showImport() {
    const box = document.getElementById('mimp');
    if (box.firstChild) { box.replaceChildren(); return; }
    await refreshStorages();
    const s = current();
    const found = (s ? s.playlists : []).filter(p => !p.owned);
    box.replaceChildren(h('div', { class: 'card', style: 'padding:6px 0' },
      h('div', { class: 'gh' }, h('b', null, 'Playlists on this player'), h('span', { class: 'sp' }), h('span', { class: 'note', style: 'margin:0' }, 'Importing makes a Listwright copy. The original is never changed.')),
      found.length ? found.map(p => h('div', { class: 'dl' },
        h('span', { class: 'nm', title: p.rel }, p.name), h('span', { class: 'num' }, fmt(p.tracks) + ' lines'), h('span', { class: 'sp' }),
        h('button', { class: 'btn', type: 'button', 'data-rel': p.rel, onclick: async () => {
          const r = await guard(() => call('ManualImport', state.root, p.rel));
          if (!r) return;
          apply(r.view); await refreshList();
          info('Imported “' + p.name.replace(/\.m3u8?$/i, '') + '” as “' + r.view.name + '”: ' + r.resolved + ' found' + (r.unresolved ? ', ' + r.unresolved + ' not found' : '') + (r.cut ? ', ' + r.cut + ' left out (limit 999)' : '') + '.');
          drawRight();
        } }, 'Import a copy')))
        : h('div', { class: 'empty', style: 'padding:16px' }, 'No playlists that Listwright did not write were found on this storage.')));
  }

  drawRight();
  await runSearch();
}
