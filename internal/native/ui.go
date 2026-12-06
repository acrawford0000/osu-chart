//go:build cgo && opengl2

package native

import (
	"cmp"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/golang-ui/nuklear/nk"
	"github.com/pkg/browser"
)

const (
	playersPage = iota
	chartPage
	settingsPage
	contactPage
)

var (
	textColor  = nk.NkRgb(238, 235, 248)
	panelColor = nk.NkRgb(28, 30, 44)
	baseColor  = nk.NkRgb(18, 19, 27)
	mutedColor = nk.NkRgb(168, 172, 193)
	accent     = nk.NkRgb(173, 155, 255)
	green      = nk.NkRgb(113, 222, 180)
	red        = nk.NkRgb(255, 154, 178)
)

type field struct {
	bytes [4096]byte
	size  int32
}

func (f *field) set(value string) {
	value = strings.ToValidUTF8(value, "")
	for len(value) >= len(f.bytes) {
		_, size := utf8.DecodeLastRuneInString(value)
		value = value[:len(value)-size]
	}
	clear(f.bytes[:])
	f.size = int32(copy(f.bytes[:], value))
}

func (f *field) value() string { return string(f.bytes[:f.size]) }

type clipboard interface {
	SetText(string)
	GetText() (string, error)
}

type UI struct {
	draw                             *drawBuffers
	state                            *State
	board                            clipboard
	images                           pictures
	page, metric                     int
	username, clientID, clientSecret field
	showSecret                       bool
	focusField                       int
	resetScroll                      bool
	chart                            chart
	dragging                         bool
	dragX                            float32
	tooltipPage                      int
	reducedMotion, animating         bool
	contactX, contactY               float64
	lastMotion                       time.Time
	copiedUntil                      time.Time
}

func newUI(d *drawBuffers, state *State, board clipboard) *UI {
	palette := make([]nk.Color, nk.ColorCount)
	for i := range palette {
		palette[i] = nk.NkRgb(43, 44, 61)
	}
	palette[nk.ColorText] = textColor
	palette[nk.ColorWindow] = baseColor
	palette[nk.ColorHeader] = panelColor
	palette[nk.ColorBorder] = nk.NkRgb(57, 60, 79)
	palette[nk.ColorButtonHover] = nk.NkRgb(76, 65, 130)
	palette[nk.ColorButtonActive] = nk.NkRgb(102, 81, 184)
	palette[nk.ColorSelectActive] = nk.NkRgb(89, 69, 159)
	palette[nk.ColorEdit] = nk.NkRgb(23, 25, 36)
	palette[nk.ColorEditCursor] = textColor
	palette[nk.ColorToggleCursor] = accent
	nk.NkStyleFromTable(d.ctx, palette)
	nk.SetPadding(d.ctx, nk.NkVec2(14, 12))
	nk.SetSpacing(d.ctx, nk.NkVec2(8, 6))
	return &UI{
		draw: d, state: state, board: board, images: newPictures(state),
		metric: 7, focusField: -1, chart: chart{metric: -1, hidden: make(map[string]bool)},
	}
}

func (u *UI) label(value string, color nk.Color) {
	nk.NkTextColored(u.draw.ctx, value, int32(len(value)), nk.TextLeft, color)
}

func (u *UI) heading(value string) {
	ctx := u.draw.ctx
	nk.NkLayoutRowDynamic(ctx, 34, 1)
	nk.NkStylePushFont(ctx, u.draw.heading)
	u.label(value, textColor)
	nk.NkStylePopFont(ctx)
}

func (u *UI) line(value string, color nk.Color) {
	nk.NkLayoutRowDynamic(u.draw.ctx, 23, 1)
	u.label(value, color)
}

func (u *UI) wrapped(value string, color nk.Color) {
	nk.NkLayoutRowDynamic(u.draw.ctx, 46, 1)
	nk.NkTextWrapColored(u.draw.ctx, value, int32(len(value)), color)
}

