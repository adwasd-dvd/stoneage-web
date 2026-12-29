package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"sa/server/internal/proto"
)

func TestClientProfessionBattleSeams(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_CLIENT")
	if dir == "" {
		t.Skip("set the shipped client directory")
	}
	testClientProfessionBattleSeams(t, dir)
}

func TestClientProfessionNewBuildSeams(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node is needed for the client build")
	}
	if err := exec.Command(node, "-e", `if (!require("node:module").stripTypeScriptTypes) process.exit(1)`).Run(); err != nil {
		t.Skip("Node does not support the client build")
	}
	source := filepath.Join("..", "..", "..", "client")
	if _, err := os.Stat(filepath.Join(source, "build.mjs")); os.IsNotExist(err) {
		t.Skip("client source is not in this checkout")
	}
	dir := t.TempDir()
	if err := os.CopyFS(filepath.Join(dir, "src"), os.DirFS(filepath.Join(source, "src"))); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"build.mjs", "index.html"} {
		body, err := os.ReadFile(filepath.Join(source, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if output, err := exec.Command(node, filepath.Join(dir, "build.mjs")).CombinedOutput(); err != nil {
		t.Fatalf("new client build failed: %v\n%s", err, output)
	}
	battlePath := filepath.Join(dir, "dist", "battle.js")
	battle, err := os.ReadFile(battlePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("generated", func(t *testing.T) { testClientProfessionBattleSeams(t, dir) })
	t.Run("generated battle assist", func(t *testing.T) {
		testClientTransportAndDayPhase(t, dir, true)
		testClientAssistBattlePolicy(t, dir)
	})
	t.Run("mixed-party battle handoff", func(t *testing.T) {
		files := os.DirFS(dir)
		handler := clientFieldCompatibility(http.FileServerFS(files), files)
		main := httptest.NewRecorder()
		handler.ServeHTTP(main, httptest.NewRequest(http.MethodGet, "/dist/main.js", nil))
		if main.Code != http.StatusOK {
			t.Fatalf("GET main.js: %d", main.Code)
		}
		builtBattle, err := filepath.Abs(battlePath)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(node, "client_compat/battle_handoff.mjs", builtBattle)
		cmd.Stdin = main.Body
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("battle handoff: %v\n%s", err, output)
		}
	})
	t.Run("legacy PetOut marker", func(t *testing.T) {
		legacy := replaceClientScript(battle, `rideMaxHp: 0, fallSprite: 0, pet: true };`,
			`rideMaxHp: 0, fallSprite: 0 };`)
		if legacy == nil {
			t.Fatal("missing native PetOut marker")
		}
		if err := os.WriteFile(battlePath, legacy, 0600); err != nil {
			t.Fatal(err)
		}
		testClientProfessionBattleSeams(t, dir)
	})
	t.Run("with assisted battle pet snapshot", func(t *testing.T) {
		afterAssist := replaceClientScript(battle, `atk: pet.info.atk, skills: pet.info.skills`,
			`atk: pet.info.atk, loyalty: pet.info.loyalty, skills: pet.info.skills`)
		if afterAssist == nil {
			t.Fatal("missing assisted battle pet snapshot")
		}
		if err := os.WriteFile(battlePath, afterAssist, 0600); err != nil {
			t.Fatal(err)
		}
		testClientProfessionBattleSeams(t, dir)
		withProfession := patchProfessionBattle(afterAssist)
		if !strings.Contains(string(withProfession), `loyalty: pet.info.loyalty, skills: pet.info.skills.filter`) {
			t.Fatal("profession patch removed the assisted battle loyalty field")
		}
	})
}

func testClientProfessionBattleSeams(t *testing.T, dir string) {
	t.Helper()
	files := os.DirFS(dir)
	handler := clientFieldCompatibility(http.FileServerFS(files), files)
	battle := httptest.NewRecorder()
	handler.ServeHTTP(battle, httptest.NewRequest(http.MethodGet, "/dist/battle.js", nil))
	dependency := regexp.MustCompile(`profession_battle\.js\?v=([A-Za-z0-9]+)`).FindString(battle.Body.String())
	if battle.Code != 200 || dependency == "" || !strings.Contains(battle.Body.String(), `if (this.professionPick && m.magicTarget !== M_ALLMYSIDE && m.magicTarget !== M_OTHER && side(s) === mine) return false;`) ||
		!strings.Contains(battle.Body.String(), `case "profession_boundary":`) || !strings.Contains(battle.Body.String(), `ELEM[a.f.boundary] + "结界"`) ||
		!strings.Contains(battle.Body.String(), "syncProfessionBattleMP(this, m)") ||
		!strings.Contains(battle.Body.String(), `case "feint":`) || !strings.Contains(battle.Body.String(), "if (e.stat === 1)") ||
		!strings.Contains(battle.Body.String(), `case "trap": {`) || !strings.Contains(battle.Body.String(), "a.rideHp = e.rideHp;") ||
		!strings.Contains(battle.Body.String(), `case "parry":`) || !strings.Contains(battle.Body.String(), "this.animOnce(readyEffect, a.x - 8, a.y - 51, now)") ||
		!strings.Contains(battle.Body.String(), `"挑拨"`) ||
		!strings.Contains(battle.Body.String(), `19: "灼烧", 20: "霜冻", 21: "电击", 22: "火附体", 23: "冰附体", 24: "雷附体"`) ||
		!strings.Contains(battle.Body.String(), `11: "水附体", 12: "冰箭降敏", 13: "嗜血蛊", 14: "恐惧"`) ||
		!strings.Contains(battle.Body.String(), `if (this.professionCharging) {`) ||
		!strings.Contains(battle.Body.String(), `!this.petSkillForgotten(s.slot)`) ||
		!strings.Contains(battle.Body.String(), `pet.info.skills.filter((skill) => !this.petSkillForgotten(skill.slot))`) ||
		!strings.Contains(battle.Body.String(), `if (this.professionPick?.targetMode === 12) return this.fighters.get(s)?.f.pet === true;`) ||
		!strings.Contains(battle.Body.String(), `rideMaxHp: 0, fallSprite: 0, pet: true`) ||
		!strings.Contains(battle.Body.String(), `if (t !== previousTarget) steps.push(this.walkStep(a, () => front(t)));`) ||
		!strings.Contains(battle.Body.String(), `if (first.effect) this.animOnce(first.effect, a.x, a.y - 48, now);`) ||
		!strings.Contains(battle.Body.String(), "if (e.fall) a.f.sprite = a.f.fallSprite;") {
		t.Fatal("the shipped battle client did not receive the skill menu and command changes")
	}
	for path, marker := range map[string]string{
		"/dist/main.js":  `t: "ProfessionFieldUse"`,
		"/dist/menus.js": `professionFieldWindow(this, FONT)`,
	} {
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, path, nil))
		if resp.Code != 200 || !strings.Contains(resp.Body.String(), marker) {
			t.Fatalf("the shipped field client did not receive %s", marker)
		}
	}
	module := httptest.NewRecorder()
	handler.ServeHTTP(module, httptest.NewRequest(http.MethodGet, "/dist/"+dependency, nil))
	if module.Code != 200 || !strings.Contains(module.Body.String(), "export function professionMenu") {
		t.Fatal("missing versioned profession module")
	}
	if node, err := exec.LookPath("node"); err == nil {
		js := filepath.Join(t.TempDir(), "battle.mjs")
		if err := os.WriteFile(js, battle.Body.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		if output, err := exec.Command(node, "--check", js).CombinedOutput(); err != nil {
			t.Fatalf("patched battle script has a syntax error: %v\n%s", err, output)
		}
		profession := filepath.Join(filepath.Dir(js), "profession.mjs")
		if err := os.WriteFile(profession, module.Body.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		const exercise = `
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { pathToFileURL } from "node:url";
const {professionFieldWindow, professionMenu, syncProfessionBattleMP} = await import(pathToFileURL(process.argv[1]));
const f = {mp: 6};
const battle = {
  me: 0, fighters: new Map([[0, f]]), queue: [], waitStep: (_, fn) => fn,
  professionSkills: [{name: "连环攻击", mp: 7}], professionPage: null, professionPick: null,
  offButtons() { this.professionPage = null; this.professionPick = null; this.selecting = false; }
};
let hit = "battle-profession";
const ui = {mouse: {}, text: (_, __, ___, ____, id) => id === hit, window() {}, hovered: () => false};
assert.equal(professionMenu(battle, ui, {}), true);
assert.equal(battle.professionPage, 0);
hit = "profession-pick-0";
professionMenu(battle, ui, {});
assert.equal(battle.professionPick, null);
f.mp = 7;
assert.equal(professionMenu(battle, ui, {}), true);
assert.equal(battle.professionPick.name, "连环攻击");
assert.equal(battle.selecting, true);
assert.equal(battle.professionPage, null);
syncProfessionBattleMP(battle, {self: {professionCharging: true, petForgotten: 6}});
assert.equal(battle.professionCharging, true);
assert.equal(battle.forgottenPetSkills, 6);
assert.equal(f.mp, 7);
battle.queue.shift()();
assert.equal(f.mp, 0);
syncProfessionBattleMP(battle, {});
assert.equal(battle.professionCharging, false);
assert.equal(battle.forgottenPetSkills, 0);
battle.professionSkills = [];
hit = "battle-profession";
assert.equal(professionMenu(battle, ui, {}), false);
const sent = [];
battle.offButtons();
battle.host = {send: (...args) => sent.push(args)};
battle.afterPlayer = (kind) => sent.push(kind);
// Profession 34 (舍已为友) submits the acting slot directly on either side.
for (const me of [2, 12]) {
  const actor = {mp: 4};
  const commands = [];
  const guard = {
    me, fighters: new Map([[me, actor]]), offButtons: battle.offButtons,
    professionSkills: [{slot: 0, name: "舍已为友", mp: 5, selfTarget: true}],
    host: {send: (...args) => commands.push(args)},
    afterPlayer: kind => commands.push(kind)
  };
  guard.offButtons();
  hit = "battle-profession";
  professionMenu(guard, ui, {});
  hit = "profession-pick-0";
  professionMenu(guard, ui, {});
  assert.deepEqual(commands, []);
  assert.equal(guard.professionPage, 0);
  assert.equal(guard.professionPick, null);
  actor.mp = 5;
  professionMenu(guard, ui, {});
  assert.deepEqual(commands, [["profession", me, 0], "profession"]);
  assert.equal(guard.selecting, false);
}
hit = "battle-profession";
battle.professionSkills = [{slot: 4, name: "能量聚集", mp: 10, selfTarget: true}];
f.mp = 20;
professionMenu(battle, ui, {});
hit = "profession-pick-4";
professionMenu(battle, ui, {});
assert.deepEqual(sent, [["profession", 0, 4], "profession"]);
// Skill 41 uses the patched client's row selection, including its
// non-sequential wire IDs. Exercise each row from the opposing side.
{
  const source = readFileSync(process.argv[3], "utf8");
  const modes = source.match(/const M_MYSELF\s*=[^;]+;/)[0];
  const pick = source.match(/^\s*chooseTarget\([^]*?^  \}/m)[0];
  battle.chooseTarget = Function("FONT", modes + " return ({" + pick + "}).chooseTarget;")({});
  battle.host.ui = ui;
  ui.hitBox = () => false;
  ui.clicked = id => id === hit;
  const original = battle.fighters;
  battle.fighters = new Map();
  for (const slot of [0, 5, 10, 15]) {
    battle.fighters.set(slot, {mp: 28, f: {slot, pet: slot === 5 || slot === 15}, rect: [0, 0, 20, 20]});
  }
  battle.professionSkills = [{slot: 6, name: "回旋攻击", mp: 28, targetMode: 10}];
  for (const [me, target, row] of [[0, 10, 23], [0, 15, 24], [10, 5, 25], [10, 0, 26]]) {
    battle.sent = false;
    battle.me = me;
    sent.length = 0;
    // Current H5 filtering only. The server accepts allied rows (#567).
    for (hit of ["battle-profession", "profession-pick-6", "mt-" + me, "mt-" + (me + 5)]) {
      professionMenu(battle, ui, {});
      assert.deepEqual(sent, []);
    }
    hit = "mt-" + target;
    battle.fighters.get(target).dead = true;
    professionMenu(battle, ui, {});
    assert.deepEqual(sent, []);
    battle.fighters.get(target).dead = false;
    assert.equal(professionMenu(battle, ui, {}), true);
    assert.deepEqual(sent, [["profession", row, 6], "profession"]);
  }
  battle.fighters = original;
  sent.length = 0;
}
battle.fighters.set(10, f);
battle.sent = false;
battle.professionSkills = [{slot: 1, name: "号召自然", mp: 50, targetMode: 2}];
f.mp = 50;
hit = "battle-profession";
professionMenu(battle, ui, {});
hit = "profession-pick-1";
professionMenu(battle, ui, {});
battle.chooseTarget = (mode, dead, onPick) => {
  assert.equal(mode, 2);
  assert.equal(dead, false);
  onPick(21);
};
hit = "";
assert.equal(professionMenu(battle, ui, {}), true);
assert.deepEqual(sent, [["profession", 21, 1], "profession"]);
// Exercise the patched target filter with simulated clicks. Hunter 55
// omits the default mode and rejects allies. Hunter 58 accepts a live
// allied pet even though the server applies the effect to the caster.
const source = readFileSync(process.argv[3], "utf8");
const modes = source.match(/const M_MYSELF\s*=[^;]+;/)[0];
const pick = source.match(/^\s*chooseTarget\([^]*?^  \}/m)[0];
battle.chooseTarget = Function("FONT", modes + " return ({" + pick + "}).chooseTarget;")({});
battle.me = 0;
battle.host.ui = ui;
ui.hitBox = () => false;
ui.clicked = id => id === hit;
for (const slot of [0, 5, 10, 15]) {
  battle.fighters.set(slot, {f: {slot, pet: slot === 5 || slot === 15}, rect: [0, 0, 20, 20]});
}
const caster = battle.fighters.get(0);
const [craft, supply, enrage] = JSON.parse(process.argv[2]);
for (const [skill, target, remaining] of [[craft, 10, 5], [supply, 5, 10], [enrage, 5, 17], [enrage, 15, 17]]) {
  sent.length = 0;
  battle.sent = false;
  battle.professionSkills = [skill];
  caster.mp = 30;
  for (hit of ["battle-profession", "profession-pick-0"]) professionMenu(battle, ui, {});
  assert.equal(battle.professionPick.name, skill.name);
  // Hunter 57 accepts live pets on either side, never their owners.
  const pet = battle.fighters.get(skill === enrage ? target : 5);
  pet.dead = skill !== craft;
  for (const rejected of skill === enrage ? [0, 10, target] : [5]) {
    hit = "mt-" + rejected;
    professionMenu(battle, ui, {});
    assert.deepEqual(sent, [], skill.name + " accepted slot " + rejected);
  }
  pet.dead = false;
  hit = "mt-" + target;
  professionMenu(battle, ui, {});
  assert.deepEqual(sent, [["profession", target, 0], "profession"]);
  syncProfessionBattleMP(battle, {self: {mp: remaining}});
  assert.equal(caster.mp, 30);
  battle.queue.shift()();
  assert.equal(caster.mp, remaining);
}
// Chaos (42) selects the first enemy. Subsequent hits are server-side.
for (const [me, target] of [[0, 10], [10, 0]]) {
  sent.length = 0;
  battle.offButtons();
  battle.sent = false;
  battle.me = me;
  battle.professionSkills = [{slot: 0, name: "混乱攻击", mp: 28}];
  const actor = battle.fighters.get(me);
  actor.mp = 27;
  for (hit of ["battle-profession", "profession-pick-0"]) professionMenu(battle, ui, {});
  assert.equal(battle.professionPage, 0);
  assert.equal(battle.professionPick, null);
  assert.deepEqual(sent, []);
  actor.mp = 28;
  hit = "profession-pick-0";
  professionMenu(battle, ui, {});
  assert.equal(battle.professionPick.name, "混乱攻击");
  for (const rejected of [me, me + 5]) {
    hit = "mt-" + rejected;
    professionMenu(battle, ui, {});
    assert.deepEqual(sent, []);
  }
  hit = "mt-" + target;
  professionMenu(battle, ui, {});
  assert.deepEqual(sent, [["profession", target, 0], "profession"]);
}
const fieldCommands = [];
const menu = {
  ui, rects: [], statusPage: 2,
  host: {
    status: {mp: 12, professionFieldSkills: [{slot: 3, name: "追寻敌踪", mp: 13}]},
    professionFieldUse(slot) { fieldCommands.push(slot); },
    uiSe() {},
  },
};
hit = "st-profession-use-3";
professionFieldWindow(menu, {});
assert.deepEqual(fieldCommands, []);
menu.host.status.mp = 13;
professionFieldWindow(menu, {});
assert.deepEqual(fieldCommands, [3]);
hit = "st-profession-back";
professionFieldWindow(menu, {});
assert.equal(menu.statusPage, 0);

// Through attack sends the clicked fighter slot.
// The server expands that slot to both ranks and also accepts allies (#567).
{
  const {readFileSync} = await import("node:fs");
  const source = readFileSync(new URL("battle.mjs", pathToFileURL(process.argv[1])), "utf8");
  const modes = source.match(/const M_MYSELF\s*=[^;]+;/)[0];
  const pick = source.match(/^\s*chooseTarget\([^]*?^  \}/m)[0];
  battle.chooseTarget = Function("FONT", modes + " return ({" + pick + "}).chooseTarget;")({});
  battle.host.ui = ui;
  ui.hitBox = () => false;
  ui.clicked = id => id === hit;
  battle.fighters = new Map();
  for (const slot of [0, 2, 7, 10, 12, 17]) {
    battle.fighters.set(slot, {f: {slot}, rect: [0, 0, 20, 20]});
  }
  battle.professionSkills = [{name: "贯穿攻击", mp: 21}];
  for (const [me, target] of [[0, 12], [0, 17], [10, 2], [10, 7]]) {
    sent.length = 0;
    battle.offButtons();
    battle.sent = false;
    battle.me = me;
    const actor = battle.fighters.get(me);
    actor.mp = 20;
    for (hit of ["battle-profession", "profession-pick-0"]) professionMenu(battle, ui, {});
    assert.equal(battle.professionPick, null);
    actor.mp = 21;
    professionMenu(battle, ui, {});
    assert.equal(battle.professionPick.name, "贯穿攻击");
    // Current H5 filtering, independent of server eligibility.
    for (hit of ["mt-" + me, "mt-" + (me + 2), "mt-" + (me + 7)]) {
      professionMenu(battle, ui, {});
      assert.deepEqual(sent, []);
    }
    hit = "mt-" + target;
    professionMenu(battle, ui, {});
    assert.deepEqual(sent, [["profession", target, 0], "profession"]);
  }
}

`
		hunter, err := json.Marshal([]proto.ProfessionBattleSkill{
			{Name: "加工", Mp: 25},
			{Name: "自给自足", Mp: 20, TargetMode: 1},
			{Name: "激怒宠物", Mp: 13, TargetMode: 12},
		})
		if err != nil {
			t.Fatal(err)
		}
		if output, err := exec.Command(node, "--input-type=module", "-e", exercise, profession, string(hunter), js).CombinedOutput(); err != nil {
			t.Fatalf("profession menu behavior failed: %v\n%s", err, output)
		}
	}
}

// A client/src/battle.ts that professionClients does not list would lose the
// professions in battle, unseen.
func TestClientProfessionKnowsThisBuild(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node is needed for the client check")
	}
	withGeneratedClient(t, node, func(t *testing.T, _, dir string) {
		client, err := os.ReadFile(filepath.Join(dir, "dist", "battle.js"))
		if err != nil {
			t.Fatal(err)
		}
		if digest := professionClientDigest(client); professionClients[digest] == "" {
			t.Fatalf("client/src/battle.ts is new; add its commit to professionClients:\n\t%q: \"\",", digest)
		}
	})
}

// The official releases that had the professions before the list was there must
// keep them (#2774). Their battle.js is not in the repository: these are its
// digests, equal for the linux, windows and darwin packages, whose raw files
// differ in the stamps. To play one, point STONEAGE_TEST_CLIENT at its client.
func TestClientProfessionKnowsTheReleases(t *testing.T) {
	for release, digest := range map[string]string{
		"v0.2.1 and v0.2.2": "2db6730cf9aa60ceb63aa99f2bfc43ea5abc4cbb053bb008b2a20d32df842449",
		"v0.2.3":            "d5e7a810ff3e89c227a94bf5856f7513d6908a9117ce337230be7a61804e516f",
		"v0.2.4":            "14d7bd30c2e7ed4f7a94c783e900d75f9ef41f6540f0bd58e9fe20dd3488b189",
	} {
		if professionClients[digest] == "" {
			t.Errorf("%s is not in professionClients: it would lose the professions in battle", release)
		}
	}
}

func swapOnce(t *testing.T, src, old, new string) string {
	t.Helper()
	if strings.Count(src, old) != 1 {
		t.Fatalf("%q is not there once", old)
	}
	return strings.Replace(src, old, new, 1)
}

// attackStepsOf is the whole method attackSteps of a client.
func attackStepsOf(client string) string {
	method := client[strings.Index(client, "          attackSteps("):]
	return method[:strings.Index(method, "\n  }\n")+len("\n  }\n")]
}

// strikeOutOfReach is client twice, with one declaration of attackSteps in a
// block of its own and its other uses going by a name that is still in reach:
// the first target, then the walk to a target. Either plays as it did, but not
// with the profession patch: that reads the name that is out of reach.
func strikeOutOfReach(t *testing.T, client, lookup string) (target, walk string) {
	t.Helper()
	method := attackStepsOf(client)
	scoped := func(part, keep, use, instead string) string {
		t.Helper()
		body := strings.ReplaceAll(method, use, instead)
		return swapOnce(t, client, method, swapOnce(t, body, part, "    let entry;\n    {\n"+part+"      "+keep+"\n    }\n"))
	}
	front := method[strings.Index(method, "    const front = ("):]
	front = front[:strings.Index(front, "\n    };\n")+len("\n    };\n")]
	return scoped("    const t0 = "+lookup+"(first.target);\n    if (!t0) return [];\n", "entry = t0;", "front(t0)", "front(entry)"),
		scoped(front, "entry = front;", "front(t", "entry(t")
}

// The walk between the targets of one striker is declared before the loop of
// attackSteps and read inside it. Both must land there, in code that can reach
// what they use, or the whole patch must stay out: a client with the reads alone
// stops at the first strike (reviews of #2774). A client that looks its fighters up either way counts, and
// each variant is served through the whole layer and played.
func TestClientProfessionStrikeSeam(t *testing.T) {
	const (
		class = "export class BattleScreen {\n"
		loop  = "    for (const e of group) {\n"
		skip  = "      if (!t) continue;\n"
		guard = "      const g = e.guardian"
	)
	check := func(t *testing.T, node, dir, client, lookup string) {
		head := loop + "      const t = " + lookup + "(e.target);\n"
		seam := head + skip + guard
		if strings.Count(client, seam) != 1 {
			t.Fatalf("the client has no single loop over the targets with %s", lookup)
		}
		swap := func(src, old, new string) string {
			t.Helper()
			return swapOnce(t, src, old, new)
		}
		// The loop, no longer to the byte, and a copy of its parts elsewhere.
		spaced := swap(client, head, strings.Replace(head, "const t =", "const t  =", 1))
		remark := func(src, text string) string { return swap(src, class, "/*\n"+text+"\n*/\n"+class) }
		unused := func(src, text string) string {
			return swap(src, class, "function unused(group, t0, fighters) {\n"+text+" >= 0;\n    }\n}\n"+class)
		}
		start := client[strings.Index(client, "          attackSteps("):]
		start = start[:strings.Index(start, "\n")+1]
		// The method whole, and the client with it written another way.
		method := attackStepsOf(client)
		moved := swap(client, method, "  "+strings.ReplaceAll(strings.TrimSuffix(method, "\n"), "\n", "\n  ")+"\n")
		noTarget, noWalk := strikeOutOfReach(t, client, lookup)
		for name, v := range map[string]struct {
			client string
			taught bool
		}{
			"as built":                               {client, true},
			"one more comment":                       {swap(client, class, class+"  // held\n"), false},
			"another space":                          {spaced, false},
			"the loop in a comment":                  {remark(spaced, head), false},
			"the loop in another function":           {unused(spaced, head+guard), false},
			"the reads in a comment":                 {remark(swap(client, skip+guard, skip+"      const g  = e.guardian"), skip+guard), false},
			"both parts in a comment":                {remark(spaced, seam), false},
			"both parts in another function":         {unused(spaced, seam), false},
			"both parts commented out in place":      {swap(client, seam, "    /*\n"+seam+" */\n"+strings.Replace(seam, "const t =", "const t  =", 1)), false},
			"both parts in the text of a template":   {swap(client, seam, "    void `\n"+seam+"`;\n"+strings.Replace(seam, "const t =", "const t  =", 1)), false},
			"both parts in another method":           {swap(spaced, start, "          unused(group, t0, front) {\n"+seam+" >= 0;\n    }\n  }\n\n"+start), false},
			"both parts in the method after":         {swap(spaced, "  /** 原版 radar", "          unused(group, t0, front) {\n"+seam+" >= 0;\n    }\n  }\n\n  /** 原版 radar"), false},
			"the loop in a method of its own":        {swap(client, head, "    return this.unused(a, group, steps, first, t0, front);\n  }\n\n          unused(a, group, steps, first, t0, front) {\n"+head), false},
			"a second one that looks up another way": {remark(client, strings.Replace(seam, lookup, map[string]string{"this.who": "this.fighters.get", "this.fighters.get": "this.who"}[lookup], 1)), false},
			"the first target under another name":    {strings.NewReplacer("const t0 = "+lookup+"(first.target);\n    if (!t0)", "const tt = "+lookup+"(first.target);\n    if (!tt)", "front(t0)", "front(tt)").Replace(client), false},
			// The same text, where what it reads is out of reach: t0 stops the turn
			// as it is queued, front only as the second walk plays.
			"the first target in a block":     {noTarget, false},
			"the walk to a target in a block": {noWalk, false},
			// The whole method, to the byte, where it never runs.
			"the method in a comment":     {swap(moved, class, "/*\n"+method+"*/\n"+class), false},
			"the method in a template":    {swap(moved, class, "void String.raw`\n"+method+"`;\n"+class), false},
			"the method in another class": {swap(moved, class, "class Unused {\n"+method+"}\n"+class), false},
		} {
			t.Run(name, func(t *testing.T) {
				if (v.client == client) != v.taught {
					t.Fatal("the change does not apply")
				}
				served := serveBattle(t, dir, v.client)
				for _, mark := range []string{"let previousTarget = t0;", "previousTarget = t;", "syncProfessionBattleMP(this, m);", "this.professionCharging = false;", `case "profession_boundary":`} {
					if strings.Contains(served, mark) != v.taught {
						t.Errorf("%q served: %t, want %t", mark, !v.taught, v.taught)
					}
				}
				own := t.TempDir()
				if err := os.CopyFS(filepath.Join(own, "dist"), os.DirFS(filepath.Join(dir, "dist"))); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(own, "dist", "battle.js"), []byte(v.client), 0600); err != nil {
					t.Fatal(err)
				}
				runJointComboHarness(t, node, own, "client_compat/battle_profession_strike.mjs")
			})
		}
	}
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		client, err := os.ReadFile(filepath.Join(dir, "dist", "battle.js"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(t.Name(), "/shipped") {
			check(t, node, dir, string(client), "this.fighters.get")
			return
		}
		check(t, node, dir, string(client), "this.who")
		t.Run("before the lookup changed", func(t *testing.T) { check(t, node, dir, lastSummonBuild(t, node, dir), "this.fighters.get") })
	})
}
