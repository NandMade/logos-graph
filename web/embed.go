// Package web embeds the HTML templates and static assets so the server ships
// as a single binary.
package web

import "embed"

// Templates holds html/template sources.
//
//go:embed templates
var Templates embed.FS

// Static holds CSS, JS and vendored Alpine.js.
//
//go:embed static
var Static embed.FS