func (u *UI) frame(width, height float32, now time.Time) {
	u.state.Drain()
	u.images.sync(u.state.Players)
	u.animating = false
	ctx := u.draw.ctx
	nk.NkWindowSetBounds(ctx, "Navigation", nk.NkRect(0, 0, width, 104))
	if nk.NkBegin(ctx, "Navigation", nk.NkRect(0, 0, width, 104), nk.WindowNoScrollbar) != 0 {
		nk.NkLayoutRowDynamic(ctx, 30, 2)
		nk.NkStylePushFont(ctx, u.draw.heading)
		u.label("osu!Chart", accent)
		nk.NkStylePopFont(ctx)
		switch {
		case u.state.AuthBusy:
			u.label("Verifying credentials...", mutedColor)
		case u.state.Ready:
			u.label("Connected to osu!", green)
		default:
			u.label("API setup needed", mutedColor)
		}
		nk.NkLayoutRowDynamic(ctx, 34, 4)
		for page, name := range []string{"Players", "Chart", "Settings", "Contact"} {
			active := flag(page == u.page)
			if nk.NkCheckText(ctx, name, int32(len(name)), active) != active {
				u.navigate(page)
			}
		}
	}
	nk.NkEnd(ctx)
	bounds := nk.NkRect(0, 104, width, height-104)
	flags := nk.Flags(0)
	if u.page == chartPage || u.page == contactPage {
		flags = nk.WindowNoScrollbar
	}
	nk.NkWindowSetBounds(ctx, "Workspace", bounds)
	if nk.NkBegin(ctx, "Workspace", bounds, flags) != 0 {
		if u.resetScroll {
			nk.NkWindowSetScroll(ctx, 0, 0)
			u.resetScroll = false
		}
		switch u.page {
		case playersPage:
			u.players()
		case chartPage:
			u.drawChart(height - 104)
		case settingsPage:
			u.settings()
		case contactPage:
			u.contact(now)
		}
	}
	nk.NkEnd(ctx)
}

func (u *UI) navigate(page int) {
	if u.page == page {
		return
	}
	u.page, u.focusField = page, -1
	u.showSecret, u.dragging = false, false
	u.tooltipPage = 0
	if page != chartPage {
		u.chart.series = nil
		u.chart.metric = -1
	}
	u.stopMotion()
	u.resetScroll = true
}

func (u *UI) edit(f *field, index int, filter nk.PluginFilter) nk.Flags {
	ctx := u.draw.ctx
	if u.focusField == index {
		nk.NkEditFocus(ctx, nk.EditField)
		u.focusField = -1
	}
	return nk.NkEditString(ctx, nk.EditField|nk.EditSigEnter, f.bytes[:], &f.size, int32(len(f.bytes)), filter)
}

func (u *UI) chooseMode(current int) int {
	ctx := u.draw.ctx
	if nk.NkComboBeginLabel(ctx, modes[current].label, nk.NkVec2(nk.NkWidgetWidth(ctx), 140)) != 0 {
		nk.NkLayoutRowDynamic(ctx, 26, 1)
		for index, mode := range modes {
			if u.modeItem(index, mode.label) {
				current = index
			}
		}
		nk.NkComboEnd(ctx)
	}
	return current
}

func (u *UI) modeItem(index int, label string) bool {
	names := [...]string{"mode-osu.png", "mode-taiko.png", "mode-mania.png", "mode-fruits.png"}
	ctx := u.draw.ctx
	if icon := u.images.bundled[names[index]]; icon.id != 0 {
		return nk.NkComboItemImageText(ctx, nk.NkImageId(int32(icon.id)), label, int32(len(label)), nk.TextLeft) != 0
	}
	return nk.NkComboItemText(ctx, label, int32(len(label)), nk.TextLeft) != 0
}

func (u *UI) players() {
	ctx := u.draw.ctx
	u.heading("Compare players")
	nk.NkLayoutRowDynamic(ctx, 23, 2)
	u.label("osu! username", mutedColor)
	u.label("Default game mode", mutedColor)
	nk.NkLayoutRowDynamic(ctx, 34, 2)
	submit := u.edit(&u.username, 0, nil)&nk.EditCommited != 0
	u.state.DefaultMode = u.chooseMode(u.state.DefaultMode)
	nk.NkLayoutRowDynamic(ctx, 32, 2)
	add := nk.NkButtonLabel(ctx, "Add player") != 0
	if (submit || add) && u.state.Add(u.username.value()) {
		u.username.set("")
	}
	if len(u.state.Players) > 0 && nk.NkButtonLabel(ctx, "Clear all") != 0 {
		u.state.Clear()
	}
	if u.state.Notice != "" {
		u.wrapped(u.state.Notice, accent)
	}
	u.line(fmt.Sprintf("Your players (%d)", len(u.state.Players)), textColor)
	if len(u.state.Players) == 0 {
		u.wrapped("Add yourself or a friend, then open Chart to compare saved stats.", mutedColor)
	}
	for _, player := range u.state.Players {
		if u.playerCard(player) {
			break
		}
	}
}

