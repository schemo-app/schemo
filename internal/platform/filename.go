package platform

import "strings"

// SafeFileName replaces characters a filesystem refuses with a dash and adds the extension. An
// empty result falls back to `fallback`.
func SafeFileName(name, fallback, extension string) string {
	safe := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, strings.TrimSpace(name))
	if safe == "" {
		safe = fallback
	}
	return safe + extension
}
