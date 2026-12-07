// Package i18n gives Go the window's translation catalogues: the same files, so that what Go reads
// out of a collection in a language is what the window writes in it.
package i18n

import "embed"

// Locales holds locales/<code>.json for every language the app speaks.
//
//go:embed locales/*.json
var Locales embed.FS
