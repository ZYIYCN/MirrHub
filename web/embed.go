package web

import "embed"

// Files contains the browser application served by the Go process.
//
//go:embed index.html app.js i18n.js style.css mirrhub_logo.png github_logo.png icons/*.svg vendor/*
var Files embed.FS
