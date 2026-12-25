package main

import (
	"bytes"
	_ "embed"
	"strings"
)

// needleHit is BattleScreen.applyHit exactly as v0.2.3 ships it.
//
//go:embed client_compat/needle_hit.js
var needleHit string

// v0.2.3 passes nested recoil through JSON but lacks both the defaults for
// NeedleRecoil and BattleScreen.applyHit's return hit (client/src/battle.ts).
// The added hit reuses the method's hitSe, so the whole method must match, not
// just its last lines. Any other client keeps its own playback. This runs
// before the patches that rename the method or add hit results to it.
func patchNeedleRecoil(battle []byte) []byte {
	if bytes.Contains(battle, []byte("recoil")) {
		return battle
	}
	patched := strings.TrimSuffix(needleHit, "  }\n") + `    if (e.recoil) {
      const recoil = { damage: 0, petDamage: 0, rideHp: 0, status: 0, fall: false, dead: false, fly: 0, ...e.recoil };
      this.applyHit({ ...e, ...recoil, actor: t.f.slot, target: a.f.slot,
        hp: e.actorHp, actorHp: e.hp, result: "normal", skill: "针刺外皮", guardian: -1,
        guarded: false, mpDamage: 0, effect: 0, shownDamage: undefined, recoil: undefined }, a, t, now, hitSe);
    }
  }
`
	if out := replaceClientScript(battle, needleHit, patched); out != nil {
		return out
	}
	return battle
}
