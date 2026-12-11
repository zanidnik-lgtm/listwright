'use strict';
// First-run wizard. It opens by itself while Settings say onboarded is false
// and can be run again from Settings. It only uses what the screens already
// use: Storages / PickFolder, AddLibraryFolder, SaveSettings and the Last.fm
// client behind TestLastFMKey. Every step can be skipped, and a skipped step
// changes nothing. The choices land in the same settings fields Settings edits.

const OB_STEPS = ['Welcome', 'Your player', 'Your music', 'Online services', 'Done'];
const LASTFM_KEY_URL = 'https://www.last.fm/api/account/create';

let obW = null; // the wizard being shown: { step, sv, ... }

// openExternal shows a page in the system browser (Wails), never in this window.
function openExternal(url) {
  if (window.runtime && window.runtime.BrowserOpenURL) window.runtime.BrowserOpenURL(url);
  else window.open(url, '_blank', 'noopener');
}

async function openWizard() {
  if (obW) return;
  const sv = await call('Settings');
  obW = {
    step: 0, sv, error: '',
    probeNow: false,
    libs: sv.libraryFolders || [],
    remove: !!sv.syncRemove, art: sv.syncArt !== false,
    lf: { on: !!sv.lastfmKeySet, touched: false, key: '', result: null, testing: false },
    lyrics: !!sv.onlineLookups, covers: !!sv.onlineLookups,
  };
  const ov = h('div', { class: 'ob-ov', id: 'ob' });
  document.body.append(ov);
  obRender();
  if (!state.storages.length) refreshStorages().then(() => { if (obW && obW.step === 1) obRender(); }).catch(() => {});
}

async function closeWizard(next) {
  const ov = document.getElementById('ob');
  if (ov) ov.remove();
  obW = null;
  try { state.settings = await call('Settings'); } catch (e) { /* the screen shows its own error */ }
  syncUI.seeded = false;
  renderNav();
  showScreen(next || state.screen);
}

// obSave writes settings through the same binding Settings uses. The colour and
// model are sent back unchanged, because SaveSettings replaces them.
async function obSave(extra) {
  const sv = obW.sv;
  obW.sv = await call('SaveSettings', Object.assign({ deviceColor: sv.deviceColor, deviceModel: sv.deviceModel }, extra));
  state.settings = obW.sv;
  return obW.sv;
}

function obSwitch(id, on, label, onchange) {
  return h('label', { class: 'ob-swl' }, h('input', { type: 'checkbox', role: 'switch', class: 'ob-sw', id, checked: on, 'aria-label': label, onchange: e => onchange(e.target.checked) }),
    h('span', null, on ? 'On' : 'Off'));
}

/* ----------------------------------------------------------------- steps */

function obWelcome() {
  return [
    h('p', { class: 'ob-lead' }, 'Listwright makes playlists for a Sony NW-A50-series player and copies your music to it. Five short steps set it up. You can skip any of them.'),
    h('div', { class: 'ob-two' },
      h('div', { class: 'card ob-box' }, h('span', { class: 'label' }, 'What it does'),
        h('ul', null, ['Smart playlists from rules, and manual playlists you arrange yourself',
          'Sync: copy your PC music folders to the player, after a review',
          'Preview any track before it goes on the player',
          'Lyrics and missing cover art, if you allow online lookups'].map(t => h('li', null, t)))),
      h('div', { class: 'card ob-box' }, h('span', { class: 'label' }, 'What it never does'),
        h('ul', null, ['Change your music files: tags and audio are never rewritten',
          'Touch files it did not write: playlists and files made by anything else are left alone',
          'Send anything anywhere until you switch a service on'].map(t => h('li', null, t))))),
  ];
}

