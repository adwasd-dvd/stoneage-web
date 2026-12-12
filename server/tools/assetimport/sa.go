package main

// 原版客户端素材文件的读取。格式参照原版客户端源码（只读参考，没有照抄）：
//   - systeminc/loadrealbin.h 的 ADRNBIN：图像地址表，每条 80 字节；
//   - systeminc/unpack.h 的 RD_HEADER 与 system/unpack.cpp 的 decoder()：real 里的 "RD" 游程编码 8 位图；
//   - systeminc/loadsprbin.h 的 SPRADRN、ANIM_HEADER、FRAMELIST 与 system/loadsprbin.cpp：动画。

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
)

// emptyFrame 是 spr 帧里"这一帧没有图"的图号。
const emptyFrame = 0xFFFFFFFF

// adrnRecord 是 adrn 里的一条记录（ADRNBIN 前 7 个字段；后面的 MAP_ATTR 这里用不到）。
type adrnRecord struct {
	No     uint32 // 图号
	Offset uint32 // 在 real 里的位置
	Size   uint32 // RD 块的字节数
	X, Y   int32  // 绘制偏移
	W, H   uint32 // 宽高；部分补丁包里的宽是乱值，以 RD 头为准
}

const adrnRecordSize = 80

func parseAdrn(b []byte) ([]adrnRecord, error) {
	if len(b)%adrnRecordSize != 0 {
		return nil, fmt.Errorf("adrn 长度 %d 不是 %d 的整数倍", len(b), adrnRecordSize)
	}
	out := make([]adrnRecord, len(b)/adrnRecordSize)
	le := binary.LittleEndian
	for i := range out {
		r := b[i*adrnRecordSize:]
		out[i] = adrnRecord{
			No: le.Uint32(r), Offset: le.Uint32(r[4:]), Size: le.Uint32(r[8:]),
			X: int32(le.Uint32(r[12:])), Y: int32(le.Uint32(r[16:])),
			W: le.Uint32(r[20:]), H: le.Uint32(r[24:]),
		}
	}
	return out, nil
}

// sprFrame 是一帧：图号、帧偏移、事件（音效号或命中标记）。
type sprFrame struct {
	Bmp   uint32
	X, Y  int16
	Event uint16
}

// sprAction 是一个"方向 × 动作"。Dt 是整个动作一轮的毫秒数。
type sprAction struct {
	Dir, Type uint16
	Dt        uint32
	Frames    []sprFrame
}

const (
	spradrnRecordSize = 12 // u32 编号、u32 在 spr 里的位置、u16 动作数、2 字节对齐
	sprActionHeader   = 12 // u16 方向、u16 动作、u32 一轮毫秒数、u32 帧数
	sprFrameSize      = 10 // u32 图号、i16 x、i16 y、u16 事件
)

// parseSpr 读 spradrn + spr，返回 编号 → 动作列表（保持文件里的顺序）。
func parseSpr(spr, spradrn []byte) (map[uint32][]sprAction, []uint32, error) {
	if len(spradrn)%spradrnRecordSize != 0 {
		return nil, nil, fmt.Errorf("spradrn 长度 %d 不是 %d 的整数倍", len(spradrn), spradrnRecordSize)
	}
	le := binary.LittleEndian
	out := map[uint32][]sprAction{}
	var order []uint32
	for i := 0; i < len(spradrn); i += spradrnRecordSize {
		no, off, cnt := le.Uint32(spradrn[i:]), int(le.Uint32(spradrn[i+4:])), int(le.Uint16(spradrn[i+8:]))
		acts := make([]sprAction, 0, cnt)
		p := off
		for range cnt {
			if p < 0 || p+sprActionHeader > len(spr) {
				return nil, nil, fmt.Errorf("动画 %d：动作头越过 spr 末尾", no)
			}
			a := sprAction{Dir: le.Uint16(spr[p:]), Type: le.Uint16(spr[p+2:]), Dt: le.Uint32(spr[p+4:])}
			n := int(le.Uint32(spr[p+8:]))
			p += sprActionHeader
			if n > 10000 || p+n*sprFrameSize > len(spr) {
				return nil, nil, fmt.Errorf("动画 %d：帧数 %d 不对", no, n)
			}
			a.Frames = make([]sprFrame, n)
			for k := range a.Frames {
				f := spr[p+k*sprFrameSize:]
				a.Frames[k] = sprFrame{Bmp: le.Uint32(f), X: int16(le.Uint16(f[4:])), Y: int16(le.Uint16(f[6:])), Event: le.Uint16(f[8:])}
			}
			p += n * sprFrameSize
			acts = append(acts, a)
		}
		if _, dup := out[no]; !dup {
			order = append(order, no)
		}
		out[no] = acts
	}
	return out, order, nil
}

