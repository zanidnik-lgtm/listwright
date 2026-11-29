'use strict';
// "Sync music": copy the PC library folders to a storage under MUSIC/. The
// plan, the free-space check and the copy are all in Go (internal/sync); this
// file draws the review, asks for confirmation, and shows progress. Nothing is
// copied until "Copy" is pressed, and nothing is removed unless the option is on.

const syncUI = { seeded: false, opts: { art: true, embed: true, remove: false, lyrics: false, cover: false }, exclude: new Set(), study: null, root: '', plan: null, status: null, onStatus: null, hooked: false };

function syncSize(n) {
  n = Number(n || 0);
  if (n >= 1e9) return (n / 1e9).toFixed(n >= 1e10 ? 0 : 1) + ' GB';
  if (n >= 1e6) return Math.round(n / 1e6) + ' MB';
  if (n >= 1e3) return Math.round(n / 1e3) + ' KB';
  return n + ' B';
}

// Progress events: Wails sends sync:progress and sync:done; the screen also asks
// SyncStatus now and then, so a missed event cannot leave it stuck.
function syncHook() {
  if (syncUI.hooked || !(window.runtime && window.runtime.EventsOn)) return;
  syncUI.hooked = true;
  const take = st => { syncUI.status = st; if (syncUI.onStatus) syncUI.onStatus(st); };
  window.runtime.EventsOn('sync:progress', take);
  window.runtime.EventsOn('sync:done', take);
}

async function viewSync(main, live) {
  syncHook();
  // The starting choices come from Settings (and the setup wizard) until the person changes them here.
  if (!syncUI.seeded && state.settings) {
    syncUI.opts.art = state.settings.syncArt !== false;
    syncUI.opts.remove = !!state.settings.syncRemove;
    syncUI.opts.embed = state.settings.embedArt !== false;
    syncUI.seeded = true;
  }
  const c = current();
  const { content } = frame(main, c ? 'Sync music to ' + storageName(c) : 'Sync music',
    storagePicker(() => { syncUI.plan = null; syncUI.exclude = new Set(); showScreen('sync'); }));
  if (needStorage(content)) return;
  if (syncUI.root !== state.root) { syncUI.root = state.root; syncUI.exclude = new Set(); syncUI.plan = null; }
  const st = await call('SyncStatus');
  if (!live()) return;
  if (syncUI.study && st.phase === 'idle' || (syncUI.study && st.phase === 'done')) return studyReview(main, content, syncUI.study);
  if (st.phase === 'copy' || st.phase === 'remove' || st.phase === 'lyrics' || st.phase === 'art' || st.phase === 'rescan') return syncRunning(main, content, live, st);
  if (st.phase === 'done' && syncUI.showDone && st.root.toLowerCase() === state.root.toLowerCase()) return syncDone(content, st);
  return syncPlan(main, content, live, false);
}

