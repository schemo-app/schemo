package agent

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// hasApp looks for the app's bundle in the usual folders, then asks Spotlight, which knows about apps
// kept anywhere else.
func (m Machine) hasApp(wanted program) bool {
	if wanted.app == "" {
		return false
	}
	bundle := wanted.app + ".app"
	if isFolder(filepath.Join("/Applications", bundle)) || isFolder(filepath.Join(m.Home, "Applications", bundle)) {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	found, _ := exec.CommandContext(ctx, "/usr/bin/mdfind",
		fmt.Sprintf("kMDItemContentType == 'com.apple.application-bundle' && kMDItemFSName == '%s'", bundle)).Output()
	return slices.ContainsFunc(strings.Split(string(found), "\n"), func(path string) bool {
		return path != "" && !strings.Contains(path, "/.Trash/") && isFolder(path)
	})
}
