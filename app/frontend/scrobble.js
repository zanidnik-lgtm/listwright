'use strict';
// Scrobble upload: the scrobbler mod writes .scrobbler.log at the storage root;
// Listwright sends its plays to Last.fm (track.scrobble, batches of 50) and, only
// after the person confirms, renames the log. Signing needs the API's shared
// secret and a session key from the desktop sign-in (Settings).

// scrobbleCard returns the device-page card for each scrobbler log found, or null.
async function scrobbleCards() {
  let logs = [];
  try { logs = (await call('ScrobbleLogs')) || []; } catch (e) { return null; }
  if (!logs.length) return null;
  return h('div', { class: 'col', style: 'gap:12px' }, logs.map(scrobbleCard));
}

function scrobbleCard(l) {
  const out = h('div', { class: 'col', style: 'gap:8px', id: 'sc-out' });
  const send = h('button', { class: 'btn led', type: 'button', id: 'sc-send', disabled: !l.plays || !!l.error,
    onclick: async () => {
      send.disabled = true;
      out.replaceChildren(busy('Sending to Last.fm, 50 plays at a time'));
      try {
        const r = await call('ScrobbleSend', l.root);
        const parts = [h('div', { id: 'sc-summary' }, fmt(r.accepted) + ' of ' + fmt(r.sent) + ' plays accepted' + (r.ignored ? ', ' + fmt(r.ignored) + ' ignored by Last.fm' : '') + '.')];
        (r.why || []).forEach(w => parts.push(h('div', { class: 'note', style: 'margin:0' }, w)));
        if (r.error) parts.push(h('div', { class: 'err', role: 'alert' }, r.error + ' The log was not changed; you can send it again.'));
        if (r.canArchive) {
          const arch = h('button', { class: 'btn', type: 'button', id: 'sc-archive', onclick: async () => {
            if (!confirm('Rename .scrobbler.log on the player to .scrobbler-' + new Date().toISOString().slice(0, 10) + '.log? Only that one file is renamed; the scrobbler starts a new log.')) return;
            arch.disabled = true;
            try { const n = await call('ScrobbleArchive', l.root); out.replaceChildren(h('div', { class: 'pill' }, h('span', { class: 'led' }), 'Archived as ' + n)); }
            catch (e) { arch.disabled = false; alert(msg(e)); }
          } }, 'Archive the log on the player…');
          parts.push(h('div', null, arch), h('div', { class: 'note', style: 'margin:0' }, 'Archiving is optional. Sending the same log again would only repeat plays Last.fm already has.'));
        }
        out.replaceChildren(...parts);
      } catch (e) { out.replaceChildren(h('div', { class: 'err', role: 'alert' }, msg(e))); send.disabled = false; }
    } },
    'Send ' + fmt(l.plays) + ' play' + (l.plays === 1 ? '' : 's') + ' to Last.fm');
  return h('div', { class: 'card', id: 'sc-card', style: 'padding:14px;display:flex;flex-direction:column;gap:10px' },
    h('div', { style: 'display:flex;gap:10px;align-items:center;flex-wrap:wrap' }, h('span', { class: 'label' }, 'Scrobbler log'), h('span', { class: 'pill mute' }, l.root), h('span', { class: 'sp' }), send),
    h('div', { class: 'mono' }, fmt(l.plays) + ' listened play' + (l.plays === 1 ? '' : 's') + (l.skipped ? ' · ' + fmt(l.skipped) + ' skipped (not sent)' : '') + (l.bad ? ' · ' + fmt(l.bad) + ' line' + (l.bad === 1 ? '' : 's') + ' unreadable' : '')),
    l.error ? h('div', { class: 'err' }, l.error) : null,
    !l.connected ? h('div', { class: 'warnbox', role: 'alert' }, h('span', { class: 'led warn', style: 'margin-top:6px' }), h('div', null, 'Not connected to Last.fm yet. ',
      h('button', { class: 'btn', type: 'button', onclick: () => showScreen('settings') }, 'Open Settings'))) : null,
    h('div', { class: 'note', style: 'margin:0' }, 'Written by the scrobbler mod on the player (Beep Settings must be off for it to log). Listwright only reads the log’s documented format; it never changes it unless you archive it. Plays older than about two weeks may be ignored by Last.fm.'),
    out);
}

