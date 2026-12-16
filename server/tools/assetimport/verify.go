package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"

	"golang.org/x/image/webp"
)

// decodePage 解一张图集页，取出每个像素的调色板序号（红色通道），连同页宽。
func decodePage(b []byte) ([]byte, int, error) {
	img, err := webp.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, 0, err
	}
	r := img.Bounds()
	out := make([]byte, r.Dx()*r.Dy())
	if n, ok := img.(*image.NRGBA); ok {
		for y := range r.Dy() {
			for x := range r.Dx() {
				out[y*r.Dx()+x] = n.Pix[y*n.Stride+4*x]
			}
		}
		return out, r.Dx(), nil
	}
	for y := range r.Dy() {
		for x := range r.Dx() {
			cr, _, _, _ := img.At(r.Min.X+x, r.Min.Y+y).RGBA()
			out[y*r.Dx()+x] = byte(cr >> 8)
		}
	}
	return out, r.Dx(), nil
}

// h5Assets 按需读网页客户端已有的图号清单和图集页。
type h5Assets struct {
	dir    string
	chunks map[int][]json.RawMessage
	pages  map[int][]byte
}

func (h *h5Assets) entry(n int) (imageEntry, bool, error) {
	c := n >> chunkShift
	img, ok := h.chunks[c]
	if !ok {
		b, err := os.ReadFile(filepath.Join(h.dir, "images", fmt.Sprintf("%04d.json", c)))
		if err != nil {
			return imageEntry{}, false, err
		}
		var j imageChunk
		if err := json.Unmarshal(b, &j); err != nil {
			return imageEntry{}, false, err
		}
		img = append(make([]json.RawMessage, j.Base-c<<chunkShift), j.Img...)
		h.chunks[c] = img
	}
	i := n - c<<chunkShift
	if i >= len(img) || img[i] == nil || string(img[i]) == "0" {
		return imageEntry{}, false, nil
	}
	var e []int
	if err := json.Unmarshal(img[i], &e); err != nil || len(e) != 10 {
		return imageEntry{}, false, fmt.Errorf("图 %d 的清单项不对", n)
	}
	return imageEntry(e), true, nil
}

func (h *h5Assets) page(n int) ([]byte, error) {
	if p, ok := h.pages[n]; ok {
		return p, nil
	}
	b, err := os.ReadFile(filepath.Join(h.dir, "pages", "i8", fmt.Sprintf("%05d.webp", n)))
	if err != nil {
		return nil, err
	}
	p, w, err := decodePage(b)
	if err != nil {
		return nil, fmt.Errorf("第 %d 页：%w", n, err)
	}
	if w != pageSize {
		return nil, fmt.Errorf("第 %d 页宽 %d，不是 %d", n, w, pageSize)
	}
	h.pages[n] = p
	return p, nil
}

// verifyAnim 把原版的动画 src 按本工具的换算方式解出来，与网页客户端已有的动画 dst 逐帧比较。
// 返回不一致的处数；每类只打印前几处。
func verifyAnim(assets string, ps []*pack, src uint32, dst int) (int, error) {
	p, acts := findAnim(ps, src)
	if p == nil {
		return 0, fmt.Errorf("动画 %d 不在任何一个 -pack 里", src)
	}
	b, err := os.ReadFile(filepath.Join(assets, "anim", fmt.Sprintf("%d.json", dst)))
	if err != nil {
		return 0, err
	}
	var af animFile
	if err := json.Unmarshal(b, &af); err != nil {
		return 0, err
	}
	h := &h5Assets{dir: assets, chunks: map[int][]json.RawMessage{}, pages: map[int][]byte{}}
	bad := map[string]int{}
	report := func(kind, format string, args ...any) {
		bad[kind]++
		if bad[kind] <= 3 {
			fmt.Printf("  %d≠%d %s："+format+"\n", append([]any{src, dst, kind}, args...)...)
		}
	}
	if len(af.Actions) != len(acts) {
		return 1, fmt.Errorf("%d 有 %d 个动作，%d 有 %d 个", src, len(acts), dst, len(af.Actions))
	}
	frames, pixels := 0, 0
	mapped := map[uint32]int{}
	for i, a := range acts {
		w := af.Actions[i]
		t, fz := ticks(a.Dt, len(a.Frames))
		if w.Dir != int(a.Dir) || w.Type != int(a.Type) || len(w.Frames) != len(a.Frames) {
			report("动作", "第 %d 个：方向/动作/帧数 %d/%d/%d 对 %d/%d/%d", i, a.Dir, a.Type, len(a.Frames), w.Dir, w.Type, len(w.Frames))
			continue
		}
		if w.Ticks != t || w.Freeze != fz {
			report("节拍", "方向 %d 动作 %d：%d 毫秒 %d 帧 → %d/%d，网页 %d/%d", a.Dir, a.Type, a.Dt, len(a.Frames), t, fz, w.Ticks, w.Freeze)
		}
		for k, f := range a.Frames {
			frames++
			g := w.Frames[k]
			if g[1] != int(f.X) || g[2] != int(f.Y) || g[3] != int(f.Event) {
				report("帧", "方向 %d 动作 %d 第 %d 帧：偏移/事件 %d,%d/%d 对 %d,%d/%d", a.Dir, a.Type, k, f.X, f.Y, f.Event, g[1], g[2], g[3])
			}
			if f.Bmp == emptyFrame || g[0] < 0 {
				if (f.Bmp == emptyFrame) != (g[0] < 0) {
					report("空帧", "方向 %d 动作 %d 第 %d 帧", a.Dir, a.Type, k)
				}
				continue
			}
			if prev, ok := mapped[f.Bmp]; ok && prev != g[0] {
				report("图号对应", "原版图 %d 先对 %d、又对 %d", f.Bmp, prev, g[0])
			}
			mapped[f.Bmp] = g[0]
			raw, err := p.image(f.Bmp)
			if err != nil {
				return 0, err
			}
			c := crop(raw)
			e, ok, err := h.entry(g[0])
			if err != nil {
				return 0, err
			}
			if !ok {
				report("缺图", "网页图 %d 不存在", g[0])
				continue
			}
			want := imageEntry{0, e[1], e[2], e[3], c.W, c.H, c.AX, c.AY, c.OW, c.OH}
			if c.W == 0 {
				want[1], want[2], want[3] = -1, 0, 0
			}
			if want != e {
				report("清单项", "原版图 %d → %v，网页图 %d 是 %v", f.Bmp, want, g[0], e)
				continue
			}
			if c.W == 0 {
				continue
			}
			pg, err := h.page(e[1])
			if err != nil {
				return 0, err
			}
			if (e[3]+c.H)*pageSize > len(pg) {
				report("像素", "网页图 %d 超出第 %d 页", g[0], e[1])
				continue
			}
			diff := 0
			for y := range c.H {
				for x := range c.W {
					if pg[(e[3]+y)*pageSize+e[2]+x] != c.Pix[y*c.W+x] {
						diff++
					}
				}
			}
			pixels += c.W * c.H
			if diff > 0 {
				report("像素", "原版图 %d / 网页图 %d：%d×%d 里 %d 个像素不同", f.Bmp, g[0], c.W, c.H, diff)
			}
		}
	}
	n := 0
	for _, v := range bad {
		n += v
	}
	fmt.Printf("%d（%s）对 %d：%d 个动作、%d 帧、%d 张图、%d 个像素；不一致 %d 处 %v\n",
		src, p.Name, dst, len(acts), frames, len(mapped), pixels, n, bad)
	if len(mapped) == 0 && frames > 0 {
		return n, errors.New("一张图也没比到")
	}
	return n, nil
}
