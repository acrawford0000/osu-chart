//go:build cgo && opengl2

package native

import (
	"fmt"
	"maps"
	"math"
	"strconv"
	"time"

	"github.com/golang-ui/nuklear/nk"
)

var seriesColors = [...]nk.Color{
	nk.NkRgb(168, 155, 255), nk.NkRgb(99, 217, 180), nk.NkRgb(243, 197, 117),
	nk.NkRgb(118, 186, 255), nk.NkRgb(242, 157, 181), nk.NkRgb(169, 213, 118),
}

func (u *UI) drawChart(height float32) {
	ctx := u.draw.ctx
	u.chart.sync(u.state, u.metric)
	u.heading(metrics[u.metric].label + " over time")
	nk.NkLayoutRowDynamic(ctx, 32, 2)
	current := metrics[u.metric].label
	menuOpen := nk.NkComboBeginLabel(ctx, current, nk.NkVec2(nk.NkWidgetWidth(ctx), 290)) != 0
	if menuOpen {
		group := ""
		for i, metric := range metrics {
			if group != metric.group {
				group = metric.group
				u.line(group, accent)
			}
			nk.NkLayoutRowDynamic(ctx, 24, 1)
			if nk.NkComboItemText(ctx, metric.label, int32(len(metric.label)), nk.TextLeft) != 0 {
				u.metric = i
				u.chart.sync(u.state, i)
			}
		}
		nk.NkComboEnd(ctx)
	}
	if nk.NkButtonLabel(ctx, "Reset zoom") != 0 {
		u.chart.view = u.chart.domain
	}
	var snapshots, loading int
	for _, player := range u.state.Players {
		snapshots += len(player.History)
		if player.Loading {
			loading++
		}
	}
	status := fmt.Sprintf("%d players   |   %d saved snapshots", len(u.state.Players), snapshots)
	if loading > 0 {
		status += fmt.Sprintf("   |   Loading %d...", loading)
	}
	u.line(status, mutedColor)
	if len(u.state.Players) == 0 {
		u.line("Add players to start comparing their saved stats.", mutedColor)
		nk.NkLayoutRowDynamic(ctx, 34, 1)
		if nk.NkButtonLabel(ctx, "Choose your players") != 0 {
			u.navigate(playersPage)
		}
		return
	}
	nk.NkLayoutRowDynamic(ctx, max(130, height-241), 1)
	var bounds nk.Rect
	if widget := nk.NkWidget(&bounds, ctx); widget != nk.WidgetInvalid {
		interactive := !menuOpen
		u.plot(bounds, interactive)
	}
	u.line("Hover for saved stats. Scroll to zoom and drag to pan.", mutedColor)
	u.legend()
}

func (u *UI) legend() {
	ctx := u.draw.ctx
	nk.NkLayoutRowDynamic(ctx, 68, 1)
	if nk.NkGroupBegin(ctx, "Player series", nk.WindowBorder) == 0 {
		return
	}
	defer nk.NkGroupEnd(ctx)
	nk.NkLayoutRowDynamic(ctx, 26, 3)
	present := make(map[string]bool, len(u.chart.series))
	for i, series := range u.chart.series {
		present[series.key] = true
		shown := flag(!u.chart.hidden[series.key])
		nk.SetTextColor(ctx, seriesColors[i%len(seriesColors)])
		next := nk.NkCheckText(ctx, series.name, int32(len(series.name)), shown)
		nk.SetTextColor(ctx, textColor)
		if next != shown {
			if next != 0 {
				delete(u.chart.hidden, series.key)
			} else {
				u.chart.hidden[series.key] = true
			}
		}
	}
	maps.DeleteFunc(u.chart.hidden, func(key string, _ bool) bool { return !present[key] })
}

