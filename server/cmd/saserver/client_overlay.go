package main

import "io/fs"

type overlayModules struct {
	ui, assets, renderer, trade []byte
}

// Mirror client/src's overlay changes on v0.2.3 after the other main and
// inventory fixes. The six modules share a frame API, so only switch together.
func patchClientOverlay(client fs.FS, main, items, assets, renderer []byte) ([]byte, []byte, overlayModules) {
	patchedUI := patchClientScript(client, "dist/ui.js",
		`export class Ui {
`, `class OverlayLayer {
  pics = [];
  texts = [];
  boxes = [];
  rects = [];
}

export class Ui {
`,
		`  quads         = [];
`, `  drag = null;
  mapLayer = new OverlayLayer();
  modalLayer = new OverlayLayer();
  quads = [];
`,
		`  begin() {
`, `  // 模态窗口在菜单之后才画。只取本次新增的底图和按钮，不用挡点击的全屏热区。
  drawModalLayer(draw) {
    const first = this.quads.length;
    const texts = this.texts.length, boxes = this.boxes.length, pics = this.pics.length;
    draw();
    const modal = this.modalLayer;
    if (texts < this.texts.length) modal.texts = this.texts.splice(texts);
    if (boxes < this.boxes.length) modal.boxes = this.boxes.splice(boxes);
    if (pics < this.pics.length) modal.pics = this.pics.splice(pics);
    for (let i = first; i < this.quads.length; i++) {
      const { x, y, w, h } = this.quads[i];
      modal.rects.push([x, y, x + w, y + h]);
    }
  }

  begin() {
`,
		`    this.quads = []; this.texts = []; this.boxes = []; this.hits = []; this.pics = [];
`, `    this.drag = null;
    this.mapLayer = new OverlayLayer();
    this.modalLayer = new OverlayLayer();
    this.quads = []; this.texts = []; this.boxes = []; this.hits = []; this.pics = [];
`,
		`  }

  /** 原版的按钮：图本身就是热区，按下时可换一张"按下"图 */
`, `  }

  // DISP_PRIO_DRAG：不登记热区，单独留到模态文字之后、CSS 光标之前。
  dragImage(num) {
    const start = this.quads.length;
    this.image(num, this.mouse.x, this.mouse.y);
    if (this.quads.length === start) return;
    const q = this.quads.pop();
    this.drag = { canvas: this.assets.dragIcon(q), x: q.x, y: q.y };
  }

  /** 原版的按钮：图本身就是热区，按下时可换一张"按下"图 */
`,
		`  for (const p of ui.pics) ctx.drawImage(p.canvas, p.x, p.y);
`, `  const map = ui.mapLayer, modal = ui.modalLayer;
  // WebGL 已经画好所有底图。模态遮挡地图与面板，普通窗口只遮挡地图。
  if (modal.rects.length) {
    ctx.save();
    clipOutside(ctx, modal.rects);
  }
  if (map.texts.length || map.boxes.length) {
    ctx.save();
    clipOutside(ctx, map.rects);
    drawLayer(ctx, map);
    ctx.restore();
  }
  drawLayer(ctx, ui);
  if (modal.rects.length) ctx.restore();
  drawLayer(ctx, modal);
  if (ui.drag) ctx.drawImage(ui.drag.canvas, ui.drag.x, ui.drag.y);
}

function clipOutside(ctx, rects) {
  // 逐个取交集，避免重叠窗口在同一条奇偶路径中抵消。
  for (const [x1, y1, x2, y2] of rects) {
    const path = new Path2D();
    path.rect(0, 0, 800, 600);
    path.rect(x1, y1, x2 - x1, y2 - y1);
    ctx.clip(path, "evenodd");
  }
}

function drawLayer(ctx, ui) {
  for (const p of ui.pics) ctx.drawImage(p.canvas, p.x, p.y);
`,
	)
	patchedAssets := replaceClientScript(assets,
		`  /** 显存里有几张图集页（?debug 显示用） */
`, `  dragIcon(q) { return this.renderer.dragIcon(q); }

  /** 显存里有几张图集页（?debug 显示用） */
`,
	)
	patchedRenderer := replaceClientScript(renderer,
		`  /** 离屏场景放大到画布（画布大小由 main.ts 的 fitView 跟着显示大小设定） */
`, `  dragCache;

  // 组帧时借用即将清空的场景缓冲，按当前调色板取出手持图标。移动鼠标不重复读回。
  dragIcon(q) {
    const { tex, u, v, w, h } = q;
    const palette = tex.indexed ? `+"`"+`${this.paletteA}/${this.paletteB}/${this.paletteMix}`+"`"+` : "";
    const cache = this.dragCache, prev = cache?.quad;
    if (cache && prev && prev.tex === tex && prev.u === u && prev.v === v &&
        prev.w === w && prev.h === h && cache.palette === palette) return cache.canvas;

    const canvas = document.createElement("canvas");
    canvas.width = w; canvas.height = h;
    const ctx = canvas.getContext("2d"), pixels = ctx.createImageData(w, h);
    const gl = this.gl;
    gl.bindFramebuffer(gl.FRAMEBUFFER, this.fbo);
    gl.viewport(0, 0, w, h);
    gl.disable(gl.BLEND); // 保留直通 alpha，交给 2D 画布混合
    gl.clearColor(0, 0, 0, 0);
    gl.clear(gl.COLOR_BUFFER_BIT);
    // readPixels 从底行开始读，反转纵轴让图标顶行落在缓冲底行。
    this.drawScene([{ ...q, x: 0, y: -h }], w, -h);
    gl.readPixels(0, 0, w, h, gl.RGBA, gl.UNSIGNED_BYTE, new Uint8Array(pixels.data.buffer));
    gl.enable(gl.BLEND);
    gl.bindFramebuffer(gl.FRAMEBUFFER, null);
    ctx.putImageData(pixels, 0, 0);
    this.dragCache = { quad: q, palette, canvas };
    return canvas;
  }

  /** 离屏场景放大到画布（画布大小由 main.ts 的 fitView 跟着显示大小设定） */
`,
	)
	patchedItems := replaceClientScript(items,
		`      ui.image(h.image, ui.mouse.x, ui.mouse.y);
`, `      ui.dragImage(h.image);
`,
	)
	patchedTrade := patchClientScript(client, "dist/trade.js",
		`    rects.push([x, y, x + W, y + H]);
`, `    // 456 是布局和点击范围。图集 26328 的底图更短，下方仍能看见聊天。
    const first = ui.quads.length;
`,
		`    ui.text(x + 5, y + 6, this.partner, FONT.PURPLE);
`, `    const bg = ui.quads[first];
    if (bg) rects.push([bg.x, bg.y, bg.x + bg.w, bg.y + bg.h]);
    else rects.push([x, y, x + W, y + H]); // 底图未载入时先保护窗口内的文字
    ui.text(x + 5, y + 6, this.partner, FONT.PURPLE);
`,
	)
	patchedMain := replaceClientScript(main,
		`    // 名字的范围（画在 (x, y − 14) 置中）碰到窗口就不画，免得一半压在窗口边上
    const covered = (l       ) => {
      const w = measure(l.text) / 2, top = l.bubble ? l.y - 70 : l.y - 14;
      return this.menus.rects.some(([x1, y1, x2, y2]) => l.x + w > x1 && l.x - w < x2 && l.y > y1 && top < y2);
    };
`, `    const map = ui.mapLayer;
`,
		`      if (modal || covered(l)) continue; // 对话框和窗口画在名字下面（名字在 2D 覆盖层），打开时先不画名字
`, "",
		`        ui.box(x - w / 2, top, x + w / 2, top + h, "rgba(0,0,0,0.6)", true);
        lines.forEach((t, i) => ui.texts.push({ x, y: top + 2 + i * 16, text: t, color: l.color, align: "center" }));
      } else ui.texts.push({ x: l.x, y: l.y - 14, text: l.text, color: l.color, align: "center" });
`, `        map.boxes.push({ x1: x - w / 2, y1: top, x2: x + w / 2, y2: top + h, color: "rgba(0,0,0,0.6)", fill: true });
        lines.forEach((t, i) => map.texts.push({ x, y: top + 2 + i * 16, text: t, color: l.color, align: "center" }));
      } else map.texts.push({ x: l.x, y: l.y - 14, text: l.text, color: l.color, align: "center" });
`,
		`    lines.forEach((l, i) => ui.text(8, 548 - (lines.length - i) * 17, l.text, l.color));
`, `    lines.forEach((l, i) => map.texts.push({ x: 8, y: 548 - (lines.length - i) * 17, text: l.text, color: l.color }));
`,
		`    wheel = 0;
`, `    map.rects = this.menus.rects;
    wheel = 0;
`,
		`  drawModal();
`, `  ui.drawModalLayer(drawModal);
`,
	)
	if patchedMain == nil || patchedItems == nil || patchedUI == nil || patchedAssets == nil || patchedRenderer == nil || patchedTrade == nil {
		return main, items, overlayModules{assets: assets, renderer: renderer}
	}
	return patchedMain, patchedItems, overlayModules{ui: patchedUI, assets: patchedAssets, renderer: patchedRenderer, trade: patchedTrade}
}
