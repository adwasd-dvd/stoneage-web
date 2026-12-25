package main

import "bytes"

// npcWindowListener is the NpcWindow listener of v0.2.3, whole.
const npcWindowListener = `    c.on("NpcWindow", (m) => {
      shop.close();
      if (familyWnd()?.onWindow(m)) { modal = null; return; }
      if (m.kind === "petskillshop") { petSkillShop.show(m); if (petSkillShop.open) modal = { kind: "petskill" }; return; }
      if (m.kind === "petskillslot") { petSkillShop.showSlots(m); modal = { kind: "petskill" }; return; }
      petSkillShop.close();
      npcInput?.remove(); npcInput = null; // 传言板翻页、留言后重发的窗口重新建输入框
      modal = { kind: "npc", win: m, lines: npcWindowLines(m.text) };
    });
`

// The server sends kind "close" when it answered or dropped a window for the
// player (world/npcwindow.go, #660). v0.2.3 does not know the kind and opens
// an empty window without buttons in its place (#2725). Close the window on
// screen when it is the one named, without a reply, as client/src/main.ts
// does. Its id and seq decide, so a late close leaves a newer window alone.
//
// The whole listener must match: any other client, including builds that
// already handle the kind, keeps its own. This runs before the patches that
// add to the listener.
func patchWindowClose(main []byte) []byte {
	start := []byte(npcWindowListener)
	if bytes.Count(main, start) != 1 {
		return main
	}
	line := len("    c.on(\"NpcWindow\", (m) => {\n")
	return bytes.Replace(main, start, []byte(npcWindowListener[:line]+`      if (m.kind === "close") {
        const open = modal?.kind === "npc" ? modal.win : modal?.kind === "shop" ? shop.win : modal?.kind === "petskill" ? petSkillShop.win : null;
        if (open && open.id === m.id && open.seq === m.seq) {
          shop.close(); petSkillShop.close(); modal = null;
          npcInput?.remove(); npcInput = null;
        }
        return;
      }
`+npcWindowListener[line:]), 1)
}
