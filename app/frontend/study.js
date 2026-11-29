'use strict';
// "Send to Language Study": copies chosen tracks into LEARNING/ at the storage
// root, where the player's Language Study feature reads them. The plan goes
// through the same review as Sync music (internal/sync, BuildStudy); the files
// it copies are recorded in the manifest, and the originals are only read.

// studyBtn is a small button; getPaths returns the track paths (relative to the
// storage root) it stands for.
function studyBtn(getPaths, label) {
  const go = async e => {
    e.stopPropagation();
    e.preventDefault();
    const paths = getPaths().filter(Boolean);
    if (!paths.length) return;
    try {
      const p = await call('StudyPlan', state.root, paths);
      syncUI.study = p;
      showScreen('sync');
    } catch (err) { alert(msg(err)); }
  };
  return h('span', { class: 'x study-btn', role: 'button', tabindex: '0', title: label || 'Send to Language Study', 'aria-label': label || 'Send to Language Study',
    onclick: go, onkeydown: e => { if (e.key === 'Enter' || e.key === ' ') go(e); } }, '🎓');
}

// studyReview draws a Language Study plan for confirmation. Nothing is copied before the button.
function studyReview(main, content, p) {
  const sym = { new: ['+', 'add-c', 'new'], changed: ['~', 'upd-c', 'update'], foreign: ['≠', 'same-c', 'left alone'], present: ['=', 'same-c', 'already there'] };
  const n = p.new + p.changed;
  const go = h('button', { class: 'btn led', type: 'button', id: 'st-go', disabled: n === 0 || !p.fits },
    n === 0 ? 'Nothing to copy' : 'Copy ' + n + ' file' + (n === 1 ? '' : 's') + ' to ' + p.musicDir + ' (' + syncSize(p.copyBytes) + ')');
  const status = h('span', { id: 'st-status', role: 'status' }, 'Nothing has been copied yet.');
  go.addEventListener('click', async () => {
    go.disabled = true;
    try { await call('SyncStart', p.id); syncUI.study = null; syncUI.showDone = false; showScreen('sync'); }
    catch (e) { go.disabled = false; status.textContent = msg(e); }
  });
  const cancel = h('button', { class: 'btn', type: 'button', id: 'st-cancel', onclick: () => { syncUI.study = null; showScreen('sync'); } }, 'Cancel');
  content.replaceChildren(h('div', { class: 'col', style: 'gap:18px;max-width:820px' },
    h('div', { class: 'card', style: 'padding:14px' },
      h('span', { class: 'label' }, 'Send to Language Study'),
      h('div', { class: 'note', style: 'margin:6px 0 0' }, 'Copies the chosen tracks into the ' + p.musicDir + ' folder at the root of this storage, where the player’s Language Study feature looks. The originals stay where they are; each copy is recorded in .listwright.json, and only files Listwright copied are ever replaced.'),
      h('div', { class: 'counts', style: 'margin-top:12px' },
        h('div', { class: 'cnt' }, h('span', { class: 'label' }, 'New'), h('b', { class: 'num add-c' }, p.new)),
        h('div', { class: 'cnt' }, h('span', { class: 'label' }, 'Updated'), h('b', { class: 'num upd-c' }, p.changed)),
        h('div', { class: 'cnt' }, h('span', { class: 'label' }, 'Already there'), h('b', { class: 'num' }, p.present)),
        h('div', { class: 'cnt' }, h('span', { class: 'label' }, 'Left alone'), h('b', { class: 'num' }, p.foreign))),
      h('div', { class: 'mono', style: 'margin-top:10px' }, 'copying ' + syncSize(p.copyBytes) + ' · ' + syncSize(p.free) + ' free'),
      !p.fits ? h('div', { class: 'warnbox', role: 'alert', style: 'margin-top:10px' }, h('span', { class: 'led warn', style: 'margin-top:6px' }), h('div', null, 'This does not fit on the player.')) : null,
      p.skipped.length ? h('div', { class: 'note' }, p.skipped.length + ' track' + (p.skipped.length === 1 ? '' : 's') + ' skipped: ' + p.skipped.slice(0, 3).map(s => s.path + ' (' + s.reason + ')').join('; ') + (p.skipped.length > 3 ? ', …' : '')) : null),
    h('div', { class: 'card grp', id: 'st-list' }, h('div', { class: 'gh' }, h('b', null, 'The files'), h('span', { class: 'sp' }), h('span', { class: 'note', style: 'margin:0' }, p.list.length ? 'Showing ' + p.list.length + (p.more ? ' of ' + (p.list.length + p.more) : '') : '')),
      p.list.length ? h('div', { style: 'max-height:320px;overflow:auto' }, p.list.map(i => { const s = sym[i.action] || sym.present;
        return h('div', { class: 'dl' }, h('span', { class: 'sym ' + s[1] }, s[0]), h('span', { class: 'nm', title: i.dest }, i.dest), h('span', { class: 'sp' }), h('span', { class: 'pill ' + (i.action === 'new' ? '' : 'warn') }, s[2]), h('span', { class: 'num' }, syncSize(i.size))); }))
        : h('div', { class: 'empty', style: 'padding:20px' }, 'Nothing to copy: these tracks are already in ' + p.musicDir + '.'))));
  main.querySelectorAll('.foot2').forEach(f => f.remove());
  main.append(h('div', { class: 'foot2' }, h('span', { class: 'led' }), status, h('span', { class: 'sp' }), cancel, go));
}

// learningCard is the "Language Study" section of a storage on the Device page.
function learningCard(s) {
  const l = s.learning || { files: 0, items: [] };
  return h('div', { class: 'learning' },
    h('span', { class: 'label' }, 'Language Study · ' + (l.dir ? fmt(l.files) + ' file' + (l.files === 1 ? '' : 's') + (l.bytes ? ' · ' + bytes(l.bytes) : '') : 'no LEARNING folder')),
    l.files ? h('details', null, h('summary', { style: 'cursor:pointer' }, 'Show what is in ' + l.dir + '/'),
      h('div', { style: 'max-height:200px;overflow:auto' }, l.items.map(i => h('div', { class: 'pl', title: i.path },
        h('span', { class: 'pill' + (i.ours ? '' : ' mute') }, i.ours ? 'Listwright' : 'Yours'), h('span', { style: 'overflow-wrap:anywhere' }, i.path), h('span', { class: 'num' }, bytes(i.size)))),
        l.more ? h('div', { class: 'note' }, '+ ' + fmt(l.more) + ' more') : null))
      : h('div', { class: 'note' }, 'Nothing there yet. Use the 🎓 button in the Library or on a manual playlist to send tracks.'));
}
