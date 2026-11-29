'use strict';
// "Lyrics & art": add .lrc lyrics and a missing cover.jpg next to the tracks of
// a player or of a PC library folder. The scan (what is missing) is local and writes nothing; the
// lookup asks LRCLIB and only runs after the person presses Fetch, and only
// when "Online lookups" is on in Settings. Audio files are never modified.
// The logic is in Go (internal/extras); this file draws the plan, the
// progress with Cancel, and the result with every unmatched item listed.

const extrasUI = { target: '', plan: null, showDone: false, onStatus: null, hooked: false, opts: { lyrics: true, cover: true } };

const PRIVACY_TEXT = 'Only the artist, album and track names, and the length of the track when it can be read, are sent to LRCLIB (lyrics) and to MusicBrainz and the Cover Art Archive (cover art). ' +
  'No audio, no file, no folder path and no account. Listwright identifies itself as “Listwright/version” with its project page. Answers, including “not found”, are kept on this computer for about 30 days.';

// extrasHook listens for progress events; the screen also polls ExtrasStatus, so a missed event cannot leave it stuck.
function extrasHook() {
  if (extrasUI.hooked || !(window.runtime && window.runtime.EventsOn)) return;
  extrasUI.hooked = true;
  const take = st => { if (extrasUI.onStatus) extrasUI.onStatus(st); };
  window.runtime.EventsOn('extras:progress', take);
  window.runtime.EventsOn('extras:done', take);
}

function extrasTargets() {
  const out = state.storages.map(s => ({ root: s.root, label: 'Player: ' + storageName(s) + (s.label ? ' (' + s.label + ')' : '') }));
  const libs = (state.settings && state.settings.libraryFolders) || [];
  libs.filter(f => f.ok).forEach(f => out.push({ root: f.path, label: 'PC folder: ' + f.path }));
  return out;
}

// extrasResult draws counts and lists for a finished run. Used by this screen and by Sync music.
function extrasResult(r) {
  const parts = [];
  parts.push(h('div', { class: 'counts' },
    h('div', { class: 'cnt' }, h('span', { class: 'label' }, 'Lyrics found'), h('b', { class: 'num add-c' }, fmt(r.lyricsFound))),
    h('div', { class: 'cnt' }, h('span', { class: 'label' }, 'Not found'), h('b', { class: 'num' }, fmt(r.lyricsNotFound))),
    h('div', { class: 'cnt' }, h('span', { class: 'label' }, 'Skipped'), h('b', { class: 'num' }, fmt(r.lyricsSkipped)))));
  if (r.artFound || r.artNotFound || r.artSkipped) parts.push(h('div', { class: 'counts' },
    h('div', { class: 'cnt' }, h('span', { class: 'label' }, 'Covers found'), h('b', { class: 'num add-c' }, fmt(r.artFound))),
    h('div', { class: 'cnt' }, h('span', { class: 'label' }, 'Not found'), h('b', { class: 'num' }, fmt(r.artNotFound))),
    h('div', { class: 'cnt' }, h('span', { class: 'label' }, 'Skipped'), h('b', { class: 'num' }, fmt(r.artSkipped)))));
  const row = e => h('div', { class: 'dl' }, h('span', { class: 'nm', title: e.path }, e.label || e.path), h('span', { class: 'sp' }),
    e.detail ? h('span', { class: 'note', style: 'margin:0' }, e.detail) : null,
    h('span', { class: 'pill ' + (e.status === 'found' ? '' : e.status === 'notfound' ? 'mute' : 'warn') }, e.status === 'notfound' ? 'not found' : e.status));
  const un = r.unmatched || [];
  if (un.length) {
    parts.push(h('div', { class: 'card grp ex-unmatched' }, h('div', { class: 'gh' }, h('b', null, 'Not matched'), h('span', { class: 'sp' }),
      h('span', { class: 'note', style: 'margin:0' }, fmt(un.length + (r.unmatchedMore || 0)) + ' item' + (un.length + (r.unmatchedMore || 0) === 1 ? '' : 's'))),
      h('div', { style: 'max-height:260px;overflow:auto' }, un.map(row), r.unmatchedMore ? h('div', { class: 'note' }, '+ ' + fmt(r.unmatchedMore) + ' more') : null)));
  }
  const fd = r.found || [];
  if (fd.length) {
    parts.push(h('details', { class: 'card grp ex-found' }, h('summary', { class: 'gh', style: 'cursor:pointer' }, h('b', null, 'Added (' + fmt(r.lyricsFound + (r.artFound || 0)) + ')')),
      h('div', { style: 'max-height:260px;overflow:auto' }, fd.map(row), (r.lyricsFound + (r.artFound || 0)) > fd.length ? h('div', { class: 'note' }, '+ ' + fmt(r.lyricsFound + (r.artFound || 0) - fd.length) + ' more') : null)));
  }
  return h('div', { class: 'col', style: 'gap:12px' }, parts);
}

