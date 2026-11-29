'use strict';
// The Mods page (A55): one card per mod with what it is, what it does, ✓ lines
// for the key improvements and ✗ lines for the drawbacks. Listwright never
// downloads, ships or runs an installer, UPG or flasher: it detects, describes,
// links and backs up wampy's settings. The wording is in internal/mods/mods.json.

function modLink(url, label) {
  // Opened in the system browser (the window's own runtime), never inside the app.
  return h('a', { href: url, rel: 'noopener noreferrer', onclick: e => { e.preventDefault(); openExternal(url); } }, label || url);
}

async function viewMods(main, live) {
  const { content } = frame(main, 'Mods');
  content.replaceChildren(busy('Looking at the connected storages'));
  const v = await call('Mods');
  if (!live()) return;
  const badge = m => {
    const cls = m.state === 'installed' ? 'pill' : 'pill mute';
    const text = m.state === 'installed' ? 'Installed' : m.state === 'cannot' ? 'Can’t detect over USB' : 'Not detected';
    return h('span', { class: cls, 'data-state': m.state }, h('span', { class: m.state === 'installed' ? 'led' : 'led off' }), text);
  };
  const card = m => {
    const msgEl = h('span', { class: 'note', style: 'margin:0' });
    const backup = m.backup && m.state === 'installed' ? h('button', { class: 'btn', type: 'button', id: 'mod-backup-' + m.id, onclick: async () => {
      try {
        const out = await call('ModsBackupWampy', m.where[0]);
        msgEl.textContent = out ? 'Backed up to ' + out : '';
      } catch (e) { msgEl.textContent = ''; alert(msg(e)); }
    } }, 'Back up wampy settings') : null;
    return h('div', { class: 'card mod', id: 'mod-' + m.id, style: 'padding:18px;display:flex;flex-direction:column;gap:10px' },
      h('div', { style: 'display:flex;gap:10px;align-items:center;flex-wrap:wrap' },
        h('h3', { style: 'margin:0;font:400 22px var(--f-disp)' }, m.name), h('span', { class: 'note', style: 'margin:0' }, 'by ' + m.author), h('span', { class: 'sp' }), badge(m)),
      h('div', null, modLink(m.link)),
      h('div', null, h('span', { class: 'label' }, 'What it is'), h('div', null, m.what)),
      h('div', null, h('span', { class: 'label' }, 'What it does'), h('div', null, m.does)),
      h('div', { class: 'mod-lines' }, m.good.map(t => h('div', { class: 'mod-good' }, h('b', { 'aria-label': 'Good' }, '✓ '), t)),
        m.bad.map(t => h('div', { class: 'mod-bad' }, h('b', { 'aria-label': 'Drawback' }, '✗ '), t))),
      h('div', { class: 'note', style: 'margin:0' }, m.detail),
      backup ? h('div', { style: 'display:flex;gap:10px;align-items:center;flex-wrap:wrap' }, backup, msgEl,
        h('span', { class: 'note', style: 'margin:0' }, 'Copies wampy/config.ini, wampy/bookmarks/ and the names of the skins to a folder on this computer. Nothing is written to the player.')) : null);
  };
  const f = v.firmware;
  const fw = h('div', { class: 'card mod', id: 'mod-firmware', style: 'padding:18px;display:flex;flex-direction:column;gap:8px' },
    h('h3', { style: 'margin:0;font:400 22px var(--f-disp)' }, f.title),
    h('div', null, f.text),
    h('div', { class: 'mod-bad' }, h('b', { 'aria-label': 'Warning' }, '✗ '), f.warning),
    h('div', null, modLink(f.link, f.linkLabel)),
    h('div', { class: 'note', style: 'margin:0' }, f.linkNote));
  content.replaceChildren(h('div', { class: 'col', style: 'gap:18px;max-width:860px' },
    h('div', { class: 'warnbox', role: 'note', id: 'mods-note' }, h('span', { class: 'led warn', style: 'margin-top:6px' }), h('div', null, h('b', null, 'Listwright never downloads, ships or runs any installer, UPG or flasher.'), h('div', { style: 'color:var(--ink2)' }, 'It only detects, describes, links and backs up. ' + v.note.replace(/^Listwright never downloads, ships or runs any installer, UPG or flasher\. It only detects, describes, links and backs up\. /, '')))),
    v.mods.map(card), fw));
}