// ticks 把一轮毫秒数换成网页客户端的每帧刻数（1 刻 = 1/60 秒）。
// 原版 loadsprbin.cpp 读入时就把 dtAnim 换成 dtAnim / frameCnt / 16（整数除法），网页客户端沿用这个数。
// 换算结果为 0 的动作（不动的图）记作 ticks 1、freeze 1。
func ticks(dt uint32, frames int) (t, freeze int) {
	if frames == 0 {
		return 1, 1
	}
	t = int(dt / uint32(frames) / 16)
	if t == 0 {
		return 1, 1
	}
	return t, 0
}

// rdHeaderSize 是 RD 头的字节数："RD"、压缩标记、1 字节对齐、u32 宽、u32 高、u32 整块字节数。
const rdHeaderSize = 16

// RD 游程编码的控制位（unpack.cpp）。
const (
	rdRun     = 0x80 // 重复一个值；否则是原样拷贝
	rdZero    = 0x40 // 重复的值是 0（不另带字节）
	rdLong2   = 0x20 // 长度另带 2 字节（只用于重复）
	rdLong    = 0x10 // 长度另带 1 字节
	rdLenMask = 0x0f
)

// overrun 记录最后一段比宽×高多出、被截掉的像素数（导入时汇报）。
var overrun int

// decodeRD 解出一张 8 位调色板图。返回的像素按 RD 里的存放顺序（自下而上，见 flipRows）。
func decodeRD(b []byte) (w, h int, pix []byte, err error) {
	if len(b) < rdHeaderSize || b[0] != 'R' || b[1] != 'D' {
		return 0, 0, nil, errors.New("不是 RD 块")
	}
	le := binary.LittleEndian
	flag := b[2]
	w, h = int(le.Uint32(b[4:])), int(le.Uint32(b[8:]))
	size := int(le.Uint32(b[12:]))
	if w <= 0 || h <= 0 || w > 4096 || h > 4096 {
		return 0, 0, nil, fmt.Errorf("RD 宽高 %d×%d 不对", w, h)
	}
	if size < rdHeaderSize || size > len(b) {
		return 0, 0, nil, fmt.Errorf("RD 长度 %d 不对（可用 %d）", size, len(b))
	}
	n := w * h
	src := b[rdHeaderSize:size]
	switch {
	case flag == 0:
		if len(src) < n {
			return 0, 0, nil, fmt.Errorf("未压缩 RD 数据不够：%d < %d", len(src), n)
		}
		return w, h, append([]byte(nil), src[:n]...), nil
	case flag >= 16:
		return 0, 0, nil, fmt.Errorf("RD 压缩标记 %d（真彩）不支持", flag)
	}
	pix = make([]byte, n)
	o, i := 0, 0
	next := func() (byte, bool) {
		if i >= len(src) {
			return 0, false
		}
		i++
		return src[i-1], true
	}
	// 解满宽×高就停：部分补丁图在像素后面还跟着 18 的倍数个字节（不是像素），原版解码器把它们当成游程
	// 写到缓冲区外面去了，显示不出来。
	for i < len(src) && o < n {
		c := src[i]
		i++
		cnt := int(c & rdLenMask)
		var ok = true
		if c&rdRun != 0 {
			var v byte
			if c&rdZero == 0 {
				v, ok = next()
			}
			switch {
			case c&rdLong2 != 0:
				b1, ok1 := next()
				b2, ok2 := next()
				ok = ok && ok1 && ok2
				cnt = cnt<<16 | int(b1)<<8 | int(b2)
			case c&rdLong != 0:
				b1, ok1 := next()
				ok = ok && ok1
				cnt = cnt<<8 | int(b1)
			}
			if !ok {
				return 0, 0, nil, errors.New("RD 数据在重复段中截断")
			}
			if o+cnt > n {
				// 有些原版图最后一段重复会多出几个像素（原版解码器直接写过界），这里截掉。
				overrun += o + cnt - n
				cnt = n - o
			}
			if v != 0 {
				for k := range cnt {
					pix[o+k] = v
				}
			}
			o += cnt
			continue
		}
		if c&rdLong != 0 {
			b1, ok1 := next()
			if !ok1 {
				return 0, 0, nil, errors.New("RD 数据在长度处截断")
			}
			cnt = cnt<<8 | int(b1)
		}
		if i+cnt > len(src) {
			return 0, 0, nil, errors.New("RD 数据在原样段中截断")
		}
		k := cnt
		if o+k > n {
			overrun += o + k - n
			k = n - o
		}
		copy(pix[o:], src[i:i+k])
		i += cnt
		o += k
	}
	if o != n {
		return 0, 0, nil, fmt.Errorf("RD 只解出 %d 个像素，应为 %d", o, n)
	}
	return w, h, pix, nil
}