async function viewExtras(main, live) {
  extrasHook();
  const targets = extrasTargets();
  if (!targets.some(t => t.root === extrasUI.target)) { extrasUI.target = targets.length ? (targets.find(t => t.root === state.root) || targets[0]).root : ''; extrasUI.plan = null; }
  const picker = targets.length ? h('select', { id: 'ex-target', 'aria-label': 'Folder to fill', onchange: e => { extrasUI.target = e.target.value; extrasUI.plan = null; extrasUI.showDone = false; showScreen('extras'); } },
    targets.map(t => h('option', { value: t.root, selected: t.root === extrasUI.target }, t.label))) : null;
  const { content } = frame(main, 'Lyrics & art', picker);
  if (!targets.length) {
    content.replaceChildren(h('div', { class: 'empty' }, 'No storage or PC library folder to work on. ',
      h('button', { class: 'btn', type: 'button', onclick: () => showScreen('settings') }, 'Open Settings')));
    return;
  }
  const st = await call('ExtrasStatus');
  if (!live()) return;
  if (st.phase === 'run') return extrasRunning(main, content, live, st);
  if (st.phase === 'done' && extrasUI.showDone && st.root.toLowerCase() === extrasUI.target.toLowerCase()) return extrasDone(content, st);
  return extrasPlan(main, content, live);
}