async function syncPlan(main, content, live, rescan) {
  content.replaceChildren(busy(rescan ? 'Reading your PC folders again' : 'Comparing your PC folders with the player. A big library takes a minute.'));
  let p;
  try {
    p = await call('SyncPlan', state.root, { art: syncUI.opts.art, embed: syncUI.opts.embed, remove: syncUI.opts.remove, exclude: [...syncUI.exclude], rescan });
  } catch (e) {
    if (!live()) return;
    content.replaceChildren(h('div', { class: 'err', role: 'alert' }, msg(e)),
      h('button', { class: 'btn', type: 'button', onclick: () => showScreen('settings') }, 'Open Settings'),
      ' ', h('button', { class: 'btn', type: 'button', onclick: () => showScreen('sync') }, 'Try again'));
    return;
  }
  if (!live()) return;
  syncUI.plan = p;
  const redo = () => syncPlan(main, content, live, false);
  let timer = 0;
  const redoSoon = () => { clearTimeout(timer); timer = setTimeout(redo, 250); };

  // Where things go.
  const mapping = h('div', { class: 'card', style: 'padding:14px' }, h('span', { class: 'label' }, 'Where things go'),
    h('div', { class: 'kv mono', style: 'margin-top:10px' },
      p.libs.flatMap(l => [h('span', null, l), h('span', null, '→ ' + p.musicDir + '/ (same folders below it)')])),
    p.collisions.length ? h('div', { class: 'warnbox', style: 'margin-top:12px', role: 'alert' }, h('span', { class: 'led warn', style: 'margin-top:6px' }),
      h('div', null, h('b', null, p.collisions.length + ' file' + (p.collisions.length === 1 ? '' : 's') + ' would land on the same path on the player.'),
        h('div', { style: 'color:var(--ink2)' }, 'Only the first library folder’s file is used; the others are left out:'),
        p.collisions.slice(0, 5).map(x => h('div', { class: 'mono', style: 'overflow-wrap:anywhere' }, p.musicDir + '/' + x.rel + '  ← not ' + x.dropped)),
        p.collisions.length > 5 ? h('div', { class: 'note', style: 'margin:0' }, '+ ' + (p.collisions.length - 5) + ' more') : null)) : null,
    p.skipped.length ? h('div', { class: 'note' }, p.skipped.length + ' file' + (p.skipped.length === 1 ? '' : 's') + ' cannot be synced (' + p.skipped[0].reason + ': ' + p.skipped[0].path + (p.skipped.length > 1 ? ', …' : '') + ').') : null);

  // Options.
  const art = h('input', { type: 'checkbox', id: 'sy-art', checked: syncUI.opts.art, onchange: e => { syncUI.opts.art = e.target.checked; redo(); } });
  const emb = h('input', { type: 'checkbox', id: 'sy-embed', checked: syncUI.opts.embed, onchange: e => { syncUI.opts.embed = e.target.checked; redo(); } });
  const rem = h('input', { type: 'checkbox', id: 'sy-rem', checked: syncUI.opts.remove, onchange: e => { syncUI.opts.remove = e.target.checked; redo(); } });
  const online = !!(state.settings && state.settings.onlineLookups);
  const lyr = h('input', { type: 'checkbox', id: 'sy-lyrics', checked: online && syncUI.opts.lyrics, disabled: !online, onchange: e => { syncUI.opts.lyrics = e.target.checked; } });
  const cov = h('input', { type: 'checkbox', id: 'sy-cover', checked: online && syncUI.opts.cover, disabled: !online, onchange: e => { syncUI.opts.cover = e.target.checked; } });
  const options = h('div', { class: 'card', style: 'padding:14px;display:flex;flex-direction:column;gap:10px' }, h('span', { class: 'label' }, 'Options'),
    h('label', { class: 'opt' }, art, h('span', null, h('b', null, 'Copy album art'), h('small', null, 'cover.jpg, folder.jpg and *.png that sit next to the tracks.'))),
    h('label', { class: 'opt' }, emb, h('span', null, h('b', null, 'Embed cover art in copies on the player (A55 shows embedded art only)'),
      h('small', null, 'Reported by A55 users, not confirmed by Sony: the player ignores cover.jpg and shows only art inside the file, as baseline JPEG or non-interlaced PNG (progressive JPEG does not show). For a track without usable art, whose album folder has a cover, Listwright puts a baseline JPEG (600 px at most) into the COPY on the player (FLAC, MP3, M4A). Your PC files are never changed, and only files Listwright copied are ever rewritten.' +
        (p.options.embed ? ' ' + p.embedTracks + ' track' + (p.embedTracks === 1 ? '' : 's') + ' in this plan have a cover to embed (up to ' + syncSize(p.embedBytes) + ' extra).' : '')))),
    h('label', { class: 'opt' }, rem, h('span', null, h('b', null, 'Remove from the player what is no longer on the PC'),
      h('small', null, 'Off by default. Only files Listwright itself copied are ever removed, and only inside ' + p.musicDir + '/. Music you put on the player by hand is never touched.' +
        (p.removable ? ' Right now ' + p.removable + ' copied file' + (p.removable === 1 ? ' is' : 's are') + ' gone from the PC.' : '')))),
    h('label', { class: 'opt' }, lyr, h('span', null, h('b', null, 'Fetch missing lyrics for the albums being synced'),
      h('small', null, 'Off by default. After the copy, adds a .lrc next to each new track on the player (never the PC folders, never audio). ' + PRIVACY_TEXT))),
    h('label', { class: 'opt' }, cov, h('span', null, h('b', null, 'Fetch missing cover art for the albums being synced'),
      h('small', null, 'Off by default. Only for albums that end up with no picture on the player: adds cover.jpg from MusicBrainz and the Cover Art Archive, only for a confident match.'))),
    online ? null : h('div', { class: 'note', style: 'margin:0', id: 'sy-offline' }, 'Online lookups are off, so this is unavailable. ',
      h('button', { class: 'btn', type: 'button', onclick: () => showScreen('settings') }, 'Open Settings')),
    p.removeBlocked ? h('div', { class: 'warnbox', role: 'alert' }, h('span', { class: 'led warn', style: 'margin-top:6px' }), h('div', null, 'Nothing will be removed: ' + p.removeBlocked + '.')) : null,
    p.orphaned ? h('div', { class: 'note', style: 'margin:0' }, p.orphaned + ' file' + (p.orphaned === 1 ? '' : 's') + ' Listwright copied came from a folder that is no longer a library folder; they are left alone.') : null);

  // Counts and space.
  const cnt = (label, n, bytesN, cls) => h('div', { class: 'cnt' }, h('span', { class: 'label' }, label), h('b', { class: 'num ' + (cls || '') }, n),
    h('span', { class: 'note', style: 'margin:0' }, bytesN == null ? '' : syncSize(bytesN)));
  const used = p.free ? Math.min(100, Math.round(100 * p.need / p.free)) : 100;
  const counts = h('div', { class: 'card', style: 'padding:14px' },
    h('div', { class: 'counts' },
      cnt('New files', p.new, null, 'add-c'), cnt('Updated', p.changed, null, 'upd-c'), cnt('Already there', p.present), cnt('Left alone', p.foreign),
      p.options.remove ? cnt('To remove', p.remove, p.removeBytes, 'upd-c') : null),
    p.options.remove && removeBits(p.removeLyrics, p.removeCovers, p.removeFolders) ? h('div', { class: 'note', id: 'sy-extra' },
      'Removing the tracks also removes ' + removeBits(p.removeLyrics, p.removeCovers, p.removeFolders) + ': lyrics and covers Listwright downloaded, and folders that end up empty. Your own .lrc files, covers and any other file are kept.') : null,
    h('div', { style: 'margin-top:14px' }, h('span', { class: 'label' }, 'Space'),
      h('div', { class: 'meter', style: 'margin:6px 0', 'aria-label': used + '% of the free space' }, h('i', { style: 'width:' + used + '%;' + (p.fits ? '' : 'background:var(--tape)') })),
      h('div', { class: 'mono' }, 'copying ' + syncSize(p.copyBytes) + ' · ' + syncSize(p.free) + ' free')),
    p.foreign ? h('div', { class: 'note' }, 'Left alone: a file with the same name is already on the player, was not copied by Listwright and differs. It is never overwritten.') : null,
    p.excluded ? h('div', { class: 'note', style: 'margin:4px 0 0' }, p.excluded + ' file' + (p.excluded === 1 ? '' : 's') + ' deselected below.') : null,
    !p.fits ? h('div', { class: 'warnbox', style: 'margin-top:12px', role: 'alert', id: 'sy-nofit' }, h('span', { class: 'led warn', style: 'margin-top:6px' }),
      h('div', null, h('b', null, 'This does not fit on the player.'),
        h('div', { style: 'color:var(--ink2)' }, 'It needs ' + syncSize(p.need) + ' and ' + syncSize(p.free) + ' is free (with a small reserve). Deselect artists or albums below.'))) : null);

  // What to copy: artists and albums, deselectable.
  const tree = h('div', { class: 'card lib', style: 'max-height:340px' });
  const rows = h('div', { class: 'tree' });
  const toggle = (key, on, albums) => {
    if (on) { syncUI.exclude.delete(key); (albums || []).forEach(a => syncUI.exclude.delete(a.key)); } else syncUI.exclude.add(key);
    redoSoon();
  };
  p.artists.forEach(a => {
    const body = h('div', { hidden: a.albums.length < 1 || a.albums.length > 12 });
    const arrow = h('span', { class: 'tw' }, body.hidden ? '▸' : '▾');
    const box = h('input', { type: 'checkbox', class: 'sy-pick', 'aria-label': 'Copy ' + a.name, 'data-key': a.key, checked: !a.excluded, onchange: e => toggle(a.key, e.target.checked, a.albums) });
    a.albums.forEach(al => body.append(h('label', { class: 't l1', style: 'cursor:pointer' },
      h('input', { type: 'checkbox', class: 'sy-pick', 'aria-label': 'Copy ' + al.name, 'data-key': al.key, checked: !al.excluded, disabled: a.excluded, onchange: e => toggle(al.key, e.target.checked) }),
      h('span', { class: 'grow' }, al.name), h('span', { class: 'tw' }, al.files + ' · ' + syncSize(al.bytes)))));
    rows.append(h('div', null,
      h('div', { class: 't', style: 'cursor:default' }, box,
        h('button', { class: 'x', type: 'button', style: 'font-size:11px', 'aria-label': 'Show albums of ' + a.name, onclick: () => { body.hidden = !body.hidden; arrow.textContent = body.hidden ? '▸' : '▾'; } }, arrow),
        h('b', { class: 'grow' }, a.name), h('span', { class: 'tw' }, a.files + ' file' + (a.files === 1 ? '' : 's') + ' · ' + syncSize(a.bytes))),
      body));
  });
  tree.append(rows);
  const all = on => { syncUI.exclude = new Set(on ? [] : p.artists.map(a => a.key)); redo(); };
  const picker = p.artists.length ? h('div', { class: 'col' },
    h('div', { style: 'display:flex;gap:10px;align-items:center' }, h('span', { class: 'label' }, 'What to copy'), h('span', { class: 'sp' }),
      h('button', { class: 'btn', type: 'button', onclick: () => all(true) }, 'Select all'), h('button', { class: 'btn', type: 'button', onclick: () => all(false) }, 'Select none')),
    tree) : null;

  // The list.
  const sym = { new: ['+', 'add-c', 'new'], changed: ['~', 'upd-c', 'update'], remove: ['−', 'upd-c', 'remove'], foreign: ['≠', 'same-c', 'left alone'] };
  const list = h('div', { class: 'card grp', id: 'sy-list' },
    h('div', { class: 'gh' }, h('b', null, 'The files'), h('span', { class: 'sp' }), h('span', { class: 'note', style: 'margin:0' }, p.list.length ? 'Showing ' + p.list.length + (p.more ? ' of ' + (p.list.length + p.more) : '') : '')),
    p.list.length ? h('div', { style: 'max-height:320px;overflow:auto' }, p.list.map(i => { const s = sym[i.action];
      return h('div', { class: 'dl' }, h('span', { class: 'sym ' + s[1] }, s[0]), h('span', { class: 'nm', title: i.dest }, i.dest), h('span', { class: 'sp' }),
        i.kind === 'art' ? h('span', { class: 'pill mute' }, 'art') : null, h('span', { class: 'pill ' + (i.action === 'new' ? '' : i.action === 'foreign' ? 'mute' : 'warn') }, s[2]), h('span', { class: 'num' }, syncSize(i.size))); }))
      : h('div', { class: 'empty', style: 'padding:20px' }, 'Nothing to copy: the player already has everything the PC folders hold.'));

  // Confirm.
  const pending = p.new + p.changed + p.remove;
  const go = h('button', { class: 'btn led', type: 'button', id: 'sy-go', disabled: pending === 0 || !p.fits },
    pending === 0 ? 'Nothing to do' : 'Copy ' + (p.new + p.changed) + ' file' + (p.new + p.changed === 1 ? '' : 's') + ' (' + syncSize(p.copyBytes) + ')' + (p.remove ? ' and remove ' + p.remove + removeExtra(p.removeLyrics, p.removeCovers, p.removeFolders) : ''));
  const status = h('span', { id: 'sy-status', role: 'status' }, pending === 0 ? 'Nothing will be copied.' : 'Nothing has been copied yet.');
  go.addEventListener('click', async () => {
    if (p.remove && !confirm('Remove ' + p.remove + ' track' + (p.remove === 1 ? '' : 's') + removeExtra(p.removeLyrics, p.removeCovers, p.removeFolders) + ' from the player? They are files Listwright copied or downloaded, and the tracks are no longer in your PC folders.')) return;
    go.disabled = true;
    try { await call('SyncStartWith', p.id, { lyrics: online && syncUI.opts.lyrics, cover: online && syncUI.opts.cover }); syncUI.showDone = false; showScreen('sync'); }
    catch (e) { go.disabled = false; status.textContent = msg(e); }
  });
  const rescanBtn = h('button', { class: 'btn', type: 'button', onclick: () => syncPlan(main, content, live, true) }, 'Read the PC folders again');
  const foot = h('div', { class: 'foot2' }, h('span', { class: 'led' }), status, h('span', { class: 'sp' }), rescanBtn, go);

  content.replaceChildren(h('div', { class: 'col', style: 'gap:18px' }, h('div', { class: 'review' }, mapping, options), counts, artCheckCard(((state.settings && state.settings.libraryFolders) || []).filter(f => f.ok).map(f => ({ root: f.path, label: f.path })), () => syncUI.opts.embed, 'sy-check'), picker, list));
  main.querySelectorAll('.foot2').forEach(f => f.remove());
  main.append(foot);
}

