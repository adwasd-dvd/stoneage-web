package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestPlayerHeroCampaignContinuesFromFireStoneToGoldTiger(t *testing.T) {
	w, db, game := trainingCampaignTestWorld(t)
	c := newChar(t, db, "hero-campaign-linked", 5535, 4, 7)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	const gold = 40000
	wantMaterials := []int{18544, 18556, 18557, 18558, 18559}
	w.Do(func() {
		e := w.players[id]
		if e.floor != 5535 {
			t.Errorf("fixture did not load at the Wind Stone handoff: %d (%d,%d)", e.floor, e.x, e.y)
			return
		}
		w.Rules.EncounterRate = 0
		e.char.Level, e.char.Gold = 120, gold
		for _, event := range []int{4, 55, 56, 57, 63} {
			e.setEventDone(event)
		}
		e.setEventNow(64)
		for _, item := range []int{2414, 18544, 18544, 18553, 18556, 18557, 18559} {
			w.addItem(e.inv, w.newItem(game.Items[item]))
		}
		for _, floor := range []int{2000, 1000} {
			slot := -1
			for _, def := range game.Items {
				if playerFeatherFits(e, def, floor) {
					slot = w.addItem(e.inv, w.newItem(def))
					break
				}
			}
			if slot < 0 {
				t.Errorf("no native feather for floor %d", floor)
			}
		}
	})
	if t.Failed() {
		return
	}
	w.AssistCatalog(id)
	catalog, ok := find[*proto.AssistCatalog](client.take())
	if !ok || !slices.ContainsFunc(catalog.Scripts, func(entry proto.AssistScript) bool {
		return entry.ID == heroCampaignID && entry.Reason == "" && entry.GoldBudget == 5000 &&
			!entry.ConfirmPet && entry.Ticket != "" && slices.Equal(entry.MaterialIDs, wantMaterials) &&
			slices.Equal(entry.Steps, []string{"炎之圣石", "四圣石交付 · 领取金格萨贝鲁"})
	}) {
		t.Fatal("catalog must start from Fire Stone, showing remaining materials and round-trip fares")
	}
	cmd := proto.AssistTaskControl{ID: heroCampaignID, Action: "start", ConfirmItems: wantMaterials, ConfirmTicket: true}
	w.AssistTaskControl(id, cmd)
	w.Do(func() {
		e := w.players[id]
		if e.assistTask != nil || e.char.Gold != gold || w.countItem(e, 18544) != 2 {
			t.Error("refusing mandatory fares must preserve money and the quest materials")
		}
	})
	cmd.ConfirmGold, cmd.GoldLimit = true, 5000
	w.AssistTaskControl(id, cmd)
	w.Do(func() {
		e := w.players[id]
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		var sawFire, sawHandoff bool
		for range 8000 {
			now = now.Add(time.Second)
			for _, bus := range w.buses {
				w.busLoop(bus)
			}
			w.tickPlayerAssistTasks()
			client.take()
			sawFire = sawFire || w.countItem(e, 18558) == 2
			task := e.assistTask
			if task == nil || task.state != "running" {
				break
			}
			sawHandoff = sawHandoff || task.heroCampaign && task.plan.ID == heroFourStonesPlan
		}
		tiger := slices.ContainsFunc(e.pets.Pets[:], func(p *Pet) bool { return p != nil && p.EnemyID == 310 })
		if !e.eventDone(64) || !sawFire || !sawHandoff || !tiger || w.countItem(e, 18558) != 1 ||
			e.char.Gold != gold-5000 || e.assistTask != nil {
			var detail string
			if e.assistTask != nil {
				detail = e.assistTask.detail
			}
			t.Errorf("campaign ended on %d (%d,%d), detail=%q, fire=%t, handoff=%t, tiger=%t, gold=%d",
				e.floor, e.x, e.y, detail, sawFire, sawHandoff, tiger, e.char.Gold)
		}
	})
	if w.Panics() != 0 {
		t.Errorf("world panics: %d", w.Panics())
	}
	if t.Failed() {
		return
	}
	select {
	case <-w.Leave(id, client):
	case <-time.After(8 * time.Second):
		t.Fatal("campaign logout save timed out")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil || !slices.Contains(strings.Split(saved.EndEvents, ","), "64") || saved.Gold != gold-5000 {
		t.Fatal("campaign completion and fare must persist")
	}
	if !slices.ContainsFunc(parsePets(saved.Pets).Pets[:], func(p *Pet) bool { return p != nil && p.EnemyID == 310 }) {
		t.Fatal("native Gold Tiger did not persist")
	}
}

func TestPlayerHeroCampaignRestoresMissingStonesWithoutRestartingWater(t *testing.T) {
	for _, sample := range []struct {
		name    string
		floor   int
		x, y    int
		missing int
	}{
		{name: "rock", floor: 5532, x: 31, y: 14, missing: 18556},
		{name: "water", floor: 5537, x: 3, y: 4, missing: 18557},
	} {
		t.Run(sample.name, func(t *testing.T) {
			w, db, game := setup(t)
			c := newChar(t, db, "hero-restore-"+sample.name, sample.floor, sample.x, sample.y)
			client := &fakeClient{}
			w.Enter(c, client)
			id := int(c.ID)
			w.Do(func() {
				e := w.players[id]
				for _, event := range []int{4, 55, 56, 57, 63} {
					e.setEventDone(event)
				}
				e.setEventNow(64)
				for _, item := range []int{2414, 18556, 18557, 18558, 18559} {
					if item != sample.missing {
						w.addItem(e.inv, w.newItem(game.Items[item]))
					}
				}
				next, _ := w.nextHeroCampaignPlan(e)
				if next.CompletionItem != sample.missing {
					t.Errorf("campaign chose %s instead of recovering %d", next.ID, sample.missing)
				}
			})
			w.AssistTaskControl(id, proto.AssistTaskControl{ID: heroCampaignID, Action: "start",
				ConfirmItems: []int{18556, 18557, 18558, 18559}})
			w.Do(func() {
				e := w.players[id]
				w.tickPlayerAssistTasks()
				if !w.hasItem(e, sample.missing) || !e.eventDone(56) || !e.eventNow(64) {
					t.Error("original NPC did not return the missing stone on the existing event flags")
				}
			})
		})
	}
}

func TestPlayerHeroCampaignGetsShellAndEntersInOneRun(t *testing.T) {
	w, db, game := setup(t)
	char := newChar(t, db, "hero-campaign-entry", 2000, 54, 92)
	char.Hometown = 1
	client := &fakeClient{}
	w.Enter(char, client)
	id := int(char.ID)
	var approval proto.AssistTaskControl
	w.Do(func() {
		w.Rules.EncounterRate = 0
		e := w.players[id]
		e.char.Level, e.char.Gold, e.char.Hometown, e.char.Charm = 80, 80000, 1, 100
		e.setEventDone(4)
		for _, def := range game.Items {
			if playerFeatherFits(e, def, 1000) {
				w.addItem(e.inv, w.newItem(def))
				break
			}
		}
		entry := w.playerHeroCampaignEntry(e)
		if entry.Reason != "" || len(entry.Steps) == 0 || !entry.ConfirmPet {
			t.Errorf("qualified starting player cannot begin with the shell: %+v", entry)
			return
		}
		approval = proto.AssistTaskControl{ID: heroCampaignID, Action: "start", ConfirmItems: entry.MaterialIDs,
			ConfirmPet: true, ConfirmTicket: true, ConfirmGold: true, GoldLimit: entry.GoldBudget}
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, approval)
	w.Do(func() {
		e := w.players[id]
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 1300 {
			if e.floor == 500 || e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
			client.take()
		}
		next, _ := w.nextHeroCampaignPlan(e)
		if e.floor != 500 || !w.hasItem(e, 2414) || e.assistTask == nil || !e.assistTask.heroCampaign ||
			next.ID != heroIslandRescuePlan {
			var detail string
			if e.assistTask != nil {
				detail = e.assistTask.detail
			}
			t.Errorf("shell and entry did not compose: floor=%d next=%q detail=%q", e.floor, next.ID, detail)
		}
	})
}

func TestPlayerHeroCampaignReachesWindFromWaterHandoff(t *testing.T) {
	w, db, game := trainingCampaignTestWorld(t)
	c := newChar(t, db, "hero-campaign-water-exit", 5537, 3, 4)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	var approval proto.AssistTaskControl
	w.Do(func() {
		e := w.players[id]
		w.Rules.EncounterRate = 0
		e.char.Level, e.char.Gold = 100, 25000
		for _, event := range []int{4, 55, 56, 63} {
			e.setEventDone(event)
		}
		e.setEventNow(64)
		for _, item := range []int{2414, 18544, 18555, 18556, 18557, 2569, 2572} {
			w.addItem(e.inv, w.newItem(game.Items[item]))
		}
		entry := w.playerHeroCampaignEntry(e)
		if entry.Reason != "" || !strings.HasPrefix(entry.Purpose, "岚之圣石") {
			t.Errorf("water handoff state should offer Wind Stone next: %+v", entry)
		}
		approval = proto.AssistTaskControl{ID: heroCampaignID, Action: "start", ConfirmItems: entry.MaterialIDs,
			ConfirmPet: true, ConfirmTicket: true, ConfirmGold: true, GoldLimit: entry.GoldBudget}
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, approval)
	w.Do(func() {
		e := w.players[id]
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 1600 {
			if e.floor == 5533 || e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
			client.take()
		}
		if e.floor != 5533 {
			var detail string
			if e.assistTask != nil {
				detail = e.assistTask.detail
			}
			t.Errorf("did not reach the native Wind Stone lodge: %d (%d,%d), %q", e.floor, e.x, e.y, detail)
		}
	})
}
