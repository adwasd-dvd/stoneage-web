package world

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestScriptWindowButtonByPosition(t *testing.T) {
	for _, test := range []struct {
		label   string
		buttons int
		want    int
	}{
		{"左键", BtnYesNo, BtnYes},
		{"左键", BtnOK | BtnCancel, BtnOK},
		{"左键", BtnOK, BtnOK},
		{"右键", BtnYesNo, BtnNo},
		{"右键", BtnOK | BtnCancel, BtnCancel},
		{"确定", BtnOK, BtnOK},
		{"选项", BtnOK, 0},
	} {
		if got := scriptWindowButton(test.label, test.buttons); got != test.want {
			t.Errorf("%s with buttons %b = %b, want %b", test.label, test.buttons, got, test.want)
		}
	}
}

// Imported helper scripts test items by part of the name, by a slot range of
// the bag (1..45) and by equipment slots counted from 101.
func TestScriptItemChecksPartialNamesAndSlotRanges(t *testing.T) {
	w, _, g := setup(t)
	var feather, ring *data.ItemDef
	for _, def := range g.Items {
		if def != nil && residentTravelFeather(def) && def.UseFunc == "ITEM_useWarp" && len([]rune(def.Name)) > 4 &&
			len(strings.Fields(def.Argument)) >= 4 && (feather == nil || def.ID < feather.ID) {
			feather = def
		}
	}
	if feather == nil {
		t.Skip("no warp feather in this data pack")
	}
	for _, def := range g.Items {
		if def != nil && def.Name != "" && def.Name != feather.Name {
			ring = def
			break
		}
	}
	part := string([]rune(feather.Name)[1:4])
	destination := strings.Fields(feather.Argument)[1]
	w.Do(func() {
		e := &entity{inv: &inventory{}}
		e.inv[data.EquipSlots+2] = w.newItem(feather) // bag slot 3
		e.inv[data.SlotDeco2] = w.newItem(ring)       // equipment 105
		run := &residentScriptRun{}
		for _, test := range []struct {
			args  []string
			match bool
		}{
			{[]string{"*", "LIKE", "*" + part + "*", "x"}, true},
			{[]string{"?", "LIKE", "*" + part + "*", "x"}, true},
			{[]string{"1-15", "LIKE", "*" + part + "*", "x"}, true},
			{[]string{"4-15", "LIKE", "*" + part + "*", "x"}, false},
			{[]string{"3", "=", feather.Name, "x"}, true},
			{[]string{"104-105", "=", ring.Name, "x"}, true},
			{[]string{"101-103", "=", ring.Name, "x"}, false},
			{[]string{"105", "=", ring.Name, "x"}, true},
			{[]string{"?", "=", ring.Name, "x"}, false},
			{[]string{"*", "=", "feather:" + destination, "x"}, true},
			{[]string{"3", "=", "feather:" + destination, "x"}, true},
			{[]string{"1-15", "!=", "feather:" + destination, "x"}, false},
			{[]string{"4", "=", "feather:" + destination, "x"}, false},
		} {
			match, target, valid := w.residentScriptCondition(e, run, "ifitem", test.args)
			if !valid || target != "x" || match != test.match {
				t.Errorf("ifitem %q: match %v valid %v, want %v", test.args, match, valid, test.match)
			}
		}
	})
}

