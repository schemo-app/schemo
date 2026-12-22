package agent

import (
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// hasApp asks Windows where the app is: it knows about Store packages, installed apps, and apps
// unpacked from an archive, which claim their links when they start. Records outlive the apps they
// describe, so the file they name has to be there.
func (m Machine) hasApp(wanted program) bool {
	return wanted.store != "" && hasPackage(wanted.store) ||
		wanted.link != "" && opensLinks(wanted.link) ||
		wanted.app != "" && isListed(wanted.app)
}

func hasPackage(family string) bool {
	const packages = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\Repository\Packages`
	return slices.ContainsFunc(subkeys(registry.CURRENT_USER, packages, 0), func(name string) bool {
		return strings.HasPrefix(name, family)
	})
}

func opensLinks(scheme string) bool {
	key, err := registry.OpenKey(registry.CLASSES_ROOT, scheme+`\shell\open\command`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	command, err := windows.DecomposeCommandLine(text(key, ""))
	return err == nil && len(command) > 0 && filepath.IsAbs(command[0]) && isFile(command[0])
}

func isListed(app string) bool {
	const uninstall = `Software\Microsoft\Windows\CurrentVersion\Uninstall`
	return listsApp(registry.CURRENT_USER, uninstall, 0, app) ||
		listsApp(registry.LOCAL_MACHINE, uninstall, registry.WOW64_64KEY, app) ||
		listsApp(registry.LOCAL_MACHINE, uninstall, registry.WOW64_32KEY, app)
}

func listsApp(root registry.Key, path string, view uint32, app string) bool {
	return slices.ContainsFunc(subkeys(root, path, view), func(name string) bool {
		entry, err := registry.OpenKey(root, path+`\`+name, registry.QUERY_VALUE|view)
		if err != nil {
			return false
		}
		defer entry.Close()
		// Installers add a version or "(User)" after the name.
		title := text(entry, "DisplayName")
		if title != app && !strings.HasPrefix(title, app+" ") {
			return false
		}
		// The icon is usually the program itself, with the icon's number after a comma.
		icon, _, _ := strings.Cut(text(entry, "DisplayIcon"), ",")
		icon, folder := strings.Trim(icon, `"`), strings.Trim(text(entry, "InstallLocation"), `"`)
		return icon == "" && folder == "" || isFile(icon) || isFolder(folder)
	})
}

func subkeys(root registry.Key, path string, view uint32) []string {
	key, err := registry.OpenKey(root, path, registry.ENUMERATE_SUB_KEYS|view)
	if err != nil {
		return nil
	}
	defer key.Close()
	names, _ := key.ReadSubKeyNames(-1)
	return names
}

// text is a value with its variables filled in, or nothing.
func text(key registry.Key, name string) string {
	value, _, _ := key.GetStringValue(name)
	if expanded, err := registry.ExpandString(value); err == nil {
		return expanded
	}
	return value
}
