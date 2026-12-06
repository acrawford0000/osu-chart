//go:build !windows && cgo && opengl2

package native

func systemReducedMotion() bool { return false }
