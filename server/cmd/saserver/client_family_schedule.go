package main

// Keep the shipped fmdetail window in sync with FamilyWindow.drawInfo.
// S|D2 field 9 may contain a time and line followed by both family names.
func patchFamilySchedule(family []byte) []byte {
	patched := replaceClientScript(family,
		`    const ui = this.host.ui, W = 7, H = 6, x = this.x0(W), y = this.y0(H);
    ui.window(x, y, W, H, "fm-info");
    rects.push([x, y, x + W * 64, y + H * 48]);
    const p = fmSplit(this.lines.join("\n"));`,
		`    const p = fmSplit(this.lines.join("\n"));
    const schedule = (p[8] ?? "").split("\n");
    const expanded = schedule.length > 1;
    const ui = this.host.ui, W = 7, H = expanded ? 7 : 6, x = this.x0(W), y = this.y0(H);
    ui.window(x, y, W, H, "fm-info");
    rects.push([x, y, x + W * 64, y + H * 48]);`,
		`"家族踢馆：", "家族徽章："`, `expanded ? "家族踢馆：见下方" : "家族踢馆：", "家族徽章："`,
		`ui.text(x + 120, y + 180, p[8] ?? "", FONT.WHITE);`,
		`if (expanded) {
      ui.text(x + 30, y + 236, schedule[0], FONT.WHITE);
      ui.text(x + 30, y + 260, schedule[1], FONT.WHITE);
    } else {
      ui.text(x + 120, y + 180, schedule[0], FONT.WHITE);
    }`,
		`y + 250, "  离  开  ", FONT.YELLOW, "fm-info-close"`, `y + H * 48 - 38, "  离  开  ", FONT.YELLOW, "fm-info-close"`,
	)
	if patched == nil {
		return family
	}
	return patched
}
