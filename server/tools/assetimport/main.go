// assetimport 把原版格式客户端（adrn/real/spr/spradrn）里的动画导入网页客户端的资源目录：
// 解出 RD 游程编码的 8 位图，裁掉四周透明边，追加新的图集页（assets/pages/i8/NNNNN.webp），
// 从一个新的图号分块开始分配图号（assets/images/CCCC.json），写入动画（assets/anim/<编号>.json），
// 最后更新 manifest.json。已有的图集页、图号与动画一个都不改；任何目标文件已经存在就停下。
// 同一资源目录一次只允许一个写入导入。中途出错会撤回这次写下的文件，若删除失败会列出待清理的路径。
// 帧引用的图在包里找不到时（原版显式空帧除外）报错，不写任何文件。
//
// 导入以后再运行 go run ./tools/assetindex 重建 index.bin.gz。
//
// 在 server 目录下运行：
//
//	go run ./tools/assetimport -pack ~/ax/sbin:_2 -pack ~/ax/sbin:_3 -ids 104026-104036,104100-104111
//
// -pack 目录:后缀 指 目录/adrn后缀.bin、real后缀.bin、spr后缀.bin、spradrn后缀.bin；
// 同一个动画号出现在多个包里时，用先列出的包。
//
// 回归核对（不写任何文件）：-verify 原版号=网页号，逐帧比较帧偏移、事件、节拍、锚点、尺寸和像素。
//
// 原版素材文件只在本地使用，不进仓库。
package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type packFlag []string

func (p *packFlag) String() string     { return strings.Join(*p, " ") }
func (p *packFlag) Set(v string) error { *p = append(*p, v); return nil }

func main() {
	assets := flag.String("assets", "../assets", "网页客户端资源目录")
	var packs packFlag
	flag.Var(&packs, "pack", "原版素材：目录:后缀（可重复，先列出的优先）")
	ids := flag.String("ids", "", "要导入的动画号，如 104026-104036,104100")
	base := flag.Int("base", 128<<12, "新图号从这里开始（要在一个没用过的分块里）")
	verify := flag.String("verify", "", "回归核对：原版号=网页号[,...]，不写文件")
	dry := flag.Bool("dry", false, "只统计，不写文件")
	flag.BoolVar(&flipRows, "flip", true, "RD 的行自下而上（换算约定，只在核对时调整）")
	flag.BoolVar(&trimLeftTop, "trimlt", true, "也裁掉左边和上边的透明边（换算约定，只在核对时调整）")
	flag.Parse()
	log.SetFlags(0)

	var ps []*pack
	for _, spec := range packs {
		dir, suffix, ok := strings.Cut(spec, ":")
		if !ok {
			log.Fatalf("-pack %q：要写成 目录:后缀", spec)
		}
		f := func(kind string) string { return filepath.Join(dir, kind+suffix+".bin") }
		p, err := openPack(spec, f("adrn"), f("real"), f("spr"), f("spradrn"))
		if err != nil {
			log.Fatal(err)
		}
		ps = append(ps, p)
	}
	if len(ps) == 0 {
		log.Fatal("至少要一个 -pack")
	}
	if *verify != "" {
		bad := 0
		for _, pair := range strings.Split(*verify, ",") {
			a, b, ok := strings.Cut(pair, "=")
			src, err1 := strconv.Atoi(a)
			dst, err2 := strconv.Atoi(b)
			if !ok || err1 != nil || err2 != nil {
				log.Fatalf("-verify %q：要写成 原版号=网页号", pair)
			}
			n, err := verifyAnim(*assets, ps, uint32(src), dst)
			if err != nil {
				log.Fatal(err)
			}
			bad += n
		}
		if bad > 0 {
			log.Fatalf("回归核对：%d 处不一致", bad)
		}
		fmt.Println("回归核对：全部一致")
		return
	}
	want, err := parseIDs(*ids)
	if err != nil {
		log.Fatal(err)
	}
	if err := importAnims(*assets, ps, want, *base, *dry); err != nil {
		log.Fatal(err)
	}
}