func TestResidentScriptSendsNativePetMail(t *testing.T) {
	w, db, g := setup(t)
	const meat = 2971
	if def := g.Items[meat]; def == nil || !def.CanPetMail {
		t.Skip("no pet-mail item in this data pack")
	}
	recipient, _ := petOwner(t, w, db, "s2mailto", 20, 80)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 1000, 47, 83)
		mailer := w.petFromEnemy(petEnemy(t, g, 1))
		mailer.Owner = e.char.ID
		slot := e.pets.free()
		e.pets.Pets[slot] = mailer
		w.addItem(e.inv, w.newItem(g.Items[meat]))
		script := &activities.Script{ID: "s2-test-mail", Title: "寄送测试", Code: [][]string{
			{"petmail", "0", g.Items[meat].Name, "1"}, {"end"}}}
		w.startResidentScript(e, script)
		w.stepResidentScript(e)
		if p.resident.script == nil || p.resident.script.pc != 0 {
			t.Fatal("pet mail without an address card should wait and retry")
		}
		e.book[0] = &addressEntry{ID: recipient.ID, Name: recipient.Name}
		now = now.Add(time.Minute)
		w.stepResidentScript(e)
		if !mailer.Away || mailer.MailItem == nil || w.countItem(e, meat) != 0 {
			t.Fatalf("idle pet should leave with the item: away=%v item=%v left=%d goal=%q",
				mailer.Away, mailer.MailItem, w.countItem(e, meat), p.goal)
		}
		if battle := w.petAt(e, e.pets.Battle); battle != nil && battle.Away {
			t.Error("the battle pet must not be mailed")
		}
	})
}

// Only an explicit 0 lets petmail pick any idle pet. A pet argument that is
// missing, not a number, negative or past the last pet slot must reject the
// step and leave the pets and the item where they are (#554).
func TestResidentScriptPetMailRejectsInvalidPetArgument(t *testing.T) {
	w, db, g := setup(t)
	const meat = 2971
	if def := g.Items[meat]; def == nil || !def.CanPetMail {
		t.Skip("no pet-mail item in this data pack")
	}
	cases := []string{"", "abc", "1.5", "-1", "-3", strconv.Itoa(PetSlots + 1), "99"}
	var programs []map[string]any
	for i, arg := range cases {
		programs = append(programs, map[string]any{"ID": "s2-bad-pet-" + strconv.Itoa(i), "Title": "寄送测试",
			"Steps": [][]string{{"pet.mail", arg, g.Items[meat].Name, "1"}, {"flow.finish"}}})
	}
	programs = append(programs, map[string]any{"ID": "s2-auto-pet", "Title": "寄送测试",
		"Steps": [][]string{{"pet.mail", "0", g.Items[meat].Name, "1"}, {"flow.finish"}}})
	raw, err := json.Marshal(map[string]any{"Version": 2, "Programs": programs})
	if err != nil {
		t.Fatal(err)
	}
	library := filepath.Join(t.TempDir(), "library.json")
	if err := os.WriteFile(library, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	scripts, err := activities.LoadScripts(library)
	if err != nil {
		t.Fatal(err)
	}
	recipient, _ := petOwner(t, w, db, "s2badpet", 20, 80)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 1000, 47, 83)
		mailer := w.petFromEnemy(petEnemy(t, g, 1))
		mailer.Owner = e.char.ID
		e.pets.Pets[e.pets.free()] = mailer
		w.addItem(e.inv, w.newItem(g.Items[meat]))
		e.book[0] = &addressEntry{ID: recipient.ID, Name: recipient.Name}
		for i, arg := range cases {
			w.startResidentScript(e, scripts[i])
			w.stepResidentScript(e)
			run := p.resident.script
			if run == nil {
				t.Fatalf("pet %q: the script ended instead of rejecting the step", arg)
			}
			if run.pc != 0 || !strings.Contains(run.retryReason, "宠物参数无效") {
				t.Fatalf("pet %q: the step should be rejected, pc=%d reason=%q", arg, run.pc, run.retryReason)
			}
			for slot, pet := range e.pets.Pets {
				if pet != nil && (pet.Away || pet.MailItem != nil) {
					t.Fatalf("pet %q: pet in slot %d left with the mail", arg, slot)
				}
			}
			if w.countItem(e, meat) != 1 {
				t.Fatalf("pet %q: item left the bag (%d left)", arg, w.countItem(e, meat))
			}
			now = now.Add(time.Minute)
		}
		w.startResidentScript(e, scripts[len(cases)])
		w.stepResidentScript(e)
		if !mailer.Away || mailer.MailItem == nil || w.countItem(e, meat) != 0 {
			t.Fatalf("explicit 0 should still pick the idle pet: away=%v item=%v left=%d goal=%q",
				mailer.Away, mailer.MailItem, w.countItem(e, meat), p.goal)
		}
	})
}
