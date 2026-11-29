'use strict';
// Preview player: a ▶ button on tracks, and one slim bar at the bottom of the
// window. The audio comes from the Go side (/media/<id>, see internal/media),
// which only serves playable files inside a library the app knows. Previous and
// next move through the list the playback was started from. No queue, no
// equaliser, no gapless: this is for checking what a track or a playlist is.
//
// Everything is inside one function so no helper can land on `window` (a
// top-level `function go()` once broke the whole app that way). The only global
// this file adds is `Preview`.

const Preview = (() => {
  const PLAYABLE = /\.(mp3|m4a|mp4|aac|flac|wav|ogg|opus)$/i;
  const NO_PREVIEW = 'can’t preview this format';
  const canPlay = path => PLAYABLE.test(path || '');
  const keyOf = (root, path) => root + '\u0000' + path;

  const audio = new Audio();
  audio.preload = 'metadata';

  let list = [];     // [{root, path, title, artist}]
  let idx = -1;
  let label = '';
  let failStreak = 0;
  let seeking = false;
  let seq = 0;     // a newer request makes an older MediaURL answer stale

  const $ = id => document.getElementById(id);
  const bar = $('player'), playBtn = $('pl-play'), prevBtn = $('pl-prev'), nextBtn = $('pl-next');
  const seek = $('pl-seek'), vol = $('pl-vol'), cur = $('pl-cur'), dur = $('pl-dur');
  const title = $('pl-title'), artist = $('pl-artist'), fromEl = $('pl-from'), closeBtn = $('pl-close');

  const clock = s => {
    if (!isFinite(s) || s < 0) return '0:00';
    const m = Math.floor(s / 60), r = Math.floor(s % 60);
    return m + ':' + (r < 10 ? '0' : '') + r;
  };

  function current() { return idx >= 0 && idx < list.length ? list[idx] : null; }

  // The ▶ buttons on the page show which track is playing.
  function syncButtons() {
    const c = current();
    const playing = c && !audio.paused && !audio.ended;
    for (const b of document.querySelectorAll('button.pv')) {
      const on = !!c && b.dataset.key === keyOf(c.root, c.path);
      b.classList.toggle('on', on);
      b.textContent = on && playing ? '⏸' : '▶';
      if (!b.disabled) b.setAttribute('aria-label', (on && playing ? 'Pause ' : 'Preview ') + (b.dataset.title || 'track'));
    }
    playBtn.textContent = playing ? '⏸' : '▶';
    playBtn.setAttribute('aria-label', playing ? 'Pause' : 'Play');
  }

  function drawTrack() {
    const c = current();
    bar.hidden = !c;
    document.body.classList.toggle('has-player', !!c);
    title.textContent = c ? (c.title || c.path.split('/').pop()) : '';
    artist.textContent = c ? (c.artist || '') : '';
    fromEl.textContent = label;
    fromEl.hidden = !label;
    const anyPlayable = (a, b) => list.slice(a, b).some(t => canPlay(t.path));
    prevBtn.disabled = !anyPlayable(0, Math.max(idx, 0));
    nextBtn.disabled = !anyPlayable(idx + 1);
  }

  function showProblem(text) {
    artist.textContent = text;
    artist.classList.add('bad');
  }

  async function load(i) {
    const my = ++seq;
    idx = i;
    const c = list[i];
    artist.classList.remove('bad');
    seek.value = 0; cur.textContent = '0:00'; dur.textContent = '0:00';
    drawTrack();
    let url;
    try {
      url = await call('MediaURL', c.root, c.path);
    } catch (e) {
      if (my !== seq) return;
      return failed(NO_PREVIEW);
    }
    if (my !== seq) return;
    audio.src = url;
    try { await audio.play(); } catch (e) { if (my === seq && e && e.name !== 'AbortError') failed(NO_PREVIEW); }
    syncButtons();
  }

  // A track that cannot be played says so and the player moves on, unless every
  // track in the list has failed in a row.
  function failed(text) {
    failStreak++;
    showProblem(text.charAt(0).toUpperCase() + text.slice(1));
    syncButtons();
    if (failStreak < list.length && step(1)) return;
    audio.pause();
  }

  // step moves to the next (or previous) playable track; false at the end.
  function step(dir) {
    let i = idx + dir;
    while (i >= 0 && i < list.length && !canPlay(list[i].path)) i += dir;
    if (i < 0 || i >= list.length) return false;
    load(i);
    return true;
  }

  function start(tracks, at, source) {
    const root = (typeof state !== 'undefined' && state.root) || '';
    list = tracks.filter(t => t && t.path).map(t => ({ root, path: t.path, title: t.title, artist: t.artist }));
    label = source || '';
    failStreak = 0;
    // `at` indexes the list that was passed in; find the same track after filtering.
    const want = tracks[at];
    let i = want ? list.findIndex(t => t.path === want.path) : 0;
    while (i >= 0 && i < list.length && !canPlay(list[i].path)) i++;
    if (i < 0 || i >= list.length) return false;
    load(i);
    return true;
  }

  audio.addEventListener('play', syncButtons);
  audio.addEventListener('pause', syncButtons);
  audio.addEventListener('playing', () => { failStreak = 0; syncButtons(); });
  audio.addEventListener('ended', () => { syncButtons(); if (!step(1)) drawTrack(); });
  audio.addEventListener('error', () => { if (audio.getAttribute('src')) failed(NO_PREVIEW); });
  audio.addEventListener('loadedmetadata', () => { dur.textContent = clock(audio.duration); });
  audio.addEventListener('durationchange', () => { dur.textContent = clock(audio.duration); });
  audio.addEventListener('timeupdate', () => {
    if (seeking) return;
    cur.textContent = clock(audio.currentTime);
    seek.value = audio.duration ? Math.round(1000 * audio.currentTime / audio.duration) : 0;
  });

  playBtn.addEventListener('click', () => { if (!current()) return; if (audio.paused) audio.play().catch(() => {}); else audio.pause(); });
  prevBtn.addEventListener('click', () => {
    if (audio.currentTime > 3) { audio.currentTime = 0; return; } // like a CD player: first press restarts
    step(-1) || (audio.currentTime = 0);
  });
  nextBtn.addEventListener('click', () => { step(1); });
  seek.addEventListener('input', () => {
    seeking = true;
    cur.textContent = clock((audio.duration || 0) * seek.value / 1000);
  });
  seek.addEventListener('change', () => {
    if (audio.duration) audio.currentTime = audio.duration * seek.value / 1000;
    seeking = false;
  });
  closeBtn.addEventListener('click', () => {
    seq++;
    audio.pause(); audio.removeAttribute('src'); audio.load();
    list = []; idx = -1; label = '';
    drawTrack(); syncButtons();
  });

  let saved = 0.8;
  try { const v = parseFloat(localStorage.getItem('volume')); if (v >= 0 && v <= 1) saved = v; } catch (e) { /* storage may be unavailable */ }
  audio.volume = saved; vol.value = saved;
  vol.addEventListener('input', () => {
    audio.volume = +vol.value;
    try { localStorage.setItem('volume', String(vol.value)); } catch (e) { /* ignore */ }
  });

  return {
    canPlay,
    // A ▶ button for one track. `tracks` is the list the playback starts from
    // and `at` the track's place in it.
    button(track, tracks, at, from) {
      const ok = canPlay(track.path);
      const root = (typeof state !== 'undefined' && state.root) || '';
      const b = h('button', {
        class: 'pv', type: 'button', disabled: !ok,
        title: ok ? 'Preview' : NO_PREVIEW,
        'aria-label': ok ? 'Preview ' + (track.title || 'track') : NO_PREVIEW,
        'data-key': keyOf(root, track.path), 'data-title': track.title || '',
        onclick: () => {
          const c = current();
          if (c && c.root === root && c.path === track.path) { playBtn.click(); return; }
          start(tracks, at, from);
        },
      }, '▶');
      const c = current();
      if (c && c.root === root && c.path === track.path) b.classList.add('on');
      return b;
    },
    // A "Play this list" button; `get` returns the tracks (it may be async).
    listButton(get, from) {
      const b = h('button', { class: 'btn pvlist', type: 'button', title: 'Preview this list from the first track' }, '▶ Play this list');
      b.addEventListener('click', async () => {
        b.disabled = true;
        try {
          const tracks = (await get()) || [];
          if (!start(tracks, 0, from)) {
            b.title = 'Nothing in this list can be previewed';
            b.textContent = 'Nothing to preview';
          }
        } catch (e) { b.title = msg(e); b.textContent = 'Could not play'; }
        b.disabled = false;
      });
      return b;
    },
  };
})();