func parseIDs(s string) ([]uint32, error) {
	var out []uint32
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		lo, hi, isRange := strings.Cut(part, "-")
		a, err := strconv.Atoi(lo)
		if err != nil {
			return nil, fmt.Errorf("动画号 %q 不对", part)
		}
		b := a
		if isRange {
			if b, err = strconv.Atoi(hi); err != nil || b < a {
				return nil, fmt.Errorf("动画号 %q 不对", part)
			}
		}
		for n := a; n <= b; n++ {
			if !slices.Contains(out, uint32(n)) {
				out = append(out, uint32(n))
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("没有给出要导入的动画号（-ids）")
	}
	return out, nil
}

// ---------------------------------------------------------------- 网页客户端的资源格式

// manifest 与 assets/manifest.json 的字段和顺序一致；读入后先核对原样写回是否不变。
type manifest struct {
	Format      int      `json:"format"`
	PageSize    int      `json:"pageSize"`
	ChunkShift  uint     `json:"chunkShift"`
	HiColorBase int      `json:"hiColorBase"`
	Sets        []string `json:"sets"`
	Pages       struct {
		I8   int `json:"i8"`
		RGBA int `json:"rgba"`
	} `json:"pages"`
	Palettes    int    `json:"palettes"`
	PageFormat  string `json:"pageFormat"`
	ImageChunks []int  `json:"imageChunks"`
}

func readManifest(assets string) (*manifest, error) {
	path := filepath.Join(assets, "manifest.json")
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("%s：%w", path, err)
	}
	again, _ := json.Marshal(&m)
	if string(again) != strings.TrimSpace(string(b)) {
		return nil, fmt.Errorf("%s 里有本工具不认识的字段，先更新工具", path)
	}
	if m.PageSize != pageSize || m.ChunkShift != chunkShift || m.PageFormat != "webp" {
		return nil, fmt.Errorf("%s：页大小 %d、分块 %d、格式 %s 与本工具不符", path, m.PageSize, m.ChunkShift, m.PageFormat)
	}
	return &m, nil
}

const (
	pageSize   = 1024
	chunkShift = 12
	pageBorder = 1 // 每张图四周留 1 像素空白
)

// imageEntry 是 images/CCCC.json 的一项：[集合, 页, x, y, 宽, 高, 锚点x, 锚点y, 原宽, 原高]；
// 宽高是裁掉透明边以后的，锚点是裁后左上角相对于站立点的偏移；整张透明时页为 −1。
type imageEntry [10]int

type imageChunk struct {
	Base int               `json:"base"`
	Img  []json.RawMessage `json:"img"`
}

type animAction struct {
	Dir    int      `json:"dir"`
	Type   int      `json:"type"`
	Ticks  int      `json:"ticks"`
	Freeze int      `json:"freeze,omitempty"`
	Frames [][4]int `json:"frames"`
}

type animFile struct {
	ID      int          `json:"id"`
	Actions []animAction `json:"actions"`
	Pages   []string     `json:"pages"`
}

// ---------------------------------------------------------------- 图像处理

// cropped 是裁掉透明边的一张图。
type cropped struct {
	W, H   int // 裁后宽高（全透明时为 0）
	AX, AY int // 裁后左上角的绘制偏移
	OW, OH int // 原宽高
	Pix    []byte
}

// trimLeftTop 为 false 时只裁右边和下边。
var trimLeftTop = true

func crop(im *rawImage) cropped {
	x0, y0, x1, y1 := im.W, im.H, -1, -1
	for y := 0; y < im.H; y++ {
		row := im.Pix[y*im.W : (y+1)*im.W]
		for x, v := range row {
			if v != 0 {
				x0, x1 = min(x0, x), max(x1, x)
				y0, y1 = min(y0, y), max(y1, y)
			}
		}
	}
	c := cropped{OW: im.W, OH: im.H, AX: im.X, AY: im.Y}
	if x1 < 0 {
		return c
	}
	if !trimLeftTop {
		x0, y0 = 0, 0
	}
	c.W, c.H = x1-x0+1, y1-y0+1
	c.AX, c.AY = im.X+x0, im.Y+y0
	c.Pix = make([]byte, c.W*c.H)
	for y := range c.H {
		copy(c.Pix[y*c.W:(y+1)*c.W], im.Pix[(y0+y)*im.W+x0:])
	}
	return c
}

func (c *cropped) key() [32]byte {
	h := sha256.New()
	binary.Write(h, binary.LittleEndian, [6]int32{int32(c.W), int32(c.H), int32(c.AX), int32(c.AY), int32(c.OW), int32(c.OH)})
	h.Write(c.Pix)
	var k [32]byte
	copy(k[:], h.Sum(nil))
	return k
}

// shelfPacker 按行把图排进 1024×1024 的页，图与图之间隔 2 像素（每边 1 像素）。
type shelfPacker struct {
	page, x, y, rowH int
	started          bool
}

