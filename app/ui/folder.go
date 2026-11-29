package ui

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
)

// openFolderCommand is the command that shows dir in the system file manager:
// explorer on Windows, open on macOS, xdg-open elsewhere. The folder is a
// separate argument and no shell is involved.
func openFolderCommand(goos, dir string) (string, []string) {
	switch goos {
	case "windows":
		return "explorer", []string{dir}
	case "darwin":
		return "open", []string{dir}
	}
	return "xdg-open", []string{dir}
}

// OpenSettingsFolder shows the folder that holds Listwright's settings in the
// system file manager, so the page never has to print its path.
func (a *App) OpenSettingsFolder() error {
	dir := a.cfg.Dir
	if dir == "" {
		return errors.New("there is no settings folder yet")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return errors.New("the settings folder could not be opened")
	}
	name, args := openFolderCommand(runtime.GOOS, dir)
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return errors.New("the file manager could not be started")
	}
	go cmd.Wait() // explorer exits with status 1 even on success: only reap it
	return nil
}
