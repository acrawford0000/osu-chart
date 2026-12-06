//go:build cgo && opengl2

package frontend

import "embed"

//go:embed src/assets/images/*.png src/assets/images/bg.jpg
var Images embed.FS
