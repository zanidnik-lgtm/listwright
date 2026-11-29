'use strict';
// "Art & lyrics check": a read-only look at a folder (internal/artcheck). It is
// drawn on the Lyrics & art screen and in the Sync music review. The player is
// reported (by users, not by Sony) to show only art embedded in the audio file,
// as baseline JPEG or non-interlaced PNG, so progressive JPEG art is flagged.

// artCheckCard returns a card with a "Run the check" button. roots is a list of
// folders to check ({root, label}); getEmbed says whether embedding is on.
function artCheckCard(roots, getEmbed, id) {
  const out = h('div', { class: 'col', style: 'gap:10px', id: id + '-out' });
  const btn = h('button', { class: 'btn', type: 'button', id: id + '-run' }, 'Run the check');
  btn.addEventListener('click', async () => {
    btn.disabled = true;
    out.replaceChildren(busy('Reading the tags and lyrics files. A big library takes a minute.'));
    try {
      const reps = [];
      for (const r of roots) reps.push({ r, rep: await call('ArtCheck', r.root, !!getEmbed()) });
      out.replaceChildren(...reps.map(x => artCheckReport(x.r.label, x.rep, roots.length > 1)));
    } catch (e) {
      out.replaceChildren(h('div', { class: 'err', role: 'alert' }, msg(e)));
    }
    btn.disabled = false;
  });
  return h('div', { class: 'card', id, style: 'padding:14px;display:flex;flex-direction:column;gap:10px' },
    h('div', { style: 'display:flex;gap:10px;align-items:center' }, h('span', { class: 'label' }, 'Art & lyrics check'), h('span', { class: 'sp' }), btn),
    h('div', { class: 'note', style: 'margin:0' }, 'Flags tracks with no embedded art, progressive JPEG art (reported by A55 users not to show; not confirmed by Sony), malformed .lrc files and .lrc files that match no track. Nothing is written.'),
    out);
}

function artCheckSection(title, n, rows, empty) {
  if (!n) return h('div', { class: 'note', style: 'margin:0' }, '✓ ' + empty);
  return h('details', { class: 'ac-sec', open: n <= 8 },
    h('summary', { style: 'cursor:pointer' }, h('b', null, fmt(n) + ' ' + title)),
    h('div', { style: 'max-height:260px;overflow:auto' }, rows.slice(0, 60), n > rows.length || rows.length > 60 ? h('div', { class: 'note' }, '+ ' + fmt(Math.max(0, n - Math.min(60, rows.length))) + ' more') : null));
}

function artCheckReport(label, r, showLabel) {
  const item = i => h('div', { class: 'dl' }, h('span', { class: 'nm', title: i.path }, i.path), h('span', { class: 'sp' }),
    h('span', { class: 'pill ' + (i.fixed ? '' : 'warn') }, i.fixed ? 'fixed in the copy' : 'needs a fix'),
    h('div', { class: 'note', style: 'margin:0;flex-basis:100%' }, i.detail + '. ' + i.hint));
  const lrcRow = f => h('div', { class: 'dl', style: 'flex-wrap:wrap' }, h('span', { class: 'nm', title: f.path }, f.path), h('span', { class: 'sp' }),
    f.problems.slice(0, 4).map(p => h('div', { class: 'note', style: 'margin:0;flex-basis:100%' }, (p.line ? 'line ' + p.line + ': ' : '') + p.message + (p.text ? ' “' + p.text + '”' : '') + '. ' + p.hint)));
  const unchecked = r.notChecked ? h('div', { class: 'note', style: 'margin:0' }, fmt(r.notChecked) + ' track' + (r.notChecked === 1 ? '' : 's') + ' in other formats (not FLAC, MP3 or M4A) were not checked for art; Listwright cannot embed art in them.') : null;
  return h('div', { class: 'col ac-rep', style: 'gap:8px' },
    showLabel ? h('b', null, label) : null,
    h('div', { class: 'mono' }, fmt(r.tracks) + ' tracks · ' + fmt(r.lrcFiles) + ' .lrc files' + (r.willFix ? ' · ' + fmt(r.willFix) + ' will be fixed in the copy' : '')),
    artCheckSection('track' + (r.noArtN === 1 ? '' : 's') + ' with no embedded art', r.noArtN, r.noArt.map(item), 'Every checked track has embedded art.'),
    artCheckSection('track' + (r.progressiveN === 1 ? '' : 's') + ' with progressive JPEG art', r.progressiveN, r.progressive.map(item), 'No progressive JPEG art.'),
    artCheckSection('malformed .lrc file' + (r.badLrcN === 1 ? '' : 's'), r.badLrcN, r.badLrc.map(lrcRow), 'No malformed .lrc files.'),
    artCheckSection('.lrc file' + (r.orphanN === 1 ? '' : 's') + ' with no matching track', r.orphanN,
      r.orphans.map(o => h('div', { class: 'dl', style: 'flex-wrap:wrap' }, h('span', { class: 'nm', title: o.path }, o.path), h('div', { class: 'note', style: 'margin:0;flex-basis:100%' }, o.hint))), 'Every .lrc file matches a track.'),
    unchecked);
}
