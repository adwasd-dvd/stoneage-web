package main

// The original client shows the battle result only back on the field: the
// "得到经验" chat line is written when the result window opens (menu.cpp),
// after the last round has played, the screen has faded out and EO has been
// sent (battleproc.cpp). The shipped v0.2.3 main.js wrote that line as soon
// as BattleEnd arrived, while the last round was still playing.
// patchBattleReport moves it to the end of finish, after the result window,
// like client/src/main.ts; patchBattleDone then sends BattleDone before both.
// A client that no longer matches is served unchanged.
func patchBattleReport(main []byte) []byte {
	patched := replaceClientScript(main, shippedBattleEndReport, battleEndReport, shippedFinishReport, finishReport)
	if patched == nil {
		return main
	}
	return patched
}

const shippedBattleEndReport = `    c.on("BattleEnd", (m) => {
      const pvp = battle?.pvp ?? false;
      battle?.onEnd(m);
      // 原版开着"经验显示"时在聊天栏写：得到经验：[自己：N LvUp!]（决斗没有经验，只有 DP 的结果窗口）
      if (m.result === "win" && !pvp && settings.showExp) {
        let s = ` + "`" + `得到经验：[自己：${m.exp}${m.levelUp > 0 ? " LvUp!" : ""}] ` + "`" + `;
        for (const p of m.pets ?? []) s += ` + "`" + `[${p.name}：${p.exp}${p.levelUp > 0 ? " LvUp!" : ""}] ` + "`" + `;
        if (m.items?.length) s += ` + "`" + `得到物品：[${m.items.map((n) => ` + "` ${n} `" + `).join("")}]` + "`" + `;
        chat(s.trim(), FONT.YELLOW);
      }
    });
`

const battleEndReport = `    c.on("BattleEnd", (m) => battle?.onEnd(m)); // 结果等最后一回合播完、离开战斗画面（finish）才显示
`

const shippedFinishReport = `          else if (end?.result === "win" && !quick) back.showResult(end); // 原版：回到地图后显示战斗结果窗口（快速战斗只写在聊天栏）
        },`

const finishReport = `          else if (end?.result === "win" && !quick) back.showResult(end); // 原版：回到地图后显示战斗结果窗口（快速战斗只写在聊天栏）
          // 原版开着"经验显示"时，回到地图、结果窗口出来时在聊天栏写：得到经验：[自己：N LvUp!]（menu.cpp 的结果窗口；决斗没有经验，只有 DP 的结果窗口）
          if (end?.result === "win" && !m.pvp && settings.showExp) {
            let s = ` + "`" + `得到经验：[自己：${end.exp}${end.levelUp > 0 ? " LvUp!" : ""}] ` + "`" + `;
            for (const p of end.pets ?? []) s += ` + "`" + `[${p.name}：${p.exp}${p.levelUp > 0 ? " LvUp!" : ""}] ` + "`" + `;
            if (end.items?.length) s += ` + "`" + `得到物品：[${end.items.map((n) => ` + "` ${n} `" + `).join("")}]` + "`" + `;
            chat(s.trim(), FONT.YELLOW);
          }
        },`

// patchQuickReplay keeps a quick battle on its (invisible) battle screen while
// the assist's quick combat log is still replaying the fight. The fight
// counts as over (finish: settlement, auto-drop, BattleDone) only after the
// log has shown its last action, like the original order: presentation, then
// EO, then the result. A client that no longer matches is served unchanged.
func patchQuickReplay(battle []byte) []byte {
	const wait = "    if (this.end && this.host.quickReplaying?.()) return; // 快速战况还没播完：等播完才算离开战斗（结算、BattleDone 都在 finish）\n"
	for _, anchor := range []string{
		"    if (this.finishIfEnded()) return;\n",
		"    if (this.end) { this.host.finish(this.end); return; }\n",
	} {
		if patched := replaceClientScript(battle, anchor, wait+anchor); patched != nil {
			return patched
		}
	}
	return battle
}