func (s *shelfPacker) place(w, h int, firstPage int) (page, x, y int, err error) {
	if w+2*pageBorder > pageSize || h+2*pageBorder > pageSize {
		return 0, 0, 0, fmt.Errorf("图 %d×%d 放不进一页", w, h)
	}
	if !s.started {
		s.started, s.page, s.x, s.y = true, firstPage, pageBorder, pageBorder
	}
	if s.x+w+pageBorder > pageSize {
		s.x, s.y, s.rowH = pageBorder, s.y+s.rowH+2*pageBorder, 0
	}
	if s.y+h+pageBorder > pageSize {
		s.page++
		s.x, s.y, s.rowH = pageBorder, pageBorder, 0
	}
	page, x, y = s.page, s.x, s.y
	s.x += w + 2*pageBorder
	s.rowH = max(s.rowH, h)
	return page, x, y, nil
}

// pagePixel 是图集页里一个调色板序号对应的像素（0xAARRGGBB）。与已有的页一样写成不透明的灰度（R=G=B=序号），
// 客户端只取红色通道当序号，0 为透明。
func pagePixel(idx byte) uint32 {
	return 0xff000000 | uint32(idx)*0x010101
}

// ---------------------------------------------------------------- 导入

type pageImage struct {
	page, x, y int
	c          *cropped
}

func findAnim(ps []*pack, no uint32) (*pack, []sprAction) {
	var hit *pack
	var acts []sprAction
	for _, p := range ps {
		if a, ok := p.anims[no]; ok {
			if hit == nil {
				hit, acts = p, a
			} else {
				log.Printf("动画 %d 在 %s 和 %s 里都有，用 %s", no, hit.Name, p.Name, hit.Name)
			}
		}
	}
	return hit, acts
}

