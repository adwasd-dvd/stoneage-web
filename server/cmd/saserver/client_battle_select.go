package main

// patchBattleSelectMenus lets the H5 client keep both menus that GMSV sends
// for several rescue targets (#102). BATTLE_RescueTry sends the join menu
// (CHAR_WINDOWTYPE_SELECTBATTLE, battle/battle.c:1836-1864) and still returns
// FALSE, so lssproto_JB_recv (callfromcli.c:2290-2291) follows with the watch
// menu (CHAR_WINDOWTYPE_SELECTBATTLEWATCH, battle/battle.c:2185-2215). The
// client has a single modal, so the second window used to replace the first.
// The patched client keeps the join menu on screen with a button that switches
// to the watch menu and back. A choice replies with the seq and index of the
// menu on screen; replying or cancelling closes both, as the server does.
func patchBattleSelectMenus(main []byte) []byte {
	patched := replaceClientScript(main,
		`      modal = { kind: "npc", win: m, lines: npcWindowLines(m.text) };
    });
    c.on("ShopWindow"`,
		`      const lines = npcWindowLines(m.text);
      if (m.id === 0 && m.kind === "select" && m.seq === 24 && modal?.kind === "npc" && !modal.alt &&
        modal.win.id === 0 && modal.win.kind === "select" && modal.win.seq === 21) {
        modal = { kind: "npc", win: modal.win, lines: modal.lines, alt: { win: m, lines } }; // 参战与观战两个选单（#102）
        return;
      }
      modal = { kind: "npc", win: m, lines };
    });
    c.on("ShopWindow"`,
		`    drawNpcWindow(modal.win, modal.lines);
  } else if (modal.kind === "shop") {`,
		`    const npc = modal;
    drawNpcWindow(npc.win, npc.lines, npc.alt ? () => {
      if (modal === npc) modal = { kind: "npc", win: npc.alt.win, lines: npc.alt.lines, alt: { win: npc.win, lines: npc.lines } };
    } : undefined);
  } else if (modal.kind === "shop") {`,
		`function drawNpcWindow(win              , lines          ) {`, `function drawNpcWindow(win              , lines          , swap) {`,
		`  const bw = W * 64 / (bits.length + 1), by = win.kind === "select" ? 196 : 198;
  bits.forEach((bit, k) => {
    if (ui.text(x + bw * (k + 1) - 27, y + by, NPC_BTN[bit], FONT.YELLOW, `+"`npc-btn${bit}`"+`)) reply(1 << bit);
  });`,
		`  const extra = swap ? 1 : 0;
  const bw = W * 64 / (bits.length + extra + 1), by = win.kind === "select" ? 196 : 198;
  if (swap && ui.text(x + bw - 27, y + by, win.seq === 21 ? "观  战" : "参  战", FONT.YELLOW, "npc-swap")) { swap(); return; }
  bits.forEach((bit, k) => {
    if (ui.text(x + bw * (k + extra + 1) - 27, y + by, NPC_BTN[bit], FONT.YELLOW, `+"`npc-btn${bit}`"+`)) reply(1 << bit);
  });`)
	if patched == nil {
		return main
	}
	return patched
}
