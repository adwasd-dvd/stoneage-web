package world

import (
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
