package world

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// Unlike the multi-pet fixture this follows the consumption of the only
// bait through a capture. Select the encounter from the real group table;
// travel and weakening the target are outside this test.
func TestClassicTigerBaitAndDelivery(t *testing.T) {
	replayTiger(t, "", false)
}

func TestMarlonWalks(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	checkSharedRoutes(t, path, map[string]int{"marlon-jan": 3400, "marlon-house": 3412, "marlon-exit": 3400, marlonVillage: 3400, "marlon-field": 200, "marlon-return": 3412}, false, 200*time.Millisecond)
	replayTiger(t, path, false)
	replayTiger(t, path, true)
}

func replayTiger(t *testing.T, path string, fromFooba bool) {
	w, db, g := setup(t)
	n := findNPC(t, w, "ExChangeMan", "jaruga/event/kikukuev")
	c, cl := besideNPC(t, w, db, "tigercatch", n)
	id := int(c.ID)
	areaIndex := -1
	for i, a := range g.Battle.Areas {
		if a.Index == 143 && a.Floor == 200 {
			areaIndex = i
			break
		}
	}
	if areaIndex < 0 {
		t.Fatal("missing field 200 encounter 143")
	}
	area := g.Battle.Areas[areaIndex]
	exChar(w, id, func(p *entity) {
		p.char.Level = 95
		p.char.Charm = 100
		w.rnd = rand.New(rand.NewPCG(1275, 2))
		if w.residentAreaOffersCapture(p, area, 524, false) {
			t.Error("resident sees tiger without bait")
		}
	})
	var gold int
	if path != "" {
		exChar(w, id, func(p *entity) {
			if _, err := w.LoadAIResidentScripts(path); err != nil {
				t.Error(err)
			}
			w.Rules.EncounterRate = 0
			if fromFooba {
				w.placeOnFloor(p, 3305, 14, 15, 0)
				clock, now := w.now, w.now()
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				prepareFoobaReturn(t, w, p, &now)
				w.addItem(p.inv, w.newItem(g.Items[dragonUliFeather]))
				pet := petFromFighter(enemyFighter(w, g.Battle.Enemies[307], 65, battle.EnemySlot(0)), p.char.ID)
				pet.Skills[0], pet.VariableAI, pet.HP = 626, 10000, w.petMaxHP(pet)
				p.pets.Pets[1], p.pets.Battle = pet, 1
				p.char.Vital = 100
				p.char.HP, p.char.MP = w.maxHPMP(p)
				w.petsChanged(p)
				w.addItem(p.inv, w.newItem(g.Items[13066]))
			} else {
				w.placeOnFloor(p, 3400, 60, 50, 0)
			}
			gold = p.char.Gold
		})
	}
	deliverTiger(t, w, cl, id, n, area, gold, path != "", 13066*boolInt(fromFooba), 0, fromFooba)
	if t.Failed() {
		return
	}
	<-w.Leave(id, cl)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	exChar(w, id, func(p *entity) {
		if fromFooba {
			checkFoobaReturn(t, w, p)
			if pet := p.pets.Pets[1]; pet == nil || pet.Skills[0] != 626 {
				t.Error("lost original battle pet")
			}
		}
		var grapes int
		for i := 2451; i <= 2454; i++ {
			grapes += w.countItem(p, i)
		}
		if grapes != 1 || w.countItem(p, 2455) != 0 || w.countItem(p, 2456) != 0 || p.pets.freeCount() != PetSlots-boolInt(fromFooba) {
			t.Error("expected one grape and no pet, mushroom or bait on reload")
		}
		if fromFooba && dragonStart(t, w, p, &dragonRewards[0]) {
			runGemTest(t, w, p, 3300)
			checkFoobaReturn(t, w, p)
			if w.hasItem(p, dragonUliFeather) || p.floor != 3300 {
				t.Error("dragon flight")
			}
		}
	})
	if !fromFooba || t.Failed() {
		return
	}
	<-w.Leave(id, cl)
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush")
	}
	saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	cl = &fakeClient{}
	w.Enter(saved, cl)
	if cp := waitAssistCheckpointOffer(t, w, cl); cp == nil || cp.ID != dragonRewards[0].id {
		t.Fatalf("missing dragon checkpoint %+v", cp)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
	exChar(w, id, func(p *entity) {
		if p.assistTask == nil || p.assistTask.resumed == nil || w.hasItem(p, dragonUliFeather) {
			t.Error("flight resume")
			return
		}
		runHuntTest(t, w, p, 0, 2505, 1)
		if !w.hasItem(p, 2505) {
			t.Error("missing flute")
		}
		checkFoobaReturn(t, w, p)
	})
}