async function extrasPlan(main, content, live) {
  content.replaceChildren(busy('Reading the tracks. A big folder takes a minute.'));
  let p;
  try { p = await call('ExtrasPlan', extrasUI.target); }
  catch (e) {
    if (!live()) return;
    content.replaceChildren(h('div', { class: 'err', role: 'alert' }, msg(e)), h('button', { class: 'btn', type: 'button', onclick: () => showScreen('extras') }, 'Try again'));
    return;
  }
  if (!live()) return;
  extrasUI.plan = p;
  const online = p.online;
  const cnt = (label, n, cls) => h('div', { class: 'cnt' }, h('span', { class: 'label' }, label), h('b', { class: 'num ' + (cls || '') }, fmt(n)));
  const counts = h('div', { class: 'card', style: 'padding:14px' },
    h('div', { class: 'counts', id: 'ex-counts' }, cnt('Tracks', p.tracks), cnt('Have lyrics', p.lyricsHave), cnt('Without lyrics', p.lyricsNeed, 'add-c'), cnt('Cannot be looked up', p.lyricsUntagged)),
    p.lyricsUntagged ? h('div', { class: 'note' }, 'Tracks with no artist or title tag cannot be looked up.') : null,
    h('div', { class: 'counts', id: 'ex-art-counts', style: 'margin-top:14px' }, cnt('Albums', p.albums), cnt('Have art', p.artHave), cnt('Without art', p.artNeed, 'add-c'), cnt('Cannot be looked up', p.artUntagged)),
    h('div', { class: 'note' }, 'An album is a folder with tracks. It has art if a .jpg or .png is in the folder or a track carries a picture. Albums with no album or artist tag, or a folder that mixes albums, cannot be looked up.'));
  const priv = h('div', { class: 'card', style: 'padding:14px;display:flex;flex-direction:column;gap:8px', id: 'ex-privacy' }, h('span', { class: 'label' }, 'Privacy'),
    h('div', { class: 'note', style: 'margin:0' }, PRIVACY_TEXT),
    online ? null : h('div', { class: 'warnbox', role: 'alert' }, h('span', { class: 'led warn', style: 'margin-top:6px' }),
      h('div', null, h('b', null, 'Online lookups are off.'), h('div', { style: 'color:var(--ink2)' }, 'Nothing is sent anywhere until you turn them on in Settings.'),
        h('button', { class: 'btn', type: 'button', style: 'margin-top:8px', onclick: () => showScreen('settings') }, 'Open Settings'))));
  const lyr = h('input', { type: 'checkbox', id: 'ex-lyrics', checked: extrasUI.opts.lyrics, onchange: e => { extrasUI.opts.lyrics = e.target.checked; sync(); } });
  const cov = h('input', { type: 'checkbox', id: 'ex-cover', checked: extrasUI.opts.cover, onchange: e => { extrasUI.opts.cover = e.target.checked; sync(); } });
  const options = h('div', { class: 'card', style: 'padding:14px;display:flex;flex-direction:column;gap:10px' }, h('span', { class: 'label' }, 'What to fetch'),
    h('label', { class: 'opt' }, lyr, h('span', null, h('b', null, 'Lyrics'),
      h('small', null, 'Saved as a .lrc file with the same name next to the track (synced when LRCLIB has it, plain text otherwise). A .lrc you already have is never replaced. Audio files are never changed.'))),
    h('label', { class: 'opt' }, cov, h('span', null, h('b', null, 'Missing cover art'),
      h('small', null, 'For albums without art only: the front cover from MusicBrainz and the Cover Art Archive, saved as cover.jpg in the album folder. Only a confident match (score 90 or more and the same artist) is used; an existing picture is never replaced.'))));
  const list = h('div', { class: 'card grp', id: 'ex-list' },
    h('div', { class: 'gh' }, h('b', null, 'Tracks without lyrics'), h('span', { class: 'sp' }), h('span', { class: 'note', style: 'margin:0' }, p.needLyrics.length ? 'Showing ' + p.needLyrics.length + (p.moreLyrics ? ' of ' + fmt(p.needLyrics.length + p.moreLyrics) : '') : '')),
    p.needLyrics.length ? h('div', { style: 'max-height:300px;overflow:auto' }, p.needLyrics.map(i => h('div', { class: 'dl' }, h('span', { class: 'nm', title: i.path }, i.label), h('span', { class: 'sp' }), h('span', { class: 'mono', style: 'color:var(--ink2)' }, i.path))))
      : h('div', { class: 'empty', style: 'padding:20px' }, 'Every track that can be looked up already has lyrics.'));
  const artList = h('div', { class: 'card grp', id: 'ex-art-list' },
    h('div', { class: 'gh' }, h('b', null, 'Albums without art'), h('span', { class: 'sp' }), h('span', { class: 'note', style: 'margin:0' }, p.needArt.length ? 'Showing ' + p.needArt.length + (p.moreArt ? ' of ' + fmt(p.needArt.length + p.moreArt) : '') : '')),
    p.needArt.length || p.untaggedArt.length ? h('div', { style: 'max-height:300px;overflow:auto' },
      p.needArt.map(i => h('div', { class: 'dl' }, h('span', { class: 'nm', title: i.path }, i.label), h('span', { class: 'sp' }), h('span', { class: 'mono', style: 'color:var(--ink2)' }, i.path || '(top folder)'))),
      p.untaggedArt.map(i => h('div', { class: 'dl' }, h('span', { class: 'nm', title: i.path }, i.label), h('span', { class: 'sp' }), h('span', { class: 'pill warn' }, i.reason))))
      : h('div', { class: 'empty', style: 'padding:20px' }, 'Every album already has art.'));
  const go = h('button', { class: 'btn led', type: 'button', id: 'ex-go' }, 'Fetch');
  const status = h('span', { id: 'ex-status', role: 'status' });
  const rescan = h('button', { class: 'btn', type: 'button', onclick: () => showScreen('extras') }, 'Read the folder again');
  function sync() {
    const nl = extrasUI.opts.lyrics ? p.lyricsNeed : 0, na = extrasUI.opts.cover ? p.artNeed : 0, n = nl + na;
    go.disabled = !online || n === 0;
    go.textContent = !online ? 'Turn on online lookups first' : n === 0 ? 'Nothing to fetch'
      : 'Fetch ' + [nl ? 'lyrics for ' + fmt(nl) + ' track' + (nl === 1 ? '' : 's') : '', na ? 'art for ' + fmt(na) + ' album' + (na === 1 ? '' : 's') : ''].filter(Boolean).join(' and ');
    status.textContent = !online ? 'Nothing is sent: online lookups are off.' : n === 0 ? '' : 'Nothing has been fetched yet.';
  }
  go.addEventListener('click', async () => {
    go.disabled = true;
    try { await call('ExtrasStart', p.id, { lyrics: extrasUI.opts.lyrics, cover: extrasUI.opts.cover }); extrasUI.showDone = false; showScreen('extras'); }
    catch (e) { status.textContent = msg(e); go.disabled = false; }
  });
  sync();
  content.replaceChildren(h('div', { class: 'col', style: 'gap:18px' }, h('div', { class: 'review' }, options, priv), counts, artCheckCard([{ root: extrasUI.target, label: extrasUI.target }], () => !(state.settings && state.settings.embedArt === false), 'ex-check'), list, artList));
  main.querySelectorAll('.foot2').forEach(f => f.remove());
  main.append(h('div', { class: 'foot2' }, h('span', { class: 'led' }), status, h('span', { class: 'sp' }), rescan, go));
}

