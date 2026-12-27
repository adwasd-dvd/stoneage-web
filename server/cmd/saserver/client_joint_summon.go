package main

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
)

// jointSummonEdits is the #2751 change to client/src/battle.ts, as built.
var jointSummonEdits = []string{
	`          fighters = new Map                 ();
`, `          fighters = new Map                 ();
  // 已收到、还排着队没登场的宠物（petout）：下一回合可能先到，合击要认得他，不能当成缺席或同格原来那只
          coming = new Map                 ();
`,
	`        const n = new Fighter(f);
        const off = f.slot < 10 ? 400 : -400;
        steps.push(this.waitStep(400, (now) => { this.popup(a, now, { icon: CG.ICON_GO }); }));
        steps.push(this.waitStep(1, () => { n.x = n.homeX + off; n.y = n.homeY + off; this.fighters.set(f.slot, n); }));
`, `        const n = new Fighter(f);
        this.coming.set(f.slot, n);
        const off = f.slot < 10 ? 400 : -400;
        steps.push(this.waitStep(400, (now) => { this.popup(a, now, { icon: CG.ICON_GO }); }));
        steps.push(this.waitStep(1, () => { n.x = n.homeX + off; n.y = n.homeY + off; this.fighters.set(f.slot, n); if (this.coming.get(f.slot) === n) this.coming.delete(f.slot); }));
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
// other client gets nil, also when it was patchJointCombo that refused it.
func patchJointSummon(battle []byte) []byte {
	// As in patchJointCombo, only a backslash can hide a name from the checks.
	// "coming" is new with this patch: a client that has one is patched, half
	// patched, or uses the name for something else.
	if bytes.IndexByte(battle, '\\') >= 0 || bytes.Contains(battle, []byte("coming")) {
		return nil
	}
	if recoil := patchJointRecoil(battle); recoil != nil {
		battle = recoil
	}
	if !slices.ContainsFunc(jointPlaybacks(battle), func(parts []string) bool { return onlyJoint(string(battle), parts) }) {
		return nil
	}
	return replaceClientScript(battle, jointSummonEdits...)
}

// jointImport finds the line that imports the helpers in an H5 build, whole:
// only the stamp client/build.mjs gives it, a time in base 36, may differ. It
// counts only at the top of the file, below nothing but blank lines, "//"
// comments and imports of names, a line each. None of those can open a block
// comment or a template, so there the line is code. After anything else it may
// not be, and the client is one the patch does not know.
var jointImport = regexp.MustCompile(`\A(?:(?: *|//[^\n\r\x{2028}\x{2029}]*|import \{[\w$, ]*\} from "[^"\n]*";)\n)*` +
	`(import \{ NOT_SUMMED, jointRunner, jointTotals,                 \} from "\./joint\.js\?v=[0-9a-z]+";)\n`)

// jointPlaybacks lists the parts of the two playbacks the patch knows, whole:
// the one patchJointCombo adds to v0.2.3, taken from what it adds, and, if
// battle imports the helpers, that of the H5 builds, which differs in types,
// one comment and that import.
func jointPlaybacks(battle []byte) [][]string {
	const attack = "  /** 攻击（含连击、反击、守护）："
	added := string(patchJointCombo([]byte(clientComboLoop + "\x00" + attack)))
	grouping, rest, _ := strings.Cut(added, "\x00")
	steps, helpers, _ := strings.Cut(rest, attack+"\n")
	known := [][]string{{grouping, steps, helpers}}
	if found := jointImport.FindSubmatch(battle); found != nil {
		known = append(known, []string{
			strings.Replace(grouping, "原版 ATT_SYNCHRONOUS 的演出", "几个人一起冲到同一个目标面前，依次出手，再一起走回去", 1),
			string(patchJointRecoil(clientJointStepsOld)),
			string(found[1]),
		})
	}
	return known
}

// onlyJoint reports whether battle has each of the parts, and nothing about
// joints beside them: no second method, call, grouping or helper.
func onlyJoint(battle string, parts []string) bool {
	for _, part := range parts {
		before, after, found := strings.Cut(battle, part)
		if !found {
			return false
		}
		battle = before + "\n" + after
	}
	return !strings.Contains(battle, "joint") && !strings.Contains(battle, clientComboLoop)
}
