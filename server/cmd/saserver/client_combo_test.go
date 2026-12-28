package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"sa/server/internal/proto"
)

func TestClientPlaysJointComboTogether(t *testing.T) {
	runServedBattleScript(t, "client_compat/battle_joint.mjs")
}

// runServedBattleScript runs a battle-screen harness against both client
// entries, each served through the compatibility layer.
func runServedBattleScript(t *testing.T, script string) {
	t.Helper()
	forEachClientEntry(t, func(t *testing.T, node, dir string) { runJointComboHarness(t, node, dir, script) })
}

// forEachClientEntry runs check on both client entries: the shipped v0.2.3
// client named by STONEAGE_TEST_CLIENT ("shipped") and the H5 build of
// client/src ("generated").
func forEachClientEntry(t *testing.T, check func(t *testing.T, node, dir string)) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node is needed for the client check")
	}
	if shipped := os.Getenv("STONEAGE_TEST_CLIENT"); shipped != "" {
		t.Run("shipped", func(t *testing.T) { check(t, node, shipped) })
	}
	withGeneratedClient(t, node, check)
}

func withGeneratedClient(t *testing.T, node string, check func(t *testing.T, node, dir string)) {
	t.Helper()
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
		t.Fatalf("client build failed: %v\n%s", err, output)
	}
	t.Run("generated", func(t *testing.T) { check(t, node, dir) })
}

// runJointComboHarness serves the client through the compatibility layer,
// writes the served modules next to the rest of its dist files and plays a
// combo turn with the served battle screen.
func runJointComboHarness(t *testing.T, node, dir, script string) {
	t.Helper()
	files := os.DirFS(dir)
	runServedHarness(t, node, dir, clientFieldCompatibility(http.FileServerFS(files), files), script)
}

// runServedHarness is runJointComboHarness for the client in dir as handler
// serves it.
func runServedHarness(t *testing.T, node, dir string, handler http.Handler, script string) {
	t.Helper()
	served := t.TempDir()
	if err := os.CopyFS(served, os.DirFS(filepath.Join(dir, "dist"))); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"main", "menus", "field", "fieldpanel", "battle", "aismart", "assist", "battle_recovery", "profession_battle"} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/dist/"+name+".js", nil))
		if res.Code != http.StatusOK {
			t.Fatalf("GET %s.js: status %d", name, res.Code)
		}
		if err := os.WriteFile(filepath.Join(served, name+".js"), res.Body.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(node, script, filepath.Join(served, "battle.js"))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", script, err, output)
	}
}

func TestJointComboPatchLeavesUnknownClientsAlone(t *testing.T) {
	if patchJointCombo([]byte("export class BattleScreen {}")) != nil {
		t.Fatal("a client without the native grouping must keep its own playback")
	}
}

// The v0.2.3 compatibility patch must schedule a combo exactly like the H5
// build: client_compat/joint.js is client/src/joint.ts without types, and the
// patched jointSteps is the type-stripped method from client/src/battle.ts.
func TestClientJointScriptMatchesSource(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node is needed for the client check")
	}
	source := filepath.Join("..", "..", "..", "client", "src")
	if _, err := os.Stat(filepath.Join(source, "joint.ts")); os.IsNotExist(err) {
		t.Skip("client source is not in this checkout")
	}
	strip := func(name string) string {
		out, err := exec.Command(node, "--no-warnings", "-e",
			`process.stdout.write(require("node:module").stripTypeScriptTypes(require("fs").readFileSync(process.argv[1], "utf8")))`,
			filepath.Join(source, name)).Output()
		if err != nil {
			t.Skipf("Node cannot strip TypeScript: %v", err)
		}
		return string(out)
	}
	if got := strip("joint.ts"); got != string(clientJointJS) {
		t.Fatal("client_compat/joint.js is out of date: regenerate it from client/src/joint.ts")
	}
	section := func(src string) string {
		start := strings.Index(src, "合击（原版 ATT_SYNCHRONOUS）")
		end := strings.Index(src, "/** 攻击（含连击、反击、守护）")
		if start < 0 || end < start {
			t.Fatal("jointSteps not found")
		}
		body := strings.Replace(src[start:end], "private jointSteps", "jointSteps", 1)
		return regexp.MustCompile(`\s+`).ReplaceAllString(body, "")
	}
	anchors := "      let j = i;\n      while (j < ev.length - 1 && ev[j].combo && ev[j + 1].actor === ev[i].actor) j++;\n  /** 攻击（含连击、反击、守护）："
	patched := patchJointCombo([]byte(anchors))
	if patched == nil {
		t.Fatal("the patch no longer applies to its own anchors")
	}
	// The #2751 change also needs the summons themselves; stand in for them.
	summons := jointSummonEdits[0] + jointPetOut
	patched = patchJointSummon(append([]byte(summons), patched...))
	if patched == nil {
		t.Fatal("the summon patch no longer applies to the joint playback")
	}
	if a, b := section(strip("battle.ts")), section(withAttackEdits(string(patched))); a != b {
		t.Fatalf("patched jointSteps differs from client/src/battle.ts:\nsource:  %s\npatched: %s", a, b)
	}
}

