package artembed

import (
	"bytes"
	"encoding/binary"
)

// mbox is one ISO-BMFF box; raw includes the header.
type mbox struct {
	typ string
	raw []byte
	hdr int
}

func (b mbox) payload() []byte { return b.raw[b.hdr:] }

// parseBoxes splits b into boxes. Fewer than 8 trailing zero bytes (the
// QuickTime udta terminator) are returned as trailer rather than rejected.
func parseBoxes(b []byte) (boxes []mbox, trailer []byte, err error) {
	p := 0
	for p < len(b) {
		rest := b[p:]
		if len(rest) < 8 {
			if allZero(rest) {
				return boxes, rest, nil
			}
			return nil, nil, malformed("truncated box header")
		}
		size := uint64(binary.BigEndian.Uint32(rest))
		hdr := 8
		switch size {
		case 1:
			if len(rest) < 16 {
				return nil, nil, malformed("truncated box header")
			}
			size = binary.BigEndian.Uint64(rest[8:])
			hdr = 16
		case 0:
			size = uint64(len(rest))
		}
		if size < uint64(hdr) || size > uint64(len(rest)) {
			return nil, nil, malformed("bad box size")
		}
		boxes = append(boxes, mbox{typ: string(rest[4:8]), raw: rest[:size], hdr: hdr})
		p += int(size)
	}
	return boxes, nil, nil
}

func allZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
}