func (u *UI) plot(bounds nk.Rect, interactive bool) {
	ctx := u.draw.ctx
	canvas := nk.NkWindowGetCanvas(ctx)
	nk.NkFillRect(canvas, bounds, 6, panelColor)
	c := &u.chart
	if c.view.size() <= 0 {
		u.drawText(canvas, nk.NkRect(bounds.X()+16, bounds.Y()+16, bounds.W()-32, 24), "No saved values for this metric.", mutedColor)
		return
	}
	plot := nk.NkRect(bounds.X()+74, bounds.Y()+14, bounds.W()-92, bounds.H()-48)
	if plot.W() <= 0 || plot.H() <= 0 {
		return
	}
	inside, cursor := false, 0.0
	if interactive {
		inside, cursor = u.plotInput(plot)
	} else {
		u.dragging = false
	}
	minY, maxY := math.Inf(1), math.Inf(-1)
	count := 0
	for _, series := range c.series {
		if c.hidden[series.key] {
			continue
		}
		visible := c.visible(series)
		if len(visible) == 0 {
			continue
		}
		count++
		for _, point := range visible {
			minY, maxY = min(minY, point.value), max(maxY, point.value)
		}
	}
	if count == 0 {
		u.drawText(canvas, nk.NkRect(bounds.X()+16, bounds.Y()+16, bounds.W()-32, 24), "No visible player series.", mutedColor)
		return
	}
	if minY == maxY {
		pad := max(1, math.Abs(minY)*0.02)
		minY, maxY = minY-pad, maxY+pad
	}
	inverse := metrics[u.metric].inverse
	y := func(value float64) float32 {
		fraction := (value - minY) / (maxY - minY)
		if !inverse {
			fraction = 1 - fraction
		}
		return plot.Y() + float32(fraction)*plot.H()
	}
	grid := nk.NkRgb(65, 67, 87)
	for i := range 5 {
		fraction := float64(i) / 4
		value := minY + fraction*(maxY-minY)
		lineY := y(value)
		nk.NkStrokeLine(canvas, plot.X(), lineY, plot.X()+plot.W(), lineY, 1, grid)
		u.drawText(canvas, nk.NkRect(bounds.X()+7, lineY-9, 66, 22), strconv.FormatFloat(value, 'g', 4, 64), mutedColor)
		x := plot.X() + float32(fraction)*plot.W()
		date := time.UnixMilli(int64(c.view.at(fraction))).Format("Jan 2006")
		u.drawText(canvas, nk.NkRect(min(x-25, bounds.X()+bounds.W()-70), plot.Y()+plot.H()+6, 68, 24), date, mutedColor)
	}
	// Keep the total conversion below the binding's 16-bit vertex index limit.
	budget := max(4, min(int(plot.W()), 1800/count))
	for i, series := range c.series {
		if c.hidden[series.key] {
			continue
		}
		color := seriesColors[i%len(seriesColors)]
		var previous point
		havePrevious := false
		sample(c.visible(series), budget, func(point point) {
			if havePrevious {
				from, to, ok := clipSegment(previous, point, c.view)
				if ok {
					nk.NkStrokeLine(canvas, plotX(plot, c.view, from.at), y(from.value), plotX(plot, c.view, to.at), y(to.value), 2, color)
				}
			}
			if float64(point.at) >= c.view.start && float64(point.at) <= c.view.end {
				x, py := plotX(plot, c.view, point.at), y(point.value)
				nk.NkFillCircle(canvas, nk.NkRect(x-1.5, py-1.5, 3, 3), color)
			}
			previous, havePrevious = point, true
		})
	}
	if inside && !u.dragging {
		x := plot.X() + float32(cursor)*plot.W()
		nk.NkStrokeLine(canvas, x, plot.Y(), x, plot.Y()+plot.H(), 1, mutedColor)
		u.plotTooltip(bounds, x, int64(c.view.at(cursor)))
	}
}

func plotX(plot nk.Rect, view interval, at int64) float32 {
	fraction := (float64(at) - view.start) / view.size()
	return plot.X() + float32(min(max(fraction, 0), 1))*plot.W()
}

func (u *UI) plotInput(plot nk.Rect) (bool, float64) {
	input := u.draw.ctx.Input()
	mouseX, _ := input.Mouse().Pos()
	x := float32(mouseX)
	inside := nk.NkInputIsMouseHoveringRect(input, plot) != 0
	cursor := min(max(float64((x-plot.X())/plot.W()), 0), 1)
	if inside {
		scroll := input.Mouse().ScrollDelta()
		if step := scroll.Y(); step != 0 {
			u.chart.view = u.chart.view.zoom(u.chart.domain, cursor, float64(step))
		}
		if nk.NkInputIsMousePressed(input, nk.ButtonLeft) != 0 {
			u.dragging, u.dragX = true, x
		}
	}
	if nk.NkInputIsMouseDown(input, nk.ButtonLeft) == 0 {
		u.dragging = false
	}
	if u.dragging {
		view := u.chart.view
		delta := float64(u.dragX-x) / float64(plot.W()) * view.size()
		u.chart.view = (interval{view.start + delta, view.end + delta}).clamp(u.chart.domain)
		u.dragX = x
	}
	return inside, cursor
}

func (u *UI) plotTooltip(bounds nk.Rect, cursorX float32, at int64) {
	canvas := nk.NkWindowGetCanvas(u.draw.ctx)
	width := min(float32(350), bounds.W()-16)
	x := min(cursorX+12, bounds.X()+bounds.W()-width-8)
	maxRows := max(1, int((bounds.H()-55)/42))
	rows := 0
	for _, series := range u.chart.series {
		if !u.chart.hidden[series.key] && len(series.points) > 0 {
			rows++
		}
	}
	if rows == 0 {
		return
	}
	input := u.draw.ctx.Input()
	lastPage := (rows - 1) / maxRows
	if nk.NkInputIsKeyPressed(input, nk.KeyScrollDown) != 0 {
		u.tooltipPage++
	}
	if nk.NkInputIsKeyPressed(input, nk.KeyScrollUp) != 0 {
		u.tooltipPage--
	}
	u.tooltipPage = min(max(u.tooltipPage, 0), lastPage)
	skip := u.tooltipPage * maxRows
	y := bounds.Y() + 12
	height := float32(min(rows-skip, maxRows)*42 + 36)
	nk.NkFillRect(canvas, nk.NkRect(x, y, width, height), 6, baseColor)
	title := time.UnixMilli(at).Format("Jan 2, 2006")
	if lastPage > 0 {
		title += fmt.Sprintf("   %d/%d (PgUp/PgDn)", u.tooltipPage+1, lastPage+1)
	}
	u.drawText(canvas, nk.NkRect(x+9, y+5, width-18, 24), title, textColor)
	y += 24
	definition := metrics[u.metric]
	for i, series := range u.chart.series {
		if maxRows == 0 {
			break
		}
		if u.chart.hidden[series.key] || len(series.points) == 0 {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		point := nearest(series.points, at)
		value := strconv.FormatFloat(point.value, 'f', definition.decimals, 64) + definition.suffix
		date := time.UnixMilli(point.at).Format("Jan 2 2006 15:04")
		u.drawText(canvas, nk.NkRect(x+9, y+5, width-18, 22), series.name+"  "+value, seriesColors[i%len(seriesColors)])
		u.drawText(canvas, nk.NkRect(x+9, y+26, width-18, 20), date, mutedColor)
		y += 42
		maxRows--
	}
}
