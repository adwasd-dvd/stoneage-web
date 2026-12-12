package main

// 无损 WebP（VP8L）编码，只做图集页需要的部分：
//   - 颜色不超过 256 种时用"颜色索引"变换（图集页正是这样：红色通道放调色板序号）；
//   - LZ77 向后引用（哈希链）+ 一组前缀码；不用颜色缓存，不分块。
// 格式见 WebP 无损位流规范（RFC 9649）。写出的每一页都会用 golang.org/x/image/webp 解回来核对。

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math/bits"
	"slices"
	"sort"
)

type bitWriter struct {
	buf   []byte
	acc   uint64
	nbits uint
}

func (w *bitWriter) write(v uint32, n uint) {
	w.acc |= uint64(v) << w.nbits
	w.nbits += n
	for w.nbits >= 8 {
		w.buf = append(w.buf, byte(w.acc))
		w.acc >>= 8
		w.nbits -= 8
	}
}

func (w *bitWriter) bytes() []byte {
	if w.nbits > 0 {
		w.buf = append(w.buf, byte(w.acc))
		w.acc, w.nbits = 0, 0
	}
	return w.buf
}

// encodeWebP 把 ARGB 像素（0xAARRGGBB）编码成无损 WebP 文件。
func encodeWebP(width, height int, argb []uint32) ([]byte, error) {
	if width < 1 || height < 1 || width > 1<<14 || height > 1<<14 || len(argb) != width*height {
		return nil, errors.New("webp：宽高不对")
	}
	bw := &bitWriter{}
	bw.write(0x2f, 8)
	bw.write(uint32(width-1), 14)
	bw.write(uint32(height-1), 14)
	alpha := uint32(0)
	for _, p := range argb {
		if p>>24 != 0xff {
			alpha = 1
			break
		}
	}
	bw.write(alpha, 1)
	bw.write(0, 3) // 版本 0

	pix := argb
	colors := map[uint32]bool{}
	for _, p := range argb {
		colors[p] = true
		if len(colors) > 256 {
			break
		}
	}
	if len(colors) <= 256 {
		// 颜色索引变换。颜色不足 17 种时补到 17 种，免得触发"多像素打包"。
		pal := make([]uint32, 0, 17)
		for c := range colors {
			pal = append(pal, c)
		}
		slices.Sort(pal)
		for v := uint32(0); len(pal) < 17; v++ {
			if !colors[v] {
				pal = append(pal, v)
				colors[v] = true
			}
		}
		slices.Sort(pal)
		index := make(map[uint32]uint32, len(pal))
		for i, c := range pal {
			index[c] = uint32(i)
		}
		bw.write(1, 1) // 有变换
		bw.write(3, 2) // 颜色索引
		bw.write(uint32(len(pal)-1), 8)
		delta := make([]uint32, len(pal))
		for i, c := range pal {
			if i == 0 {
				delta[i] = c
				continue
			}
			delta[i] = subPixels(c, pal[i-1])
		}
		writeImageData(bw, delta, len(pal), false)
		pix = make([]uint32, len(argb))
		for i, p := range argb {
			pix[i] = index[p] << 8 // 序号放在绿色通道
		}
	}
	bw.write(0, 1) // 没有更多变换
	writeImageData(bw, pix, width, true)
	data := bw.bytes()

	var out bytes.Buffer
	pad := len(data) & 1
	out.WriteString("RIFF")
	binary.Write(&out, binary.LittleEndian, uint32(4+8+len(data)+pad))
	out.WriteString("WEBPVP8L")
	binary.Write(&out, binary.LittleEndian, uint32(len(data)))
	out.Write(data)
	if pad == 1 {
		out.WriteByte(0)
	}
	return out.Bytes(), nil
}

// subPixels 按通道相减（mod 256）。
func subPixels(a, b uint32) uint32 {
	var r uint32
	for s := uint(0); s < 32; s += 8 {
		r |= ((a>>s - b>>s) & 0xff) << s
	}
	return r
}

// 符号：0..255 字面值（绿色），256..279 长度前缀；另有红、蓝、透明、距离四组。
type token struct {
	argb   uint32 // 字面值
	length int    // >0 表示向后引用
	dist   int    // 距离码（已经过二维短距离映射）
}

