// Package extension holds the "wipnote cloud setup" Chrome extension. The
// folder loads unpacked as it is. Go code uses only FillScript, so that other
// ways to fill the form run the same script as the extension.
package extension

import _ "embed"

// FillScript is fill.js, the script that fills in the open form. It uses no
// extension API, so it also runs as a bookmark.
//
//go:embed fill.js
var FillScript string
