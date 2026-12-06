//go:build cgo && opengl2

package native

import (
	"math"
	"time"

	"github.com/golang-ui/nuklear/nk"
)

func (u *UI) stopMotion() {
	u.contactX, u.contactY = 0, 0
	u.lastMotion = time.Time{}
}

func (u *UI) contact(now time.Time) {
	ctx := u.draw.ctx
	bounds := nk.NkWindowGetContentRegion(ctx)
	canvas := nk.NkWindowGetCanvas(ctx)
	u.moveBackground(bounds, now)
	if bg := u.images.bundled["bg.jpg"]; bg.id != 0 {
		scale := 1.10 * max(bounds.W()/bg.w, bounds.H()/bg.h)
		w, h := bg.w*scale, bg.h*scale
		bg.draw(canvas, nk.NkRect(bounds.X()+(bounds.W()-w)/2+float32(u.contactX),
			bounds.Y()+(bounds.H()-h)/2+float32(u.contactY), w, h))
		nk.NkFillRect(canvas, bounds, 0, nk.NkRgba(10, 12, 21, 115))
	}
	cardW := min(float32(440), bounds.W()-36)
	cardH := float32(312)
	cardX := bounds.X() + (bounds.W()-cardW)/2 + float32(u.contactX)*0.5
	cardY := bounds.Y() + max(8, (bounds.H()-cardH)/2) + float32(u.contactY)*0.5
	card := nk.NkRect(cardX, cardY, cardW, cardH)
	nk.NkFillRect(canvas, card, 12, panelColor)
	if avatar := u.images.bundled["ac_pfp.png"]; avatar.id != 0 {
		avatar.draw(canvas, nk.NkRect(cardX+18, cardY+20, 72, 72))
	}
	u.drawText(canvas, nk.NkRect(cardX+108, cardY+25, cardW-122, 28), "Andrew Crawford", textColor)
	u.drawText(canvas, nk.NkRect(cardX+108, cardY+57, cardW-122, 24), "@ACrawford", accent)
	u.drawText(canvas, nk.NkRect(cardX+18, cardY+103, cardW-36, 24), "Built for the love of osu!", mutedColor)
	nk.NkLayoutSpaceBegin(ctx, nk.Static, bounds.H(), 5)
	push := func(x, y, w, h float32) {
		nk.NkLayoutSpacePush(ctx, nk.NkLayoutSpaceRectToLocal(ctx, nk.NkRect(x, y, w, h)))
	}
	half := (cardW - 44) / 2
	push(cardX+18, cardY+140, half, 34)
	u.link("YouTube", "https://www.youtube.com/@ACrawford00")
	push(cardX+26+half, cardY+140, half, 34)
	u.link("GitHub", "https://github.com/acrawford0000")
	push(cardX+18, cardY+185, cardW-36, 34)
	label := "Copy Discord username (acrawford69)"
	if now.Before(u.copiedUntil) {
		label = "Discord username copied"
	}
	if nk.NkButtonLabel(ctx, label) != 0 && u.board != nil {
		u.board.SetText("acrawford69")
		if value, err := u.board.GetText(); err == nil && value == "acrawford69" {
			u.copiedUntil = now.Add(2200 * time.Millisecond)
			u.state.Notice = ""
		} else {
			u.state.Notice = "Could not copy. Discord username: acrawford69."
		}
	}
	push(cardX+18, cardY+231, cardW-36, 31)
	name := "Reduce motion"
	u.reducedMotion = nk.NkCheckText(ctx, name, int32(len(name)), flag(u.reducedMotion)) != 0
	if u.reducedMotion {
		u.stopMotion()
	}
	if u.state.Notice == "Could not open the browser." || u.state.Notice == "Could not copy. Discord username: acrawford69." {
		push(cardX+18, cardY+270, cardW-36, 26)
		u.label(u.state.Notice, red)
	}
	nk.NkLayoutSpaceEnd(ctx)
}

func (u *UI) moveBackground(bounds nk.Rect, now time.Time) {
	if u.reducedMotion {
		u.stopMotion()
		return
	}
	var targetX, targetY float64
	input := u.draw.ctx.Input()
	if nk.NkInputIsMouseHoveringRect(input, bounds) != 0 {
		x, y := input.Mouse().Pos()
		targetX = -0.045 * float64(float32(x)-bounds.X()-bounds.W()/2)
		targetY = -0.045 * float64(float32(y)-bounds.Y()-bounds.H()/2)
	}
	elapsed := now.Sub(u.lastMotion).Seconds()
	if u.lastMotion.IsZero() || elapsed > 0.064 {
		elapsed = 0.016
	}
	u.lastMotion = now
	mix := 1 - math.Exp(-elapsed/0.10)
	u.contactX += (targetX - u.contactX) * mix
	u.contactY += (targetY - u.contactY) * mix
	u.animating = math.Abs(targetX-u.contactX) > 0.1 || math.Abs(targetY-u.contactY) > 0.1
	if !u.animating {
		u.contactX, u.contactY = targetX, targetY
	}
}