const (
	minMatch   = 3
	maxMatch   = 4096
	hashBits   = 16
	maxChain   = 48
	maxDistant = 1<<20 - 120 // 距离码要放进 40 个前缀里
)

// shortDistanceTable 给出二维短距离码（1..120）对应的像素距离；与解码器的 distanceMapTable 同一张表。
var shortDistanceTable = [120]uint8{
	0x18, 0x07, 0x17, 0x19, 0x28, 0x06, 0x27, 0x29, 0x16, 0x1a,
	0x26, 0x2a, 0x38, 0x05, 0x37, 0x39, 0x15, 0x1b, 0x36, 0x3a,
	0x25, 0x2b, 0x48, 0x04, 0x47, 0x49, 0x14, 0x1c, 0x35, 0x3b,
	0x46, 0x4a, 0x24, 0x2c, 0x58, 0x45, 0x4b, 0x34, 0x3c, 0x03,
	0x57, 0x59, 0x13, 0x1d, 0x56, 0x5a, 0x23, 0x2d, 0x44, 0x4c,
	0x55, 0x5b, 0x33, 0x3d, 0x68, 0x02, 0x67, 0x69, 0x12, 0x1e,
	0x66, 0x6a, 0x22, 0x2e, 0x54, 0x5c, 0x43, 0x4d, 0x65, 0x6b,
	0x32, 0x3e, 0x78, 0x01, 0x77, 0x79, 0x53, 0x5d, 0x11, 0x1f,
	0x64, 0x6c, 0x42, 0x4e, 0x76, 0x7a, 0x21, 0x2f, 0x75, 0x7b,
	0x31, 0x3f, 0x63, 0x6d, 0x52, 0x5e, 0x00, 0x74, 0x7c, 0x41,
	0x4f, 0x10, 0x20, 0x62, 0x6e, 0x30, 0x73, 0x7d, 0x51, 0x5f,
	0x40, 0x72, 0x7e, 0x61, 0x6f, 0x50, 0x71, 0x7f, 0x60, 0x70,
}

func distanceCodes(width int) map[int]int {
	m := map[int]int{}
	for i, c := range shortDistanceTable {
		d := int(c>>4)*width + 8 - int(c&0xf)
		if d < 1 {
			d = 1
		}
		if _, ok := m[d]; !ok {
			m[d] = i + 1
		}
	}
	return m
}

// lz77 把像素切成字面值和向后引用（贪心 + 一步惰性）。
func lz77(pix []uint32, width int) []token {
	n := len(pix)
	short := distanceCodes(width)
	code := func(d int) int {
		if c, ok := short[d]; ok {
			return c
		}
		return d + 120
	}
	head := make([]int32, 1<<hashBits)
	for i := range head {
		head[i] = -1
	}
	prev := make([]int32, n)
	hash := func(i int) uint32 {
		h := pix[i]*0x9e3779b1 ^ pix[i+1]*0x85ebca6b ^ pix[i+2]*0xc2b2ae35
		return h >> (32 - hashBits)
	}
	insert := func(i int) {
		if i+minMatch <= n {
			h := hash(i)
			prev[i] = head[h]
			head[h] = int32(i)
		}
	}
	matchLen := func(i, j, limit int) int {
		l := 0
		for l < limit && pix[i+l] == pix[j+l] {
			l++
		}
		return l
	}
	best := func(i int) (int, int) {
		limit := min(maxMatch, n-i)
		if limit < minMatch {
			return 0, 0
		}
		bl, bd := 0, 0
		// 先试左边一个和上一行同一位置，这两种在图集页里最常见、距离码也最短。
		for _, d := range [2]int{1, width} {
			if d <= i {
				if l := matchLen(i, i-d, limit); l > bl {
					bl, bd = l, d
				}
			}
		}
		j := head[hash(i)]
		for c := 0; j >= 0 && c < maxChain && bl < limit; c++ {
			d := i - int(j)
			if d > maxDistant {
				break
			}
			if pix[int(j)+bl] == pix[i+bl] {
				if l := matchLen(i, int(j), limit); l > bl || (l == bl && code(d) < code(bd)) {
					bl, bd = l, d
				}
			}
			j = prev[j]
		}
		if bl < minMatch {
			return 0, 0
		}
		return bl, bd
	}
	var toks []token
	for i := 0; i < n; {
		l, d := best(i)
		if l > 0 && l < 32 && i+1 < n {
			// 惰性匹配：下一个位置能匹配得明显更长，就先出一个字面值。
			if l2, _ := best(i + 1); l2 > l+1 {
				l = 0
			}
		}
		if l == 0 {
			toks = append(toks, token{argb: pix[i]})
			insert(i)
			i++
			continue
		}
		toks = append(toks, token{length: l, dist: code(d)})
		for k := range l {
			insert(i + k)
		}
		i += l
	}
	return toks
}

