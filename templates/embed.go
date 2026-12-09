// Package templates embeds goapplib's base templates, for an app that has no disk to load them from,
// such as one built to wasm. Pass FS to goapplib.SetupTemplatesFS after the app's own folders.
package templates

import "embed"

// FS holds BasePage.html and the other top-level templates, components/ and page/, at its root.
//
//go:embed *.html components page
var FS embed.FS
