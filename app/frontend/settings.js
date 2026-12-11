'use strict';
// Settings screen: the device drawing (model, colour) and the person's own
// Last.fm API key. The key is stored in settings.json on this computer only and
// is never sent back to the page after it is saved.

async function viewSettings(main, live) {
  const sv = await call('Settings');
  if (!live()) return;
  state.settings = sv;
  const status = h('span', { class: 'note', style: 'margin:0', role: 'status' });
  const { content } = frame(main, 'Settings', status);
  const draft = { deviceColor: sv.deviceColor, deviceModel: sv.deviceModel };

  const preview = h('div', { class: 'dev-big', id: 'dev-preview' });
  const drawn = () => {
    const d = deviceFor(current());
    preview.replaceChildren(deviceSVG(d.body, draft.deviceColor));
  };
  const save = async (extra, okText) => {
    try {
      const r = await call('SaveSettings', Object.assign({ deviceColor: draft.deviceColor, deviceModel: draft.deviceModel }, extra || {}));
      state.settings = r; Object.assign(sv, r);
      status.textContent = okText || 'Saved.';
      renderNav();
      return r;
    } catch (e) { status.textContent = ''; alert(msg(e)); }
  };

  const det = current();
  const detected = det && det.model && det.model.known ? 'Detected on this player: ' + det.model.name + '.' : 'Nothing on this player names its model, so the generic A50-series drawing is used.';
  const swatches = h('div', { class: 'seg', role: 'radiogroup', 'aria-label': 'Colour' }, sv.colours.map(c =>
    h('button', { type: 'button', role: 'radio', 'aria-checked': String(c === draft.deviceColor), class: c === draft.deviceColor ? 'on' : '', 'data-colour': c, onclick: e => {
      draft.deviceColor = c; state.settings = Object.assign({}, state.settings, draft);
      swatches.querySelectorAll('button').forEach(b => { const on = b.dataset.colour === c; b.classList.toggle('on', on); b.setAttribute('aria-checked', String(on)); });
      drawn(); save();
    } }, h('span', { class: 'sw', style: 'background:' + DEVICE_COLOURS[c][1] }), DEVICE_COLOURS[c][0])));

  const keyIn = h('input', { type: 'password', id: 'lfkey', autocomplete: 'off', spellcheck: 'false', placeholder: sv.lastfmKeySet ? '•••• •••• saved key ends …' + sv.lastfmKeyTail : 'Paste your Last.fm API key', 'aria-label': 'Last.fm API key', style: 'width:340px' });
  const keyState = h('span', { class: 'pill' + (sv.lastfmKeySet ? '' : ' mute') }, sv.lastfmKeySet ? 'Key saved' : 'No key');
  const keyBtn = h('button', { class: 'btn pri', type: 'button', id: 'lfsave', onclick: async () => {
    const v = keyIn.value.trim();
    if (!v) { status.textContent = 'Paste a key first.'; return; }
    const r = await save({ lastfmKey: v }, 'Last.fm key saved on this computer.');
    if (r) { keyIn.value = ''; showScreen('settings'); }
  } }, 'Save key');
  const clearBtn = h('button', { class: 'btn', type: 'button', id: 'lfclear', disabled: !sv.lastfmKeySet, onclick: async () => {
    const r = await save({ clearLastfmKey: true }, 'Last.fm key removed.');
    if (r) showScreen('settings');
  } }, 'Remove key');

  const onlineBox = h('input', { type: 'checkbox', id: 'online', checked: !!sv.onlineLookups, onchange: async e => {
    const r = await save({ onlineLookups: e.target.checked }, e.target.checked ? 'Online lookups are on.' : 'Online lookups are off.');
    if (!r) e.target.checked = !e.target.checked;
    else onlineNote.textContent = r.onlineLookups ? 'On: Lyrics & art may ask the online services when you press Fetch.' : 'Off: nothing is sent anywhere.';
  } });
  const onlineNote = h('div', { class: 'note', style: 'margin:0', id: 'online-note' }, sv.onlineLookups ? 'On: Lyrics & art may ask the online services when you press Fetch.' : 'Off: nothing is sent anywhere.');
  const onlineCard = h('div', { class: 'card', style: 'padding:18px;display:flex;flex-direction:column;gap:12px', id: 'online-card' },
    h('h3', { style: 'margin:0;font:400 20px var(--f-disp)' }, 'Online lookups'),
    h('label', { class: 'opt' }, onlineBox, h('span', null, h('b', null, 'Allow Lyrics & art to look things up online'),
      h('small', null, 'Off by default. ' + PRIVACY_TEXT))),
    onlineNote);

  const syncBox = (id, key, on, title, small) => h('label', { class: 'opt' },
    h('input', { type: 'checkbox', id, checked: on, onchange: async e => {
      const r = await save({ [key]: e.target.checked }, 'Sync defaults saved.');
      if (!r) e.target.checked = !e.target.checked; else syncUI.seeded = false;
    } }), h('span', null, h('b', null, title), h('small', null, small)));
  const syncCard = h('div', { class: 'card', style: 'padding:18px;display:flex;flex-direction:column;gap:12px', id: 'sync-card' },
    h('h3', { style: 'margin:0;font:400 20px var(--f-disp)' }, 'Sync defaults'),
    syncBox('syncdef-rem', 'syncRemove', !!sv.syncRemove, 'Remove from the player what is no longer on the PC', 'Off is the safe choice. This is only the starting choice on the Sync music screen.'),
    syncBox('syncdef-art', 'syncArt', sv.syncArt !== false, 'Copy album art', 'The starting choice on the Sync music screen.'),
    syncBox('syncdef-embed', 'embedArt', sv.embedArt !== false, 'Embed cover art in copies on the player (A55 shows embedded art only)', 'On by default. Users report that the A55 ignores cover.jpg and folder.jpg and shows only art inside the file, as baseline JPEG or non-interlaced PNG; this is not confirmed by Sony. Only the copies on the player are changed, never the PC files.'));
  const setupCard = h('div', { class: 'card', style: 'padding:18px;display:flex;flex-direction:column;gap:12px', id: 'setup-card' },
    h('h3', { style: 'margin:0;font:400 20px var(--f-disp)' }, 'First-run setup'),
    h('div', { class: 'note', style: 'margin:0' }, 'The short guide that opens on first launch: your player, your music folders, and the online services.'),
    h('div', null, h('button', { class: 'btn', type: 'button', id: 'setup-again', onclick: () => openWizard() }, 'Run setup again')));

  const libs = sv.libraryFolders || [];
  const pathIn = h('input', { type: 'text', id: 'libpath', placeholder: 'Or type a folder path, e.g. D:/Music', 'aria-label': 'Library folder path', style: 'width:300px' });
  const addLib = fn => async () => {
    try { await fn(); showScreen('settings'); } catch (e) { status.textContent = ''; alert(msg(e)); }
  };
  const libCard = h('div', { class: 'card', style: 'padding:18px;display:flex;flex-direction:column;gap:12px' },
    h('h3', { style: 'margin:0;font:400 20px var(--f-disp)' }, 'PC library folders'),
    h('div', { class: 'note', style: 'margin:0' }, 'Sync music copies these folders to the player, keeping the folders below them: D:/Music/Radiohead/OK Computer/01.flac goes to MUSIC/Radiohead/OK Computer/01.flac. Nothing is changed in these folders.'),
    libs.length ? libs.map(f => h('div', { class: 'pl lib-row', title: f.path },
      h('span', { class: 'pill' + (f.ok ? '' : ' warn') }, f.ok ? 'Found' : 'Not found'), h('span', { class: 'mono' }, f.path),
      h('button', { class: 'btn', type: 'button', 'aria-label': 'Remove ' + f.path, onclick: addLib(() => call('RemoveLibraryFolder', f.path)) }, 'Remove')))
      : h('div', { class: 'note', style: 'margin:0' }, 'No folders yet.'),
    h('div', { style: 'display:flex;gap:8px;align-items:center;flex-wrap:wrap' },
      h('button', { class: 'btn pri', type: 'button', id: 'libadd', onclick: addLib(() => call('AddLibraryFolder')) }, 'Add folder…'),
      pathIn, h('button', { class: 'btn', type: 'button', id: 'libaddpath', onclick: addLib(() => { const v = pathIn.value.trim(); if (!v) throw 'Type a folder path first.'; return call('AddLibraryFolderPath', v); }) }, 'Add')));

  content.append(h('div', { class: 'two', style: 'grid-template-columns:200px 1fr;height:auto' },
    h('div', { class: 'devcard' }, preview, h('b', { class: 'dn' }, deviceFor(det).name)),
    h('div', { class: 'col', style: 'gap:22px;max-width:640px' }, libCard,
      h('div', { class: 'card', style: 'padding:18px;display:flex;flex-direction:column;gap:12px' },
        h('h3', { style: 'margin:0;font:400 20px var(--f-disp)' }, 'Player drawing'),
        h('div', { class: 'note', style: 'margin:0' }, detected + ' Listwright works with the Sony NW-A50 series (A55, A56, A57) only; the name is a guess from the volume label and small files at the root of the drive, not checked on a real player.'),
        h('div', { class: 'field' }, h('span', { class: 'label' }, 'Colour'), swatches)),
      onlineCard,
      syncCard,
      setupCard,
      h('div', { class: 'card', style: 'padding:18px;display:flex;flex-direction:column;gap:12px' },
        h('h3', { style: 'margin:0;font:400 20px var(--f-disp)' }, 'Last.fm'),
        h('div', { class: 'note', style: 'margin:0' }, 'The From your taste screen uses this, only if you choose the Last.fm engine, and so does sending plays (below). Make a key at last.fm/api and paste it here. Listwright ships none. Scrobble upload works with a free Last.fm account. Taste playlists use Last.fm’s similar-artists data, which Last.fm’s API terms (last.fm/api/tos) reserve for Pro subscribers. The key is stored in your Listwright settings folder on this computer, and only artist names are ever sent to Last.fm.'),
        h('div', null, h('button', { class: 'btn', type: 'button', id: 'openfolder', onclick: async () => {
          try { await call('OpenSettingsFolder'); } catch (e) { status.textContent = ''; alert(msg(e)); }
        } }, 'Open folder')),
        h('div', { style: 'display:flex;gap:8px;align-items:center;flex-wrap:wrap' }, keyIn, keyBtn, clearBtn, keyState)),
      lastfmConnectCard(sv, save, status))));
  drawn();
}
