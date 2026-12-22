package world

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestPlayerAssistRunsReviewedImportedRoutes(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires the reviewed ASSA import library")
	}
	for _, spec := range reviewedAssistImports {
		t.Run(spec.id, func(t *testing.T) {
			w, db, _ := setup(t)
			var floor, x, y int
			w.Do(func() {
				if spec.ticket > 0 {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
				}
				if _, err := w.LoadAIResidentScripts(catalog); err != nil {
					t.Error(err)
					return
				}
				i := slices.IndexFunc(w.assistPrograms, func(p *activities.Script) bool { return p.ID == spec.id })
				if i < 0 {
					t.Errorf("missing source program %s", spec.id)
					return
				}
				program := w.assistPrograms[i]
				if _, ok := w.importedAssistRoutes[spec.id]; !ok {
					_, err := w.compileImportedAssistRoute(program, spec)
					t.Errorf("route not published: %v", err)
				}
				wrongFloor := *program
				wrongFloor.Code = slices.Clone(program.Code)
				for i, instruction := range wrongFloor.Code {
					if len(instruction) < 2 {
						continue
					}
					if spec.featherLanding != nil && instruction[0] == "useitem" || instruction[0] == "waitmap" && scriptNumber(instruction[1]) == spec.targetFloor {
						wrongFloor.Code[i] = []string{"waitmap", "1"}
						break
					}
				}
				if _, err := w.compileImportedAssistRoute(&wrongFloor, spec); err == nil {
					t.Error("an altered native destination must reject publication")
				}
				floor, x, y = program.Floor, program.Anchor[0], program.Anchor[1]
			})
			if t.Failed() {
				return
			}
			c := newChar(t, db, "imported-assist", floor, x, y)
			client := &fakeClient{}
			w.Enter(c, client)
			id := int(c.ID)
			var companionID int
			if spec.featherLanding != nil && spec.targetFloor == 4000 {
				companion := newChar(t, db, "imported-peer", floor, x, y)
				w.Enter(companion, &fakeClient{})
				companionID = int(companion.ID)
			}
			const startingGold = 30_000
			var featherPrice int
			w.Do(func() {
				e := w.players[id]
				e.char.Level, e.char.HP, e.noenemy = spec.level, -1, 1
				if spec.ticket != 0 {
					e.inv[data.EquipSlots], e.inv[data.EquipSlots+1] = w.newItem(w.game.Items[spec.ticket]), w.newItem(w.game.Items[spec.ticket])
					w.Rules.EncounterRate = 1
				}
				if spec.featherLanding != nil {
					e.char.Gold = startingGold
					offer := w.playerFeatherOffer(e, spec.targetFloor)
					if offer.shop == nil || offer.good.price <= 0 {
						t.Error("missing native feather offer")
						return
					}
					if spec.targetFloor == 1100 {
						e.inv[data.EquipSlots] = w.newItem(w.game.Items[13068])
					} else if spec.targetFloor == 3300 {
						e.inv[data.EquipSlots] = w.newItem(offer.good.def)
					} else {
						featherPrice = offer.good.price
					}
					if companionID != 0 {
						peer := w.players[companionID]
						team := &party{slots: [partyMax]*entity{e, peer}}
						e.party, peer.party = team, team
						offer = w.playerFeatherOffer(e, spec.targetFloor)
						if offer.shop == nil || !strings.HasPrefix(offer.good.def.Argument, "1 ") {
							t.Error("a team needs an original group feather")
							return
						}
						featherPrice = offer.good.price
					}
				}
			})
			if t.Failed() {
				return
			}
			if spec.ticket != 0 {
				w.AssistTaskControl(id, proto.AssistTaskControl{ID: spec.id, Action: "start"})
				w.Do(func() {
					w.tickPlayerAssistTasks()
					e := w.players[id]
					if e.floor != floor || e.inv[data.EquipSlots] == nil || e.assistTask == nil || e.assistTask.state != "paused" {
						t.Error("unconfirmed ticket use must pause without consuming anything")
					}
				})
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
			}
			if featherPrice > 0 {
				w.AssistTaskControl(id, proto.AssistTaskControl{ID: spec.id, Action: "start", ConfirmTicket: true, ConfirmGold: true, GoldLimit: featherPrice - 1})
				w.Do(func() {
					w.tickPlayerAssistTasks()
					e := w.players[id]
					if e.char.Gold != startingGold || e.assistTask == nil || !strings.Contains(e.assistTask.detail, "超出已确认的上限") {
						t.Error("feather purchase must pause at the confirmed ceiling")
					}
				})
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
			}
			w.AssistCatalog(id)
			offered := false
			for _, packet := range client.take() {
				if list, ok := packet.(*proto.AssistCatalog); ok {
					for _, script := range list.Scripts {
						if script.ID == spec.id && script.Native && script.Reason == "" {
							offered = (script.Ticket != "") == (spec.ticket > 0 || spec.featherLanding != nil) && script.GoldBudget == featherPrice
						}
					}
				}
			}
			if !offered {
				t.Fatal("reviewed route must be usable through the player catalog")
			}
			w.AssistTaskControl(id, proto.AssistTaskControl{ID: spec.id, Action: "start", ConfirmTicket: spec.ticket != 0 || spec.featherLanding != nil,
				ConfirmGold: featherPrice > 0, GoldLimit: featherPrice})
			w.Do(func() {
				e := w.players[id]
				clock, now := w.now, w.now()
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
				for range 2600 {
					if e.assistTask == nil || e.assistTask.state != "running" || e.assistTask.training.area > 0 {
						break
					}
					now = now.Add(time.Second)
					w.tickPlayerAssistTasks()
				}
				var detail string
				if e.assistTask != nil {
					detail = e.assistTask.detail
				}
				if e.floor != spec.targetFloor {
					t.Errorf("ended at map %d (%d,%d): %s", e.floor, e.x, e.y, detail)
				} else if spec.encounter == 0 && e.assistTask != nil {
					t.Errorf("transit did not finish: %s", detail)
				} else if spec.encounter > 0 && (e.assistTask == nil || e.assistTask.training.area != spec.encounter ||
					e.inv[data.EquipSlots] != nil || e.inv[data.EquipSlots+1] == nil) {
					t.Errorf("expected confirmed encounter area and exactly one ticket used: %s", detail)
				}
				if spec.featherLanding != nil {
					if _, item := w.playerHeldFeather(e, spec.targetFloor); item != nil || e.char.Gold != startingGold-featherPrice {
						t.Errorf("feather should be used once at the quoted price, gold %d", e.char.Gold)
					}
					if companionID != 0 && (w.players[companionID].floor != spec.targetFloor || w.players[companionID].party != e.party) {
						t.Error("native group feather must keep and carry the team")
					}
				}
			})
			if w.Panics() != 0 {
				t.Error("route panicked")
			}
		})
	}
}

