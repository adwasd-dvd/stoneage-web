package main

// patchMessageBox gives the common message box room for its OK line, as
// client/src/main.ts does. Older builds draw it over the lower border when
// the text has three or five lines (#2763).
func patchMessageBox(main []byte) []byte {
	return replaceClientScript(main,
		`h = Math.max(2, Math.ceil((modal.lines.length * 30 + 40) / 48))`,
		`h = Math.max(2, Math.ceil((modal.lines.length * 30 + 60) / 48))`)
}

// patchFamilyRule keeps a family's motto inside the left column: older builds
// write it on one line across the divider.
func patchFamilyRule(family []byte) []byte {
	return replaceClientScript(family, "    if (!this.input) ui.text(x + 82, y + 162, d.rule, FONT.WHITE);\n", `    if (!this.input) { // 主旨写在左栏的三条格线上，字多时排密一点
      const rows = [""];
      for (const ch of d.rule) {
        const k = rows.length - 1, last = rows[k];
        if (measure(last + ch) <= 338) rows[k] += ch;
        else if ("，。、；：！？）」』”".includes(ch)) { rows[k] = last.slice(0, -1); rows.push(last.slice(-1) + ch); } // 标点不放行首
        else rows.push(ch);
      }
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
