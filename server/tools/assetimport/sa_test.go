package main

import (
	"bytes"
	"encoding/binary"
	"slices"
	"testing"
)

func rdBlock(flag byte, w, h int, body []byte) []byte {
	var b bytes.Buffer
	b.WriteString("RD")
	b.WriteByte(flag)
	b.WriteByte(0)
	binary.Write(&b, binary.LittleEndian, [3]uint32{uint32(w), uint32(h), uint32(rdHeaderSize + len(body))})
	b.Write(body)
	return b.Bytes()
}

func TestDecodeRDRuns(t *testing.T) {
	// 5×4 = 20 像素：
	//   原样 3 个（1,2,3）；重复 0 共 4 个；重复 7 共 2 个；
	//   长原样（0x10）1 个（9）；长重复（0x10）0 共 5 个；更长重复（0x20）值 5 共 5 个。
	body := []byte{
		0x03, 1, 2, 3,
		0xc4,
		0x82, 7,
		0x10, 0x01, 9,
		0xd0, 0x05,
		0xa0, 5, 0x00, 0x05,
	}
	w, h, pix, err := decodeRD(rdBlock(1, 5, 4, body))
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{1, 2, 3, 0, 0, 0, 0, 7, 7, 9, 0, 0, 0, 0, 0, 5, 5, 5, 5, 5}
	if w != 5 || h != 4 || !slices.Equal(pix, want) {
		t.Fatalf("got %d×%d %v, want 5×4 %v", w, h, pix, want)
	}
}

func TestDecodeRDRaw(t *testing.T) {
	_, _, pix, err := decodeRD(rdBlock(0, 2, 2, []byte{4, 3, 2, 1}))
	if err != nil || !slices.Equal(pix, []byte{4, 3, 2, 1}) {
		t.Fatalf("got %v %v", pix, err)
	}
}

func TestDecodeRDErrors(t *testing.T) {
	cases := map[string][]byte{
		"not RD":     append([]byte("XX"), make([]byte, 20)...),
		"short":      rdBlock(1, 2, 2, []byte{0xc3}),
		"truncated":  rdBlock(1, 2, 2, []byte{0x04, 1, 2}),
		"true color": rdBlock(16, 2, 2, []byte{0, 0, 0, 0}),
	}
	for name, b := range cases {
		if _, _, _, err := decodeRD(b); err == nil {
			t.Errorf("%s：应当出错", name)
		}
	}
}

func TestDecodeRDOverrun(t *testing.T) {
	// 最后一段重复多写 1 个像素：截掉，并记下来。
	overrun = 0
	_, _, pix, err := decodeRD(rdBlock(1, 2, 2, []byte{0x02, 4, 5, 0x83, 6}))
	if err != nil || !slices.Equal(pix, []byte{4, 5, 6, 6}) || overrun != 1 {
		t.Fatalf("got %v %v overrun=%d", pix, err, overrun)
	}
}

func TestDecodeRDTrailer(t *testing.T) {
	// 像素解满以后的尾巴（这里是会越界的"原样 15 个"）不再解。
	_, _, pix, err := decodeRD(rdBlock(1, 2, 1, []byte{0x02, 4, 5, 0x0f, 1, 2}))
	if err != nil || !slices.Equal(pix, []byte{4, 5}) {
		t.Fatalf("got %v %v", pix, err)
	}
}

func TestParseSpr(t *testing.T) {
	le := binary.LittleEndian
	var spr []byte
	spr = le.AppendUint16(spr, 3)    // 方向
	spr = le.AppendUint16(spr, 4)    // 动作
	spr = le.AppendUint32(spr, 1100) // 一轮毫秒数
	spr = le.AppendUint32(spr, 2)    // 帧数
	spr = le.AppendUint32(spr, 397360)
	spr = le.AppendUint16(spr, uint16(0xfffe)) // x = -2
	spr = le.AppendUint16(spr, 5)
	spr = le.AppendUint16(spr, 10100)
	spr = le.AppendUint32(spr, emptyFrame)
	spr = append(spr, make([]byte, 6)...)
	var adrn []byte
	adrn = le.AppendUint32(adrn, 104026)
	adrn = le.AppendUint32(adrn, 0)
	adrn = le.AppendUint16(adrn, 1)
	adrn = append(adrn, 0, 0)
	anims, order, err := parseSpr(spr, adrn)
	if err != nil {
		t.Fatal(err)
	}
	a := anims[104026]
	if !slices.Equal(order, []uint32{104026}) || len(a) != 1 || a[0].Dir != 3 || a[0].Type != 4 || a[0].Dt != 1100 {
		t.Fatalf("got %+v", anims)
	}
	if a[0].Frames[0] != (sprFrame{397360, -2, 5, 10100}) || a[0].Frames[1].Bmp != emptyFrame {
		t.Fatalf("frames %+v", a[0].Frames)
	}
	if _, _, err := parseSpr(spr[:20], adrn); err == nil {
		t.Fatal("截断的 spr 应当出错")
	}
}

func TestTicks(t *testing.T) {
	// 与网页客户端已有动画 106173 的节拍对照得来（dtAnim / frameCnt / 16，整数除法）。
	for _, c := range []struct{ dt, n, t, fz int }{
		{1100, 12, 5, 0}, {1000, 10, 6, 0}, {300, 2, 9, 0}, {1000, 1, 62, 0}, {1500, 11, 8, 0}, {1300, 8, 10, 0},
		{0, 4, 1, 1}, {10, 1, 1, 1}, {100, 0, 1, 1},
	} {
		if tk, fz := ticks(uint32(c.dt), c.n); tk != c.t || fz != c.fz {
			t.Errorf("ticks(%d, %d) = %d,%d, want %d,%d", c.dt, c.n, tk, fz, c.t, c.fz)
		}
	}
}

func TestCrop(t *testing.T) {
	im := &rawImage{W: 4, H: 3, X: -10, Y: -20, Pix: []byte{
		0, 0, 0, 0,
		0, 5, 6, 0,
		0, 0, 7, 0,
	}}
	c := crop(im)
	if c.W != 2 || c.H != 2 || c.AX != -9 || c.AY != -19 || c.OW != 4 || c.OH != 3 || !slices.Equal(c.Pix, []byte{5, 6, 0, 7}) {
		t.Fatalf("got %+v", c)
	}
	empty := crop(&rawImage{W: 2, H: 2, X: 3, Y: 4, Pix: make([]byte, 4)})
	if empty.W != 0 || empty.AX != 3 || empty.AY != 4 || empty.OW != 2 {
		t.Fatalf("empty %+v", empty)
	}
}

func TestShelfPacker(t *testing.T) {
	var s shelfPacker
	type pos struct{ p, x, y int }
	var got []pos
	for _, wh := range [][2]int{{275, 172}, {263, 175}, {500, 100}, {300, 900}} {
		p, x, y, err := s.place(wh[0], wh[1], 7)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, pos{p, x, y})
	}
	want := []pos{{7, 1, 1}, {7, 278, 1}, {7, 1, 178}, {8, 1, 1}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if _, _, _, err := s.place(1023, 10, 7); err == nil {
		t.Fatal("放不下的图应当出错")
	}
}

func TestParseIDs(t *testing.T) {
	got, err := parseIDs("104026-104028, 104100,104027")
	if err != nil || !slices.Equal(got, []uint32{104026, 104027, 104028, 104100}) {
		t.Fatalf("got %v %v", got, err)
	}
	for _, bad := range []string{"", "x", "5-3"} {
		if _, err := parseIDs(bad); err == nil {
			t.Errorf("%q 应当出错", bad)
		}
	}
}