func mkBox(typ string, parts ...[]byte) []byte {
	n := 8
	for _, p := range parts {
		n += len(p)
	}
	var out []byte
	if uint64(n) > 0xFFFFFFFF {
		out = make([]byte, 0, n+8)
		out = binary.BigEndian.AppendUint32(out, 1)
		out = append(out, typ...)
		out = binary.BigEndian.AppendUint64(out, uint64(n+8))
	} else {
		out = make([]byte, 0, n)
		out = binary.BigEndian.AppendUint32(out, uint32(n))
		out = append(out, typ...)
	}
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func findBox(bs []mbox, typ string) int {
	for i, b := range bs {
		if b.typ == typ {
			return i
		}
	}
	return -1
}

func raws(bs []mbox) []byte {
	var out []byte
	for _, b := range bs {
		out = append(out, b.raw...)
	}
	return out
}

// metaOff is where a meta box's children start inside its payload: after the
// 4-byte version/flags of ISO files, at 0 for QuickTime-style meta.
func metaOff(p []byte) int {
	if len(p) >= 8 && string(p[4:8]) == "hdlr" {
		return 0
	}
	return 4
}

// ilstBoxes walks moov/udta/meta/ilst and returns the ilst children of the
// first ilst found.
func ilstItems(top []mbox) ([]mbox, bool, error) {
	mi := findBox(top, "moov")
	if mi < 0 {
		return nil, false, nil
	}
	mk, _, err := parseBoxes(top[mi].payload())
	if err != nil {
		return nil, false, err
	}
	for _, u := range mk {
		if u.typ != "udta" {
			continue
		}
		uk, _, err := parseBoxes(u.payload())
		if err != nil {
			continue // an odd udta that has no meta we can read
		}
		for _, m := range uk {
			if m.typ != "meta" {
				continue
			}
			pl := m.payload()
			off := metaOff(pl)
			if len(pl) < off {
				return nil, false, malformed("truncated meta box")
			}
			kk, _, err := parseBoxes(pl[off:])
			if err != nil {
				return nil, false, err
			}
			if i := findBox(kk, "ilst"); i >= 0 {
				items, _, err := parseBoxes(kk[i].payload())
				return items, true, err
			}
		}
	}
	return nil, false, nil
}

// covrPictures returns the image bytes of every data box in a covr item.
func covrData(covr mbox) ([]mbox, error) {
	kids, _, err := parseBoxes(covr.payload())
	return kids, err
}

func dataImage(d mbox) []byte {
	pl := d.payload()
	if len(pl) < 8 {
		return nil
	}
	return pl[8:]
}

func m4aPictures(data []byte) ([]picture, error) {
	top, _, err := parseBoxes(data)
	if err != nil {
		return nil, err
	}
	items, _, err := ilstItems(top)
	if err != nil {
		return nil, err
	}
	var out []picture
	for _, it := range items {
		if it.typ != "covr" {
			continue
		}
		ds, err := covrData(it)
		if err != nil {
			return nil, err
		}
		for _, d := range ds {
			if d.typ == "data" {
				out = append(out, picture{typ: 3, data: dataImage(d)})
			}
		}
	}
	return out, nil
}

func m4aAudioHash(data []byte) ([32]byte, error) {
	top, _, err := parseBoxes(data)
	if err != nil {
		return [32]byte{}, err
	}
	var buf bytes.Buffer
	for _, b := range top {
		if b.typ == "mdat" {
			buf.Write(b.payload())
		}
	}
	return sum(buf.Bytes()), nil
}

// m4aFingerprint covers ftyp and every ilst item except covr.
func m4aFingerprint(data []byte) ([32]byte, error) {
	top, _, err := parseBoxes(data)
	if err != nil {
		return [32]byte{}, err
	}
	var buf bytes.Buffer
	if i := findBox(top, "ftyp"); i >= 0 {
		buf.Write(top[i].raw)
	}
	items, _, err := ilstItems(top)
	if err != nil {
		return [32]byte{}, err
	}
	for _, it := range items {
		if it.typ != "covr" {
			buf.Write(it.raw)
		}
	}
	return sum(buf.Bytes()), nil
}

func isPadBox(t string) bool { return t == "free" || t == "skip" }

// absorbPad returns the new length of a free box of length n after the
// neighbouring content changed by d bytes; 0 means the box disappears.
func absorbPad(n, d int) int {
	switch {
	case d > 0:
		if r := n - d; r >= 8 {
			return r
		}
		return 0
	case d < 0:
		return n - d
	}
	return n
}

func freeBox(n int) []byte {
	if n < 8 {
		return nil
	}
	return mkBox("free", make([]byte, n-8))
}

// rewriteIlst drops every covr data box (the caller has established that none
// is a good picture) and puts newCovr where the first covr was, else at the end.
func rewriteIlst(items []mbox, newCovr []byte) ([]byte, error) {
	var out []byte
	pos := -1
	for _, it := range items {
		if it.typ != "covr" {
			out = append(out, it.raw...)
			continue
		}
		if pos < 0 {
			pos = len(out)
		}
		ds, err := covrData(it)
		if err != nil {
			return nil, err
		}
		var other []byte
		for _, d := range ds {
			if d.typ != "data" {
				other = append(other, d.raw...)
			}
		}
		if len(other) > 0 {
			out = append(out, mkBox("covr", other)...)
		}
	}
	if pos < 0 {
		pos = len(out)
	}
	res := make([]byte, 0, len(out)+len(newCovr))
	res = append(res, out[:pos]...)
	res = append(res, newCovr...)
	res = append(res, out[pos:]...)
	return res, nil
}

func checkNoGoodCovr(items []mbox) error {
	for _, it := range items {
		if it.typ != "covr" {
			continue
		}
		ds, err := covrData(it)
		if err != nil {
			return err
		}
		for _, d := range ds {
			if d.typ == "data" && (picture{typ: 3, data: dataImage(d)}).isGoodFront() {
				return ErrAlreadyHasArt
			}
		}
	}
	return nil
}

func newHdlr() []byte {
	return mkBox("hdlr", make([]byte, 8), []byte("mdir"), []byte("appl"), make([]byte, 9))
}

func rebuildMeta(meta mbox, newCovr []byte) ([]byte, error) {
	pl := meta.payload()
	off := metaOff(pl)
	if len(pl) < off {
		return nil, malformed("truncated meta box")
	}
	kids, tr, err := parseBoxes(pl[off:])
	if err != nil {
		return nil, err
	}
	var parts [][]byte
	ii := findBox(kids, "ilst")
	if ii >= 0 {
		items, _, err := parseBoxes(kids[ii].payload())
		if err != nil {
			return nil, err
		}
		body, err := rewriteIlst(items, newCovr)
		if err != nil {
			return nil, err
		}
		newIlst := mkBox("ilst", body)
		d := len(newIlst) - len(kids[ii].raw)
		freed := false
		for i, k := range kids {
			switch {
			case i == ii:
				parts = append(parts, newIlst)
			case i > ii && !freed && isPadBox(k.typ):
				freed = true
				if n := absorbPad(len(k.raw), d); n > 0 {
					parts = append(parts, freeBox(n))
				}
			default:
				parts = append(parts, k.raw)
			}
		}
	} else {
		newIlst := mkBox("ilst", newCovr)
		placed := false
		for _, k := range kids {
			if !placed && isPadBox(k.typ) {
				placed = true
				parts = append(parts, newIlst)
				if n := absorbPad(len(k.raw), len(newIlst)); n > 0 {
					parts = append(parts, freeBox(n))
				}
				continue
			}
			parts = append(parts, k.raw)
		}
		if !placed {
			parts = append(parts, newIlst)
		}
	}
	all := [][]byte{pl[:off]}
	all = append(all, parts...)
	all = append(all, tr)
	return mkBox("meta", all...), nil
}

func newMeta(newCovr []byte) []byte {
	return mkBox("meta", make([]byte, 4), newHdlr(), mkBox("ilst", newCovr))
}

func rebuildMoov(moov mbox, newCovr []byte) ([]byte, error) {
	kids, tr, err := parseBoxes(moov.payload())
	if err != nil {
		return nil, err
	}
	ui := -1
	for i, k := range kids {
		if k.typ == "mvex" {
			return nil, ErrUnsupportedLayout
		}
		if k.typ != "udta" {
			continue
		}
		uk, _, err := parseBoxes(k.payload())
		if err != nil {
			return nil, err
		}
		if findBox(uk, "meta") >= 0 {
			if ui < 0 || findBox(mustBoxes(kids[ui].payload()), "meta") < 0 {
				ui = i
			}
		} else if ui < 0 {
			ui = i
		}
	}
	var parts [][]byte
	if ui < 0 {
		for _, k := range kids {
			parts = append(parts, k.raw)
		}
		parts = append(parts, mkBox("udta", newMeta(newCovr)))
	} else {
		uk, utr, err := parseBoxes(kids[ui].payload())
		if err != nil {
			return nil, err
		}
		var up [][]byte
		if mi := findBox(uk, "meta"); mi >= 0 {
			nm, err := rebuildMeta(uk[mi], newCovr)
			if err != nil {
				return nil, err
			}
			for i, k := range uk {
				if i == mi {
					up = append(up, nm)
				} else {
					up = append(up, k.raw)
				}
			}
		} else {
			for _, k := range uk {
				up = append(up, k.raw)
			}
			up = append(up, newMeta(newCovr))
		}
		up = append(up, utr)
		nu := mkBox("udta", up...)
		for i, k := range kids {
			if i == ui {
				parts = append(parts, nu)
			} else {
				parts = append(parts, k.raw)
			}
		}
	}
	parts = append(parts, tr)
	return mkBox("moov", parts...), nil
}

func mustBoxes(b []byte) []mbox {
	bs, _, _ := parseBoxes(b)
	return bs
}

// walkChunkTables calls fn for every stco / co64 payload under moov. Payloads
// alias moov's memory, so fn may patch in place.
func walkChunkTables(moov mbox, fn func(typ string, payload []byte) error) error {
	traks, _, err := parseBoxes(moov.payload())
	if err != nil {
		return err
	}
	for _, trak := range traks {
		if trak.typ != "trak" {
			continue
		}
		path := []string{"mdia", "minf", "stbl"}
		cur := trak
		ok := true
		for _, name := range path {
			kids, _, err := parseBoxes(cur.payload())
			if err != nil {
				return err
			}
			i := findBox(kids, name)
			if i < 0 {
				ok = false
				break
			}
			cur = kids[i]
		}
		if !ok {
			continue
		}
		tabs, _, err := parseBoxes(cur.payload())
		if err != nil {
			return err
		}
		for _, t := range tabs {
			if t.typ == "stco" || t.typ == "co64" {
				if err := fn(t.typ, t.payload()); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func chunkTable(typ string, p []byte) (width, n int, err error) {
	width = 4
	if typ == "co64" {
		width = 8
	}
	if len(p) < 8 {
		return 0, 0, malformed("truncated %s", typ)
	}
	cnt := uint64(binary.BigEndian.Uint32(p[4:]))
	if cnt > uint64(len(p)-8)/uint64(width) {
		return 0, 0, malformed("%s entry count exceeds box", typ)
	}
	return width, int(cnt), nil
}

func patchChunkOffsets(newMoov []byte, thr, shift int64) error {
	bs, _, err := parseBoxes(newMoov)
	if err != nil || len(bs) != 1 {
		return malformed("rebuilt moov unreadable")
	}
	if shift == 0 {
		return nil
	}
	return walkChunkTables(bs[0], func(typ string, p []byte) error {
		w, n, err := chunkTable(typ, p)
		if err != nil {
			return err
		}
		for i := 0; i < n; i++ {
			e := p[8+i*w:]
			var o int64
			if w == 4 {
				o = int64(binary.BigEndian.Uint32(e))
			} else {
				o = int64(binary.BigEndian.Uint64(e))
			}
			if o < thr {
				continue
			}
			o += shift
			if o < 0 || (w == 4 && o > 0xFFFFFFFF) {
				return ErrUnsupportedLayout
			}
			if w == 4 {
				binary.BigEndian.PutUint32(e, uint32(o))
			} else {
				binary.BigEndian.PutUint64(e, uint64(o))
			}
		}
		return nil
	})
}

// m4aChunkOffsets lists every chunk offset of the file in table order.
func m4aChunkOffsets(data []byte) ([]int64, error) {
	top, _, err := parseBoxes(data)
	if err != nil {
		return nil, err
	}
	mi := findBox(top, "moov")
	if mi < 0 {
		return nil, nil
	}
	var out []int64
	err = walkChunkTables(top[mi], func(typ string, p []byte) error {
		w, n, err := chunkTable(typ, p)
		if err != nil {
			return err
		}
		for i := 0; i < n; i++ {
			e := p[8+i*w:]
			if w == 4 {
				out = append(out, int64(binary.BigEndian.Uint32(e)))
			} else {
				out = append(out, int64(binary.BigEndian.Uint64(e)))
			}
		}
		return nil
	})
	return out, err
}

func embedM4A(data, jpeg []byte) ([]byte, int, error) {
	top, trailer, err := parseBoxes(data)
	if err != nil {
		return nil, 0, err
	}
	mi := -1
	for i, b := range top {
		switch b.typ {
		case "moof", "sidx", "mfra":
			return nil, 0, ErrUnsupportedLayout
		case "moov":
			if mi >= 0 {
				return nil, 0, ErrUnsupportedLayout
			}
			mi = i
		}
	}
	if mi < 0 {
		return nil, 0, ErrUnsupportedLayout
	}
	items, _, err := ilstItems(top)
	if err != nil {
		return nil, 0, err
	}
	if err := checkNoGoodCovr(items); err != nil {
		return nil, 0, err
	}
	newCovr := mkBox("covr", mkBox("data", []byte{0, 0, 0, 13, 0, 0, 0, 0}, jpeg))
	newMoov, err := rebuildMoov(top[mi], newCovr)
	if err != nil {
		return nil, 0, err
	}
	start := int64(0)
	for _, b := range top[:mi] {
		start += int64(len(b.raw))
	}
	oldRegion := len(top[mi].raw)
	newRegion := len(newMoov)
	var newFree []byte
	next := mi + 1
	if next < len(top) && isPadBox(top[next].typ) {
		oldRegion += len(top[next].raw)
		n := absorbPad(len(top[next].raw), len(newMoov)-len(top[mi].raw))
		newFree = freeBox(n)
		newRegion += len(newFree)
		next++
	}
	thr := start + int64(oldRegion)
	if err := patchChunkOffsets(newMoov, thr, int64(newRegion-oldRegion)); err != nil {
		return nil, 0, err
	}
	var out bytes.Buffer
	out.Grow(len(data) + len(jpeg) + 256)
	for _, b := range top[:mi] {
		out.Write(b.raw)
	}
	out.Write(newMoov)
	out.Write(newFree)
	for _, b := range top[next:] {
		out.Write(b.raw)
	}
	out.Write(trailer)
	return out.Bytes(), 1, nil
}