func importAnims(assets string, ps []*pack, want []uint32, base int, dry bool) (err error) {
	if !dry {
		// 同一目录中的原子 mkdir 跨进程互斥，不受 manifest 替换影响。
		lock := filepath.Join(assets, ".assetimport.lock")
		if err := os.Mkdir(lock, 0o700); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return fmt.Errorf("另一个导入可能正在写入，请等它结束后重试；若上次进程异常退出，确认无导入在运行并检查残留后移除锁 %s：%w", lock, err)
			}
			return fmt.Errorf("锁定资源目录 %s：%w", assets, err)
		}
		defer func() {
			if removeErr := os.Remove(lock); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
				if err == nil {
					err = fmt.Errorf("导入已发布，但无法删除锁 %s：%w", lock, removeErr)
				} else {
					err = errors.Join(err, fmt.Errorf("无法删除锁 %s，清理后重试：%w", lock, removeErr))
				}
			}
		}()
	}
	m, err := readManifest(assets)
	if err != nil {
		return err
	}
	if base < 0 || base%(1<<chunkShift) != 0 || slices.Contains(m.ImageChunks, base>>chunkShift) {
		return fmt.Errorf("新图号 %d 要从一个没用过的分块开头开始，换一个 -base", base)
	}
	for _, no := range want {
		if _, err := os.Stat(filepath.Join(assets, "anim", fmt.Sprintf("%d.json", no))); err == nil {
			return fmt.Errorf("动画 %d 已经存在，不覆盖", no)
		}
	}

	type srcKey struct {
		p   *pack
		bmp uint32
	}
	newID := map[srcKey]int{}
	byContent := map[[32]byte]int{}
	var images []*cropped // 新图号 base+i
	var missing []string
	anims := make([]animFile, 0, len(want))
	for _, no := range want {
		p, acts := findAnim(ps, no)
		if p == nil {
			return fmt.Errorf("动画 %d 不在任何一个 -pack 里", no)
		}
		af := animFile{ID: int(no)}
		for _, a := range acts {
			t, fz := ticks(a.Dt, len(a.Frames))
			act := animAction{Dir: int(a.Dir), Type: int(a.Type), Ticks: t, Freeze: fz, Frames: make([][4]int, len(a.Frames))}
			for k, f := range a.Frames {
				id := -1
				if f.Bmp != emptyFrame {
					if v, ok := newID[srcKey{p, f.Bmp}]; ok {
						id = v
					} else if _, ok := p.images[f.Bmp]; !ok {
						missing = append(missing, fmt.Sprintf("动画 %d 方向 %d 动作 %d 第 %d 帧：图 %d", no, a.Dir, a.Type, k, f.Bmp))
					} else {
						raw, err := p.image(f.Bmp)
						if err != nil {
							return fmt.Errorf("动画 %d：%w", no, err)
						}
						c := crop(raw)
						k := c.key()
						if v, ok := byContent[k]; ok {
							id = v
						} else {
							id = base + len(images)
							images = append(images, &c)
							byContent[k] = id
						}
						newID[srcKey{p, f.Bmp}] = id
					}
				}
				act.Frames[k] = [4]int{id, int(f.X), int(f.Y), int(f.Event)}
			}
			af.Actions = append(af.Actions, act)
		}
		anims = append(anims, af)
	}

	if len(missing) > 0 {
		if len(missing) > 20 {
			missing = append(missing[:20], fmt.Sprintf("……共 %d 帧", len(missing)))
		}
		return fmt.Errorf("这些帧引用的图在包里找不到（原版的空帧不算），什么都没写：\n%s", strings.Join(missing, "\n"))
	}
	if last := base + len(images) - 1; last >= m.HiColorBase {
		return fmt.Errorf("新图号会排到 %d，进到了高彩图号段", last)
	}
	for c := base >> chunkShift; c <= (base+len(images)-1)>>chunkShift; c++ {
		if slices.Contains(m.ImageChunks, c) {
			return fmt.Errorf("新图号会用到已有的分块 %d，换一个 -base", c)
		}
	}

	// 排页
	firstPage := m.Pages.I8
	var sp shelfPacker
	placed := make([]pageImage, len(images))
	lastPage := firstPage - 1
	for i, c := range images {
		if c.W == 0 {
			placed[i] = pageImage{page: -1, c: c}
			continue
		}
		pg, x, y, err := sp.place(c.W, c.H, firstPage)
		if err != nil {
			return err
		}
		placed[i] = pageImage{pg, x, y, c}
		lastPage = pg
	}
	for i := range anims {
		seen := map[int]bool{}
		for _, a := range anims[i].Actions {
			for _, f := range a.Frames {
				if f[0] >= 0 && placed[f[0]-base].page >= 0 {
					seen[placed[f[0]-base].page] = true
				}
			}
		}
		pages := make([]int, 0, len(seen))
		for pg := range seen {
			pages = append(pages, pg)
		}
		slices.Sort(pages)
		for _, pg := range pages {
			anims[i].Pages = append(anims[i].Pages, fmt.Sprintf("i8/%d", pg))
		}
	}
	nPages := lastPage - firstPage + 1
	fmt.Printf("%d 个动画，%d 张新图（图号 %d–%d），%d 张新图集页（%05d–%05d）；RD 多出的 %d 个像素已截掉\n",
		len(anims), len(images), base, base+len(images)-1, nPages, firstPage, lastPage, overrun)
	if dry {
		return nil
	}

	// 先在内存里备齐所有要写的文件，再落盘。
	var out []outFile
	for pg := firstPage; pg <= lastPage; pg++ {
		out = append(out, outFile{rel: filepath.Join("pages", "i8", fmt.Sprintf("%05d.webp", pg)), page: pg})
	}
	chunks := map[int][]json.RawMessage{}
	for i, pi := range placed {
		n := base + i
		c := n >> chunkShift
		for len(chunks[c]) < n-c<<chunkShift {
			chunks[c] = append(chunks[c], json.RawMessage("0"))
		}
		e := imageEntry{0, pi.page, pi.x, pi.y, pi.c.W, pi.c.H, pi.c.AX, pi.c.AY, pi.c.OW, pi.c.OH}
		b, _ := json.Marshal(e)
		chunks[c] = append(chunks[c], b)
	}
	for _, c := range slices.Sorted(maps.Keys(chunks)) {
		b, _ := json.Marshal(imageChunk{Base: c << chunkShift, Img: chunks[c]})
		out = append(out, outFile{rel: filepath.Join("images", fmt.Sprintf("%04d.json", c)), data: b})
		m.ImageChunks = append(m.ImageChunks, c)
	}
	slices.Sort(m.ImageChunks)
	for _, af := range anims {
		b, _ := json.Marshal(af)
		out = append(out, outFile{rel: filepath.Join("anim", fmt.Sprintf("%d.json", af.ID)), data: b})
	}
	// 所有目标文件都必须还不存在（包括没登记进 manifest 的分块和图集页）。
	for _, f := range out {
		if _, err := os.Lstat(filepath.Join(assets, f.rel)); !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%s 已经存在（或无法确认），不覆盖，什么都没写", f.rel)
		}
	}
	total := 0
	for i := range out {
		if out[i].data != nil { // 只有图集页还没编码
			continue
		}
		pg := out[i].page
		idx := make([]byte, pageSize*pageSize)
		used := 1 // 和已有的页一样，页高只到最下面一张图的下边（多留 1 像素空白）
		for _, pi := range placed {
			if pi.page != pg {
				continue
			}
			used = max(used, min(pageSize, pi.y+pi.c.H+pageBorder))
			for y := range pi.c.H {
				copy(idx[(pi.y+y)*pageSize+pi.x:], pi.c.Pix[y*pi.c.W:(y+1)*pi.c.W])
			}
		}
		b, err := encodePage(idx[:used*pageSize])
		if err != nil {
			return fmt.Errorf("第 %d 页：%w（什么都没写）", pg, err)
		}
		out[i].data = b
		total += len(b)
	}
	m.Pages.I8 = lastPage + 1
	mb, _ := json.Marshal(m)
	if err := commitFiles(assets, out, mb); err != nil {
		return err
	}
	fmt.Printf("写入 %d 张图集页共 %.1f MB、%d 个图号分块、%d 个动画；接着运行 go run ./tools/assetindex\n",
		nPages, float64(total)/1e6, len(chunks), len(anims))
	return nil
}

