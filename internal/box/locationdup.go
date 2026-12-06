package box

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
)

// errPathTaken refuses a second location for a folder the box already
// lists under another name. Two names for one folder are one repository
// twice: the app groups them into one project with two main checkouts,
// and neither can be told apart or removed from its row. Adding the same
// name again (to move it) is still allowed.
func errPathTaken(all []savedLocation, name, abs string) error {
	for _, s := range all {
		if s.Name != name && sameFolder(s.Path, abs) {
			return fmt.Errorf("%s is already on this box as project %q", abs, s.Name)
		}
	}
	return nil
}

// sameFolder is samePath (symlinks resolved), and on macOS and Windows,
// whose filesystems usually ignore case, the same path in another case.
func sameFolder(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if samePath(a, b) {
		return true
	}
	return (runtime.GOOS == "darwin" || runtime.GOOS == "windows") && strings.EqualFold(a, b)
}