// lastfmConnectCard is the Settings card for the scrobble sign-in.
function lastfmConnectCard(sv, save, status) {
  const secIn = h('input', { type: 'password', id: 'lfsecret', autocomplete: 'off', spellcheck: 'false',
    placeholder: sv.lastfmSecretSet ? '•••• saved secret' : 'paste the shared secret', style: 'width:300px' });
  const saveSec = h('button', { class: 'btn pri', type: 'button', id: 'lfsecret-save', onclick: async () => {
    const v = secIn.value.trim();
    if (!v) { status.textContent = 'Paste the shared secret first.'; return; }
    const r = await save({ lastfmSecret: v }, 'Shared secret saved on this computer.');
    if (r) showScreen('settings');
  } }, 'Save secret');
  const clearSec = h('button', { class: 'btn', type: 'button', id: 'lfsecret-clear', disabled: !sv.lastfmSecretSet, onclick: async () => {
    const r = await save({ clearLastfmSecret: true }, 'Shared secret and sign-in removed.');
    if (r) showScreen('settings');
  } }, 'Remove secret');
  const canConnect = sv.lastfmKeySet && sv.lastfmSecretSet;
  let started = false;
  const approved = h('button', { class: 'btn pri', type: 'button', id: 'lf-approved', hidden: true, onclick: async () => {
    try { await call('LastFMConnectFinish'); status.textContent = 'Connected to Last.fm.'; showScreen('settings'); }
    catch (e) { status.textContent = ''; alert(msg(e)); }
  } }, 'I’ve approved it');
  const connect = h('button', { class: 'btn', type: 'button', id: 'lf-connect', disabled: !canConnect, onclick: async () => {
    try { await call('LastFMConnectStart'); started = true; approved.hidden = false; status.textContent = 'Last.fm opened in your browser: approve Listwright there, then press “I’ve approved it”.'; }
    catch (e) { status.textContent = ''; alert(msg(e)); }
  } }, sv.lastfmConnected ? 'Connect again' : 'Connect Last.fm');
  const disc = h('button', { class: 'btn', type: 'button', id: 'lf-disconnect', disabled: !sv.lastfmConnected, onclick: async () => {
    try { await call('LastFMDisconnect'); showScreen('settings'); } catch (e) { alert(msg(e)); }
  } }, 'Disconnect');
  return h('div', { class: 'card', id: 'scrobble-card', style: 'padding:18px;display:flex;flex-direction:column;gap:12px' },
    h('h3', { style: 'margin:0;font:400 20px var(--f-disp)' }, 'Send plays to Last.fm (scrobbling)'),
    h('div', { class: 'note', style: 'margin:0' }, 'Optional. If your player runs the scrobbler mod, Listwright can upload its log. Unlike the playlist features, this one ',
      h('b', null, 'needs the shared secret'), ' of your Last.fm API account (shown next to the API key), because submitting plays is signed on your behalf. The secret and the session key are stored only in your Listwright settings folder on this computer and are never shown again. Plays are sent in batches of 50; the artist, title, album, track number, length and the time played are sent, nothing else.'),
    h('div', { style: 'display:flex;gap:8px;align-items:center;flex-wrap:wrap' }, secIn, saveSec, clearSec, h('span', { class: 'pill' + (sv.lastfmSecretSet ? '' : ' mute') }, sv.lastfmSecretSet ? 'Secret saved' : 'No secret')),
    h('div', { style: 'display:flex;gap:8px;align-items:center;flex-wrap:wrap' }, connect, approved, disc,
      h('span', { class: 'pill' + (sv.lastfmConnected ? '' : ' mute'), id: 'lf-state' }, sv.lastfmConnected ? 'Connected as ' + (sv.lastfmUser || '?') : 'Not connected')),
    canConnect ? null : h('div', { class: 'note', style: 'margin:0' }, 'Save the API key (above) and the shared secret first.'));
}
