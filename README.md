# Listwright

Smart and manual playlists for the **Sony NW-A50 series** (NW-A55, NW-A56,
NW-A57), made on your computer. The player can add tracks to a playlist one at
a time, but it has no rule-based playlists ("all jazz from the 60s",
"recently added", "hi-res only"). Listwright adds them.

It works on the player's storage as a plain USB drive. It never touches the
player's firmware or database, and it never overwrites a playlist it did not
write.

> Not affiliated with or endorsed by Sony. "Walkman" is a trademark of Sony
> Group Corporation.

## Status

Early. The command-line tool works. A desktop window follows.

**The exact playlist format the A50 firmware accepts is not yet verified on a
device.** Sony's help guide confirms the following:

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

## Desktop window (phase 1)

`app/` is a Wails v2 window (Go + plain JS) over the same `internal/` packages:
device detection, library browser, smart playlist editor with live match count,
a write review (nothing is written without it) and the format probe wizard.
Rules and the chosen format are saved in `os.UserConfigDir()/Listwright/rules.json`,
the same format the command line reads.

```
cd app && wails build      # app/build/bin/Listwright.exe
```

Bundled fonts (Sora, Instrument Sans, IBM Plex Mono) are under the SIL OFL; see
`app/frontend/fonts/NOTICE.txt`.

## Roadmap

1. Verify the format on a real A55 (probe) and make it the default.
2. A desktop window: browse the library, edit rules with a live track count,
   build manual playlists by drag and drop, and re-run everything with one
   click after copying new music.
3. Read and edit the playlists already on the player.
4. Check whether the A30/A40/ZX300 behave the same.

## License

MIT. See [LICENSE](LICENSE).
