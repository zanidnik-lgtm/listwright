'use strict';
// The player drawings from mockups/index.html: an A50-series body, a ZX300-style
// body and an outlined "no player" state. They are original line drawings: no
// photo, logo or brand mark of Sony's. The model and colour that reach the
// string are whitelisted below, and no text from the player is ever put in it.

const DEVICE_COLOURS = {
  black: ['Grayish black', '#3d444b'], blue: ['Moonlit blue', '#4a5f7a'], red: ['Twilight red', '#9a4a52'],
  green: ['Ash green', '#6f8574'], white: ['White', '#e8eaea'],
};
let deviceDrawings = 0;

// deviceSVG returns an <svg> element. body is 'a55', 'zx' or 'none'; colour is a key of DEVICE_COLOURS.
function deviceSVG(body, colour) {
  if (body !== 'zx' && body !== 'none') body = 'a55';
  if (!DEVICE_COLOURS[colour]) colour = 'black';
  return new DOMParser().parseFromString(deviceMarkup(body, colour, ++deviceDrawings), 'image/svg+xml').documentElement;
}

function deviceMarkup(m, c, uid) {
  if (m === 'none') {
    return '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 178" role="img" aria-label="No player connected"><rect x="4" y="2" width="88" height="174" rx="9" fill="none" stroke="currentColor" stroke-width="1.5" stroke-dasharray="5 4" opacity=".6"/><rect x="9" y="14" width="78" height="148" rx="3" fill="none" stroke="currentColor" stroke-width="1" stroke-dasharray="3 3" opacity=".4"/></svg>';
  }
  const zx = m === 'zx', T = 'font-family="Sora,system-ui,sans-serif"';
  const f = zx ? (c === 'black' ? '#2a2d30' : '#b8bdc1') : DEVICE_COLOURS[c][1];
  const hl = '<stop offset="0" stop-color="#fff" stop-opacity=".22"/><stop offset=".5" stop-color="#fff" stop-opacity="0"/><stop offset="1" stop-color="#000" stop-opacity=".22"/>';
  const H = zx ? 200 : 178, gid = 'dg' + uid;
  let s = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 ' + H + '" role="img" aria-label="Player illustration"><defs><linearGradient id="' + gid + '" x1="0" y1="0" x2="1" y2="0">' + hl + '</linearGradient></defs>';
  const bump = zx ? [[30, 10], [44, 10], [70, 6]] : [[28, 10], [42, 10], [62, 6], [98, 12], [124, 5]];
  bump.forEach(b => { s += '<rect x="91" y="' + b[0] + '" width="4" height="' + b[1] + '" rx="1.5" fill="' + f + '"/><rect x="91" y="' + b[0] + '" width="4" height="' + b[1] + '" rx="1.5" fill="#000" fill-opacity=".25"/>'; });
  s += '<rect x="4" y="2" width="88" height="' + (H - 4) + '" rx="' + (zx ? 7 : 9) + '" fill="' + f + '"/><rect x="4" y="2" width="88" height="' + (H - 4) + '" rx="' + (zx ? 7 : 9) + '" fill="url(#' + gid + ')"/>';
  const gh = zx ? 96 : 148;
  s += '<rect x="8" y="14" width="80" height="' + gh + '" rx="3" fill="#07090a"/><rect x="11" y="17" width="74" height="' + (gh - 6) + '" rx="1.5" fill="#101417"/>';
  const w = '#e6ebec', d = '#8d9ba0';
  if (!zx) {
    s += '<path d="M15 24l4 2.5-4 2.5z" fill="' + w + '"/><text x="44" y="28" font-size="3.4" fill="' + d + '" ' + T + '>042</text><rect x="68" y="23.5" width="12" height="5" rx="1" fill="none" stroke="' + d + '" stroke-width=".6"/><rect x="69" y="24.5" width="9" height="3" fill="#5fd0a0"/>'
      + '<rect x="18" y="33" width="60" height="60" fill="#1d2a2f"/><circle cx="48" cy="63" r="26" fill="none" stroke="#5fd0a0" stroke-width="1.2" opacity=".8"/><circle cx="48" cy="63" r="19" fill="none" stroke="#8d9ba0" stroke-width="1"/><circle cx="48" cy="63" r="12" fill="none" stroke="#e6ebec" stroke-width="1.6" opacity=".7"/><circle cx="48" cy="63" r="4" fill="#5fd0a0"/><path d="M18 93L78 33" stroke="#fff" stroke-opacity=".06" stroke-width="12"/>'
      + '<text x="15" y="100" font-size="3.2" fill="' + w + '" ' + T + '>00:23</text><text x="40" y="100" font-size="3.2" fill="' + d + '" ' + T + '>56/307</text><text x="68" y="100" font-size="3.2" fill="' + w + '" ' + T + '>04:32</text>'
      + '<rect x="15" y="103" width="66" height="1" fill="#3a464b"/><rect x="15" y="103" width="16" height="1" fill="' + w + '"/><circle cx="31" cy="103.5" r="1.4" fill="' + w + '"/>'
      + '<text x="48" y="113" font-size="5.2" text-anchor="middle" fill="' + w + '" ' + T + '>Teardrop</text><text x="48" y="119.5" font-size="3.8" text-anchor="middle" fill="' + d + '" ' + T + '>Massive Attack</text><text x="48" y="125" font-size="3.8" text-anchor="middle" fill="' + d + '" ' + T + '>Mezzanine</text>'
      + '<rect x="15" y="108.5" width="5" height="4.5" rx=".8" fill="none" stroke="' + d + '" stroke-width=".6"/><rect x="76" y="108.5" width="5" height="4.5" rx=".8" fill="none" stroke="#c8a24a" stroke-width=".6"/>'
      + '<circle cx="29" cy="138" r="6.5" fill="none" stroke="' + w + '" stroke-width=".9"/><circle cx="48" cy="138" r="8.5" fill="none" stroke="' + w + '" stroke-width=".9"/><circle cx="67" cy="138" r="6.5" fill="none" stroke="' + w + '" stroke-width=".9"/>'
      + '<rect x="46" y="134" width="1.8" height="8" fill="' + w + '"/><rect x="49.4" y="134" width="1.8" height="8" fill="' + w + '"/><path d="M31 134.5v7M31 138l4-3v6zM27 138l4-3v6z" fill="' + w + '" stroke="' + w + '" stroke-width=".5"/><path d="M65 134.5v7M65 138l-4-3v6zM69 138l-4-3v6z" fill="' + w + '" stroke="' + w + '" stroke-width=".5"/>'
      + '<path d="M17 138h4M17 138l1.5-1.5" stroke="' + d + '" stroke-width=".7" fill="none"/><path d="M75 138h4" stroke="' + d + '" stroke-width=".7"/>'
      + '<g fill="none" stroke="' + d + '" stroke-width=".8"><path d="M20 152h6M20 152l2-2M20 152l2 2"/><rect x="36" y="149.5" width="8" height="6" rx=".8"/><rect x="52" y="149.5" width="8" height="6" rx=".8"/><path d="M50 152h-3"/><rect x="71" y="150" width="8" height="5.5" rx="1"/><path d="M73 150v-1.5h4V150"/></g>';
  } else {
    s += '<path d="M15 24l4 2.5-4 2.5z" fill="' + w + '"/><text x="44" y="28" font-size="3.4" fill="' + d + '" ' + T + '>042</text><rect x="68" y="23.5" width="12" height="5" rx="1" fill="none" stroke="' + d + '" stroke-width=".6"/><rect x="69" y="24.5" width="9" height="3" fill="#5fd0a0"/>'
      + '<rect x="14" y="32" width="28" height="28" fill="#1d2a2f"/><circle cx="28" cy="46" r="11" fill="none" stroke="#5fd0a0" stroke-width="1"/><circle cx="28" cy="46" r="6" fill="none" stroke="#e6ebec" stroke-width="1.2" opacity=".7"/><circle cx="28" cy="46" r="2" fill="#5fd0a0"/>'
      + '<text x="47" y="40" font-size="4.6" fill="' + w + '" ' + T + '>Teardrop</text><text x="47" y="46" font-size="3.4" fill="' + d + '" ' + T + '>Massive Attack</text><text x="47" y="51.5" font-size="3.4" fill="' + d + '" ' + T + '>Mezzanine</text>'
      + '<text x="14" y="68" font-size="3" fill="' + w + '" ' + T + '>00:23</text><text x="68" y="68" font-size="3" fill="' + w + '" ' + T + '>04:32</text><rect x="14" y="71" width="68" height="1" fill="#3a464b"/><rect x="14" y="71" width="16" height="1" fill="' + w + '"/><circle cx="30" cy="71.5" r="1.3" fill="' + w + '"/>'
      + '<circle cx="30" cy="85" r="5" fill="none" stroke="' + w + '" stroke-width=".8"/><circle cx="48" cy="85" r="6.5" fill="none" stroke="' + w + '" stroke-width=".8"/><circle cx="66" cy="85" r="5" fill="none" stroke="' + w + '" stroke-width=".8"/><rect x="46" y="82" width="1.6" height="6" fill="' + w + '"/><rect x="49" y="82" width="1.6" height="6" fill="' + w + '"/>'
      + '<g fill="none" stroke="' + d + '" stroke-width=".7"><rect x="18" y="97" width="7" height="5" rx=".8"/><rect x="44" y="97" width="7" height="5" rx=".8"/><rect x="70" y="97" width="7" height="5" rx=".8"/></g>';
    const bf = c === 'black' ? '#3a3f43' : '#2a2d30';
    [30, 48, 66].forEach(x => { s += '<circle cx="' + x + '" cy="128" r="7" fill="' + bf + '"/><circle cx="' + x + '" cy="128" r="7" fill="none" stroke="#fff" stroke-opacity=".25"/>'; });
    [150, 168].forEach(y => { [16, 40, 64].forEach(x => { s += '<rect x="' + x + '" y="' + y + '" width="22" height="9" rx="4.5" fill="' + bf + '"/>'; }); });
  }
  return s + '</svg>';
}

// deviceFor decides which drawing a storage gets: the person's override from
// Settings, else what the backend recognised, else the generic A55.
function deviceFor(storage) {
  const st = state.settings || { deviceColor: 'black', deviceModel: 'auto' };
  if (!storage) return { body: 'none', colour: st.deviceColor, name: 'Not connected' };
  let body = storage.model && storage.model.body ? storage.model.body : 'a55';
  if (st.deviceModel === 'a55' || st.deviceModel === 'zx') body = st.deviceModel;
  let name = storage.model && storage.model.known ? storage.model.name : 'Sony NW-A50 series';
  if (st.deviceModel === 'a55') name = 'NW-A55 (chosen in Settings)';
  if (st.deviceModel === 'zx') name = 'ZX300-style body (chosen in Settings)';
  return { body, colour: st.deviceColor, name };
}
