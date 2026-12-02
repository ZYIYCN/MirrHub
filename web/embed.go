package web

import "embed"

// Files contains the browser application served by the Go process.
//
//go:embed index.html app.js i18n.js particle-field.js style.css vendor/*
var Files embed.FS
