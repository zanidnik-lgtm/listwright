package ui

import (
	"context"
	"errors"

	"github.com/zanidnik-lgtm/listwright/internal/artcheck"
)

// ArtCheck is the "Art & lyrics check" of a storage or a PC library folder. It
// reads tags and lyrics files and writes nothing. embed says whether Sync music
// will embed covers (the Sync screen passes its own checkbox).
func (a *App) ArtCheck(root string, embed bool) (*artcheck.Report, error) {
	if !a.knownRoot(root) {
		return nil, errors.New("choose a storage or one of the PC library folders")
	}
	return artcheck.Scan(context.Background(), root, embed)
}