func TestMarlonVillageTicketChange(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "marlon-flight", 3300, 59, 45)
	c.Level = 40
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	var token string
	exChar(w, id, func(e *entity) {
		w.addItem(e.inv, w.newItem(g.Items[13066]))
		e.pets.Pets[0] = &Pet{TempNo: 524, Level: 15}
		if step, ok := w.playerActivityStep(e, marlonFlight); !ok || step.Blocked == "" {
			t.Error("accepted an old tiger")
		}
		e.pets.Pets[0] = nil
		task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + marlonFlightID, ConfirmTicket: true})
		if task == nil {
			t.Error(res)
			return
		}
		w.advanceAssistTask(e, task)
		if task.state != "paused" || task.ticketPrompt == "" || !strings.Contains(task.ticket, "单人") {
			t.Error("missing single prompt")
			return
		}
		token = task.ticketPrompt
		slot, it := w.residentScriptNamedItem(e, marlonFeather)
		if it == nil {
			t.Error("missing single")
			return
		}
		e.inv[slot] = w.newItem(g.Items[13046])
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ConfirmTicket: true, RouteHash: token})
	exChar(w, id, func(e *entity) {
		task := e.assistTask
		if task == nil {
			t.Error("missing task")
			return
		}
		w.advanceAssistTask(e, task)
		if task.state != "paused" || task.ticketPrompt == "" || task.ticketPrompt == token || !strings.Contains(task.ticket, "集体") || !w.hasItem(e, 13046) || e.floor != 3300 {
			t.Error("changed ticket not protected")
		}
	})
}