// prefixCode 把长度或距离码（≥1）拆成前缀符号与附加位。
func prefixCode(v int) (sym int, extraBits uint, extra uint32) {
	v--
	if v < 4 {
		return v, 0, 0
	}
	hb := bits.Len32(uint32(v)) - 1
	second := (v >> (hb - 1)) & 1
	extraBits = uint(hb - 1)
	return 2*hb + second, extraBits, uint32(v) & (1<<extraBits - 1)
}

// writeImageData 写一段"熵编码图像"：主图（topLevel）多一个"不用元前缀码"的位。
func writeImageData(bw *bitWriter, pix []uint32, width int, topLevel bool) {
	bw.write(0, 1) // 不用颜色缓存
	if topLevel {
		bw.write(0, 1) // 不用元前缀码
	}
	toks := lz77(pix, width)
	var hist [5][]int
	sizes := [5]int{256 + 24, 256, 256, 256, 40}
	for i := range hist {
		hist[i] = make([]int, sizes[i])
	}
	for _, t := range toks {
		if t.length > 0 {
			s, _, _ := prefixCode(t.length)
			hist[0][256+s]++
			s, _, _ = prefixCode(t.dist)
			hist[4][s]++
			continue
		}
		hist[0][t.argb>>8&0xff]++
		hist[1][t.argb>>16&0xff]++
		hist[2][t.argb&0xff]++
		hist[3][t.argb>>24]++
	}
	var codes [5][]huffCode
	for i := range hist {
		codes[i] = writeHuffman(bw, hist[i])
	}
	put := func(c []huffCode, s int) { bw.write(c[s].bits, c[s].len) }
	for _, t := range toks {
		if t.length > 0 {
			s, nb, ex := prefixCode(t.length)
			put(codes[0], 256+s)
			bw.write(ex, nb)
			s, nb, ex = prefixCode(t.dist)
			put(codes[4], s)
			bw.write(ex, nb)
			continue
		}
		put(codes[0], int(t.argb>>8&0xff))
		put(codes[1], int(t.argb>>16&0xff))
		put(codes[2], int(t.argb&0xff))
		put(codes[3], int(t.argb>>24))
	}
}

// huffCode 是一个符号的码：bits 已按写出顺序（低位先出）反转好。
type huffCode struct {
	bits uint32
	len  uint
}

// writeHuffman 为直方图建前缀码并写出它的描述，返回各符号的码。
func writeHuffman(bw *bitWriter, hist []int) []huffCode {
	var used []int
	for s, c := range hist {
		if c > 0 {
			used = append(used, s)
		}
	}
	codes := make([]huffCode, len(hist))
	// 0 或 1 个符号且能用简单码表示：0 位。
	if len(used) <= 1 {
		s := 0
		if len(used) == 1 {
			s = used[0]
		}
		if s < 256 {
			bw.write(1, 1) // 简单码
			bw.write(0, 1) // 1 个符号
			if s < 2 {
				bw.write(0, 1)
				bw.write(uint32(s), 1)
			} else {
				bw.write(1, 1)
				bw.write(uint32(s), 8)
			}
			return codes
		}
	}
	lengths := huffmanLengths(hist, 15)
	assignCodes(lengths, codes)
	writeCodeLengths(bw, lengths)
	return codes
}

// huffmanLengths 求限长前缀码的码长；只有一个符号时补一个，保证是满二叉树。
func huffmanLengths(hist []int, limit int) []int {
	freq := slices.Clone(hist)
	used := 0
	for _, c := range freq {
		if c > 0 {
			used++
		}
	}
	if used < 2 {
		for s := range freq {
			if freq[s] == 0 {
				freq[s] = 1
				used++
				if used == 2 {
					break
				}
			}
		}
	}
	for floor := 0; ; floor = max(1, floor*2) {
		f := slices.Clone(freq)
		for s := range f {
			if f[s] > 0 && f[s] < floor {
				f[s] = floor
			}
		}
		l := plainHuffman(f)
		if slices.Max(l) <= limit {
			return l
		}
	}
}

