package main

// jointSummonEdits is the #2751 change to client/src/battle.ts, as built.
var jointSummonEdits = []string{
	`          fighters = new Map                 ();
`, `          fighters = new Map                 ();
  // 已收到、还排着队没登场的宠物（petout）：下一回合可能先到，合击要认得他，不能当成缺席或同格原来那只
          coming = new Map                 ();
`,
	`        const n = new Fighter(f);
`, `        const n = new Fighter(f);
        this.coming.set(f.slot, n);
`,
	`this.fighters.set(f.slot, n); }));
`, `this.fighters.set(f.slot, n); if (this.coming.get(f.slot) === n) this.coming.delete(f.slot); }));
`,
	`    const t = this.fighters.get(group[0].target);
    if (!t) return [];
    const last`, `    const t = this.coming.get(group[0].target) ?? this.fighters.get(group[0].target);
    if (!t) return [];
    const last`,
	`      const a = this.fighters.get(e.actor);
      return a && !a.gone ?`, `      const a = this.coming.get(e.actor) ?? this.fighters.get(e.actor);
      return a && !a.gone ?`,
	`        t.hp = last.hp; t.status = last.status; t.rideHp = last.rideHp;
`, `        t.hp = last.hp; t.status = last.status;
        // 前面都没打中、最后一下被反射或踩中陷阱：骑宠体力是出手的人的，目标的没有变
        if (sum > 0 || last.result !== "reflect" && last.result !== "trap") t.rideHp = last.rideHp;
`,
}

// patchJointSummon teaches a client whose joint playback is the one from
// patchJointCombo, or an H5 build from before #2751, what client/src/battle.ts
// does since. A turn can arrive while the summons of the one before still wait
// to play, so a combo looks for the pets in them first. And when nobody in a
// combo can be shown, the mount HP of a last strike that was mirrored or
// trapped is the striker's: it stays off a target that took no damage. Any
// other client gets nil.
func patchJointSummon(battle []byte) []byte {
	return replaceClientScript(battle, jointSummonEdits...)
}