// Share the real NPC and battle sequence with the South Island replay.
// A zero ticket starts locally. A nonzero ticket flies from Fooba and
// the long replays use healthy targets and a battle pet with mercy.
func deliverTiger(t *testing.T, w *World, cl *fakeClient, id int, n *entity, area data.EncountArea, gold int, walk bool, ticket, captureSlot int, healthy bool) {
	t.Helper()
	g := w.game

	if walk {
		if ticket != 0 {
			flight := gapEntry(t, w, cl, id, playerQuestPrefix+marlonFlightID)
			if flight.Reason != "" {
				t.Fatal(flight.Reason)
			}
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: flight.ID})
			token := ""
			exChar(w, id, func(p *entity) {
				task := p.assistTask
				if task != nil && task.state == "running" {
					w.advanceAssistTask(p, task)
				}
				if task == nil || task.state != "paused" || task.ticketPrompt == "" || !w.hasItem(p, ticket) {
					t.Error("missing flight consent")
					return
				}
				token = task.ticketPrompt
			})
			if t.Failed() {
				return
			}
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ConfirmTicket: true, RouteHash: "stale"})
			exChar(w, id, func(p *entity) {
				if p.assistTask == nil || p.assistTask.state != "paused" || p.floor != 3305 || !w.hasItem(p, ticket) {
					t.Error("used stale consent")
				}
			})
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ConfirmTicket: true, RouteHash: token})
			exChar(w, id, func(p *entity) {
				task := p.assistTask
				if task == nil {
					t.Error("no flight task")
					return
				}
				for range 6 {
					if task.state != "running" {
						break
					}
					w.advanceAssistTask(p, task)
				}
				if task.state != "done" || p.floor != 3400 || p.x != 63 || p.y != 48 || w.hasItem(p, ticket) {
					t.Errorf("flight at %d %d,%d %+v", p.floor, p.x, p.y, task.result())
				}
			})
		}
		classicWalkReplay(t, w, id, gold)("marlon-house", 3412, 14, 15)
	}
	request, _ := exTalk(w, cl, id, n)
	if request == nil {
		t.Fatal("no bait request")
	}
	exFinish(w, cl, id, n, request)
	if exCount(w, id, 2456) != 1 {
		t.Fatal("expected one bait")
	}
	if walk {
		walk := classicWalkReplay(t, w, id, gold)
		walk("marlon-exit", 3400, 59, 72)
		walk(marlonVillage, 3400, 58, 49)
		walk("marlon-field", 200, 298, 928)
		exChar(w, id, func(p *entity) {
			if a := g.Battle.AreaAt(p.floor, p.x, p.y); a == nil || a.Index != 143 {
				t.Error("wrong tiger area")
			} else {
				area = *a
			}
		})
		if t.Failed() {
			return
		}
	}
	slot := battle.EnemySlot(0)
	ready := false
	exChar(w, id, func(p *entity) {
		if !w.residentAreaOffersCapture(p, area, 524, false) {
			t.Error("resident cannot locate tiger with bait")
		}
		for i := 0; i < 500; i++ {
			enemies := battle.PickEnemies(g.Battle, &area, w.rnd, w.encounterCharacter(p))
			if len(enemies) != 1 || enemies[0].Enemy.TempNo != 524 {
				continue
			}
			target := battle.NewEnemy(enemies[0], slot, g.Battle.Skills, w.rnd)
			if !healthy {
				target.HP = 1
				target.Tactics = "gu:1"
			} else if target.HP <= 1 {
				t.Error("expected healthy tiger")
				return
			}
			w.startBattleWith(p, []*battle.Fighter{target}, nil, nil)
			ready = p.fight != nil
			return
		}
	})
	if !ready {
		t.Fatal("no native tiger encounter")
	}
	if healthy {
		weakened := false
		for range 12 {
			w.BattleCommand(id, string(battle.Guard), -1, -1)
			w.BattlePetCommand(id, 0, slot)
			exChar(w, id, func(p *entity) { weakened = p.fight != nil && p.fight.b.F[slot].HP == 1 })
			if weakened {
				break
			}
		}
		if !weakened {
			t.Fatal("could not soften the tiger with mercy")
		}
	}
	for turn := 0; turn < 20; turn++ {
		w.BattleCommand(id, "capture", slot, -1)
		if healthy {
			w.BattlePetCommand(id, -1, -1)
		}
		var done bool
		exChar(w, id, func(p *entity) { done = p.fight == nil })
		if done {
			break
		}
	}
	exChar(w, id, func(p *entity) {
		pet := p.pets.Pets[captureSlot]
		if p.fight != nil || pet == nil || pet.TempNo != 524 || pet.Level != 15 || w.countItem(p, 2456) != 0 || w.residentAreaOffersCapture(p, area, 524, false) {
			t.Error("capture did not consume bait and close opportunity")
		}
	})
	if t.Failed() {
		return
	}
	if walk {
		classicWalkReplay(t, w, id, gold)("marlon-return", 3412, 14, 15)
	}
	w.PetRename(id, captureSlot, "加特力奴")
	cl.take()
	offer, _ := exTalk(w, cl, id, n)
	if offer == nil || !strings.Contains(offer.Text, fmt.Sprintf("第%d栏  加特力奴  Lv15", captureSlot+1)) {
		t.Fatalf("bad named offer: %+v", offer)
	}
	exFinish(w, cl, id, n, offer)
}
