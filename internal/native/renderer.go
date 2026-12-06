//go:build cgo && opengl2

package native

import (
	"fmt"
	"unsafe"

	"github.com/go-gl/gl/v2.1/gl"
	"github.com/golang-ui/nuklear/nk"
)

type vertex struct {
	pos, uv [2]float32
	color   [4]byte
}

// A context, atlas and conversion buffers live for the entire window lifetime.
type drawBuffers struct {
	ctx                         *nk.Context
	atlas                       *nk.FontAtlas
	font, heading               *nk.UserFont
	commands, vertices, indices *nk.Buffer
	config                      nk.ConvertConfig
	fontTexture                 uint32
}

func makeDrawBuffers(upload func(unsafe.Pointer, int32, int32) uint32) (*drawBuffers, error) {
	d := &drawBuffers{ctx: nk.NewContext(), atlas: nk.NewFontAtlas()}
	if nk.NkInitDefault(d.ctx, nil) == 0 {
		d.ctx.Free()
		d.atlas.Free()
		return nil, fmt.Errorf("initialize Nuklear context")
	}
	nk.NkFontAtlasInitDefault(d.atlas)
	nk.NkFontAtlasBegin(d.atlas)
	normal := nk.NkFontAtlasAddDefault(d.atlas, 16, nil)
	big := nk.NkFontAtlasAddDefault(d.atlas, 24, nil)
	var width, height int32
	pixels := nk.NkFontAtlasBake(d.atlas, &width, &height, nk.FontAtlasRgba32)
	if normal == nil || big == nil || pixels == nil {
		d.close()
		return nil, fmt.Errorf("bake Nuklear fonts")
	}
	var null nk.DrawNullTexture
	d.fontTexture = upload(pixels, width, height)
	nk.NkFontAtlasEnd(d.atlas, nk.NkHandleId(int32(d.fontTexture)), &null)
	nk.NkFontAtlasCleanup(d.atlas)
	d.font, d.heading = normal.GetHandle(), big.GetHandle()
	nk.NkStyleSetFont(d.ctx, d.font)
	d.commands, d.vertices, d.indices = nk.NewBuffer(), nk.NewBuffer(), nk.NewBuffer()
	for _, buffer := range []*nk.Buffer{d.commands, d.vertices, d.indices} {
		nk.NkBufferInitDefault(buffer)
	}
	var v vertex
	d.config = nk.ConvertConfig{
		VertexLayout: []nk.DrawVertexLayoutElement{
			{Attribute: nk.VertexPosition, Format: nk.FormatFloat, Offset: nk.Size(unsafe.Offsetof(v.pos))},
			{Attribute: nk.VertexTexcoord, Format: nk.FormatFloat, Offset: nk.Size(unsafe.Offsetof(v.uv))},
			{Attribute: nk.VertexColor, Format: nk.FormatR8g8b8a8, Offset: nk.Size(unsafe.Offsetof(v.color))},
			nk.VertexLayoutEnd,
		},
		VertexSize: nk.Size(unsafe.Sizeof(v)), VertexAlignment: nk.Size(unsafe.Alignof(v)),
		Null: null, GlobalAlpha: 1, CircleSegmentCount: 12, CurveSegmentCount: 12, ArcSegmentCount: 12,
	}
	return d, nil
}

func (d *drawBuffers) close() {
	d.config.Free()
	for _, buffer := range []*nk.Buffer{d.commands, d.vertices, d.indices} {
		if buffer != nil {
			nk.NkBufferFree(buffer)
			buffer.Free()
		}
	}
	nk.NkFree(d.ctx)
	nk.NkFontAtlasClear(d.atlas)
	d.ctx.Free()
	d.atlas.Free()
}

func (d *drawBuffers) convert() nk.Flags {
	for _, buffer := range []*nk.Buffer{d.commands, d.vertices, d.indices} {
		nk.NkBufferClear(buffer)
	}
	return nk.NkConvert(d.ctx, d.commands, d.vertices, d.indices, &d.config)
}

func texture(pixels unsafe.Pointer, width, height int32) uint32 {
	var id uint32
	gl.GenTextures(1, &id)
	gl.BindTexture(gl.TEXTURE_2D, id)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA, width, height, 0, gl.RGBA, gl.UNSIGNED_BYTE, pixels)
	return id
}

func (d *drawBuffers) render(width, height, fbWidth, fbHeight int) error {
	defer nk.NkClear(d.ctx)
	if result := d.convert(); result != nk.ConvertSuccess {
		return fmt.Errorf("convert Nuklear draw commands: status %d", result)
	}
	gl.Viewport(0, 0, int32(fbWidth), int32(fbHeight))
	gl.Disable(gl.SCISSOR_TEST)
	gl.ClearColor(0.065, 0.07, 0.095, 1)
	gl.Clear(gl.COLOR_BUFFER_BIT)
	gl.Enable(gl.BLEND)
	gl.Enable(gl.TEXTURE_2D)
	gl.Enable(gl.SCISSOR_TEST)
	gl.BlendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA)
	gl.MatrixMode(gl.PROJECTION)
	gl.LoadIdentity()
	gl.Ortho(0, float64(width), float64(height), 0, -1, 1)
	gl.MatrixMode(gl.MODELVIEW)
	gl.LoadIdentity()
	gl.EnableClientState(gl.VERTEX_ARRAY)
	gl.EnableClientState(gl.TEXTURE_COORD_ARRAY)
	gl.EnableClientState(gl.COLOR_ARRAY)
	var v vertex
	vertices := nk.NkBufferMemoryConst(d.vertices)
	stride := int32(unsafe.Sizeof(v))
	gl.VertexPointer(2, gl.FLOAT, stride, unsafe.Add(vertices, unsafe.Offsetof(v.pos)))
	gl.TexCoordPointer(2, gl.FLOAT, stride, unsafe.Add(vertices, unsafe.Offsetof(v.uv)))
	gl.ColorPointer(4, gl.UNSIGNED_BYTE, stride, unsafe.Add(vertices, unsafe.Offsetof(v.color)))
	indices := nk.NkBufferMemoryConst(d.indices)
	var offset uintptr
	scaleX, scaleY := float32(fbWidth)/float32(width), float32(fbHeight)/float32(height)
	nk.NkDrawForeach(d.ctx, d.commands, func(command *nk.DrawCommand) {
		count := command.ElemCount()
		if count == 0 {
			return
		}
		clip := command.ClipRect()
		gl.BindTexture(gl.TEXTURE_2D, uint32(command.Texture().ID()))
		gl.Scissor(int32(clip.X()*scaleX), int32((float32(height)-clip.Y()-clip.H())*scaleY),
			int32(clip.W()*scaleX), int32(clip.H()*scaleY))
		gl.DrawElements(gl.TRIANGLES, int32(count), gl.UNSIGNED_SHORT, unsafe.Add(indices, offset))
		offset += uintptr(count) * unsafe.Sizeof(nk.DrawIndex(0))
	})
	return nil
}
