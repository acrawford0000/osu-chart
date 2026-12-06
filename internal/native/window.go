//go:build cgo && opengl2

package native

import (
	"fmt"
	"runtime"
	"sync"
	"time"

	"github.com/go-gl/gl/v2.1/gl"
	"github.com/go-gl/glfw/v3.2/glfw"
	"github.com/golang-ui/nuklear/nk"
)

// Run opens the only native window. GLFW, Nuklear and OpenGL stay on this thread.
func Run(api API, credentials func() (string, string, error)) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := glfw.Init(); err != nil {
		return fmt.Errorf("initialize GLFW: %w", err)
	}
	defer glfw.Terminate()
	glfw.WindowHint(glfw.ContextVersionMajor, 2)
	glfw.WindowHint(glfw.ContextVersionMinor, 1)
	window, err := glfw.CreateWindow(1080, 780, "osu!Chart", nil, nil)
	if err != nil {
		return fmt.Errorf("open osu!Chart window with OpenGL 2.1: %w", err)
	}
	defer window.Destroy()
	window.SetSizeLimits(500, 500, glfw.DontCare, glfw.DontCare)
	window.MakeContextCurrent()
	glfw.SwapInterval(1)
	if err := gl.Init(); err != nil {
		return fmt.Errorf("initialize OpenGL 2.1: %w", err)
	}
	draw, err := makeDrawBuffers(texture)
	if err != nil {
		return err
	}
	defer draw.close()
	defer gl.DeleteTextures(1, &draw.fontTexture)

	// Stop wakeups before GLFW is torn down, even if an HTTP request finishes late.
	var wakeLock sync.Mutex
	closed := false
	wake := func() {
		wakeLock.Lock()
		defer wakeLock.Unlock()
		if !closed {
			glfw.PostEmptyEvent()
		}
	}
	state := NewState(api, wake)
	defer func() {
		wakeLock.Lock()
		closed = true
		wakeLock.Unlock()
		state.Close()
	}()
	board := nk.NewGLFWClipboard(window)
	draw.ctx.SetClipboard(board)
	defer draw.ctx.SetClipboard(nil)
	ui := newUI(draw, state, board)
	ui.reducedMotion = systemReducedMotion()
	defer ui.images.close()
	ui.images.loadBundled()
	state.Initialize(credentials, func(id, secret string) {
		ui.clientID.set(id)
		ui.clientSecret.set(secret)
	})
	input := newInput(window)
	animating := false
	for !window.ShouldClose() {
		width, height := window.GetSize()
		fbWidth, fbHeight := window.GetFramebufferSize()
		if width > 0 && height > 0 && fbWidth > 0 && fbHeight > 0 && window.GetAttrib(glfw.Iconified) == glfw.False {
			input.update(draw.ctx)
			ui.frame(float32(width), float32(height), time.Now())
			if err := draw.render(width, height, fbWidth, fbHeight); err != nil {
				return err
			}
			window.SwapBuffers()
			animating = ui.animating || len(input.mouseEvents) > 0
		} else {
			ui.stopMotion()
			animating = false
			input.keyDown = false
		}
		if animating {
			glfw.PollEvents()
		} else if input.keyDown {
			// A sticky press can outlive its native release event by one frame.
			glfw.WaitEventsTimeout(0.03)
		} else if now := time.Now(); ui.page == contactPage && ui.copiedUntil.After(now) {
			glfw.WaitEventsTimeout(ui.copiedUntil.Sub(now).Seconds())
		} else {
			glfw.WaitEvents()
		}
	}
	return nil
}

type inputState struct {
	window      *glfw.Window
	text        []rune
	scroll      nk.Vec2
	prev        map[nk.Keys]bool
	repeat      map[glfw.Key]bool
	mouseEvents []mouseEvent
	keyDown     bool
}

type mouseEvent struct {
	button nk.Buttons
	x, y   int32
	down   bool
}

