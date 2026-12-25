package main

import "bytes"

// v0.2.3 passes nested recoil through JSON but lacks both the defaults for
// NeedleRecoil and BattleScreen.applyHit's return hit (client/src/battle.ts).
// The added hit reuses applyHit's hitSe, so a client without that parameter or
// without the closing block keeps its own playback.
func patchNeedleRecoil(battle []byte) []byte {
	if bytes.Contains(battle, []byte("recoil")) || !bytes.Contains(battle, []byte("hitSe = damageSe(a.hitMarker)")) {
		return battle
	}
	const end = `      if (t.motion) t.dying = true; else this.die(t, now);
    }
  }`
	const patched = `      if (t.motion) t.dying = true; else this.die(t, now);
    }
    if (e.recoil) {
      const recoil = { damage: 0, petDamage: 0, rideHp: 0, status: 0, fall: false, dead: false, fly: 0, ...e.recoil };
      this.applyHit({ ...e, ...recoil, actor: t.f.slot, target: a.f.slot,
        hp: e.actorHp, actorHp: e.hp, result: "normal", skill: "针刺外皮", guardian: -1,
        guarded: false, mpDamage: 0, effect: 0, shownDamage: undefined, recoil: undefined }, a, t, now, hitSe);
    }
  }`
	if out := replaceClientScript(battle, end, patched); out != nil {
		return out
	}
	return battle
}