function syncRunning(main, content, live, st) {
  main.querySelectorAll('.foot2').forEach(f => f.remove());
  const bar = h('i', { style: 'width:0%' });
  const title = h('b', { id: 'sy-title' }, 'Copying…');
  const detail = h('div', { class: 'mono', id: 'sy-detail', style: 'overflow-wrap:anywhere' });
  const sub = h('div', { class: 'note', style: 'margin:0', id: 'sy-sub' });
  const cancel = h('button', { class: 'btn', type: 'button', id: 'sy-cancel', onclick: async e => { e.target.disabled = true; e.target.textContent = 'Cancelling…'; await call('SyncCancel'); } }, 'Cancel');
  content.replaceChildren(h('div', { class: 'card', style: 'padding:20px;display:flex;flex-direction:column;gap:12px;max-width:760px' },
    title, h('div', { class: 'meter', role: 'progressbar' }, bar), sub, detail,
    h('div', { class: 'note', style: 'margin:0' }, 'Each file is written under a temporary name, checked, then renamed. Cancelling removes the file being copied and leaves everything already finished in place.'),
    h('div', null, cancel)));
  const draw = s => {
    if (!live()) { syncUI.onStatus = null; return; }
    if (s.phase === 'done') { syncUI.onStatus = null; syncUI.showDone = true; clearInterval(poll); refreshStorages().then(() => live() && showScreen('sync')); return; }
    const pr = s.progress || {};
    if (s.phase === 'lyrics' || s.phase === 'art') {
      const ex = s.extras || {};
      title.textContent = s.phase === 'art' ? 'Fetching cover art…' : 'Fetching lyrics…';
      bar.style.width = (ex.total ? Math.round(100 * ex.done / ex.total) : 0) + '%';
      sub.textContent = fmt(ex.done) + ' of ' + fmt(ex.total) + (s.phase === 'art' ? ' albums' : ' tracks') + ' · the copy is finished';
      detail.textContent = ex.current || '';
      return;
    }
    if (s.phase === 'rescan') { title.textContent = 'Reading the player again…'; sub.textContent = ''; detail.textContent = ''; bar.style.width = '100%'; cancel.disabled = true; return; }
    title.textContent = s.phase === 'remove' ? 'Removing files that are gone from the PC…' : 'Copying…';
    const pct = pr.bytesTotal ? Math.round(100 * pr.bytesDone / pr.bytesTotal) : (pr.filesTotal ? Math.round(100 * pr.filesDone / pr.filesTotal) : 0);
    bar.style.width = pct + '%';
    sub.textContent = fmt(pr.filesDone) + ' of ' + fmt(pr.filesTotal) + ' files' + (s.phase === 'copy' ? ' · ' + syncSize(pr.bytesDone) + ' of ' + syncSize(pr.bytesTotal) : '');
    detail.textContent = pr.file || '';
  };
  syncUI.onStatus = draw;
  const poll = setInterval(async () => { if (!live()) { clearInterval(poll); return; } try { draw(await call('SyncStatus')); } catch (e) { /* the next tick tries again */ } }, 1500);
  draw(st);
}

