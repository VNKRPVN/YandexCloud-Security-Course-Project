package frontend

import "embed"

//go:embed *.html *.css *.js
var Pages embed.FS
