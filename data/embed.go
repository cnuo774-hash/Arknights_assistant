package data

import "embed"

// Files ships the reviewed text corpus with the desktop application.
//
//go:embed *.txt
var Files embed.FS
