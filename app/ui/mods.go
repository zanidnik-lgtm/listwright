package ui

import (
	"errors"
	"time"

	"github.com/zanidnik-lgtm/listwright/internal/mods"
)

// ModsView is the Mods page: the catalog, with each mod's state on the connected
// storages. Listwright only detects, describes, links and backs up here.
type ModsView struct {
	Note     string        `json:"note"`
	Device   string        `json:"device"`
	Mods     []mods.Status `json:"mods"`
	Firmware mods.Firmware `json:"firmware"`
	Roots    []string      `json:"roots"`
}

// Mods describes the mods and says which of them the connected storages show.
func (a *App) Mods() (ModsView, error) {
	c, err := mods.Load()
	if err != nil {
		return ModsView{}, err
	}
	roots := a.allowedRoots()
	return ModsView{Note: c.Note, Device: c.Device, Mods: mods.Check(c, roots), Firmware: c.Firmware, Roots: roots}, nil
}

// ModsBackupWampy copies wampy's settings from the storage at root to a PC
// folder the person picks. It only reads the player.
func (a *App) ModsBackupWampy(root string) (string, error) {
	if !a.knownRoot(root) {
		return "", errors.New("choose one of the connected storages")
	}
	if a.PickBackupDir == nil {
		return "", errors.New("no folder dialog here")
	}
	dir, err := a.PickBackupDir()
	if err != nil || dir == "" {
		return "", err
	}
	return mods.BackupWampy(root, dir, time.Now())
}