function obPlayer() {
  const W = obW;
  const ss = state.storages;
  const redo = () => obRender();
  const detect = h('button', { class: 'btn', type: 'button', id: 'ob-detect', onclick: async () => {
    try { await refreshStorages(); } catch (e) { W.error = msg(e); }
    redo();
  } }, 'Detect again');
  const pick = h('button', { class: 'btn', type: 'button', id: 'ob-pick', onclick: async () => {
    try { const s = await call('PickFolder'); if (s) { await refreshStorages(); chooseStorage(s.root); } } catch (e) { W.error = msg(e); }
    redo();
  } }, 'Pick folder…');
  const rows = ss.length ? ss.map(s => h('div', { class: 'pl ob-store', title: s.root },
    h('span', { class: 'pill' + (s.root === state.root ? '' : ' mute') }, s.root === state.root ? 'Chosen' : 'Found'),
    h('span', null, storageName(s) + (s.label ? ' (' + s.label + ')' : '') + ' · ' + s.root + ' · ' + fmt(s.tracks) + ' tracks'),
    s.root === state.root ? null : h('button', { class: 'btn', type: 'button', onclick: () => { chooseStorage(s.root); redo(); } }, 'Use this'))) :
    [h('div', { class: 'note', style: 'margin:0' }, 'No player found yet. Connect it over USB as a drive, then press Detect again, or pick its folder by hand.')];
  const probe = h('div', { class: 'card ob-box' }, h('span', { class: 'label' }, 'Format probe'),
    h('div', { class: 'note', style: 'margin:0' }, 'The firmware’s accepted playlist spelling is not known until it is tested. Listwright writes ten test playlists and asks which ones play.'),
    h('div', { class: 'eng', style: 'grid-template-columns:1fr 1fr' },
      [[false, 'Later', 'Run it from Format probe in the sidebar.'], [true, 'Right after setup', 'The last step will offer it first.']].map(([v, t, s]) =>
        h('label', null, h('input', { type: 'radio', name: 'ob-probe', value: String(v), checked: W.probeNow === v, onchange: () => { W.probeNow = v; } }), h('span', null, h('b', null, t), h('small', null, s))))));
  return [
    h('p', { class: 'ob-lead' }, 'Connect the player over USB as a drive. Listwright looks for a drive with a MUSIC folder.'),
    W.error ? h('div', { class: 'err', role: 'alert' }, W.error) : null,
    h('div', { class: 'card ob-box' }, rows, h('div', { style: 'display:flex;gap:8px;margin-top:8px' }, detect, pick)),
    h('div', { class: 'note' }, 'Internal memory and microSD are handled separately: a playlist can only list tracks from its own storage, so Listwright builds each one on its own and never mixes them.'),
    probe,
  ];
}

function obLibrary() {
  const W = obW;
  const status = h('div', { class: 'err', role: 'alert', hidden: !W.error }, W.error);
  const run = fn => async () => {
    try { W.error = ''; const r = await fn(); if (r) W.libs = r.libraryFolders || []; } catch (e) { W.error = msg(e); }
    obRender();
  };
  const pathIn = h('input', { type: 'text', id: 'ob-libpath', placeholder: 'Or type a folder path, e.g. D:/Music', 'aria-label': 'Library folder path', style: 'width:300px' });
  return [
    h('p', { class: 'ob-lead' }, 'Choose the folders on this PC that hold your music. Sync reads them and copies them to the player. Nothing in them is changed.'),
    status,
    h('div', { class: 'card ob-box' }, h('span', { class: 'label' }, 'Music folders on this PC'),
      W.libs.length ? W.libs.map(f => h('div', { class: 'pl lib-row', title: f.path },
        h('span', { class: 'pill' + (f.ok ? '' : ' warn') }, f.ok ? 'Found' : 'Not found'), h('span', { class: 'mono' }, f.path),
        h('button', { class: 'btn', type: 'button', 'aria-label': 'Remove ' + f.path, onclick: run(() => call('RemoveLibraryFolder', f.path)) }, 'Remove')))
        : h('div', { class: 'note', style: 'margin:0' }, 'No folders yet.'),
      h('div', { style: 'display:flex;gap:8px;align-items:center;flex-wrap:wrap;margin-top:8px' },
        h('button', { class: 'btn pri', type: 'button', id: 'ob-libadd', onclick: run(() => call('AddLibraryFolder')) }, 'Add folder…'),
        pathIn, h('button', { class: 'btn', type: 'button', id: 'ob-libaddpath', onclick: run(() => { const v = pathIn.value.trim(); if (!v) throw 'Type a folder path first.'; return call('AddLibraryFolderPath', v); }) }, 'Add'))),
    h('div', { class: 'card ob-box' }, h('span', { class: 'label' }, 'Sync defaults'),
      h('label', { class: 'opt' }, h('input', { type: 'checkbox', id: 'ob-rem', checked: W.remove, onchange: e => { W.remove = e.target.checked; } }),
        h('span', null, h('b', null, 'Remove from the player what is no longer on the PC'), h('small', null, 'Off is the safe choice. Only files Listwright itself copied are ever removed.'))),
      h('label', { class: 'opt' }, h('input', { type: 'checkbox', id: 'ob-art', checked: W.art, onchange: e => { W.art = e.target.checked; } }),
        h('span', null, h('b', null, 'Copy cover art'), h('small', null, 'cover.jpg, folder.jpg and *.png that sit next to the tracks.')))),
  ];
}

function obService(title, sw, sends, extra) {
  return h('div', { class: 'card ob-box ob-svc' },
    h('div', { style: 'display:flex;align-items:center;gap:12px' }, h('h3', null, title), h('span', { class: 'sp' }), sw),
    h('div', { class: 'note', style: 'margin:0' }, h('b', null, 'Sends: '), sends), extra);
}

