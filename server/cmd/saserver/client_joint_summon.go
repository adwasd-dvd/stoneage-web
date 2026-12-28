package main

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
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

// patchJointSummon teaches a client that jointClientKnown vouches for what
// client/src/battle.ts does since #2751. A turn can arrive while the summons of
// the one before still wait to play, so a combo looks for the pets in them
// first. And when nobody in a combo can be shown, the mount HP of a last strike
// that was mirrored or trapped is the striker's: it stays off a target that
// took no damage.
func patchJointSummon(battle []byte) []byte {
	return replaceClientScript(battle, jointSummonEdits...)
}

// jointClients are the clients without #2751, by the SHA-256 of battle.js in
// the form jointClientKnown brings it to: the official one, and the H5 builds by
// the commits that wrote them. The list is closed: every build of
// client/src/battle.ts from now on has the change. Do not add a client that
// was put together for a test.
var jointClients = map[string]string{
	"1d70016076ad774104918a68f31def5420aed06c92a7079cb1889450652945e0": "v0.2.3",
	"ec6c6353c93200f57e74dea094236aa131ec63cefbfe046bb36aef3118128a25": "3bc622a5",
	"a77505021e8ae25df30c90ef13bfcc3ac472f36b4a2df6ca0eaaddf7282c0991": "64d277ee, 097c3cc6",
	"2a9293633c74c669e127f89c984b251037c0a25932fc3576fc5756e4e615ecff": "0ed79e82",
	"fdd1ae233109a75c8c57ed486f0e636c8a1e757c1d5831ac0f005420b581c64d": "4c2c03d8",
	"1eec5da6a489e6ded925811407d36f16cf915339daa4ed3b65e29289d2643d10": "d111439f",
	"063b6c25c720fca1a490e7e0a36e1a004fa6b7e681360c0a41e9658cfe3ac573": "0d94b16e",
	"bef0af7e31f5c35aa7a42e16c2c769846f352f7b47621e6471d5f9820ed42a1c": "ad901f62",
	"622a89aabfeff34376f801d5f4a95cdfe6d8ea51a2a55594a79d68a53e5cd0c7": "1e757578",
	"949ebce2a8f2b001fcade16a7f9899ba1aad1c157b21c7fd523e4a848cf8191a": "2acd8823 to a89d3c3d",
}

// jointClientKnown reports whether dist/battle.js, as the client has it on
// disk, is one of jointClients. The five edits only work together: a field that
// lands in a comment, with the summons that use it in code, stops the battle at
// the first pet called out. Whether a line runs cannot be told from the line,
// so the file has to be one that was read and played as a whole. Two things may
// differ: the stamps client/build.mjs puts on imports, and what jointImport
// lets stand above the import of the helpers. patchJointCombo comes first, for
// it makes one client of those that differ in the joint playback alone.
func jointClientKnown(source []byte) bool {
	if joint := patchJointCombo(source); joint != nil {
		source = joint
	}
	if top := jointImport.FindSubmatchIndex(source); top != nil {
		source = source[top[2]:]
	}
	sum := sha256.Sum256(jointStamp.ReplaceAll(source, []byte(`$1"`)))
	return jointClients[hex.EncodeToString(sum[:])] != ""
}

// jointStamp is the stamp of an import, a time in base 36.
var jointStamp = regexp.MustCompile(`(?m)^(import \{[^{}"'\n]*\} from "\./\w+\.js)\?v=[0-9a-z]+"`)

// jointImport finds the line that imports the helpers in an H5 build, whole. It
// counts only at the top of the file, below nothing but blank lines, "//"
// comments and imports of names, a line each. None of those can open a block
// comment or a template, so there the line is code.
var jointImport = regexp.MustCompile(`\A(?:(?: *|//[^\n\r\x{2028}\x{2029}]*|import \{[\w$, ]*\} from "[^"\n]*";)\n)*` +
	`(import \{ NOT_SUMMED, jointRunner, jointTotals,                 \} from "\./joint\.js\?v=[0-9a-z]+";)\n`)
