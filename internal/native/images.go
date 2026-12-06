//go:build cgo && opengl2

package native

import (
	"bytes"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"time"
	"unsafe"

	"project/frontend"

	"github.com/go-gl/gl/v2.1/gl"
	"github.com/golang-ui/nuklear/nk"
)

type picture struct {
	id   uint32
	w, h float32
}

func makePicture(src image.Image) picture {
	bounds := src.Bounds()
	rgba := image.NewNRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(rgba, rgba.Bounds(), src, bounds.Min, draw.Src)
	id := texture(unsafe.Pointer(&rgba.Pix[0]), int32(bounds.Dx()), int32(bounds.Dy()))
	return picture{id, float32(bounds.Dx()), float32(bounds.Dy())}
}

func (p picture) draw(canvas *nk.CommandBuffer, bounds nk.Rect) {
	img := nk.NkImageId(int32(p.id))
	nk.NkDrawImage(canvas, bounds, &img, nk.NkRgb(255, 255, 255))
}

type pictures struct {
	bundled map[string]picture
	remote  map[string]picture
	pending map[string]bool
	wanted  map[string]bool
	state   *State
}

func newPictures(state *State) pictures {
	return pictures{make(map[string]picture), make(map[string]picture), make(map[string]bool), make(map[string]bool), state}
}

func (p *pictures) loadBundled() {
	for _, name := range []string{"bg.jpg", "ac_pfp.png", "mode-osu.png", "mode-taiko.png", "mode-mania.png", "mode-fruits.png"} {
		raw, err := frontend.Images.ReadFile("src/assets/images/" + name)
		if err == nil {
			if img, _, err := image.Decode(bytes.NewReader(raw)); err == nil {
				p.bundled[name] = makePicture(img)
			}
		}
	}
}

var imageClient = &http.Client{
	Timeout: 10 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if !imageURL(req.URL) || len(via) >= 4 {
			return http.ErrUseLastResponse
		}
		return nil
	},
}

func imageURL(u *url.URL) bool {
	if u.Scheme != "https" || u.User != nil {
		return false
	}
	switch u.Host {
	case "a.ppy.sh", "assets.ppy.sh", "osu.ppy.sh", "cdn.ppy.sh":
		return true
	default:
		return false
	}
}

func (p *pictures) sync(players []Player) {
	clear(p.wanted)
	for _, player := range players {
		if player.Profile != nil {
			for _, address := range []string{player.Profile.AvatarURL, player.Profile.CoverURL} {
				if address != "" {
					p.wanted[address] = true
				}
			}
		}
	}
	for address, img := range p.remote {
		if !p.wanted[address] {
			if img.id != 0 {
				gl.DeleteTextures(1, &img.id)
			}
			delete(p.remote, address)
		}
	}
}

func (p *pictures) get(address string) picture {
	if img, ok := p.remote[address]; ok {
		return img
	}
	if !p.wanted[address] || p.pending[address] {
		return picture{}
	}
	request, err := http.NewRequestWithContext(p.state.ctx, http.MethodGet, address, nil)
	if err != nil || !imageURL(request.URL) {
		return picture{}
	}
	p.pending[address] = p.state.enqueue(func() {
		img := fetchPicture(request)
		p.state.publish(func() {
			delete(p.pending, address)
			if p.wanted[address] {
				p.remote[address] = picture{}
				if img != nil {
					p.remote[address] = makePicture(img)
				}
			}
		})
	})
	return picture{}
}

func fetchPicture(request *http.Request) image.Image {
	resp, err := imageClient.Do(request)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	const maxImageBytes = 4 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil || len(data) > maxImageBytes {
		return nil
	}
	size, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || size.Width <= 0 || size.Height <= 0 || size.Width > 4096 || size.Height > 2048 {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return img
}

func (p *pictures) close() {
	for _, textures := range []map[string]picture{p.bundled, p.remote} {
		for _, img := range textures {
			if img.id != 0 {
				gl.DeleteTextures(1, &img.id)
			}
		}
	}
}