func TestClientNeedleRecoil(t *testing.T) {
	msg, err := proto.Encode(&proto.BattleTurn{Turn: 1, Events: []proto.BattleEvent{{
		Kind: "attack", Actor: 0, Target: 10, Guardian: -1, Result: "normal", Damage: 12, PetDamage: 16, HP: 88, RideHp: 34, ActorHp: 90,
		Recoil: &proto.NeedleRecoil{Damage: 10, PetDamage: 4, Fall: true},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("NEEDLE_TURN", string(msg))
	runServedBattleScript(t, "client_compat/battle_needle.mjs")
}

// A combo strike before the last one must play its needle recoil too (#344).
func TestClientJointNeedleRecoil(t *testing.T) {
	runServedBattleScript(t, "client_compat/battle_joint_needle.mjs")
}

// A trapped strike before the last one must show the HP of the attacker's own
// mount, not the target's (#2727).
func TestClientJointTrapMount(t *testing.T) {
	runServedBattleScript(t, "client_compat/battle_joint_trap.mjs")
}

// jointPetOut is how every client brings in a pet called out in battle, and
// jointGrouping how one that plays combos picks their strikes, but for the end
// of a comment.
const (
	jointPetOut = `        const n = new Fighter(f);
        const off = f.slot < 10 ? 400 : -400;
        steps.push(this.waitStep(400, (now) => { this.popup(a, now, { icon: CG.ICON_GO }); }));
        steps.push(this.waitStep(1, () => { n.x = n.homeX + off; n.y = n.homeY + off; this.fighters.set(f.slot, n); }));
`
	jointGrouping = `      let j = i;
      if (ev[i].joint > 0 && ev[i].kind === "attack") {
        // 合击（BATTLE_Combo 的 BY 段）：%
        while (j < ev.length - 1 && ev[j + 1].joint === ev[i].joint) j++;
        this.queue.push(...this.jointSteps(ev.slice(i, j + 1)));
        i = j;
        continue;
      }
      while (j < ev.length - 1 && ev[j].combo && ev[j + 1].actor === ev[i].actor) j++;
`
)

// A combo must find the pets called out in a turn that has not played yet, and
// a trap's mount HP is never the target's (#2751).
func TestClientJointSummonedPets(t *testing.T) {
	runServedBattleScript(t, "client_compat/battle_joint_summon.mjs")
}

// The summon patch changes a client once, and only one it knows whole.
func TestJointSummonPatchGuards(t *testing.T) {
	// The rest of what those builds have for a combo: the helpers and the grouping.
	summons := "import { NOT_SUMMED, jointRunner, jointTotals,                 } from \"./joint.js?v=1\";\n" + jointSummonEdits[0] + jointPetOut +
		strings.Replace(jointGrouping, "%", "几个人一起冲到同一个目标面前，依次出手，再一起走回去", 1)
	for name, steps := range map[string]string{"7640 build": string(clientJointStepsOld), "before #2727": jointStepsBeforeTrap(t), "before #2751": string(patchJointRecoil(clientJointStepsOld))} {
		client := summons + steps + "}\n"
		once := patchJointSummon([]byte(client))
		if once == nil {
			t.Errorf("%s: the patch must apply", name)
			continue
		}
		for damaged, src := range map[string]string{
			"second pass":      string(once),
			"method twice":     client + steps,
			"no summons":       steps,
			"summons twice":    summons + client,
			"another lookup":   strings.Replace(client, "this.fighters.get(e.actor)", "this.find(e.actor)", 1),
			"another handover": strings.Replace(client, "this.fighters.set(f.slot, n);", "this.add(f.slot, n);", 1),
		} {
			if patchJointSummon([]byte(src)) != nil {
				t.Errorf("%s, %s: the client must be left alone", name, damaged)
			}
		}
	}
}

// battleFS is a client with another battle.js.
type battleFS struct {
	fs.FS
	battle string
}

func (c battleFS) Open(name string) (fs.File, error) {
	if name == "dist/battle.js" {
		return fstest.MapFS{name: {Data: []byte(c.battle)}}.Open(name)
	}
	return c.FS.Open(name)
}

// lastJointBuild is dist/battle.js as client/build.mjs writes it from the last
// client/src/battle.ts without #2751, that of a89d3c3d, with the generated
// client in dir around it. battle.ts moves on, and taking the edits out of a
// later one would give a client that never was.
func lastJointBuild(t *testing.T, node, dir string) string {
	t.Helper()
	source, err := os.ReadFile("testdata/battle_a89d3c3d.ts")
	if err != nil {
		t.Fatal(err)
	}
	last := t.TempDir()
	if err := os.CopyFS(last, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(last, "src", "battle.ts"), source, 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command(node, filepath.Join(last, "build.mjs")).CombinedOutput(); err != nil {
		t.Fatalf("build of the last client before #2751 failed: %v\n%s", err, output)
	}
	body, err := os.ReadFile(filepath.Join(last, "dist", "battle.js"))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// serveBattle returns battle.js of the client in dir after the whole
// compatibility layer, with battle in its place.
func serveBattle(t *testing.T, dir, battle string) string {
	t.Helper()
	files := battleFS{os.DirFS(dir), battle}
	res := httptest.NewRecorder()
	clientFieldCompatibility(http.FileServerFS(files), files).ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/dist/battle.js", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("GET battle.js: status %d", res.Code)
	}
	return res.Body.String()
}

// A client patchJointCombo refuses must not be changed by the summon patch
// that runs after it, and one with a "coming" of its own would lose its
// summons to it (#2751). Every client here goes through the whole layer.
func TestClientJointSummonKeepsUnknownClients(t *testing.T) {
	const (
		attack   = "  /** 攻击（含连击、反击、守护）："
		summoned = "        const n = new Fighter(f);\n"
		grouping = "      if (ev[i].joint > 0 && ev[i].kind === \"attack\") {\n"
	)
	member := func(text string) func(string) string {
		return func(src string) string { return strings.Replace(src, attack, "  "+text+"\n\n"+attack, 1) }
	}
	swap := func(old, new string) func(string) string {
		return func(src string) string { return strings.Replace(src, old, new, 1) }
	}
	changes := map[string]func(string) string{
		"second method":          member("jointSteps(group) {return [];}"),
		"second method, escaped": member("joint\\u0053teps(group) {return [];}"),
		"second method, hidden":  member("\"jo\\x69ntSteps\"(group) {return [];}"),
		"old method too":         member(string(clientJointStepsOld)),
		"another call":           member("again(group) { return this.jointSteps(group); }"),
		"official loop too":      member("again(ev, i) {\n" + clientComboLoop + "\n    return j;\n  }"),
		"coming field":           member("coming = false;"),
		"coming accessor":        member("get coming() { return false; }"),
		"coming, quoted":         member("\"coming\" = false;"),
		"coming, computed":       member("[\"coming\"] = false;"),
		"coming, escaped":        member("com\\u0069ng = false;"),
		"coming, assigned":       member("forget() { this.coming = null; }"),
		"another summon":         swap(summoned, summoned+"        if (n.f.hp <= 0) break;\n"),
		// Only a client that has a joint playback can lose a part of it.
		"no call":          swap(clientJointCall, ""),
		"another grouping": swap(grouping, strings.Replace(grouping, "ev[i].joint > 0", "ev[i].joint > 1", 1)),
		"another method":   swap("          if (!hit && now - at > 2500)", "          if (!hit && now - at > 2600)"),
		"no helper":        swap("jointRunner, ", ""),
		"no added helper":  swap("function jointRunner(", "function runner("),
	}
	// Only an H5 build imports the helpers, and only from its own joint.js: the
	// name goes on to a stamp and the end of the line, or it is another file.
	imports := map[string]func(string) string{
		"import of joint.js.bak.js": swap("\"./joint.js?v=", "\"./joint.js.bak.js?v="),
		"import of joint.js2.js":    swap("\"./joint.js?v=", "\"./joint.js2.js?v="),
		"import of joint.jsx":       swap("\"./joint.js?v=", "\"./joint.jsx?v="),
		"import below joint.js":     swap("\"./joint.js?v=", "\"./joint.js/joint.js?v="),
		"import of joint-alt.js":    swap("\"./joint.js?v=", "\"./joint-alt.js?v="),
		"import with no stamp":      swap("\"./joint.js?v=", "\"./joint.js\"; //"),
		"import with a bare stamp":  swap("\"./joint.js?v=", "\"./joint.js?v=\"; //"),
		"import with a path stamp":  swap("\"./joint.js?v=", "\"./joint.js?v=1/../joint2.js?v="),
		"import with another query": swap("\"./joint.js?v=", "\"./joint.js?a=1&v="),
		"import with a second query": func(src string) string {
			return regexp.MustCompile(`("\./joint\.js\?v=[^"]*)"`).ReplaceAllString(src, `${1}&a=1"`)
		},
		"import in a comment": swap("import { NOT_SUMMED,", "// import { NOT_SUMMED,"),
	}
	// The line itself can be whole and still import nothing: what comes before
	// it decides whether it is code.
	around := func(before, after string) func(string) string {
		return func(src string) string {
			return regexp.MustCompile(`(?m)^import \{ NOT_SUMMED,.*$`).ReplaceAllStringFunc(src, func(line string) string { return before + line + after })
		}
	}
	for name, change := range map[string]func(string) string{
		"import in a block comment":            around("/*\n", "\n*/"),
		"import in a comment after code":       around("const held = 0; /*\n", "\n*/"),
		"import in a comment from an import":   around("import { sfx as held /* } from \"./audio.js?v=1\";\n", "\n*/ } from \"./audio.js?v=1\";"),
		"import in a comment, other line end":  around("// held\u2028/*\n", "\n*/"),
		"import in a comment, carriage return": around("// held\r/*\n", "\n*/"),
		"import in a template":                 around("const held = `\n", "\n`;"),
		"import in a nested template":          around("const held = `${`\n", "\n`}`;"),
		"import in a comment, helpers instead": around("/*\n", "\n*/\nimport \"./helpers.js\";"),
		// The rest of the file can close them too, and is the same to the byte.
		"open comment before the import":                   around("/*\n", ""),
		"open comment after code before the import":        around("const held = 0; /*\n", ""),
		"open comment in an import before the import":      around("import { sfx as held /* } from \"./audio.js?v=1\";\n", ""),
		"open comment, other line end, before the import":  around("// held\u2028/*\n", ""),
		"open comment, carriage return, before the import": around("// held\r/*\n", ""),
		"open template before the import":                  around("const held = `\n", ""),
	} {
		imports[name] = change
	}
	for name, change := range imports {
		changes[name] = change
	}
	// A client can hold every part the patch looks for, whole and once, and run
	// another: the part sits in a comment or a template and what runs is spelled
	// a little differently, or it is code that is never reached.
	parts := map[string]string{
		"fighters":    jointSummonEdits[0],
		"summons":     jointPetOut,
		"grouping":    grouping,
		"call":        clientJointCall,
		"target":      jointSummonEdits[4],
		"strikers":    jointSummonEdits[6],
		"mount HP":    jointSummonEdits[8],
		"method":      string(patchJointRecoil(clientJointStepsOld)),
		"old method":  string(clientJointStepsOld),
		"added steps": "          jointSteps(group ) {\n",
		"runner":      "function jointRunner(",
	}
	for name, part := range parts {
		runs := regexp.MustCompile(` *([=(;]) *`).ReplaceAllString(part, " $1 ")
		if name == "fighters" {
			runs = "  fighters = new Map();\n"
		}
		changes[name+" in a comment"] = swap(part, "/*\n"+part+"*/\n"+runs)
		changes[name+" in a template"] = swap(part, "`\n"+part+"`;\n"+runs)
	}
	changes["fighters in a template field"] = swap(jointSummonEdits[0], "  doc = `\n"+jointSummonEdits[0]+"`;\n  fighters = new Map();\n")
	changes["summons never reached"] = swap(jointPetOut, "        if (!a) {\n"+jointPetOut+"        }\n")
	changes["summons after a break"] = swap(summoned, "        if (a) break;\n"+summoned)
	changes["another method in its place"] = func(src string) string {
		if !strings.Contains(src, "jointSteps") {
			return src
		}
		return src + "BattleScreen.prototype[\"joint\" + \"Steps\"] = () => [];\n"
	}
	changes["another class"] = swap("export class BattleScreen {\n", "export class BattleScreen {}\nclass Unused {\n")
	for i := 0; i < len(jointSummonEdits); i += 2 {
		changes[fmt.Sprintf("edit %d done", i/2+1)] = swap(jointSummonEdits[i], jointSummonEdits[i+1])
		changes[fmt.Sprintf("edit %d missing", i/2+1)] = func(src string) string {
			for k := 0; k < len(jointSummonEdits); k += 2 {
				if k != i {
					src = strings.Replace(src, jointSummonEdits[k], jointSummonEdits[k+1], 1)
				}
			}
			return src
		}
	}
	// Every text either patch leaves in a client: the attack edits rewrite some
	// of the ones before them.
	var edits []string
	for i := 1; i < len(jointSummonEdits); i += 2 {
		edits = append(edits, withAttackEdits(jointSummonEdits[i]))
	}
	for i := 1; i < len(attackSummonEdits); i += 2 {
		edits = append(edits, attackSummonEdits[i])
	}
	check := func(t *testing.T, dir, client string) {
		served := serveBattle(t, dir, client)
		again := serveBattle(t, dir, served)
		for i, text := range edits {
			if a, b := strings.Count(served, text), strings.Count(again, text); a != 1 || b != 1 {
				t.Errorf("edit %d: in the served client %d times, served again %d times, want 1", i+1, a, b)
			}
		}
		// Lines that cannot hold the import back are no reason to leave it.
		plain := around("// client/src/*.ts, `combo` and /* are only words here\n\nimport { held } from \"./held.js?v=1\";\n", "")(client)
		if strings.Contains(client, "joint.js") {
			if plain == client {
				t.Error("plain lines: the change does not apply")
			}
			if got := serveBattle(t, dir, plain); !strings.Contains(got, edits[0]) {
				t.Error("plain lines before the import: the summon patch must apply")
			}
		}
		for name, change := range changes {
			changed := change(client)
			if changed == client {
				applies := strings.Contains(client, "jointSteps") && name != "no helper" && name != "no added helper"
				if imports[name] != nil {
					applies = strings.Contains(client, "joint.js")
				}
				for part, text := range parts {
					if strings.HasPrefix(name, part+" in a ") {
						applies = strings.Contains(client, text)
					}
				}
				if applies {
					t.Errorf("%s: the change does not apply", name)
				}
				continue
			}
			served := serveBattle(t, dir, changed)
			var added []int
			for i := 1; i < len(jointSummonEdits); i += 2 {
				if strings.Count(changed, jointSummonEdits[i]) != strings.Count(served, jointSummonEdits[i]) {
					added = append(added, i/2+1)
				}
			}
			for i, text := range edits {
				if strings.Count(changed, text) != strings.Count(served, text) {
					added = append(added, i+1)
				}
			}
			if added != nil {
				t.Errorf("%s: the client must be left alone, got edits %v", name, added)
			}
		}
	}
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		raw, err := os.ReadFile(filepath.Join(dir, "dist", "battle.js"))
		if err != nil {
			t.Fatal(err)
		}
		client := string(raw)
		if !strings.Contains(client, "jointSteps") {
			t.Run("official", func(t *testing.T) { check(t, dir, client) })
			t.Run("official with the playback", func(t *testing.T) { check(t, dir, string(patchJointCombo(raw))) })
			return
		}
		if strings.Contains(client, attackSummonEdits[1]) {
			if withoutSummonEdits(raw) == nil {
				t.Fatal("the summon edits are not the ones in client/src/battle.ts")
			}
			client = lastJointBuild(t, node, dir)
			old := replaceClientScript([]byte(client), string(patchJointRecoil(clientJointStepsOld)), string(clientJointStepsOld))
			if old == nil {
				t.Fatal("the patched method is not the one built from client/src/battle.ts")
			}
			t.Run("old method", func(t *testing.T) { check(t, dir, string(old)) })
		}
		t.Run("H5 build", func(t *testing.T) { check(t, dir, client) })
	})
}

// The 7640 client has its own jointSteps from before #344. Put that method
// back into the H5 build: served, it must play like the current one.
func TestClientOldJointNeedleRecoil(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node is needed for the client check")
	}
	steps := patchJointRecoil(clientJointStepsOld)
	if steps == nil {
		t.Fatal("the old jointSteps is not recognized")
	}
	withGeneratedClient(t, node, func(t *testing.T, node, dir string) {
		path := filepath.Join(dir, "dist", "battle.js")
		current, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		// That build is from before #2751 too.
		old := replaceClientScript(withoutSummonEdits(current), string(steps), string(clientJointStepsOld))
		if old == nil {
			t.Fatal("the patched method is not the one built from client/src/battle.ts")
		}
		if got := patchAttackSummon(patchJointSummon(patchJointCombo(old))); string(got) != string(current) {
			t.Fatal("the old build must become the current one, byte for byte")
		}
		// Served, it must be a build that was: the last one, with the old method.
		old = replaceClientScript([]byte(lastJointBuild(t, node, dir)), string(steps), string(clientJointStepsOld))
		if old == nil {
			t.Fatal("the last build before #2751 does not have the patched method")
		}
		if err := os.WriteFile(path, old, 0600); err != nil {
			t.Fatal(err)
		}
		runJointComboHarness(t, node, dir, "client_compat/battle_joint_needle.mjs")
		runJointComboHarness(t, node, dir, "client_compat/battle_joint.mjs")
		runJointComboHarness(t, node, dir, "client_compat/battle_joint_trap.mjs")
		runJointComboHarness(t, node, dir, "client_compat/battle_joint_summon.mjs")
		runJointComboHarness(t, node, dir, "client_compat/battle_attack_summon.mjs")
	})
}

// jointStepsBeforeTrap is jointSteps as built between #344 and #2727.
func jointStepsBeforeTrap(t *testing.T) string {
	t.Helper()
	const added = "      // 陷阱的 rideHp 是踩中的人自己的骑宠；其余几种不带骑宠体力，目标的留到最后一下\n"
	steps := replaceClientScript(patchJointRecoil(clientJointStepsOld), added, "", `e.result === "trap" ? e.rideHp : t.rideHp`, `t.rideHp`)
	if steps == nil {
		t.Fatal("the trap edit is not in the patched method")
	}
	// Taken from the client build of be7592aa, the last one before #2727.
	const built = "3e3acc338dd950bfe8e65e3df144e095ba02155037c3be60c402539d5a89c466"
	if sum := sha256.Sum256(steps); hex.EncodeToString(sum[:]) != built {
		t.Fatal("this is not the method that build has")
	}
	return string(steps)
}

func TestJointTrapPatchReachesEarlierBuilds(t *testing.T) {
	want := string(patchJointRecoil(clientJointStepsOld))
	for name, steps := range map[string]string{"before #344": string(clientJointStepsOld), "before #2727": jointStepsBeforeTrap(t)} {
		if got := string(patchJointCombo([]byte("class BattleScreen {\n" + steps + "}\n"))); got != "class BattleScreen {\n"+want+"}\n" {
			t.Errorf("%s: the method must become the current one", name)
		}
	}
}

func TestJointRecoilPatchGuards(t *testing.T) {
	old := string(clientJointStepsOld)
	fixed := patchJointCombo([]byte("class BattleScreen {\n" + old + "}\n"))
	if n := strings.Count(string(fixed), "if (e.recoil) {"); n != 1 {
		t.Fatalf("recoil added %d times, want 1", n)
	}
	if strings.Contains(string(fixed), "function jointRunner") {
		t.Error("a client that imports the joint helpers must not get them twice")
	}
	for name, client := range map[string]string{
		"already fixed":      string(fixed),
		"method twice":       old + old,
		"one edit":           strings.Replace(old, "now - at > 2500", "now - at > 2600", 1),
		"another whitespace": strings.Replace(old, "    return steps;\n  }\n", "    return steps;\n\n  }\n", 1),
		"cut short":          old[:len(old)/2],
		"later method twice": jointStepsBeforeTrap(t) + jointStepsBeforeTrap(t),
		"later, one edit":    strings.Replace(jointStepsBeforeTrap(t), "now - at > 2500", "now - at > 2600", 1),
	} {
		if got := patchJointCombo([]byte(client)); got != nil {
			t.Errorf("%s: the client must be left alone", name)
		}
	}
}

// Two old methods in one client, of the same version or not, leave no way to
// tell which one plays: neither may be replaced.
func TestJointRecoilPatchLeavesMixedVersions(t *testing.T) {
	methods := map[rune]string{'A': string(clientJointStepsOld), 'B': jointStepsBeforeTrap(t)}
	for _, order := range []string{"AA", "BB", "AB", "BA", "AAB", "ABA", "BAA", "ABB", "BAB", "BBA"} {
		client := "class BattleScreen {\n"
		for _, version := range order {
			client += methods[version]
		}
		client += "}\n"
		if got := patchJointCombo([]byte(client)); got != nil {
			t.Errorf("%s: the client must be left alone, got %d of A and %d of B", order,
				strings.Count(string(got), methods['A']), strings.Count(string(got), methods['B']))
		}
	}
}

// The official playback goes only into a client without any joint playback:
// a second method beside the added one could be the one that plays (#2727).
func TestJointPatchLeavesMixedPlaybacksAlone(t *testing.T) {
	const (
		loop   = "      let j = i;\n      while (j < ev.length - 1 && ev[j].combo && ev[j + 1].actor === ev[i].actor) j++;\n"
		attack = "  /** 攻击（含连击、反击、守护）："
	)
	a, b := string(clientJointStepsOld), jointStepsBeforeTrap(t)
	current := string(patchJointRecoil(clientJointStepsOld))
	mixes := map[string]string{
		"A": a, "B": b, "AB": a + b, "BA": b + a, "current": current, "current A": current + a, "B current": b + current,
		"unknown method": strings.Replace(a, "now - at > 2500", "now - at > 2600", 1),
	}
	leftAlone := func(t *testing.T, client string) {
		t.Helper()
		if got := patchJointCombo([]byte(client)); got != nil {
			t.Errorf("the client must be left alone, methods %d -> %d",
				strings.Count(client, "jointSteps(group"), strings.Count(string(got), "jointSteps(group"))
		}
	}
	check := func(t *testing.T, client string) {
		if strings.Contains(client, loop) {
			once := string(patchJointCombo([]byte(client)))
			if n := strings.Count(once, "jointSteps(group"); n != 1 || strings.Count(once, "function jointRunner(") != 1 {
				t.Fatalf("official client: got %d methods, want the method and its helpers once", n)
			}
			t.Run("second pass", func(t *testing.T) { leftAlone(t, once) })
			t.Run("loop beside the added playback", func(t *testing.T) { leftAlone(t, once+loop) })
			// The added helpers would be declared twice, a syntax error.
			t.Run("helpers alone", func(t *testing.T) { leftAlone(t, client+strings.ReplaceAll(string(clientJointJS), "export ", "")) })
			t.Run("two loops and A", func(t *testing.T) { leftAlone(t, strings.Replace(client, attack, loop+a+attack, 1)) })
		}
		for name, methods := range mixes {
			t.Run(name+" before", func(t *testing.T) { leftAlone(t, strings.Replace(client, attack, methods+attack, 1)) })
			t.Run(name+" after", func(t *testing.T) { leftAlone(t, client+methods) })
		}
	}
	t.Run("anchors", func(t *testing.T) { check(t, "class BattleScreen {\n"+loop+attack+" */\n") })
	if dir := os.Getenv("STONEAGE_TEST_CLIENT"); dir != "" {
		t.Run("shipped", func(t *testing.T) {
			battle, err := os.ReadFile(filepath.Join(dir, "dist", "battle.js"))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(string(battle), attack) != 1 {
				t.Fatal("the attack method is not in the client once")
			}
			check(t, string(battle))
		})
	}
	// Without the official loop, one old method beside any other one stays too.
	for name, methods := range map[string]string{"current A": current + a, "A current": a + current, "B current": b + current, "unknown A": mixes["unknown method"] + a} {
		t.Run("no loop, "+name, func(t *testing.T) { leftAlone(t, "class BattleScreen {\n"+methods+"}\n") })
	}
}

// A second jointSteps counts however it is written: JavaScript allows spaces,
// line breaks and comments around the name, any parameter name, and a property
// or an assignment in place of a method (#2727).
func TestJointRecoilPatchCountsAnySpelling(t *testing.T) {
	const (
		header = "          jointSteps(group               )         {"
		call   = "        this.queue.push(...this.jointSteps(ev.slice(i, j + 1)));\n"
		attack = "  /** 攻击（含连击、反击、守护）："
	)
	a, b, current := string(clientJointStepsOld), jointStepsBeforeTrap(t), string(patchJointRecoil(clientJointStepsOld))
	spellings := map[string]string{
		"space":          "  jointSteps (group) {",
		"tab":            "  jointSteps\t(group) {",
		"line break":     "  jointSteps\n(group) {",
		"block comment":  "  jointSteps/* BY */(group) {",
		"line comment":   "  jointSteps // BY\n(group) {",
		"inner space":    "  jointSteps( group) {",
		"inner comment":  "  jointSteps(/* BY */group) {",
		"parameter name": "  jointSteps(strikes) { const group = strikes;",
		"rest parameter": "  jointSteps(...[group]) {",
		"async":          "  async jointSteps(group) {",
		"quoted name":    "  \"jointSteps\"(group) {",
		"computed name":  "  [\"jointSteps\"](group) {",
		"arrow field":    "  jointSteps = (group) => {",
		"escaped name":   "  joint\\u0053teps(group) {",
		"braced escape":  "  \\u{6a}ointSteps(group) {",
	}
	// Escapes in a quoted name are resolved when the script is read, so each of
	// these declares jointSteps, yet "joint" is nowhere in it.
	hidden := map[string]string{
		"unicode escape":         `"jo\u0069ntSteps"`,
		"hex escape":             `"jo\x69ntSteps"`,
		"identity escape":        `"jo\intSteps"`,
		"single quotes":          `'jo\intSteps'`,
		"line continuation":      "\"jo\\\nintSteps\"",
		"CRLF line continuation": "\"jo\\\r\nintSteps\"",
		"computed hex escape":    `["jo\x69ntSteps"]`,
		"template hex escape":    "[`jo\\x69ntSteps`]",
	}
	for spelling, name := range hidden {
		if strings.Contains(name, "joint") {
			t.Fatal("the name is not hidden")
		}
		spellings[spelling] = "  " + name + "(group) {"
	}
	leftAlone := func(t *testing.T, name, client string) {
		t.Helper()
		if got := patchJointCombo([]byte(client)); got != nil {
			t.Errorf("%s: the client must be left alone: A %d -> %d, B %d -> %d, current %d -> %d", name,
				strings.Count(client, a), strings.Count(string(got), a), strings.Count(client, b), strings.Count(string(got), b),
				strings.Count(client, current), strings.Count(string(got), current))
		}
	}
	// client holds A as its only method, and at most the one call of it.
	check := func(t *testing.T, client string) {
		if strings.Count(client, a) != 1 {
			t.Fatal("the old method is not in the client once")
		}
		for version, method := range map[string]string{"A": a, "B": b} {
			one := strings.Replace(client, a, method, 1)
			if got := string(patchJointCombo([]byte(one))); got != strings.Replace(client, a, current, 1) {
				t.Errorf("%s alone must become the current method, and nothing else change", version)
			}
			for other, second := range map[string]string{"A": a, "B": b, "current": current} {
				for spelling, declared := range spellings {
					respelled := strings.Replace(second, header, declared, 1)
					if respelled == second {
						t.Fatal("the declaration is not in the method")
					}
					leftAlone(t, version+" before "+other+" with "+spelling, strings.Replace(client, a, method+respelled, 1))
					leftAlone(t, version+" after "+other+" with "+spelling, strings.Replace(client, a, respelled+method, 1))
				}
			}
			leftAlone(t, version+", assigned later", one+"BattleScreen.prototype.jointSteps = function (group) { return []; };\n")
			leftAlone(t, version+", assigned by an escaped name", one+"BattleScreen.prototype[\"jo\\x69ntSteps\"] = function (group) { return []; };\n")
			leftAlone(t, version+", another call", one+"screen.jointSteps(group);\n")
			leftAlone(t, version+", the call twice", one+call+call)
		}
	}
	t.Run("method", func(t *testing.T) { check(t, "class BattleScreen {\n"+a+"}\n") })
	t.Run("method and call", func(t *testing.T) { check(t, "class BattleScreen {\n  next(ev, i, j) {\n"+call+"  }\n"+a+"}\n") })
	if dir := os.Getenv("STONEAGE_TEST_CLIENT"); dir != "" {
		t.Run("shipped", func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(dir, "dist", "battle.js"))
			if err != nil {
				t.Fatal(err)
			}
			battle := string(raw)
			if strings.Contains(battle, "jointSteps") {
				check(t, battle)
				return
			}
			// The official client: any spelling beside its own loop stops the added playback.
			if strings.Count(battle, attack) != 1 {
				t.Fatal("the attack method is not in the client once")
			}
			if patchJointCombo(raw) == nil {
				t.Fatal("the official client must get the playback")
			}
			for spelling, declared := range spellings {
				for version, method := range map[string]string{"A": a, "B": b, "current": current} {
					respelled := strings.Replace(method, header, declared, 1)
					leftAlone(t, version+" with "+spelling, strings.Replace(battle, attack, respelled+attack, 1))
				}
			}
			leftAlone(t, "escaped empty method", strings.Replace(battle, attack, "  \\u{6a}ointSteps(group) { return []; }\n\n"+attack, 1))
			for spelling, name := range hidden {
				leftAlone(t, "empty method with "+spelling, strings.Replace(battle, attack, "  "+name+"(group) { return []; }\n\n"+attack, 1))
			}
		})
	}
}