func (u *UI) playerCard(player Player) bool {
	ctx := u.draw.ctx
	height := float32(144)
	if player.Profile != nil {
		height = 165
	}
	nk.NkLayoutRowDynamic(ctx, height, 1)
	if nk.NkGroupBegin(ctx, "player-"+player.Key, nk.WindowBorder|nk.WindowNoScrollbar) == 0 {
		return false
	}
	defer nk.NkGroupEnd(ctx)
	if profile := player.Profile; profile != nil {
		nk.NkLayoutRowDynamic(ctx, 42, 1)
		var imageBounds nk.Rect
		if nk.NkWidget(&imageBounds, ctx) != nk.WidgetInvalid {
			canvas := nk.NkWindowGetCanvas(ctx)
			if cover := u.images.get(profile.CoverURL); cover.id != 0 {
				cover.draw(canvas, imageBounds)
			}
			nk.NkFillRect(canvas, imageBounds, 4, nk.NkRgba(25, 24, 46, 180))
			if avatar := u.images.get(profile.AvatarURL); avatar.id != 0 {
				avatar.draw(canvas, nk.NkRect(imageBounds.X()+2, imageBounds.Y()+2, 38, 38))
			}
			u.drawText(canvas, nk.NkRect(imageBounds.X()+50, imageBounds.Y()+9, imageBounds.W()-54, 25),
				player.Name+"  |  "+cmp.Or(profile.Country.Name, profile.CountryCode, "osu! player"), textColor)
		}
	} else {
		u.line(player.Name, textColor)
	}
	status := fmt.Sprintf("%d saved snapshots", len(player.History))
	color := green
	switch {
	case player.Loading:
		status, color = "Loading saved history...", mutedColor
	case player.Err != nil:
		status, color = message(player.Err), red
	case len(player.History) == 0:
		status, color = "No saved history for this mode.", mutedColor
	}
	u.wrapped(status, color)
	cols := int32(2)
	if player.Err != nil {
		cols++
	}
	nk.NkLayoutRowDynamic(ctx, 30, cols)
	mode := u.chooseMode(player.Mode)
	if mode != player.Mode {
		u.state.Load(player.Key, mode, false)
	}
	if player.Err != nil && nk.NkButtonLabel(ctx, "Retry") != 0 {
		u.state.Load(player.Key, player.Mode, true)
	}
	if nk.NkButtonLabel(ctx, "Remove") != 0 {
		u.state.Remove(player.Key)
		return true
	}
	return false
}

func (u *UI) settings() {
	ctx := u.draw.ctx
	u.heading("Settings")
	u.line("Client ID", mutedColor)
	nk.NkLayoutRowDynamic(ctx, 34, 1)
	submit := false
	if u.state.AuthBusy {
		u.label(u.clientID.value(), mutedColor)
	} else {
		flags := u.edit(&u.clientID, 0, nil)
		submit = flags&nk.EditCommited != 0
		if flags&nk.EditActive != 0 && nk.NkInputIsKeyPressed(ctx.Input(), nk.KeyTab) != 0 {
			if u.showSecret {
				u.focusField = 1
			}
		}
	}
	u.line("Client Secret", mutedColor)
	nk.NkLayoutRowDynamic(ctx, 34, 3)
	if u.showSecret && !u.state.AuthBusy {
		submit = u.edit(&u.clientSecret, 1, nil)&nk.EditCommited != 0 || submit
	} else {
		mask := "No secret set"
		if u.clientSecret.size > 0 {
			mask = "****************"
		}
		u.label(mask, mutedColor)
	}
	button := "Show / edit secret"
	if u.showSecret {
		button = "Hide secret"
	}
	if nk.NkButtonLabel(ctx, button) != 0 {
		u.showSecret = !u.showSecret
		if u.showSecret {
			u.focusField = 1
		} else {
			nk.NkEditUnfocus(ctx)
		}
	}
	if nk.NkButtonLabel(ctx, "Paste secret") != 0 && !u.state.AuthBusy && u.board != nil {
		if value, err := u.board.GetText(); err == nil {
			u.clientSecret.set(value)
		} else {
			u.state.Notice = "Could not read the clipboard."
		}
	}
	nk.NkLayoutRowDynamic(ctx, 34, 2)
	if u.state.AuthBusy {
		u.label("Verifying...", mutedColor)
	} else if nk.NkButtonLabel(ctx, "Save credentials") != 0 || submit {
		u.state.Save(u.clientID.value(), u.clientSecret.value(), func() { u.showSecret = false })
	}
	u.link("Open osu! account settings", "https://osu.ppy.sh/home/account/edit#new-oauth-application")
	if u.state.Notice != "" {
		u.wrapped(u.state.Notice, accent)
	}
	u.wrapped("Register an OAuth application in your osu! account settings. Leave the callback URL empty, then paste its Client ID and Client Secret here.", mutedColor)
}

func (u *UI) link(label, address string) {
	if nk.NkButtonLabel(u.draw.ctx, label) != 0 {
		go func() {
			if err := browser.OpenURL(address); err != nil {
				u.state.publish(func() { u.state.Notice = "Could not open the browser." })
			}
		}()
	}
}

func (u *UI) drawText(canvas *nk.CommandBuffer, bounds nk.Rect, text string, color nk.Color) {
	nk.NkDrawText(canvas, bounds, text, int32(len(text)), u.draw.font, nk.NkRgba(0, 0, 0, 0), color)
}
