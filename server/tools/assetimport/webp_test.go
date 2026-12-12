package main

import (
	"bytes"
	"image"
	"math/rand"
	"slices"
	"testing"

	"golang.org/x/image/webp"
)

func decodeARGB(t *testing.T, b []byte) (int, int, []uint32) {
	t.Helper()
	img, err := webp.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	r := img.Bounds()
	out := make([]uint32, 0, r.Dx()*r.Dy())
	n := img.(*image.NRGBA)
	for y := range r.Dy() {
		for x := range r.Dx() {
			p := n.Pix[y*n.Stride+4*x:]
			out = append(out, uint32(p[3])<<24|uint32(p[0])<<16|uint32(p[1])<<8|uint32(p[2]))
		}
	}
	return r.Dx(), r.Dy(), out
}

func TestWebPRoundTrip(t *testing.T) {
	rng := rand.New(rand.NewSource(668))
	cases := map[string]func(i, w int) uint32{
		"one color":   func(i, w int) uint32 { return 0 },
		"two colors":  func(i, w int) uint32 { return pagePixel(byte(i / 7 % 2 * 9)) },
		"few colors":  func(i, w int) uint32 { return pagePixel(byte(i % 5)) },
		"palette":     func(i, w int) uint32 { return pagePixel(byte(rng.Intn(256))) },
		"sprite-like": func(i, w int) uint32 { x, y := i%w, i/w; return pagePixel(byte((x/3 + y/5) % 40 * (x / 13 % 2))) },
		"truecolor":   func(i, w int) uint32 { return rng.Uint32() | 0xff000000 },
		"alpha":       func(i, w int) uint32 { return rng.Uint32() },
	}
	for name, f := range cases {
		for _, wh := range [][2]int{{1, 1}, {7, 3}, {64, 64}, {300, 41}} {
			w, h := wh[0], wh[1]
			px := make([]uint32, w*h)
			for i := range px {
				px[i] = f(i, w)
			}
			b, err := encodeWebP(w, h, px)
			if err != nil {
				t.Fatal(name, err)
			}
			gw, gh, got := decodeARGB(t, b)
			if gw != w || gh != h || !slices.Equal(got, px) {
				t.Fatalf("%s %d×%d：解回来不一致", name, w, h)
			}
		}
	}
}

func TestEncodePageRoundTrip(t *testing.T) {
	// 一整页：大片透明、重复的小图、长行。
	idx := make([]byte, pageSize*pageSize)
	rng := rand.New(rand.NewSource(1))
	sprite := make([]byte, 40*60)
	for i := range sprite {
		if rng.Intn(4) > 0 {
			sprite[i] = byte(1 + rng.Intn(200))
		}
	}
	for k := range 50 {
		x0, y0 := 1+(k%20)*50, 1+(k/20)*70
		for y := range 60 {
			copy(idx[(y0+y)*pageSize+x0:], sprite[y*40:(y+1)*40])
		}
	}
	b, err := encodePage(idx)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > 40000 {
		t.Errorf("重复的图应当压得很小，实际 %d 字节", len(b))
	}
}

func TestPrefixCode(t *testing.T) {
	for _, c := range []struct {
		v, sym int
		nb     uint
		extra  uint32
	}{{1, 0, 0, 0}, {4, 3, 0, 0}, {5, 4, 1, 0}, {6, 4, 1, 1}, {7, 5, 1, 0}, {9, 6, 2, 0}, {4096, 23, 10, 1023}, {1<<20 - 1, 39, 18, 1<<18 - 2}} {
		sym, nb, extra := prefixCode(c.v)
		if sym != c.sym || nb != c.nb || extra != c.extra {
			t.Errorf("prefixCode(%d) = %d,%d,%d want %d,%d,%d", c.v, sym, nb, extra, c.sym, c.nb, c.extra)
		}
		// 按规范的解码方式还原
		got := sym + 1
		if sym >= 4 {
			eb := (sym - 2) >> 1
			got = (2+sym&1)<<eb + int(extra) + 1
		}
		if got != c.v {
			t.Errorf("prefixCode(%d) 还原成 %d", c.v, got)
		}
	}
}
