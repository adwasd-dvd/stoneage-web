package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// withAttackEdits is text as the attack edits leave it.
func withAttackEdits(text string) string {
	for i := 0; i < len(attackSummonEdits); i += 2 {
		text = strings.ReplaceAll(text, attackSummonEdits[i], attackSummonEdits[i+1])
	}
	return text
}

// withoutSummonEdits takes both sets of #2751 edits out of the current build,
// or gives nil when client/src/battle.ts does not have them as they are here.
func withoutSummonEdits(current []byte) []byte {
	var undo []string
	for _, edits := range [][]string{slices.Concat(attackSummonEdits, attackSummonBoomerang), jointSummonEdits} {
		for i := len(edits) - 2; i >= 0; i -= 2 {
			undo = append(undo, edits[i+1], edits[i])
		}
	}
	return replaceClientScript(current, undo...)
}

// A strike must find who stands in the place when it plays, also when he was
// called out, swapped in or recalled earlier in the same turn (#2751).
func TestClientAttackSummonedPets(t *testing.T) {
	runServedBattleScript(t, "client_compat/battle_attack_summon.mjs")
}

// lastSummonBuild is dist/battle.js of the last build without the attack edits,
// that of 21b6e8a2. attackClients lists it by its digest, so this is that file
// and not one like it.
func lastSummonBuild(t *testing.T, node, dir string) string {
	t.Helper()
	build := patchJointSummon([]byte(lastJointBuild(t, node, dir)))
	if attackClients[jointClientDigest(build)] == "" {
		t.Fatal("this is not the client built from 21b6e8a2")
	}
	return string(build)
}

// The builds between the two sets of edits get the second one alone, and play
// like the current client.
func TestClientAttackSummonReachesLastBuild(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node is needed for the client check")
	}
	withGeneratedClient(t, node, func(t *testing.T, node, dir string) {
		last := lastSummonBuild(t, node, dir)
		if err := os.WriteFile(filepath.Join(dir, "dist", "battle.js"), []byte(last), 0600); err != nil {
			t.Fatal(err)
		}
		for _, script := range []string{"battle_attack_summon", "battle_joint_summon", "battle_joint", "battle_joint_needle", "battle_joint_trap"} {
			runJointComboHarness(t, node, dir, "client_compat/"+script+".mjs")
		}
	})
}

// A client that is not that build to the byte keeps its own playback, whole.
func TestClientAttackSummonKeepsUnknownClients(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node is needed for the client check")
	}
	swap := func(old, new string) func(string) string {
		return func(src string) string { return strings.Replace(src, old, new, 1) }
	}
	const class = "export class BattleScreen {\n"
	changes := map[string]func(string) string{
		"who of its own":   swap(class, class+"  who = 0;\n"),
		"who, escaped":     swap(class, class+"  \"w\\x68o\"() { return undefined; }\n"),
		"another class":    swap(class, "export class BattleScreen {}\nclass Unused {\n"),
		"one more comment": swap(class, class+"  // held\n"),
		"open comment":     swap(class, "/*\n"+class),
	}
	edits := slices.Concat(attackSummonEdits, attackSummonBoomerang)
	for i := 0; i < len(edits); i += 2 {
		n, old := i/2+1, edits[i]
		changes[fmt.Sprintf("edit %d done", n)] = swap(old, edits[i+1])
		changes[fmt.Sprintf("edit %d in a comment", n)] = swap(old, "/*\n"+old+"*/\n")
		changes[fmt.Sprintf("edit %d missing", n)] = func(src string) string {
			for k := 0; k < len(edits); k += 2 {
				if k != i {
					src = strings.Replace(src, edits[k], edits[k+1], 1)
				}
			}
			return src
		}
	}
	withGeneratedClient(t, node, func(t *testing.T, node, dir string) {
		last := lastSummonBuild(t, node, dir)
		added := func(client string) (n []int) {
			served := serveBattle(t, dir, client)
			for i := 1; i < len(edits); i += 2 {
				if strings.Count(client, edits[i]) != strings.Count(served, edits[i]) {
					n = append(n, i/2+1)
				}
			}
			return n
		}
		if got := added(last); len(got) != len(edits)/2 {
			t.Errorf("the last build got only the edits %v", got)
		}
		if got := added(serveBattle(t, dir, last)); got != nil {
			t.Errorf("served again, it got the edits %v", got)
		}
		for name, change := range changes {
			client := change(last)
			if client == last {
				t.Errorf("%s: the change does not apply", name)
			} else if got := added(client); got != nil {
				t.Errorf("%s: the client must be left alone, got edits %v", name, got)
			}
		}
	})
}
