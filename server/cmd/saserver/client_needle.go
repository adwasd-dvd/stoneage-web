package main

import (
	"bytes"
	"regexp"
)

// needleHit is the method that settles a hit: applyHit itself, or the
// applyHitNative that the STW layer moves its body to.
var needleHit = regexp.MustCompile(`(?m)^ *applyHit(?:Native)?\(e *, t *, a *, now *, hitSe(?: = damageSe\(a\.hitMarker\))?(?:, shownDamage(?: = e\.damage)?)?\) \{$`)

// v0.2.3 passes nested recoil through JSON but lacks both the defaults for
// NeedleRecoil and BattleScreen.applyHit's return hit (client/src/battle.ts).
// The added hit reuses the method's hitSe, so it is only added when the closing
// block ends a method with that parameter. Any other client keeps its own playback.
func patchNeedleRecoil(battle []byte) []byte {
	if bytes.Contains(battle, []byte("recoil")) {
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
	out := replaceClientScript(battle, end, patched)
	if out == nil || !endsNeedleHit(battle[:bytes.Index(battle, []byte(end))+len(end)]) {
		return battle
	}
	return out
}

// endsNeedleHit reports whether the last brace of src closes the nearest
// needleHit before it, and not another method or a signature in a comment.
func endsNeedleHit(src []byte) bool {
	heads := needleHit.FindAllIndex(src, -1)
	if len(heads) == 0 {
		return false
	}
	body, depth := src[heads[len(heads)-1][1]-1:], 0
	if bytes.Contains(body, []byte("*/")) {
		return false // the signature may be commented out
	}
	for i, c := range body {
		switch c {
		case '{':
			depth++
		case '}':
			depth--
		}
		if depth == 0 {
			return i == len(body)-1
		}
	}
	return false
}
