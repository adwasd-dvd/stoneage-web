package world

import "sa/server/internal/data"

// 8.5 map.cpp readHitMap draws a part right and up from its anchor.
// Intersect that mask with GMSV walkability: bridge parts win overlaps,
// but cannot open a server-blocked tile. Keep explicit warp markers.
func (w *World) maskClientObjects(f *data.Floor, x1, y1, x2, y2 int, walk []byte) {
	if w.maxHitW == 0 {
		w.maxHitW, w.maxHitH = 1, 1
		for _, a := range w.game.Tiles {
			w.maxHitW = max(w.maxHitW, a.HitW)
			w.maxHitH = max(w.maxHitH, a.HitH)
		}
	}
	// Include anchors outside the requested rectangle, even for a 1x1 refresh.
	left := max(0, x1-min(f.W, w.maxHitW)+1)
	bottom := min(f.H, y2+min(f.H, w.maxHitH)-1)
	const blocked, bridge = 1, 2
	mask := make([]byte, len(walk))
	for y := max(0, y1); y < bottom; y++ {
		for x := left; x < min(f.W, x2); x++ {
			id := f.Objs[y*f.W+x]
			if id == 0 {
				continue
			}
			a := w.game.Tiles[int(id)]
			var mark byte
			switch {
			case a.Walkable == 2:
				mark = bridge
			case a.Walkable == 0 && (a.HitW > 1 || a.HitH > 1):
				mark = blocked
			default:
				continue
			}
			top := max(y1, 0, y-min(f.H, max(1, a.HitH))+1)
			right := min(x2, f.W, x+min(f.W, max(1, a.HitW)))
			for py := min(y, y2-1); py >= top; py-- {
				for px := max(x, x1); px < right; px++ {
					i := (py-y1)*(x2-x1) + px - x1
					mask[i] = max(mask[i], mark)
				}
			}
		}
	}
	for i, mark := range mask {
		if mark == blocked && walk[i] == '1' {
			walk[i] = '0'
		}
	}
}
