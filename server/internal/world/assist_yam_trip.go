package world

import (
	"fmt"
	"slices"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const yamTripID = playerQuestPrefix + "yam-trip"

func (w *World) yamTripHash(e *entity) string {
	return fmt.Sprintf("yam:%d/%d/%d/%d/%d/%d/%d/%t/%t/%t/%t", w.countItem(e, 13070), w.countItem(e, 13072), w.countItem(e, 2416), w.countItem(e, 2423), w.countItem(e, 13061), w.countItem(e, 2474), w.countItem(e, 2448), e.eventNow(3), e.eventDone(3), e.eventNow(5), e.eventDone(5))
}

// North 37, 3846–4008. Keep the actual axe and letter exchanges in
// yamPlan. These legs only reach the issuer or leave after the award.
func (w *World) yamTripPlan(e *entity) (proto.AssistScript, *mengRun) {
	a := proto.AssistScript{ID: yamTripID, Title: "矿坑换证后 · 去卡坦送斧", Native: true, Category: "任务", Folder: "版本任务 › 1.82", Purpose: "单人从矿坑出发。备齐两村单人票且能补回用票时可直飞，否则步行过愿藏桥，遇守卫要战斗。缺送斧用票时在当地各买一张，每张 2000 石币。抵达后另选亚姆亚姆的斧头。", Steps: []string{"前往卡坦村", "备齐送斧的两张单人票"}}
	fail := func(s string) (proto.AssistScript, *mengRun) { a.Reason = s; return a, nil }
	back := e.eventDone(5)
	if w.north34Axe(e) {
		switch e.floor {
		case 2006, 2000, 2009, 7407, 7119, 7203, 7305:
			a.Title = "马祖送信后 · 寄放店备票"
			a.Progress = "回记录点后准备送斧"
			a.Purpose = "在寄放店取霍特尔单人票和卡坦单人票，可寄放萨村余票，每件 50 石币。用卡坦票飞到卡坦，留霍特尔票送斧。"
			if w.hasItem(e, 13072) && w.hasItem(e, 13070) {
				a.Purpose = "已带齐两地单人票，用卡坦票飞到卡坦，保留霍特尔票送斧。"
			}
			return fail(a.Purpose + "到村后再选准备，缺卡坦回信票需 2000 石币。")
		case 1300, 1302, 1400:
			a.Title = "马祖送信后 · 去卡坦送斧"
			a.Progress = "在霍特尔备票，步行去卡坦。也可回记录点取霍特尔和卡坦单人票，直飞卡坦"
			if e.floor == 1400 {
				a.Progress = "已到卡坦，核对送斧用票"
			}
			a.Purpose = "霍特尔和卡坦单人票各需一张，缺票可在当地按每张 2000 石币补买。到卡坦后选择亚姆亚姆的斧头。"
		}
	}
	if back {
		a.Title = "亚姆改良斧 · 回萨村"
		a.Purpose = "带改良斧和采石鉴定书回萨村。确认使用萨村单人票，缺票步行经愿藏桥，遇守卫要战斗。"
		a.Steps = []string{"回萨姆吉尔村"}
	}
	if e.floor == 100 && (e.x < 240 || e.x > 650 || e.y < 140 || e.y > 510) {
		return fail("请从矿坑或卡坦附近出发")
	}
	if !w.hasItem(e, 2474) {
		return fail("请先取得采石鉴定书")
	}
	if e.party != nil || e.bus != nil || residentHasFreight(e) {
		return fail("请先交货并单人出发")
	}
	if back {
		if !e.eventDone(3) || !w.hasItem(e, 2448) || e.floor != 1400 && e.floor != 100 {
			return fail("请带改良斧从卡坦村出发")
		}
	} else if e.eventDone(3) || e.eventNow(3) || e.eventNow(5) || w.hasItem(e, 2416) || w.hasItem(e, 2423) || w.hasItem(e, 2448) {
		return fail("请核对亚姆送斧进度")
	}
	f := e.floor
	m := &mengRun{signature: w.yamTripHash(e)}
	add := func(kind, title string, x, y, to, id int, via ...activities.Point) {
		m.legs = append(m.legs, gemLeg{title: title, feather: id, route: activities.Route{Floor: f, Action: kind, At: activities.Point{x, y}, To: to, Checkpoints: via, FallbackCheckpoints: true}})
		if to != 0 {
			f = to
		}
	}
	flight := func(id, to int, name string) bool {
		if residentHasFreight(e) || w.automaticWarpBlocked(e) || !playerFeatherFits(e, w.game.Items[id], to) || w.protectPlayerQuestFeather(e, activities.Step{Target: activities.Route{Action: "feather", To: to}}).Blocked != "" {
			return false
		}
		a.MaterialIDs = []int{id}
		a.Materials = []string{name}
		add("feather", name, 0, 0, to, id)
		return true
	}
	bridge := func(y int) bool {
		n := w.mineNPC(&entity{floor: 100}, 472, 297, mengNPCs[[3]int{100, 472, 297}])
		if n == nil || !n.hidden() && (w.guardAttackRisk(e, n, "愿藏") != "" || isResident(e) && !w.sotBridgeCanPass(e)) {
			return false
		}
		if y == 298 {
			add("walk", "到愿藏桥", 472, y, 0, 0)
		}
		add("battle", "挑战愿藏", 472, 297, 0, 0)
		return true
	}
	hot, kat := w.hasItem(e, 13072), w.countItem(e, 13070)
	if back {
		if f == 1400 && w.hasItem(e, 13061) {
			if !flight(13061, 1000, "萨村单人羽毛") {
				return fail(automaticWarpAdvice)
			}
		} else {
			if f == 1400 {
				add("walk", "离开卡坦村", 71, 116, 100, 0)
			}
			if e.floor != 100 || e.y <= 296 {
				west, north := w.gemRoad("meng-katan"), w.gemRoad("meng-hotter")
				if len(west) != 3 || len(north) != 2 {
					return fail("请核对返萨道路")
				}
				via := slices.Concat(north[0].route.Checkpoints, west[1].route.Checkpoints)
				slices.Reverse(via)
				add("walk", "从卡坦绕行到愿藏桥北", 472, 296, 0, 0, via...)
				if !bridge(296) {
					return fail("请先核对愿藏桥和战力")
				}
			}
			add("walk", "走回萨村", 638, 492, 1000, 0, activities.Point{470, 303}, activities.Point{476, 341}, activities.Point{506, 371}, activities.Point{531, 399}, activities.Point{573, 439}, activities.Point{609, 479}, activities.Point{629, 491})
		}
		add("arrive", "已带改良斧回萨村", 0, 0, 0, 0)
	} else {
		if f >= 10601 && f <= 10605 {
			// Walking preserves the last Katan fare for the letter if a
			// replacement would dip into the resident's reserve.
			available := e.char.Gold
			if isResident(e) {
				available = w.residentDiscretionaryGold(e)
			}
			if hot && kat > 0 && (kat > 1 || available >= sotReturnPrice) && flight(13070, 1400, "卡坦单人羽毛") {
				kat--
			} else {
				for _, p := range []classicWalkPoint{{11, 4, 10604}, {4, 3, 10603}, {7, 3, 10602}, {7, 41, 10601}, {28, 49, 100}} {
					if f == p.to+1 || f == 10601 && p.to == 100 {
						add("walk", "走出矿坑", p.x, p.y, p.to, 0)
					}
				}
			}
		}
		if f == 100 && (e.floor != 100 || e.y > 220) {
			if e.floor != 100 || e.y >= 298 {
				if !bridge(298) {
					return fail("请先核对愿藏桥和战力")
				}
			}
			road := w.gemRoad("meng-hotter")
			if len(road) != 2 {
				return fail("请核对霍特尔村入口")
			}
			m.legs = append(m.legs, road[0])
			f = 1300
		}
		if f == 1300 || f == 1302 {
			if !hot {
				if f == 1300 {
					add("walk", "进入霍特尔商店", 33, 42, 1302, 0)
				}
				add("buy", "买霍特尔单人票", 14, 15, 0, 13072)
				a.GoldBudget += sotReturnPrice
				hot = true
			}
			if f == 1302 {
				add("walk", "回霍特尔村", 15, 21, 1300, 0)
			}
			add("walk", "从霍特尔西行", 23, 62, 100, 0)
		}
		if f == 100 {
			road := w.gemRoad("meng-katan")
			if len(road) != 3 {
				return fail("请核对卡坦村入口")
			}
			m.legs = append(m.legs, road[1])
			f = 1400
		}
		if f != 1400 || !hot {
			return fail("请从矿坑或霍特尔村出发")
		}
		if kat == 0 {
			add("buy", "买卡坦单人票", 75, 102, 0, 13070)
			a.GoldBudget += sotReturnPrice
		}
		free := w.freeBagSlots(e)
		if len(a.MaterialIDs) > 0 {
			if k := residentFreightFeatherItemSlot(e, 13070); k >= 0 && e.inv[k].count() == 1 {
				free++
			}
		}
		if free < 1+a.GoldBudget/sotReturnPrice {
			return fail("请给单人票和斧头留足空间")
		}
		add("walk", "到亚姆亚姆身边", 69, 90, 0, 0)
		add("arrive", "已到卡坦，请选择亚姆亚姆的斧头", 0, 0, 0, 0)
	}
	for _, l := range m.legs {
		r := l.route
		if r.Action == "walk" && r.To != 0 {
			wp, ok := w.game.WarpAt(r.Floor, r.At[0], r.At[1])
			if !ok || wp.ToFloor != r.To || wp.Free != "" || wp.Period != "" {
				return fail("请核对村口或矿坑出口")
			}
		}
		if r.Action == "buy" && w.sotReplacement(e, sotShop(9, r.Floor)).shop == nil {
			return fail("请核对单人票和售价")
		}
	}
	if e.char.Gold < a.GoldBudget {
		return fail("单人票费用不足")
	}
	return a, m
}

func (w *World) yamTripEntry(e *entity) proto.AssistScript { a, _ := w.yamTripPlan(e); return a }

// After the mine, normal field care can leave the battle pet below
// the bridge's 90% threshold. Only spend medicine if health is the
// missing condition for the walk. The next decision still ranks the trip.
func (w *World) prepareYamBridge(e *entity) bool {
	if e.floor != 10605 || !w.hasItem(e, 2474) || !w.residentIslandQuestAvailable(e) ||
		!w.residentBattlePetAvailable(e, e.pets.Battle) || w.sotBridgeCanPass(e) {
		return false
	}
	probe, pets := *e, *e.pets
	pet := *w.petAt(e, e.pets.Battle)
	probe.pets = &pets
	pets.Pets[pets.Battle] = &pet
	probe.char.HP, _ = w.maxHPMP(e)
	pet.HP = w.petMaxHP(&pet)
	if trip, score := w.residentYamTrip(&probe); score <= 0 || len(trip.MaterialIDs) != 0 {
		return false
	}
	return w.recoverWithAssist(e, fieldRecovery{healHP: 90, petHP: 90, separateRideHP: true, medicine: true})
}

func (w *World) residentYamTrip(e *entity) (proto.AssistScript, float64) {
	none := proto.AssistScript{}
	if !e.eventDone(9) || !e.eventDone(38) || !w.hasItem(e, 2474) || !w.residentIslandQuestReady(e) || residentHasFreight(e) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: yamTripID}) {
		return none, 0
	}
	if _, n := sotProgress(e); n != 0 {
		return none, 0
	}
	if e.floor == 1400 && !e.eventDone(5) && w.hasItem(e, 13070) && w.hasItem(e, 13072) {
		return none, 0
	}
	// On the shared island map only resume an actual Yam departure.
	// A mining certificate alone does not make unrelated travel part of this trip.
	r := e.aiActor.resident
	if e.floor == 100 && residentYamRoad(e) == nil {
		// Walking during the cooldown discards the exact stop. Give this
		// guard handback one more cooldown window to plan from here.
		h := &r.sharedAssistHandback
		age := w.now().Sub(h.at)
		if !h.yamReplan || h.id != yamTripID || h.reason != assistReasonGuardBusy ||
			age < residentSharedAssistCooldown || age >= 2*residentSharedAssistCooldown || e.aiActor.retiring || e.aiActor.entity != e {
			return none, 0
		}
	}
	if r.lastScript == yamTripID && w.now().Before(r.lastScriptUntil) {
		return none, 0
	}
	a := w.yamTripEntry(e)
	if a.Reason != "" || a.GoldBudget > w.residentDiscretionaryGold(e) {
		return none, 0
	}
	return a, 5.5
}

// Only the location survives a temporary guard or recovery wait. The
// resident must check the guard, health and budget again after loading.
func yamRoadWait(t *playerAssistTask) bool {
	return t.result().State == assistTaskPaused && (t.reason == assistReasonGuardBusy || t.resume.encounterHP > 0 || t.recoveryHold != "")
}

// Only a timeout at the original guard is resumable. A new bid must
// still pass the normal cooldown, quest, health and fare checks.
func (w *World) expiredYamGuardStop(e *entity, task *playerAssistTask) *assistRoutePoint {
	g := task.resume.guard
	if g == nil || task.reason != assistReasonGuardBusy || !isResident(e) || e.aiActor.retiring || e.aiActor.entity != e || w.now().Before(g.until) || !g.sameEncounter(w, e) {
		return nil
	}
	run := e.aiActor.resident.sharedAssist
	if run == nil || run.id != yamTripID || run.task != task || run.closed {
		return nil
	}
	return residentYamRoad(e)
}