function obOnline() {
  const W = obW, lf = W.lf, sv = W.sv;
  const keyIn = h('input', { type: 'password', id: 'ob-lfkey', autocomplete: 'off', spellcheck: 'false', value: lf.key, 'aria-label': 'Last.fm API key',
    placeholder: sv.lastfmKeySet ? 'A key is saved (ends …' + sv.lastfmKeyTail + '). Paste a new one to replace it.' : 'Paste your Last.fm API key', style: 'width:100%',
    oninput: e => { lf.key = e.target.value; lf.result = null; testBtn.disabled = lf.testing || !(lf.key.trim() || sv.lastfmKeySet); res.replaceChildren(); } });
  const res = h('span', { id: 'ob-lfresult', role: 'status', class: 'ob-res' });
  const show = () => { res.className = 'ob-res' + (lf.result ? (lf.result.ok ? ' ok' : ' bad') : ''); res.textContent = lf.testing ? 'Asking Last.fm…' : (lf.result ? (lf.result.ok ? 'OK: ' : 'Not OK: ') + lf.result.message : ''); };
  const testBtn = h('button', { class: 'btn', type: 'button', id: 'ob-lftest', disabled: !(lf.key.trim() || sv.lastfmKeySet), onclick: async () => {
    if (!lf.on) return;
    lf.testing = true; lf.result = null; testBtn.disabled = true; show();
    try { lf.result = await call('TestLastFMKey', lf.key.trim()); } catch (e) { lf.result = { ok: false, message: msg(e) }; }
    lf.testing = false; testBtn.disabled = false; show();
  } }, 'Test key');
  const lfExtra = lf.on ? h('div', { class: 'ob-how' },
    h('div', null, 'To get a key (you need a Last.fm account). Taste playlists use Last.fm’s similar-artists data, which Last.fm’s API terms (last.fm/api/tos) reserve for Pro subscribers; scrobble upload works with a free account.'),
    h('ol', null,
      h('li', null, 'Open ', h('button', { class: 'ob-link', type: 'button', id: 'ob-lfopen', onclick: () => openExternal(LASTFM_KEY_URL) }, LASTFM_KEY_URL), ' in your browser.'),
      h('li', null, 'Application name: ', h('b', null, 'Listwright'), '. Description: anything, for example “playlists for my own music”.'),
      h('li', null, 'Leave the callback URL and the application homepage empty.'),
      h('li', null, 'Copy the ', h('b', null, 'API key'), ' and paste it below. The shared secret is not needed for playlists: leave it out. Only the optional “send plays to Last.fm” feature needs it, and that is set up later in Settings.')),
    keyIn,
    h('div', { style: 'display:flex;gap:10px;align-items:center;margin-top:8px' }, testBtn, res),
    h('div', { class: 'note', style: 'margin:6px 0 0' }, 'Test key makes one request to Last.fm, only when you press it.')) : null;
  const sw = (id, on, label, set) => obSwitch(id, on, label, v => { set(v); obRender(); });
  return [
    h('p', { class: 'ob-lead' }, 'Everything here is off until you switch it on. Nothing is sent anywhere otherwise.'),
    obService('Last.fm', sw('ob-sw-lastfm', lf.on, 'Last.fm', v => { lf.on = v; lf.touched = true; lf.result = null; }),
      'artist names from your music, and your key, to ws.audioscrobbler.com. Only used by “From your taste” with the Last.fm engine. Turning this off removes a saved key from this computer.', lfExtra),
    obService('LRCLIB: lyrics', sw('ob-sw-lyrics', W.lyrics, 'LRCLIB lyrics', v => { W.lyrics = v; }),
      'artist, album and track names and the track length, to lrclib.net, when you fetch lyrics. No key.'),
    obService('MusicBrainz + Cover Art Archive: missing covers', sw('ob-sw-covers', W.covers, 'MusicBrainz and Cover Art Archive covers', v => { W.covers = v; }),
      'artist and album names, to musicbrainz.org and coverartarchive.org, when you fetch missing covers. No key.'),
    h('div', { class: 'note' }, 'Lyrics and covers share one online switch in Settings: it is on if either is on here. You still choose what to fetch each time you sync. You can change all of this later in Settings.'),
  ];
}