// "9 lyrics files, 2 covers, 3 empty folders": what goes along with the removed tracks.
function removeBits(lyrics, covers, folders) {
  const bits = [];
  if (lyrics) bits.push(fmt(lyrics) + ' lyrics file' + (lyrics === 1 ? '' : 's'));
  if (covers) bits.push(fmt(covers) + ' cover' + (covers === 1 ? '' : 's'));
  if (folders) bits.push(fmt(folders) + ' empty folder' + (folders === 1 ? '' : 's'));
  return bits.join(', ');
}
function removeExtra(lyrics, covers, folders) {
  const b = removeBits(lyrics, covers, folders);
  return b ? ' (+ ' + b + ')' : '';
}
function syncDone(content, st) {
  const r = st.result || {};
  const lines = [];
  if (r.copied) lines.push(fmt(r.copied) + ' new file' + (r.copied === 1 ? '' : 's') + ' copied');
  if (r.updated) lines.push(fmt(r.updated) + ' updated');
  if (r.removed) lines.push(fmt(r.removed) + ' removed' + removeExtra(r.removedLyrics, r.removedCovers, r.removedFolders));
  if (r.embedded) lines.push(fmt(r.embedded) + ' cop' + (r.embedded === 1 ? 'y' : 'ies') + ' got embedded cover art');
  if (st.lateEmbedded) lines.push(fmt(st.lateEmbedded) + ' cop' + (st.lateEmbedded === 1 ? 'y' : 'ies') + ' got a fetched cover embedded');
  if (r.skipped) lines.push(fmt(r.skipped) + ' left alone (changed on the player since the review)');
  if (r.failed) lines.push(fmt(r.failed) + ' failed');
  const head = r.cancelled ? 'Cancelled' : r.noSpace ? 'The player is full' : st.error ? 'Stopped' : 'Sync finished';
  content.replaceChildren(h('div', { class: 'col', style: 'max-width:760px;gap:14px' },
    h('div', { class: 'card result' }, h('span', { class: 'label' }, head),
      h('div', null, h('span', { class: (r.cancelled || r.noSpace || st.error || r.failed) ? 'pill warn' : 'pill' }, h('span', { class: (r.cancelled || r.noSpace || st.error || r.failed) ? 'led warn' : 'led' }), head)),
      h('div', { id: 'sy-summary' }, lines.length ? lines.map(l => h('div', null, l)) : h('div', null, 'Nothing was copied.')),
      r.bytes ? h('div', { class: 'note', style: 'margin:0' }, syncSize(r.bytes) + ' written.') : null,
      r.cancelled ? h('div', { class: 'note', style: 'margin:0' }, 'No partial file was left on the player, and the record of what Listwright copied matches what is there.') : null,
      st.error ? h('div', { class: 'err' }, st.error) : null,
      embedNotes(r, st),
      st.extrasResult ? h('div', { id: 'sy-extras' }, h('span', { class: 'label' }, 'Lyrics and art'), extrasResult(st.extrasResult)) : null,
      r.errors && r.errors.length ? h('div', { class: 'err' }, r.errors.slice(0, 8).map(x => h('div', null, x)), r.errors.length > 8 ? h('div', null, '…') : null) : null,
      h('div', { class: 'note', style: 'margin:0' }, 'The player’s library has been read again. Playlists only list files that exist, so rebuild them now.'),
      h('div', { style: 'display:flex;gap:10px;flex-wrap:wrap' },
        h('button', { class: 'btn led', type: 'button', id: 'sy-playlists', onclick: () => showScreen('write') }, 'Review and rebuild the playlists…'),
        h('button', { class: 'btn', type: 'button', onclick: () => { syncUI.showDone = false; syncUI.plan = null; showScreen('sync'); } }, 'Sync again')))));
}

// Tracks that stayed plain copies although art was wanted, with the reason.
function embedNotes(r, st) {
  const notes = (r.embedNotes || []).concat(st.lateEmbedNotes || []);
  if (!notes.length) return null;
  return h('details', { id: 'sy-embednotes' }, h('summary', null, notes.length + (r.embedNotesMore ? '+' : '') + ' track' + (notes.length === 1 ? '' : 's') + ' without embedded art from this sync'),
    notes.slice(0, 40).map(n => h('div', { class: 'mono', style: 'overflow-wrap:anywhere' }, n.path + ' — ' + n.reason)),
    notes.length > 40 ? h('div', { class: 'note' }, '…') : null);
}
