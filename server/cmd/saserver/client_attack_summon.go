package main

import (
	"bytes"
	"slices"
)

// attackSummonEdits is what client/src/battle.ts changed after the
// jointSummonEdits, as built (#2751).
var attackSummonEdits = []string{
	`  // 已收到、还排着队没登场的宠物（petout）：下一回合可能先到，合击要认得他，不能当成缺席或同格原来那只
          coming = new Map                 ();
`, `  // 已收到、还排着队没播的叫宠和收宠，每格只留最后一次：f 是要登场的宠物，没有 f 就是这一格要空出来
          coming = new Map                         ();
`,
	`      this.fighters.set(f.slot, a);
      added.push(a);
`, `      this.fighters.set(f.slot, a);
      this.coming.delete(f.slot); // 这一格换人了
      added.push(a);
`,
	`  onTurn(m               ) {
`, `  /** 轮到这个动作播放时站在这一格的人：收包就排动作，前面的叫宠、收宠可能还没播 */
          who(slot        )                      {
    const c = this.coming.get(slot);
    return c ? c.f : this.fighters.get(slot);
  }

  onTurn(m               ) {
`,
	`    const e = group[0];
    const a = this.fighters.get(e.actor);
`, `    const e = group[0];
    const a = e.kind === "attack" || e.kind === "counter" ? this.who(e.actor) : this.fighters.get(e.actor);
`,
	`        const t = this.fighters.get(e.target);
        if (!t || t.gone) break;
`, `        const t = this.who(e.target);
        if (!t || t.gone) break;
        const left = {};
        this.coming.set(e.target, left);
`,
	`t.gone = true; this.fighters.delete(e.target); }));
`, `t.gone = true; this.fighters.delete(e.target); if (this.coming.get(e.target) === left) this.coming.delete(e.target); }));
`,
	`        this.coming.set(f.slot, n);
`, `        const out = { f: n };
        this.coming.set(f.slot, out);
`,
	`if (this.coming.get(f.slot) === n) this.coming.delete(f.slot);`, `if (this.coming.get(f.slot) === out) this.coming.delete(f.slot);`,
	`    const t = this.coming.get(group[0].target) ?? this.fighters.get(group[0].target);
`, `    const t = this.who(group[0].target);
`,
	`      const a = this.coming.get(e.actor) ?? this.fighters.get(e.actor);
`, `      const a = this.who(e.actor);
`,
	`    const t0 = this.fighters.get(first.target);
`, `    const t0 = this.who(first.target);
`,
	`      const t = this.fighters.get(e.target);
      if (!t) continue;
`, `      const t = this.who(e.target);
      if (!t) continue;
`,
	`      const g = e.guardian >= 0 ? this.fighters.get(e.guardian) : undefined;
      if (g) {
`, `      const g = e.guardian >= 0 ? this.who(e.guardian) : undefined;
      if (g) {
`,
	`      const t0 = this.fighters.get(e.target);
      if (!t0) continue;
      const g = e.guardian >= 0 ? this.fighters.get(e.guardian) : undefined;
`, `      const t0 = this.who(e.target);
      if (!t0) continue;
      const g = e.guardian >= 0 ? this.who(e.guardian) : undefined;
`,
}

// attackSummonBoomerang is the same change to a boomerang's hits. The v0.2.3
// client has no guardian there, and still has none after it.
var (
	attackSummonBoomerang = []string{
		`      const guardian = e.guardian >= 0 ? this.fighters.get(e.guardian) : undefined;
      const t = guardian ?? this.fighters.get(e.target);
`, `      const guardian = e.guardian >= 0 ? this.who(e.guardian) : undefined;
      const t = guardian ?? this.who(e.target);
`,
	}
	attackSummonBoomerangShipped = []string{
		`    const hits = group.flatMap((e) => { const t = this.fighters.get(e.target); return t ? [{ e, t }] : []; });
`, `    const hits = group.flatMap((e) => { const t = this.who(e.target); return t ? [{ e, t }] : []; });
`,
	}
)

// attackClients are the H5 builds that have the jointSummonEdits but not the
// attackSummonEdits, listed like jointClients and closed like them.
var attackClients = map[string]string{
	"03e6b777df85029dfc24e6af3264da3432fb92434c686b983f75178e5248661e": "d7fe2795 to 21b6e8a2",
}

// patchAttackSummon teaches a client that has the jointSummonEdits, its own or
// those of patchJointSummon, what client/src/battle.ts does since. A turn is
// queued as it arrives, so a pet the owner calls out or swaps in is on screen
// only after the strikes of that same turn have looked for him: they missed
// him, or hit the one he replaced. Strikes now go by the summons and recalls
// queued before them. Spells and healing still look at the screen.
func patchAttackSummon(battle []byte) []byte {
	edits := attackSummonBoomerang
	if bytes.Contains(battle, []byte(attackSummonBoomerangShipped[0])) {
		edits = attackSummonBoomerangShipped
	}
	return replaceClientScript(battle, slices.Concat(attackSummonEdits, edits)...)
}