function obDone() {
  const W = obW, sv = W.sv, c = current();
  const rows = [
    ['Player', c ? storageName(c) + ' (' + c.root + ')' : 'Not chosen yet'],
    ['Music folders', sv.libraryFolders && sv.libraryFolders.length ? sv.libraryFolders.length + ' on this PC' : 'None yet'],
    ['Sync defaults', (sv.syncRemove ? 'Remove on sync: on' : 'Remove on sync: off') + ' · ' + (sv.syncArt ? 'Copy cover art: on' : 'Copy cover art: off')],
    ['Last.fm', sv.lastfmKeySet ? 'On, key saved' : 'Off'],
    ['Lyrics (LRCLIB)', sv.onlineLookups && W.lyrics ? 'On' : 'Off'],
    ['Covers (MusicBrainz)', sv.onlineLookups && W.covers ? 'On' : 'Off'],
    ['Format probe', W.probeNow ? 'Run it next' : 'Later'],
  ];
  const go = (screen) => () => closeWizard(screen);
  return [
    h('p', { class: 'ob-lead' }, 'Setup is finished. Everything can be changed in Settings, and “Run setup again” brings this back.'),
    h('div', { class: 'card ob-box', id: 'ob-summary' }, h('div', { class: 'kv' }, rows.flatMap(([k, v]) => [h('span', null, k), h('span', null, v)]))),
    h('div', { class: 'ob-next' },
      W.probeNow && c ? h('button', { class: 'btn pri', type: 'button', onclick: go('probe') }, 'Run the format probe') : null,
      h('button', { class: W.probeNow && c ? 'btn' : 'btn pri', type: 'button', id: 'ob-go-smart', onclick: go('smart') }, 'Build your first smart playlist'),
      h('button', { class: 'btn', type: 'button', id: 'ob-go-sync', onclick: go('sync') }, 'Sync music'),
      h('button', { class: 'btn', type: 'button', id: 'ob-go-device', onclick: go('device') }, 'Go to Device')),
  ];
}

/* ------------------------------------------------------------- the frame */

// obApply saves what a step chose. It runs on Next, never on Skip.
async function obApply(step) {
  const W = obW;
  if (step === 2) {
    await obSave({ syncRemove: W.remove, syncArt: W.art });
  } else if (step === 3) {
    const extra = { onlineLookups: W.lyrics || W.covers };
    if (W.lf.on && W.lf.key.trim()) extra.lastfmKey = W.lf.key.trim();
    else if (!W.lf.on && W.lf.touched && W.sv.lastfmKeySet) extra.clearLastfmKey = true;
    await obSave(extra);
    W.lf.key = ''; W.lf.on = !!W.sv.lastfmKeySet;
    W.libs = W.sv.libraryFolders || W.libs;
  }
}

async function obGo(to, apply) {
  const W = obW;
  try {
    if (apply) await obApply(W.step);
    W.error = '';
    W.step = to;
    if (to === 4) await obSave({ onboarded: true });
  } catch (e) { W.error = msg(e); }
  syncUI.seeded = false;
  obRender();
}

function obRender() {
  const W = obW;
  if (!W) return;
  const ov = document.getElementById('ob');
  const steps = [obWelcome, obPlayer, obLibrary, obOnline, obDone];
  const last = W.step === steps.length - 1;
  const dots = h('div', { class: 'ob-dots', role: 'list', 'aria-label': 'Step ' + (W.step + 1) + ' of ' + steps.length },
    OB_STEPS.map((n, i) => h('span', { role: 'listitem', class: 'ob-dot' + (i === W.step ? ' cur' : i < W.step ? ' done' : ''), 'aria-current': i === W.step ? 'step' : null, title: n })));
  const title = h('h2', { id: 'ob-title', tabindex: '-1' }, OB_STEPS[W.step]);
  const body = h('div', { class: 'ob-body' }, ...steps[W.step]());
  const foot = h('div', { class: 'ob-foot' },
    h('button', { class: 'btn', type: 'button', id: 'ob-back', disabled: W.step === 0, onclick: () => obGo(W.step - 1, false) }, 'Back'),
    h('span', { class: 'sp' }),
    last ? null : h('button', { class: 'btn', type: 'button', id: 'ob-skip', onclick: () => obGo(W.step + 1, false) }, 'Skip this step'),
    last ? h('button', { class: 'btn', type: 'button', id: 'ob-close', onclick: () => closeWizard() }, 'Close')
      : h('button', { class: 'btn pri', type: 'button', id: 'ob-next', onclick: () => obGo(W.step + 1, true) }, W.step === 0 ? 'Start' : 'Next'));
  const quit = h('button', { class: 'ob-quit', type: 'button', id: 'ob-quit', onclick: async () => {
    try { await obSave({ onboarded: true }); } catch (e) { /* the wizard is closed anyway */ }
    closeWizard();
  } }, last ? '' : 'Skip setup');
  ov.replaceChildren(h('div', { class: 'ob', role: 'dialog', 'aria-modal': 'true', 'aria-labelledby': 'ob-title' },
    h('div', { class: 'ob-head' }, h('span', { class: 'label' }, 'Welcome to Listwright'), dots, quit), title, body, foot));
  title.focus();
}
