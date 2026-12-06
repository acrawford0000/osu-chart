//go:build windows && cgo && opengl2

package native

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func systemReducedMotion() bool {
	const getClientAreaAnimation = 0x1042
	proc := windows.NewLazySystemDLL("user32.dll").NewProc("SystemParametersInfoW")
	var enabled uint32
	ok, _, _ := proc.Call(getClientAreaAnimation, 0, uintptr(unsafe.Pointer(&enabled)), 0)
	return ok != 0 && enabled == 0
}
