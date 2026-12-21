// Package assets embeds static resources (icons) compiled into the binary so
// the app and tray share a single source of truth and need no files at runtime.
package assets

import _ "embed"

//go:embed icon_512px.png
var appIconPNG []byte

//go:embed icon_128px.png
var trayIconPNG []byte

// AppIconPNG is the embedded application/window icon as raw PNG bytes. A large
// pre-rendered PNG is used (rather than the source SVG) so it stays crisp when
// scaled up.
var AppIconPNG = appIconPNG

// TrayIconPNG is the color PNG shared by the MyGo tray and settings header.
var TrayIconPNG = trayIconPNG
