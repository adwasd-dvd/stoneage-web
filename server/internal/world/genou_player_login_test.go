package world

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

// Isolate the native gate check from the catalogue recommendation. Keep serial.
func TestGenouPlayerPaidLogin(t *testing.T) {
	scripts := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if scripts == "" {
		t.Skip("requires resident scripts")
	}
	saved, campaign := residentActivities, caveCampaignPlans
	defer func() { residentActivities, caveCampaignPlans = saved, campaign }()
	residentActivities, caveCampaignPlans = slices.Clone(saved), slices.Clone(campaign)
	for _, list := range [][]activities.Plan{residentActivities, caveCampaignPlans} {
		for i := range list {
			if list[i].ID == "genou-cave" {
				list[i].Level = 69
			}
		}
	}
	for _, floor := range []int{fishingVillage, fishingElderHouse} {
		for _, key := range []string{playerQuestPrefix + "genou-cave", caveCampaignID} {
			for _, mode := range []string{"noConsent", "consented", "lostLevel", "lostRite"} {
				name := fmt.Sprintf("%d/%s/%s", floor, key, mode)
				t.Run(name, func(t *testing.T) {
					checkGenouPlayerLogin(t, scripts, floor, key, mode, false)
				})
				if mode != "noConsent" {
					t.Run(name+"/legacy", func(t *testing.T) {
						checkGenouPlayerLogin(t, scripts, floor, key, mode, true)
					})
				}
			}
		}
	}
}

func checkGenouPlayerLogin(t *testing.T, scripts string, floor int, key, mode string, legacy bool) {
	w, db, g := setup(t)
	x, y := 91, 90
	if floor == fishingElderHouse {
		x, y = 20, 16
	}
	c := newChar(t, db, "genou-login", floor, x, y)
	c.Hometown, c.Elder, c.Level, c.Gold = 1, -1, 70, 30000
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	var now time.Time
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(scripts); err != nil {
			t.Error("missing program")
			return
		}
		now = w.now()
		w.now = func() time.Time { return now }
		e := w.players[id]
		e.setEventDone(4)
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.inv = &inventory{}
		w.addItem(e.inv, w.newItem(g.Items[13070]))
		w.itemsChanged(e)
	})
	entry := gapEntry(t, w, cl, id, key)
	if entry.FillGold != 7500 || len(entry.FillItems) != 1 {
		t.Fatal("missing one-ticket fill")
	}
	oldConsent := mode != "noConsent"
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "fill", ID: key, FillItems: entry.FillItems, FillGold: entry.FillGold, ConfirmTicket: oldConsent})
	count := func(e *entity) int { return w.residentQuestFeatherCount(e, genouPreflightTicket) }
	clean := func(e *entity) bool {
		return e.char.Gold == 22500 && !e.eventNow(41) && !e.eventDone(41) && !e.eventNow(42) && !e.eventDone(42)
	}
	w.Do(func() {
		e := w.players[id]
		for i := 0; i < 400 && e.assistTask != nil && e.assistTask.after != nil; i++ {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		task := e.assistTask
		if task == nil || task.after != nil || task.start.ID != key || task.start.ConfirmTicket != oldConsent || !clean(e) || count(e) != 2 || e.floor != fishingVillage {
			t.Errorf("purchase task=%t village=%t balance=%d tickets=%d", task != nil, e.floor == fishingVillage, e.char.Gold, count(e))
			return
		}
		// Freeze just the interval between the completed order and the next tick.
		task.retryAt = now.Add(time.Hour)
		if mode == "lostLevel" {
			e.char.Level = 69
		}
		if mode == "lostRite" {
			e.clearEvent(4)
		}
	})
	if t.Failed() {
		return
	}
	<-w.Leave(id, cl)
	// Inspect the saved command independently of login sanitization. Recreate
	// an older build's approval bit only in this synthetic character's store.
	raw, err := db.GetKV(t.Context(), assistCheckpointKey(id))
	var checkpoint scriptCheckpoint
	if err != nil || json.Unmarshal([]byte(raw), &checkpoint) != nil || checkpoint.Assist == nil || checkpoint.Assist.Command.ID != key || checkpoint.Assist.Command.ConfirmTicket {
		t.Fatal("missing checkpoint or persisted ticket consent")
	}
	if legacy {
		checkpoint.Assist.Command.ConfirmTicket = true
		data, err := json.Marshal(checkpoint)
		if err != nil || db.PutKV(t.Context(), assistCheckpointKey(id), string(data)) != nil {
			t.Fatal("cannot seed legacy checkpoint")
		}
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal("missing saved character")
	}
	cl = &fakeClient{}
	w.Enter(saved, cl)
	flushSaves(w)
	w.Do(func() {
		e := w.players[id]
		cp := e.assistOffer
		level := 70
		if mode == "lostLevel" {
			level = 69
		}
		if cp == nil || cp.Assist == nil || cp.Program != key || e.assistTask != nil || e.floor != fishingVillage || !clean(e) || count(e) != 2 || e.char.Level != level || e.eventDone(4) != (mode != "lostRite") {
			t.Errorf("login offer=%t idle=%t village=%t balance=%d tickets=%d level=%d rite=%t", cp != nil, e.assistTask == nil, e.floor == fishingVillage, e.char.Gold, count(e), e.char.Level, e.eventDone(4))
			return
		}
		if cp.Assist.Command.ConfirmTicket {
			t.Error("login retained old ticket consent")
		}
	})
	if t.Failed() {
		return
	}
	resume := func(action string, consent bool) {
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: action, ID: key, ConfirmTicket: consent})
		w.Do(func() { now = now.Add(time.Second); w.tickPlayerAssistTasks() })
	}
	resume("resume_checkpoint", false)
	if mode == "lostLevel" || mode == "lostRite" {
		action := "resume_checkpoint"
		w.Do(func() {
			e := w.players[id]
			if e.floor != fishingVillage || count(e) != 2 || !clean(e) || (e.assistTask != nil && e.assistTask.state != "paused") {
				t.Error("ineligible departure or charge")
				return
			}
			if e.assistTask != nil {
				action = "resume"
			} else if e.assistOffer == nil {
				t.Error("lost blocked checkpoint")
				return
			}
			t.Logf("blocked at login, retained two, retry=%s", action)
			if mode == "lostLevel" {
				e.char.Level = 70
			} else {
				e.setEventDone(4)
			}
		})
		if t.Failed() {
			return
		}
		resume(action, false)
	}
	w.Do(func() {
		e := w.players[id]
		if !clean(e) {
			t.Error("unexpected fare or quest change")
			return
		}
		if e.floor == 1400 && count(e) == 1 {
			t.Error("flew without fresh confirmation")
			return
		}
		if e.floor != fishingVillage || count(e) != 2 || e.assistTask == nil || e.assistTask.state != "paused" || e.assistTask.ticket == "" {
			t.Errorf("missing confirmation pause, village=%t task=%t tickets=%d", e.floor == fishingVillage, e.assistTask != nil, count(e))
		}
	})
	if t.Failed() {
		return
	}
	resume("resume", true)
	w.Do(func() {
		e := w.players[id]
		if e.floor != 1400 || count(e) != 1 || !clean(e) {
			t.Error("explicit confirmation failed to use exactly one ticket")
			return
		}
		t.Logf("fresh confirmation required, balance=%d tickets=1", e.char.Gold)
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}
