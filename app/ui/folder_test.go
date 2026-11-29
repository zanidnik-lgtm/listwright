package ui

import (
	"reflect"
	"testing"
)

func TestOpenFolderCommandPerOS(t *testing.T) {
	const dir = `C:\Some Dir\with "quotes" & spaces`
	for goos, want := range map[string]string{"windows": "explorer", "darwin": "open", "linux": "xdg-open", "freebsd": "xdg-open"} {
		name, args := openFolderCommand(goos, dir)
		if name != want || !reflect.DeepEqual(args, []string{dir}) {
			t.Errorf("%s: got %q %q", goos, name, args)
		}
	}
}