// pack 是一组原版素材文件（同一个补丁包的 adrn/real/spr/spradrn）。
type pack struct {
	Name   string
	real   *os.File
	images map[uint32]adrnRecord
	anims  map[uint32][]sprAction
	order  []uint32
}

func openPack(name, adrn, real, spr, spradrn string) (*pack, error) {
	ab, err := os.ReadFile(adrn)
	if err != nil {
		return nil, err
	}
	recs, err := parseAdrn(ab)
	if err != nil {
		return nil, fmt.Errorf("%s：%w", adrn, err)
	}
	sb, err := os.ReadFile(spr)
	if err != nil {
		return nil, err
	}
	sab, err := os.ReadFile(spradrn)
	if err != nil {
		return nil, err
	}
	anims, order, err := parseSpr(sb, sab)
	if err != nil {
		return nil, fmt.Errorf("%s：%w", spr, err)
	}
	rf, err := os.Open(real)
	if err != nil {
		return nil, err
	}
	p := &pack{Name: name, real: rf, images: make(map[uint32]adrnRecord, len(recs)), anims: anims, order: order}
	for _, r := range recs {
		p.images[r.No] = r // 同号以后出现的为准（原版也是后读的覆盖先读的）
	}
	return p, nil
}

// rawImage 是解出来的一张图：像素自上而下、调色板序号，0 透明。
type rawImage struct {
	W, H int
	X, Y int // 绘制偏移（adrn）
	Pix  []byte
}

// flipRows：RD 里的行是自下而上存的（Windows DIB 的习惯），换成自上而下。
var flipRows = true

func (p *pack) image(no uint32) (*rawImage, error) {
	r, ok := p.images[no]
	if !ok {
		return nil, fmt.Errorf("%s 里没有图 %d", p.Name, no)
	}
	if r.Size < rdHeaderSize || r.Size > 64<<20 {
		return nil, fmt.Errorf("图 %d：RD 长度 %d 不对", no, r.Size)
	}
	b := make([]byte, r.Size)
	if _, err := p.real.ReadAt(b, int64(r.Offset)); err != nil {
		return nil, fmt.Errorf("图 %d：%w", no, err)
	}
	w, h, pix, err := decodeRD(b)
	if err != nil {
		return nil, fmt.Errorf("图 %d：%w", no, err)
	}
	if flipRows {
		row := make([]byte, w)
		for y := 0; y < h/2; y++ {
			a, z := pix[y*w:(y+1)*w], pix[(h-1-y)*w:(h-y)*w]
			copy(row, a)
			copy(a, z)
			copy(z, row)
		}
	}
	return &rawImage{W: w, H: h, X: int(r.X), Y: int(r.Y), Pix: pix}, nil
}
