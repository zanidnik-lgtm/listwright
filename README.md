# Listwright

**Website:** <https://zanidnik-lgtm.github.io/listwright/> ·
**[Download for Windows](https://github.com/zanidnik-lgtm/listwright/releases/latest)**
(64-bit; the .exe is not code-signed, so Windows SmartScreen warns on first
run: choose *More info → Run anyway*, or build it yourself, see below).

Smart and manual playlists for the **Sony NW-A50 series** (NW-A55, NW-A56,
NW-A57), made on your computer. The player can add tracks to a playlist one at
a time, but it has no rule-based playlists ("all jazz from the 60s",
"recently added", "hi-res only"). Listwright adds them.

**Tested on the NW-A55 only.** Other NW-A50-series models (A56, A57) share its
firmware but are untested. [Reports welcome](https://github.com/zanidnik-lgtm/listwright/issues).

It works on the player's storage as a plain USB drive. It never touches the
player's firmware or database, and it never overwrites a playlist it did not
write.

> Not affiliated with or endorsed by Sony. "Walkman" is a trademark of Sony
> Group Corporation.

## Status

Early. The command-line tool and the desktop window (below) were built and
tested on fake drives; the playlist format was then checked on a real NW-A55
with the format probe on 2026-12-11. On that player Listwright is installed and
in use: the player is recognised, its storage detected, Sync music works and the
Library manager is in use. The firmware version and the battery are still not
read on it (see Device page below).

**The exact playlist format the A50 firmware accepts has been checked on one
device only, an NW-A55 (with the probe, 2026-12-11).** Sony's help guide
confirms the following:

- the player reads m3u playlists
- a playlist holds at most 999 tracks
- a playlist on internal memory can't list tracks on the microSD card, or the
  other way round

It doesn't say whether the player wants these:

- `.m3u` or `.m3u8`
- a byte-order mark
- `/` or `\` between folders
- paths relative to the playlist or to the drive root

`listwright probe` answers that on your own player. If you own an A50-series
player, please run it and report what you see. That is the most useful thing
you can contribute right now.

## Use

```
listwright scan  E:\                 # what is on the player
listwright probe E:\                 # write 10 test playlists + an answer sheet
listwright build E:\ rules.json      # write smart playlists from rules
listwright clean E:\                 # remove everything listwright wrote
```

Add `--dry-run` to any command to see what it would do without writing anything.

Run each command once for the internal memory and once for the microSD card,
because the player keeps their playlists separate.

### Probing the format

1. Copy a few albums to the player, including at least one with an accented
   name (Björk, Sigur Rós) and one in a deep folder.
2. Run `listwright probe <drive>`. This writes `LISTWRIGHT PROBE 01` … `10`, each in a
   different spelling, and `LISTWRIGHT PROBE KEY.txt`, which says which is which.
3. Eject the player and let it rebuild its database.
4. Open **Playlists** on the player. For each probe, note whether it appears
   and how many of its tracks play.
5. Run `listwright clean <drive>` to remove the probes.

### Rules files

See [examples/rules.json](examples/rules.json). Each playlist has conditions:

| field | ops |
|---|---|
| title, artist, album, albumartist, genre, format, path | `is`, `is_not`, `contains`, `not_contains` (ignoring case and accents: `bjork` matches Björk) |
| year | `is`, `gte`, `lte` |
| added (date the file was copied over) | `within_days` |

Other settings:

- `match`: `all` (the default) or `any`.
- `sort`: `album` (the default: album artist, album, disc, track), `path`,
  `added` (newest first), `year` or `shuffle`.
- `limit`: the most tracks to keep. Anything over 999 is cut, because that is
  the player's limit.

Once the probe has shown the right format, you can set it once at the top of
the rules file:

```json
"style": { "ext": ".m3u8", "bom": false, "backslash": false, "fromRoot": false, "extended": true, "crlf": true }
```

### Safety

Listwright records every file it writes in `.listwright.json` at the root of the
drive.

- `build` refuses to replace a playlist that isn't listed there, unless you pass
  `--force`.
- `clean` removes only files that are listed there.

## Build

Needs Go 1.22 or later.

```
go build -o listwright.exe ./cmd/listwright   # Windows
go build -o listwright ./cmd/listwright       # macOS / Linux
go test ./...
```

## Desktop window

`app/` is a Wails v2 window (Go + plain JS, no framework) over the same
`internal/` packages. Nothing is written to a player without the write review.

```
cd app && wails build      # app/build/bin/Listwright.exe
```

- **Device:** the connected storages, with a line drawing of the A50-series
  player (a dashed outline when nothing is connected). Listwright is A55-only for
  now (NW-A55, A56, A57 share one body); the one device table is in
  `internal/device/model.go`, so another series can be added later. The model
  name is guessed from the volume label and small files at the root of the drive
  (a name like `NW-A55`); when nothing names it the generic A50 series is shown.
  On a real NW-A55 (2026-12-11) the player was recognised and its storage
  detected. The colour is in
  **Settings**. The drawing is original: no Sony photo, logo or "WALKMAN" mark.
- **Library:** browse the drive by artist and album. Search ignores case and
  accents: `bjork` finds Björk, `agaetis` finds Ágætis byrjun.
- **Smart playlists:** rules with a live match count (see above).
- **Manual playlists:** the library on the left, a playlist on the right. Drag
  tracks, albums or artists across (or press +), drag rows to reorder, remove
  with ×. A counter shows n / 999 and an add that would pass 999 is refused.
  Each playlist belongs to one storage: internal memory and microSD never mix.
  Playlists are saved in the config folder (`manual.json`) in order.
  *Import from player* reads a playlist already on the player, matches each line
  to a file (relative to the playlist or from the drive root, `/` or `\` between
  folders, with or without a drive letter) and makes a Listwright copy named
  `<name> (copy)`. Lines that match nothing stay in the list, marked in red, and
  are not written. The original file is only read, never changed.
- **From your taste:** build playlists from music you already own.
  - Seeds: paste a tracklist (`Artist - Title`, one per line) or import a CSV
    (an Exportify export, or the "music library songs" file from Google Takeout
    for YouTube Music; the columns are detected from the header). Each seed shows
    how many of its tracks are in your library. A Spotify link is not read:
    Listwright does not call the Spotify API; export the playlist with
    [Exportify](https://exportify.app) or paste the list.
  - *Offline* engine: matches tracks and artists to your library without regard
    to accents, and ignores tags such as "feat. X", "- Remastered 2011" and
    "(Live)". It builds "what you own" and "more from your artists" playlists and
    can copy the list of tracks you are missing. Nothing leaves your computer.
  - *Last.fm* engine: expands your seed artists with Last.fm's similar artists
    and keeps the ones you own. You enter your own API key in Settings
    (Listwright ships none). Last.fm's [API terms](https://www.last.fm/api/tos)
    reserve its similar-artists data for Pro subscribers. **Only artist names are sent to Last.fm**; titles,
    file paths and your playlists never are. Answers are cached under the user
    cache folder, requests are paced to about five a second, and being offline or
    using a wrong key gives a plain message (the Offline engine keeps working).
  - There is no AI model anywhere. The playlists are saved as manual playlists
    and go through the write review like all the others.

- **Preview playback:** a ▶ button on tracks in the Library, the smart playlist
  preview, both manual-editor panes and the taste suggestions, and **Play this
  list** on playlist previews. A slim bar at the bottom has play/pause, seek with
  times, previous/next through the list playback started from, and volume.
  MP3, AAC/M4A, FLAC, WAV and OGG/Opus play; DSF, DFF, APE, WMA and ALAC show a
  disabled ▶ ("can't preview this format"); there are no decoders. Audio is
  served by the app itself (`/media/<opaque id>`, with range requests so seeking
  works) and only for files inside a storage the app detected, after the path is
  cleaned and symlinks are resolved: no traversal, no arbitrary file reads. An
  ALAC file inside `.m4a` is only found out when it fails to play; the player then
  says so and moves on. Not included: queues, equaliser, gapless (and the preview player does not scrobble; see Scrobble upload for the player's own log).

- **Sync music:** copy your PC music to a storage. In **Settings** choose one or
  more *PC library folders*; each is mirrored under `MUSIC/` keeping the folders
  below it (`D:/Music/Radiohead/OK Computer/01.flac` becomes
  `MUSIC/Radiohead/OK Computer/01.flac`). With several folders, two files that
  would land on the same path are listed as collisions and the first folder wins.
  The screen works per storage and shows a plan before anything happens:
  new files, changed files (same path, different size or modification time),
  files already there, and files left alone (a file with that name is on the
  player, Listwright did not copy it, and it differs: never overwritten).
  - *Copy album art* (on by default): `cover.jpg`, `folder.jpg` and `*.png` that
    sit in a folder with tracks.
  - *Remove from the player what is no longer on the PC* (**off** by default):
    only files Listwright itself copied are ever removed, and only inside
    `MUSIC/`. Copies are recorded in `.listwright.json` (a new `music` list; older
    manifests still load). Files you put on the player by hand are never recorded,
    even when they match, so they can never be removed. Nothing is removed when a
    library folder is missing or could not be read completely, or when the copy
    came from a folder that is no longer a library folder.
  - *Space*: free space is checked first. If the plan does not fit the screen says
    so and you deselect artists or albums (the first two folders of each path).
  - *Copying* needs the review and a button press. Progress comes as events with a
    Cancel button. Each file is written under a temporary name (`.lwpart`), its
    size checked, then renamed, so a cancel or failure leaves no partial file and
    the manifest lists exactly the finished files. A copy has its own modification
    time (the time it arrived), which the `added` rule field relies on.
  - Afterwards the storage is read again and the screen offers to review and
    rebuild the playlists.
  - *Embed cover art in copies on the player* (on by default; **Settings** and the
    Sync screen). **User-reported, not confirmed by Sony:** the A45/A55 ignore
    `folder.jpg` and `cover.jpg` and show only art embedded in the audio file, and
    only baseline JPEG or non-interlaced PNG (a progressive JPEG does not
    display). So for each track Listwright copies, if the PC original has no
    embedded picture or only a progressive one, and the album folder has
    `cover.jpg`/`folder.jpg` (or a `.png` of those names, or a cover fetched by
    *Lyrics & art* into that folder), a baseline JPEG is written into the **copy**:
    re-encoded and shrunk to 600 px at most when the source is progressive, a PNG
    or larger. FLAC (picture block), MP3 (ID3v2 `APIC`) and M4A (`covr`) are
    supported (`internal/artembed`, no third-party tag library: the writers are
    hand-made and tested on synthetic files); other formats are copied as they
    are and listed in the result. The copy is built under a temporary name,
    verified (picture readable, audio bytes and the other tags unchanged), then
    renamed; if anything fails the track is copied plainly and listed. **The PC
    original is never changed, and a file on the player that Listwright did not
    copy is never opened for writing.** The manifest records the copy's own size
    (`copySize`, older manifests still load) so the next plan sees it as
    unchanged, and the plan adds the embedding to the space it needs. When the
    sync also fetches missing covers onto the player, they are embedded into the
    copies of those albums afterwards. Files copied before this option existed get
    no embedded art until they are copied again.
  While a sync runs, playlist writes to that storage are refused.

- **Lyrics & art:** adds files (`.lrc` lyrics, a missing `cover.jpg`) *next to* the
  music; it never modifies, re-tags or deletes an audio file, and there is no AI model anywhere. Works on a
  storage or on a PC library folder, picked at the top of the screen.
  - *Online lookups* are **off** until you turn them on in **Settings**. Only the
    artist, album and track names, plus the track's length when it can be read
    (FLAC and M4A/MP4; MP3 lengths are not read), are sent. No audio, files, paths
    or account. The `User-Agent` is `Listwright/<version>
    (https://github.com/zanidnik-lgtm/listwright)`.
  - *Lyrics* come from [LRCLIB](https://lrclib.net) (public, no key):
    `/api/get` with the length when known, else `/api/search`. A search hit counts
    only if artist and title match after accent folding, within a few seconds of
    the length; without a length only a single, unambiguous match is taken.
    Synced lyrics are preferred over plain text; instrumental tracks get nothing.
    Written as `<track name>.lrc`, UTF-8 without a BOM, beside the track.
  - *Missing cover art* comes from [MusicBrainz](https://musicbrainz.org) and the
    [Cover Art Archive](https://coverartarchive.org) (no key). An album is a folder
    with tracks; it **has art** if a `.jpg`, `.jpeg` or `.png` is in the folder or a
    track carries an embedded picture, and only albums without art are looked up.
    The release search is `artist:"…" AND release:"…"`; a release is accepted only
    with a score of 90 or more **and** the same artist after accent folding
    (`internal/fold`). The `front-500` image is saved as `cover.jpg` in the album
    folder (only if it is a JPEG). Albums with no album or artist tag, or a folder
    that mixes albums, are listed as "cannot be looked up", not guessed. MusicBrainz
    is held to one request a second.
  - The screen shows the plan first (tracks without lyrics, albums without art,
    from tags and file names only, nothing sent), then runs with progress and
    Cancel, then lists the result: added, not found, skipped (instrumental,
    ambiguous, a `.lrc` or `cover.jpg` that is not Listwright's), with the reason
    for each. Cancel keeps what was already written and recorded.
  - A `.lrc` that already exists is never replaced unless Listwright wrote it:
    what it writes is recorded in the `fetched` list of `.listwright.json` at the
    root it worked in (the player's root, or the library folder's root; older
    manifests still load, older programs ignore the list).
  - *Sync music* has two options, off by default, to fetch missing lyrics and
    cover art for the albums it just copied (on the player only). Files added this
    way are not removed when a later sync removes the music they sit beside.
  - Every answer, "not found" included, is cached under the user cache directory
    (`Listwright/online`) for about 30 days, so re-runs cost no requests.
  - Testing: `LISTWRIGHT_LRCLIB_URL`, `LISTWRIGHT_MUSICBRAINZ_URL` and
    `LISTWRIGHT_COVERART_URL` point the clients at another server and
    `LISTWRIGHT_CACHE_DIR` moves the cache; the tests use local fake servers
    and make no real network calls.

- **Scrobble upload:** if `.scrobbler.log` is at the root of a storage (written by
  unknown321's scrobbler mod in the Audioscrobbler/Rockbox portable log format;
  Listwright only reads that documented format and uses none of the mod's code),
  the **Device** page offers *Send N plays to Last.fm*. Only listened (`L`) lines
  count; skipped (`S`) lines and unreadable lines are reported and not sent. With
  `#TZ/UNKNOWN` the times are read as this computer's local time. Plays go to
  `track.scrobble` in batches of 50. This feature, and only this one, needs the
  **shared secret** of your Last.fm API account (Settings, next to the key) plus
  a session key from Last.fm's desktop sign-in: *Connect Last.fm* opens the
  approval page in your browser, then *I've approved it* fetches the session.
  The secret and the session key are stored only in `settings.json` (owner-only)
  and never shown to the window again. After every batch is accepted, *Archive
  the log on the player* (after a confirmation) renames `.scrobbler.log` to
  `.scrobbler-<date>.log`: the one write to a file Listwright did not create,
  limited to that exact name, never replacing an existing file, and not offered
  after a failed upload. The scrobbler's Beep Settings must be off for it to log
  (per the mod). Tests use `httptest` only; `LISTWRIGHT_LASTFM_URL` and
  `LISTWRIGHT_LASTFM_AUTH_URL` redirect the two Last.fm addresses.

- **Mods:** one card per mod people run on the A55 (`internal/mods/mods.json`,
  embedded, easy to edit): **wampy** and the scrobbler by unknown321, and **Walkman
  One** by MrWalkman. Each shows what it is, what it does, ✓ lines for the key
  improvements, ✗ lines for the drawbacks and risks, and an *Installed / Not
  detected* badge. wampy is detected by a `wampy/` folder and the scrobbler by
  `.scrobbler.log` (or a log Listwright archived) at a storage root; Walkman One
  shows "Can't detect over USB" because no file that identifies it is known.
  *Back up wampy settings* copies `wampy/config.ini`, `wampy/bookmarks/` and the
  *names* of the skins into a new folder on the PC. A "Sony firmware" card
  quotes the latest A50-series firmware as 1.02 (29 Aug 2019), taken from search
  results and unverified, links Sony's NW-A55 support page (the address was not
  checked) and notes that firmware updates can't be reverted. The descriptions
  come from the mods' pages and user reports; Listwright has not verified them on
  a device. **Listwright never downloads, ships or runs any installer, UPG or
  flasher: it only detects, describes, links and backs up.**

- **Storage status, firmware and battery** (Device page). Each storage has a
  used/free bar split into music, playlists, `LEARNING`, other and free. The
  **firmware tag and battery are not files on the drive**, so they come from
  Windows (`internal/device`, behind an interface with fakes in the tests; other
  systems show "unknown"):
  - *Firmware (from USB REV):* the player's USB device descriptor revision, read
    from the PnP hardware ID `USB\VID_054C&PID_xxxx&REV_xxxx` (Sony's vendor ID),
    shown as `REV_0102` = `1.02`. The REV is tied to a Sony node named like the
    player; a game controller or another Sony device is not taken for it, and
    several unnamed Sony devices that disagree give "unknown". It is labelled
    **derived, not verified**.
  - *Battery and firmware over MTP:* with the player's USB connection set to MTP,
    Windows Portable Devices can report `WPD_DEVICE_POWER_LEVEL` and
    `WPD_DEVICE_FIRMWARE_VERSION`. In USB storage mode the page says "Battery: not
    readable in USB storage mode — switch the player's USB connection to MTP to
    see it". The MTP read is a hidden `powershell -NoProfile -NonInteractive`
    bridge with a timeout, so it also works when no drive letter exists.
  - **Checked on a real NW-A55 (2026-12-11):** the player is recognised and the
    storage bar is shown for its storage. **Still unverified:** the firmware
    version and the battery. The USB REV is not the firmware version, and the
    player runs as USB mass storage, where MTP does not see it, so no battery
    level is read. That the A55 answers the WPD properties in MTP mode is an
    assumption.

- **Language Study:** the 🎓 button next to a track, album or artist in the Library
  and on a manual playlist sends those tracks to `LEARNING/` at the storage root
  (the folder the player's Language Study feature reads; an existing
  `learning` folder keeps its capitalisation). It goes through the same review
  as Sync music (counts, space, the file list, a button), keeps the folders below
  `MUSIC/`, and records each copy in the manifest's `music` list, so only files
  Listwright copied are ever replaced and a "foreign" file with the same name is
  left alone. The tracks are copied from the same storage and never changed.
  Sync music's removal never touches `LEARNING/`, and the Library, smart
  playlists and the track count leave `LEARNING/` out so a study copy does not
  double a track. The **Device** page lists what is in `LEARNING/`, marking the
  files Listwright copied. (How the player's Language Study uses the folder has
  not been checked on a real A55.)

- **Art & lyrics check:** a read-only report (`internal/artcheck`, `internal/lrccheck`),
  on the **Lyrics & art** screen for the chosen folder and in the **Sync music**
  review for every PC library folder. It flags tracks with no embedded art,
  tracks whose art is a progressive JPEG (reported by A55 users not to show; not
  confirmed by Sony), malformed `.lrc` files (not UTF-8, a bad timestamp such as
  `[00:75.00]`, timestamps out of order, an empty file) and `.lrc` files whose
  name matches no track in the same folder. Each item carries a short fix hint;
  with *Embed cover art* on, tracks whose folder has a cover are marked "fixed in
  the copy". FLAC, MP3 and M4A are read (only the tag area of FLAC and MP3); other
  formats are counted as not checked. Nothing is written.

Rules, manual playlists and the chosen format are kept in
`os.UserConfigDir()/Listwright/` (`rules.json` is the same file the command line
reads; `settings.json` holds the colour and your Last.fm key and is never
shared with it).

Bundled fonts (Sora, Instrument Sans, IBM Plex Mono) are under the SIL OFL; see
`app/frontend/fonts/NOTICE.txt`.

### First run

The first time the window opens (and whenever Settings has no `onboarded`
flag, unless you already have library folders or a Last.fm key saved) a short
setup wizard appears: welcome, your player, your music folders and sync
defaults, online services, done. Every step can be skipped, and a skipped step
changes nothing. *Skip setup* closes it for good. Run it again any time from
**Settings > Run setup again**; Settings stays the place to change everything.

All online services are off until you switch them on, and each card says exactly
what it sends. Last.fm needs a key of your own (Listwright ships none). Scrobble
upload works with a free Last.fm account. Taste playlists use Last.fm's
similar-artists data, which Last.fm's [API terms](https://www.last.fm/api/tos)
reserve for Pro subscribers (and only for small, non-commercial, personal
projects).

1. Open <https://www.last.fm/api/account/create> (the wizard has a button) and
   sign in to Last.fm.
2. Application name: `Listwright`. Description: anything, for example
   "playlists for my own music". Leave the callback URL and homepage empty.
3. Copy the **API key** and paste it into the wizard or into Settings. The
   shared secret is not needed for playlists: leave it out of the wizard. Only the
   optional *Send plays to Last.fm* feature (below) needs it.
4. *Test key* makes one request to Last.fm, only when you press it.

## Roadmap

1. ~~Run the format probe on a real A55~~ (done 2026-12-11); make the format
   it found the default.
2. ~~A desktop window: library, smart playlists, write review, probe wizard~~
   (phase 1); ~~device drawing, accent-insensitive search, manual playlists,
   import from the player, From your taste~~ (phase 2).
3. Edit and delete the playlists already on the player (today they can be
   imported as copies, not changed).
4. Check the device-model guess on real hardware. (Other series, such as the
   A30/A40/ZX300, are out of scope for now.)
5. ~~Copy new music from the PC (Sync music)~~; re-run everything with one
   click afterwards (today it ends at the playlist review).

## License

MIT. See [LICENSE](LICENSE).
