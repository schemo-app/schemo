package agent

import (
	"os/exec"
	"path/filepath"
	"slices"
)

// program is how an agent shows it is installed: any one of the names is enough. Its settings folder
// does not count, because uninstalling leaves the folder behind.
type program struct {
	// command is what a command-line tool, or an app on Linux, is started with.
	command string
	// app is a desktop app's name: its bundle on macOS, its entry among the installed apps on Windows.
	app string
	// store is the family name a Windows Store package begins with.
	store string
	// link is the scheme of the links a desktop app opens, such as "vscode" in vscode://.
	link string
}

func (m Machine) programInstalled(wanted program) bool {
	return wanted.command != "" && m.hasCommand(wanted.command) || m.hasApp(wanted)
}

// hasCommand looks along PATH and in the folders installers use: an app started from the dock or the
// desktop gets a shorter PATH than a terminal does.
func (m Machine) hasCommand(name string) bool {
	if _, err := exec.LookPath(name); err == nil {
		return true
	}
	folders := []string{"/usr/local/bin", "/opt/homebrew/bin", filepath.Join(m.roaming(), "npm")}
	for _, folder := range []string{
		".local/bin", ".bun/bin", ".cargo/bin", ".volta/bin", ".npm-global/bin", ".opencode/bin", ".claude/local",
		"Library/pnpm", ".local/share/pnpm", "AppData/Local/pnpm",
	} {
		folders = append(folders, filepath.Join(m.Home, filepath.FromSlash(folder)))
	}
	versions, _ := filepath.Glob(filepath.Join(m.Home, ".nvm", "versions", "node", "*", "bin"))
	return slices.ContainsFunc(append(folders, versions...), func(folder string) bool {
		_, err := exec.LookPath(filepath.Join(folder, name))
		return err == nil
	})
}