func TestNeedleRecoilPatchGuards(t *testing.T) {
	const (
		params    = "(e, t, a, now, hitSe = damageSe(a.hitMarker)) {\n"
		signature = "  applyHit" + params
		noSound   = "  applyHit(e, t, a, now) {\n"
		native    = "  applyHitNative(e, t, a, now, hitSe, shownDamage) {\n"
		settle    = "  settle(e, t, a, now) {\n"
		end       = "    if (t.dead) {\n      if (t.motion) t.dying = true; else this.die(t, now);\n    }\n  }"
	)
	raw, err := os.ReadFile("client_compat/needle_hit.js")
	if err != nil {
		t.Fatal(err)
	}
	shipped := string(raw)
	head, body, _ := strings.Cut(shipped, "\n")
	once := patchNeedleRecoil([]byte("class BattleScreen {\n" + shipped + "}\n"))
	if n := strings.Count(string(once), "if (e.recoil) {"); n != 1 {
		t.Errorf("shipped method: return hit added %d times, want 1", n)
	}
	if twice := patchNeedleRecoil(once); string(twice) != string(once) {
		t.Error("shipped method: a second pass must not add another return hit")
	}
	for name, client := range map[string]string{
		"native recoil":               signature + "if (e.recoil) {}\n" + end,
		"no closing block":            signature,
		"no hit sound":                noSound + end,
		"two closing blocks":          signature + end + "\n" + end,
		"unrelated client":            "export class BattleScreen {}",
		"hit sound in a helper":       "  helper(a, hitSe = damageSe(a.hitMarker)) {\n  }\n" + noSound + end,
		"hit sound in a line comment": "  // applyHit" + params + noSound + end,
		"signature in a comment":      "  /*\n" + signature + "  */\n" + noSound + end,
		"comment with a brace":        "  /*\n" + signature + "  */\n" + noSound + "    // }\n" + end,
		"hit sound inside the body":   noSound + "    // hitSe = damageSe(a.hitMarker)\n" + end,
		"closing block elsewhere":     signature + "  }\n" + settle + end,
		"wrapper without hit sound":   signature + "    this.applyHitNative(e, t, a, now);\n  }\n  applyHitNative(e, t, a, now) {\n" + end,
		// Braces in strings cancel out across the two methods.
		"assigned brace strings":     signature + "    this.log = \"hit {\";\n  }\n" + settle + "    this.log = \"} end\";\n" + end,
		"returned brace strings":     signature + "    return \"{\";\n  }\n" + settle + "    void \"}\";\n" + end,
		"STW method, brace strings":  native + "    return \"{\";\n  }\n" + settle + "    void \"}\";\n" + end,
		"methods on one line":        signature + "    return \"{\"; } settle(e, t, a, now) { void \"}\";\n" + end,
		"shipped body, other method": head + "\n    return \"{\";\n  }\n" + settle + "    void \"}\";\n" + body,
		"shipped body, no hit sound": noSound + body,
		"shipped method, one edit":   strings.Replace(shipped, "    a.hp = e.actorHp;\n", "    a.hp = e.actorHp; void \"}\";\n", 1),
		"shipped method twice":       shipped + shipped,
	} {
		if got := patchNeedleRecoil([]byte(client)); string(got) != client {
			t.Errorf("%s: the client must be left alone, got:\n%s", name, got)
		}
	}
}
