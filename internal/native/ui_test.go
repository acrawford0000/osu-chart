//go:build cgo && opengl2

package native

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
	"unsafe"

	"project/backend/api/model"

	"github.com/golang-ui/nuklear/nk"
)

func TestNuklearNavigationAndDrawBuffers(t *testing.T) {
	d, err := makeDrawBuffers(func(_ unsafe.Pointer, _, _ int32) uint32 { return 1 })
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	s := NewState(nil, nil)
	defer s.Close()
	s.Ready = true
	for i := range 24 {
		player := Player{Key: fmt.Sprint(i), Name: fmt.Sprintf("Player %d", i)}
		for j := range 2000 {
			player.History = append(player.History, &model.UserStats{
				Timestamp:   time.Unix(int64(100000+j*1000+i*13), 0),
				CountRankSS: int(200 + 150*math.Sin(float64(j)/19)),
			})
		}
		s.Players = append(s.Players, player)
	}
	s.Revision++
	u := newUI(d, s, nil)
	now := time.Now()
	frame := func(w, h float32) nk.Size {
		t.Helper()
		u.frame(w, h, now)
		if result := d.convert(); result != nk.ConvertSuccess {
			t.Fatalf("page %d conversion status %d", u.page, result)
		}
		commands, elements := 0, 0
		nk.NkDrawForeach(d.ctx, d.commands, func(command *nk.DrawCommand) {
			commands++
			elements += command.ElemCount()
		})
		if commands == 0 || elements == 0 {
			t.Fatalf("page %d emitted no triangles", u.page)
		}
		// A wrapped index would render the wrong geometry or read unrelated vertices.
		var memory nk.MemoryStatus
		nk.NkBufferInfo(&memory, d.vertices)
		vertexBytes := *memory.GetAllocated()
		if vertexBytes > 65535*nk.Size(unsafe.Sizeof(vertex{})) {
			t.Fatalf("page %d exceeded 16-bit vertex budget: %d bytes", u.page, vertexBytes)
		}
		nk.NkClear(d.ctx)
		return nk.NkBufferTotal(d.vertices)
	}
	frame(1080, 780)
	// Navigate through the same input and widgets used by the desktop entry point.
	nk.NkInputBegin(d.ctx)
	nk.NkInputMotion(d.ctx, 400, 65)
	nk.NkInputButton(d.ctx, nk.ButtonLeft, 400, 65, 1)
	nk.NkInputEnd(d.ctx)
	frame(1080, 780)
	nk.NkInputBegin(d.ctx)
	nk.NkInputButton(d.ctx, nk.ButtonLeft, 400, 65, 0)
	nk.NkInputEnd(d.ctx)
	frame(1080, 780)
	if u.page != chartPage {
		t.Fatalf("navigation click did not open chart: %d", u.page)
	}
	full := u.chart.view
	nk.NkInputBegin(d.ctx)
	nk.NkInputMotion(d.ctx, 480, 310)
	nk.NkInputScroll(d.ctx, nk.NkVec2(0, 2))
	nk.NkInputEnd(d.ctx)
	frame(1080, 780)
	if u.chart.view.size() >= full.size() {
		t.Fatalf("scroll inside plot did not zoom: before %v, after %v; %d series",
			full, u.chart.view, len(u.chart.series))
	}
	nk.NkInputBegin(d.ctx)
	nk.NkInputEnd(d.ctx)
	var capacity nk.Size
	for cycle := range 100 {
		u.navigate(playersPage)
		frame(500, 500)
		if u.chart.series != nil {
			t.Fatal("leaving chart retained point arrays")
		}
		u.navigate(chartPage)
		current := frame(500, 500)
		if cycle == 9 {
			capacity = current
		}
		if cycle > 9 && current != capacity {
			t.Fatal("chart vertex buffer grew after warmup")
		}
	}
	u.navigate(settingsPage)
	u.clientSecret.set("test-only-secret")
	u.frame(500, 500, now)
	for command := nk.Nk_Begin(d.ctx); command != nil; command = nk.Nk_Next(d.ctx, command) {
		if *command.GetType() != nk.CommandTypeText {
			continue
		}
		text := nk.NewCommandTextRef(unsafe.Pointer(command))
		// The binding exposes the first byte and length of Nuklear's inline text array.
		if *text.GetLength() == int32(len("test-only-secret")) && text.GetString()[0] == 't' {
			t.Fatal("masked secret appeared in a draw command")
		}
	}
	nk.NkClear(d.ctx)
	frame(500, 500)
	u.navigate(contactPage)
	frame(500, 500)
	u.reducedMotion = true
	frame(500, 500)
	if u.animating || u.contactX != 0 || u.contactY != 0 {
		t.Fatal("reduced motion did not stop parallax")
	}
}

func TestInputBufferRemainsValidUTF8(t *testing.T) {
	var f field
	f.set(strings.Repeat("応援", 700))
	if !utf8.ValidString(f.value()) || len(f.value()) >= len(f.bytes) {
		t.Fatal("invalid field boundary")
	}
	f.set("spaced 日本語 username")
	if f.value() != "spaced 日本語 username" {
		t.Fatal("username changed")
	}
}