func TestLegacyFlightRejectsChangedSource(t *testing.T) {
	for _, variant := range []string{"wrong row", "different use", "extra step", "different map", "other script"} {
		t.Run(variant, func(t *testing.T) {
			code := featherPurchaseSteps("精灵的羽毛")
			code[14] = []string{"buy", "2", "1"}
			code = append(code, []string{"waitmap", "1100", "3", "s"}, []string{"end"})
			p := &activities.Script{ID: "assa-300c71770c6d", Category: "任务", Floor: fishingVillage, Anchor: activities.Point{64, 58}, Code: code}
			switch variant {
			case "wrong row":
				code[14][1] = "9"
			case "different use":
				code[16][1] = "other"
			case "extra step":
				p.Code = append(code, []string{"buy", "1", "1"})
			case "different map":
				code[17][1] = "3400"
			case "other script":
				p.ID = "quest"
			}
			normalizeLegacyFlight(p)
			if p.StartFeather != 0 || p.Category != "任务" || strings.HasPrefix(p.Code[14][1], "feather:") {
				t.Fatal("rewrote changed flight")
			}
		})
	}
}

func TestGoldCaveWaypoint(t *testing.T) {
	for _, id := range []string{goldCaptureScriptID, goldCaveAssistImportID, "other"} {
		p := &activities.Script{ID: id, Code: [][]string{
			{"waitmap", "60055"}, {"walkpos", "27", "74"}, {"walkpos", "25", "49"},
			{"walkpos", "35", "34"}, {"waitmap", "60056"},
		}}
		before := experienceSourceVersion(p)
		run := &residentScriptRun{residentScriptFrame: residentScriptFrame{script: p, pc: 2}}
		check := func(floor int, want activities.Point) {
			t.Helper()
			if got, ok := run.walkTarget(floor, "walkpos", p.Code[2][1:]); !ok || got != want {
				t.Errorf("%s on %d got %v, want %v", id, floor, got, want)
			}
		}
		original := activities.Point{25, 49}
		if id == "other" {
			check(60055, original)
			continue
		}
		check(60055, activities.Point{48, 49})
		check(60056, original)
		if run.status(time.Time{}).Step != "走向 (48,49)" || experienceSourceVersion(p) != before {
			t.Errorf("%s should report the actual waypoint without changing the checkpoint version", id)
		}
		p.Code[3] = []string{"walkpos", "31", "58"}
		check(60055, original)
	}
}