func newInput(window *glfw.Window) *inputState {
	input := &inputState{window: window, prev: make(map[nk.Keys]bool), repeat: make(map[glfw.Key]bool)}
	window.SetInputMode(glfw.StickyKeysMode, glfw.True)
	window.SetKeyCallback(func(_ *glfw.Window, key glfw.Key, _ int, action glfw.Action, _ glfw.ModifierKey) {
		if action == glfw.Repeat {
			input.repeat[key] = true
		}
	})
	window.SetMouseButtonCallback(func(window *glfw.Window, button glfw.MouseButton, action glfw.Action, _ glfw.ModifierKey) {
		var mapped nk.Buttons
		switch button {
		case glfw.MouseButtonLeft:
			mapped = nk.ButtonLeft
		case glfw.MouseButtonRight:
			mapped = nk.ButtonRight
		default:
			return
		}
		x, y := window.GetCursorPos()
		if len(input.mouseEvents) < 64 {
			input.mouseEvents = append(input.mouseEvents, mouseEvent{mapped, int32(x), int32(y), action == glfw.Press})
		}
	})
	window.SetCharCallback(func(_ *glfw.Window, char rune) {
		if len(input.text) < 64 {
			input.text = append(input.text, char)
		}
	})
	window.SetScrollCallback(func(_ *glfw.Window, x, y float64) {
		input.scroll.SetX(input.scroll.X() + float32(x))
		input.scroll.SetY(input.scroll.Y() + float32(y))
	})
	return input
}

func (i *inputState) update(ctx *nk.Context) {
	win := i.window
	pressed := func(key glfw.Key) bool { return win.GetKey(key) == glfw.Press }
	nk.NkInputBegin(ctx)
	for _, char := range i.text {
		nk.NkInputUnicode(ctx, nk.Rune(char))
	}
	i.text = i.text[:0]
	ctrl := pressed(glfw.KeyLeftControl) || pressed(glfw.KeyRightControl) ||
		pressed(glfw.KeyLeftSuper) || pressed(glfw.KeyRightSuper)
	key := func(key nk.Keys, down bool, repeat bool) {
		i.keyDown = i.keyDown || down
		if i.prev[key] != down || repeat && down {
			nk.NkInputKey(ctx, key, flag(down))
			i.prev[key] = down
		}
	}
	i.keyDown = false
	key(nk.KeyEnter, pressed(glfw.KeyEnter) || pressed(glfw.KeyKPEnter), false)
	key(nk.KeyTab, pressed(glfw.KeyTab), false)
	key(nk.KeyShift, pressed(glfw.KeyLeftShift) || pressed(glfw.KeyRightShift), false)
	key(nk.KeyDel, pressed(glfw.KeyDelete), i.repeat[glfw.KeyDelete])
	key(nk.KeyBackspace, pressed(glfw.KeyBackspace), i.repeat[glfw.KeyBackspace])
	key(nk.KeyTextStart, pressed(glfw.KeyHome), false)
	key(nk.KeyTextEnd, pressed(glfw.KeyEnd), false)
	key(nk.KeyUp, pressed(glfw.KeyUp), i.repeat[glfw.KeyUp])
	key(nk.KeyDown, pressed(glfw.KeyDown), i.repeat[glfw.KeyDown])
	key(nk.KeyScrollUp, pressed(glfw.KeyPageUp), i.repeat[glfw.KeyPageUp])
	key(nk.KeyScrollDown, pressed(glfw.KeyPageDown), i.repeat[glfw.KeyPageDown])
	left, right := pressed(glfw.KeyLeft), pressed(glfw.KeyRight)
	key(nk.KeyLeft, left && !ctrl, i.repeat[glfw.KeyLeft])
	key(nk.KeyRight, right && !ctrl, i.repeat[glfw.KeyRight])
	key(nk.KeyTextWordLeft, left && ctrl, i.repeat[glfw.KeyLeft])
	key(nk.KeyTextWordRight, right && ctrl, i.repeat[glfw.KeyRight])
	key(nk.KeyCopy, ctrl && pressed(glfw.KeyC), false)
	key(nk.KeyPaste, ctrl && pressed(glfw.KeyV), false)
	key(nk.KeyCut, ctrl && pressed(glfw.KeyX), false)
	key(nk.KeyTextUndo, ctrl && pressed(glfw.KeyZ), false)
	key(nk.KeyTextRedo, ctrl && pressed(glfw.KeyY), false)
	key(nk.KeyTextSelectAll, ctrl && pressed(glfw.KeyA), false)
	clear(i.repeat)
	x, y := win.GetCursorPos()
	nk.NkInputMotion(ctx, int32(x), int32(y))
	if len(i.mouseEvents) > 0 {
		event := i.mouseEvents[0]
		nk.NkInputButton(ctx, event.button, event.x, event.y, flag(event.down))
		copy(i.mouseEvents, i.mouseEvents[1:])
		i.mouseEvents = i.mouseEvents[:len(i.mouseEvents)-1]
	}
	nk.NkInputScroll(ctx, i.scroll)
	i.scroll = nk.NkVec2(0, 0)
	nk.NkInputEnd(ctx)
}

func flag(value bool) int32 {
	if value {
		return 1
	}
	return 0
}