type outFile struct {
	rel  string
	page int // 图集页号；其他文件为 0
	data []byte
}

// beforeWrite 只给测试用：在写每个文件之前调用，返回错误就模拟写盘失败。
var beforeWrite = func(rel string) error { return nil }

// removeImportFile 可在测试中模拟目标文件和临时文件的删除失败。
var removeImportFile = os.Remove

// commitFiles 把新文件逐个以“临时文件 + 不覆盖的硬链接”放到位，最后替换 manifest。
// 发布前失败时撤回本次的文件，并报告无法删除的残留。
func commitFiles(assets string, out []outFile, manifestJSON []byte) (err error) {
	var placed []string
	var pendingTemp string
	defer func() {
		if err == nil {
			return
		}
		if pendingTemp != "" {
			placed = append(placed, pendingTemp)
		}
		var cleanup []error
		for _, path := range placed {
			if removeErr := removeImportFile(path); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
				cleanup = append(cleanup, fmt.Errorf("删除残留 %s：%w", path, removeErr))
			}
		}
		if len(cleanup) != 0 {
			err = fmt.Errorf("导入失败且回滚不完整，请清理下列残留后重试：%w", errors.Join(err, errors.Join(cleanup...)))
			return
		}
		err = fmt.Errorf("%w（已撤回本次写入，可以直接重试）", err)
	}()
	put := func(rel string, data []byte, replace bool) error {
		if err := beforeWrite(rel); err != nil {
			return err
		}
		path := filepath.Join(assets, rel)
		tmp, err := os.CreateTemp(filepath.Dir(path), ".assetimport-*")
		if err != nil {
			return err
		}
		pendingTemp = tmp.Name()
		_, werr := tmp.Write(data)
		cerr := tmp.Close()
		if werr != nil || cerr != nil {
			return fmt.Errorf("写 %s：%w", rel, errors.Join(werr, cerr))
		}
		if err := os.Chmod(pendingTemp, 0o644); err != nil {
			return err
		}
		if replace {
			if err := os.Rename(pendingTemp, path); err != nil {
				return fmt.Errorf("发布 %s：%w", rel, err)
			}
		} else {
			if err := os.Link(pendingTemp, path); err != nil {
				return fmt.Errorf("放置 %s：%w", rel, err)
			}
			placed = append(placed, path)
			if err := removeImportFile(pendingTemp); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("删除临时文件 %s：%w", pendingTemp, err)
			}
		}
		pendingTemp = ""
		return nil
	}
	for _, f := range out {
		if err := put(f.rel, f.data, false); err != nil {
			return err
		}
	}
	return put("manifest.json", manifestJSON, true)
}

// encodePage 把一页调色板序号（宽 pageSize，高 len/pageSize）编码成 WebP，并解回来核对。
func encodePage(idx []byte) ([]byte, error) {
	argb := make([]uint32, len(idx))
	for i, v := range idx {
		argb[i] = pagePixel(v)
	}
	b, err := encodeWebP(pageSize, len(idx)/pageSize, argb)
	if err != nil {
		return nil, err
	}
	back, _, err := decodePage(b)
	if err != nil {
		return nil, fmt.Errorf("编码后解不回来：%w", err)
	}
	if !slices.Equal(back, idx) {
		return nil, errors.New("编码后解回来的像素不一致")
	}
	return b, nil
}