function extrasRunning(main, content, live, st) {
  main.querySelectorAll('.foot2').forEach(f => f.remove());
  const bar = h('i', { style: 'width:0%' });
  const title = h('b', { id: 'ex-title' }, 'Fetching lyrics…');
  const sub = h('div', { class: 'note', style: 'margin:0', id: 'ex-sub' });
  const detail = h('div', { class: 'mono', id: 'ex-detail', style: 'overflow-wrap:anywhere' });
  const cancel = h('button', { class: 'btn', type: 'button', id: 'ex-cancel', onclick: async e => { e.target.disabled = true; e.target.textContent = 'Cancelling…'; await call('ExtrasCancel'); } }, 'Cancel');
  content.replaceChildren(h('div', { class: 'card', style: 'padding:20px;display:flex;flex-direction:column;gap:12px;max-width:760px' }, title, h('div', { class: 'meter', role: 'progressbar' }, bar), sub, detail,
    h('div', { class: 'note', style: 'margin:0' }, 'Cancelling stops after the item being looked up. Files already added stay, and are recorded.'), h('div', null, cancel)));
  let poll = 0;
  const draw = s => {
    if (!live()) { extrasUI.onStatus = null; clearInterval(poll); return; }
    if (s.phase === 'done') { extrasUI.onStatus = null; clearInterval(poll); extrasUI.showDone = true; showScreen('extras'); return; }
    const pr = s.progress || {};
    title.textContent = pr.phase === 'art' ? 'Fetching cover art…' : 'Fetching lyrics…';
    bar.style.width = (pr.total ? Math.round(100 * pr.done / pr.total) : 0) + '%';
    sub.textContent = fmt(pr.done) + ' of ' + fmt(pr.total) + (pr.phase === 'art' ? ' albums' : ' tracks');
    detail.textContent = pr.current || '';
  };
  extrasUI.onStatus = draw;
  poll = setInterval(async () => { if (!live()) { clearInterval(poll); return; } try { draw(await call('ExtrasStatus')); } catch (e) { /* the next tick tries again */ } }, 1500);
  draw(st);
}

function extrasDone(content, st) {
  const r = st.result || {};
  const head = r.cancelled ? 'Cancelled' : st.error ? 'Stopped' : 'Finished';
  const bad = r.cancelled || st.error;
  content.replaceChildren(h('div', { class: 'col', style: 'max-width:760px;gap:14px' },
    h('div', { class: 'card result' }, h('span', { class: 'label' }, head),
      h('div', null, h('span', { class: bad ? 'pill warn' : 'pill' }, h('span', { class: bad ? 'led warn' : 'led' }), head)),
      st.error ? h('div', { class: 'err' }, st.error) : null,
      h('div', { id: 'ex-summary' }, extrasResult(r)),
      h('div', { class: 'note', style: 'margin:0' }, 'Only .lrc and cover.jpg files were added next to the music. No audio file was changed.'),
      h('div', { style: 'display:flex;gap:10px;flex-wrap:wrap' },
        h('button', { class: 'btn', type: 'button', onclick: () => { extrasUI.showDone = false; extrasUI.plan = null; showScreen('extras'); } }, 'Check again')))));
}