func plainHuffman(freq []int) []int {
	type node struct {
		w           int
		left, right int // 子节点；叶子为 -1，sym 有效
		sym         int
	}
	var nodes []node
	var q []int
	for s, c := range freq {
		if c > 0 {
			nodes = append(nodes, node{w: c, left: -1, right: -1, sym: s})
			q = append(q, len(nodes)-1)
		}
	}
	less := func(a, b int) bool {
		if nodes[a].w != nodes[b].w {
			return nodes[a].w < nodes[b].w
		}
		return a < b
	}
	for len(q) > 1 {
		sort.Slice(q, func(i, j int) bool { return less(q[i], q[j]) })
		a, b := q[0], q[1]
		nodes = append(nodes, node{w: nodes[a].w + nodes[b].w, left: a, right: b, sym: -1})
		q = append(q[2:], len(nodes)-1)
	}
	lengths := make([]int, len(freq))
	var walk func(i, d int)
	walk = func(i, d int) {
		if nodes[i].left < 0 {
			lengths[nodes[i].sym] = max(d, 1)
			return
		}
		walk(nodes[i].left, d+1)
		walk(nodes[i].right, d+1)
	}
	if len(q) == 1 {
		walk(q[0], 0)
	}
	return lengths
}

// assignCodes 按规范顺序（码长、符号号）分配码，再反转成低位先出。
func assignCodes(lengths []int, codes []huffCode) {
	var count [16]int // count[0] 保持 0
	for _, l := range lengths {
		if l > 0 {
			count[l]++
		}
	}
	var next [16]uint32
	code := uint32(0)
	for l := 1; l < 16; l++ {
		code = (code + uint32(count[l-1])) << 1
		next[l] = code
	}
	for s, l := range lengths {
		if l == 0 {
			continue
		}
		c := next[l]
		next[l]++
		var r uint32
		for k := 0; k < l; k++ {
			r = r<<1 | (c>>k)&1
		}
		codes[s] = huffCode{bits: r, len: uint(l)}
	}
}

var codeLengthOrder = [19]int{17, 18, 0, 1, 2, 3, 4, 5, 16, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}

// writeCodeLengths 写"普通码"的码长：先用 16/17/18 做游程，再用码长码编码。
func writeCodeLengths(bw *bitWriter, lengths []int) {
	type rl struct{ sym, extra int }
	var seq []rl
	prev := 8
	for i := 0; i < len(lengths); {
		l := lengths[i]
		run := 1
		for i+run < len(lengths) && lengths[i+run] == l {
			run++
		}
		i += run
		if l == 0 {
			for run > 0 {
				switch {
				case run >= 11:
					k := min(run, 138)
					seq = append(seq, rl{18, k - 11})
					run -= k
				case run >= 3:
					seq = append(seq, rl{17, run - 3})
					run = 0
				default:
					seq = append(seq, rl{0, 0})
					run--
				}
			}
			continue
		}
		if l != prev {
			seq = append(seq, rl{l, 0})
			prev = l
			run--
		}
		for run > 0 {
			if run >= 3 {
				k := min(run, 6)
				seq = append(seq, rl{16, k - 3})
				run -= k
			} else {
				seq = append(seq, rl{l, 0})
				run--
			}
		}
	}
	hist := make([]int, 19)
	for _, r := range seq {
		hist[r.sym]++
	}
	cl := huffmanLengths(hist, 7)
	codes := make([]huffCode, 19)
	assignCodes(cl, codes)
	n := 19
	for n > 4 && cl[codeLengthOrder[n-1]] == 0 {
		n--
	}
	bw.write(0, 1) // 普通码
	bw.write(uint32(n-4), 4)
	for i := range n {
		bw.write(uint32(cl[codeLengthOrder[i]]), 3)
	}
	bw.write(0, 1) // 码长一直写到字母表末尾
	extraBits := map[int]uint{16: 2, 17: 3, 18: 7}
	for _, r := range seq {
		bw.write(codes[r.sym].bits, codes[r.sym].len)
		if nb, ok := extraBits[r.sym]; ok {
			bw.write(uint32(r.extra), nb)
		}
	}
}
