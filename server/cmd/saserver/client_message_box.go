package main

// patchMessageBox gives the common message box room for its OK line, as
// client/src/main.ts does. Older builds draw it over the lower border when
// the text has three or five lines (#2763).
func patchMessageBox(main []byte) []byte {
	return replaceClientScript(main,
		`h = Math.max(2, Math.ceil((modal.lines.length * 30 + 40) / 48))`,
		`h = Math.max(2, Math.ceil((modal.lines.length * 30 + 60) / 48))`)
}

// patchSignBoardEnter lets Enter close a sign, as client/src/main.ts does and
// as it did while signs used the common message box. Only the server's sign
// sequence qualifies: other OK windows may charge or advance a script (#2763).
func patchSignBoardEnter(main []byte) []byte {
	const escape = "  if (keyPressed.has(\"Escape\") && modal) { if (win.kind === \"select\") reply(2); else modal = null; }\n"
	return replaceClientScript(main, "  });\n"+escape, "  });\n"+
		"  if (win.kind === \"message\" && win.seq === -2 && win.buttons === 1 && keyPressed.has(\"Enter\") && modal) reply(1);\n"+escape)
}

// patchFamilyRule keeps a family's motto inside the left column: older builds
// write it on one line across the divider.
func patchFamilyRule(family []byte) []byte {
	return replaceClientScript(family, "    if (!this.input) ui.text(x + 82, y + 162, d.rule, FONT.WHITE);\n", `    if (!this.input) { // 主旨写在左栏的三条格线上，字多时排密一点
      const wrap = (stops) => {
        const rows = [""];
        for (const ch of d.rule) {
          const k = rows.length - 1, last = [...rows[k]];
          if (measure(rows[k] + ch) <= 338) { rows[k] += ch; continue; }
          let cut = last.length;
          if (stops.includes(ch)) do cut--; while (cut > 0 && stops.includes(last[cut])); // 标点不放行首，连着的一起带下去
          const tail = last.slice(cut).join("") + ch;
          if (cut > 0 && measure(tail) <= 338) { rows[k] = last.slice(0, cut).join(""); rows.push(tail); }
          else rows.push(ch);
        }
        return rows;
      };
      let rows = wrap("，。、；：！？）」』”");
      if (rows.length > 6) rows = wrap(""); // 标点太多排不下时，先保住全文
      rows.slice(0, 6).forEach((row, i) => ui.text(x + 14, y + (rows.length > 3 ? 158 + i * 15 : 162 + i * 30), row, FONT.WHITE));
    }
`,
		`this.makeInput(this.x0() + 82, this.y0() + 162, 46 * 7, 120, this.detail.rule)`,
		`this.makeInput(this.x0() + 14, this.y0() + 162, 338, 120, this.detail.rule)`)
}

// patchVendorHints shortens the two hints that ran past the stall window.
func patchVendorHints(vendor []byte) []byte {
	return replaceClientScript(vendor,
		`"（最多 8 个中文字，空白就是\"欢迎光临!!\"）"`, `"最多 8 字，空白用“欢迎光临!!”"`,
		`"点一行加进清单并填价钱，再点一次取消；登出会消失的道具、守护兽、骑着的宠物不能卖。"`, `"点一行加进清单并填价钱，再点一次取消；登出消失的道具、守护兽、骑宠不能卖。"`)
}

// patchManorTable draws the manor occupancy table in three fixed columns, as
// client/src/serverwindow.ts does. The server pads whole lines, which cannot
// line up in a proportional font. Every other wide window keeps its text.
func patchManorTable(main []byte) []byte {
	return replaceClientScript(main,
		"  npcWindowLines(win.text, len).slice(0, total - 1).forEach((l, i) => { if (l) ui.text(tx, y + top + 20 * i, l, FONT.WHITE); });\n",
		`  const manorRows = () => {
    const [title, gap, ...rows] = win.text.split("\n");
    if (win.id !== 0 || win.seq !== -1 || title.trim() !== "『庄园占据时间表』" || gap || !rows.length) return null;
    const cols = rows.map((r) => /^(\S+庄园)[ 　]+([^]*?)[ 　]*(已占据 -?\d+ 天 -?\d+ 小时)?$/.exec(r)?.slice(1).map((s) => s ?? "") ?? []);
    return cols.every((c) => c.length && measure(c[1]) <= 232) ? [title, "", ...cols] : null;
  };
  (manorRows() ?? npcWindowLines(win.text, len)).slice(0, total - 1).forEach((l, i) => {
    [l].flat().forEach((s, k) => { if (s) ui.text(tx + [0, 104, 344][k], y + top + 20 * i, s, FONT.WHITE); });
  });
`)
}
