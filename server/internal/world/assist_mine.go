package world

import (
	"crypto/sha256"
	"fmt"
	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const mineID = playerQuestPrefix + "mine-certificate"

var mineSite = activities.Route{Floor: 10603, At: activities.Point{33, 10}, Action: "encounter", Encounter: 239}

type mineRun struct {
	ore              int
	book, challenged bool
	rock             *entity
}

func mineReserved(i int) bool { return i == 2471 || i == 2474 || i == 2477 }
func (w *World) mineHash(e *entity) string {
	return fmt.Sprintf("mine:%d:%d", w.countItem(e, 2471), w.countItem(e, 2477))
}
func (w *World) mineOffer() residentSupplyPurchase {
	return w.activityShopOffer(activities.Route{Floor: 100, At: activities.Point{412, 337}, NPC: "genout/ss_100_412_337", Item: 2477})
}
func (w *World) mineEntry(e *entity) proto.AssistScript {
	k := w.countItem(e, 2471)
	a := proto.AssistScript{ID: mineID, Title: "超特级矿证书", Native: true, Category: "任务", Folder: "版本任务 › 1.82",
		Purpose: "萨村单人出发，缺权利书时购买一本。进坑挑战落石，矿工只在没有矿石时赠送一块。第二矿点集齐五块，去五层换一张采石鉴定书。",
		Steps:   []string{fmt.Sprintf("超特级矿石（%d/5）", k), "五层鉴定家换证"}, Materials: []string{"超特级矿石 5 块"}, MaterialIDs: []int{2471}}
	slots, budget := w.mineRequirements(e)
	a.GoldBudget = budget
	switch {
	case e.party != nil:
		a.Reason = "请单人入坑"
	case e.floor != 1006 && e.floor != 1000 && e.floor != 100 && (e.floor < 10601 || e.floor > 10605):
		a.Reason = "请从萨村出发"
	case w.hasItem(e, 2474):
		a.Reason = "已持有采石鉴定书"
	case k >= 8:
		a.Reason = "已达到多证档，请手动鉴定或先寄存多余矿石"
	case k < 5 && e.floor > 10603:
		a.Reason = "请先回三层补矿"
	case a.GoldBudget > 0 && e.floor >= 10601:
		a.Reason = "请先回柜台购买采石权利书"
	case e.char.Gold < a.GoldBudget:
		a.Reason = "购买权利书需要 1000 石币"
	case w.freeBagSlots(e) < slots:
		a.Reason = fmt.Sprintf("请预留 %d 格背包", slots)
	case w.game.Items[2474] == nil || w.game.Items[2471] == nil:
		a.Reason = "请核对矿石和鉴定书资料"
	}
	return a
}

func (w *World) mineRequirements(e *entity) (slots, budget int) {
	k := w.countItem(e, 2471)
	slots = max(0, 5-k)
	if k < 5 && !w.hasItem(e, 2477) {
		slots++
		budget = 1000
	}
	return
}

func mineEastOfRock(e *entity) bool {
	return e.floor == 10603 && e.x > 42 && e.x <= 46 && e.y >= 21 && e.y <= 26
}

func (w *World) mineGate() *entity {
	return w.mineNPC(&entity{floor: 100}, 412, 339, "e0c96880d91b699a1acee3c1b02cd8e96488f148ca5e7ce8e997b540ef574265")
}

func (w *World) mineRock() *entity {
	return w.mineNPC(&entity{floor: 10603}, 42, 24, "6e2a3bb192a6bd6c23cc3fde4a8e1ff3c6c98deaf3fe174affaa606ca1edfd2a")
}

func (w *World) residentMine(e *entity) (proto.AssistScript, float64) {
	none := proto.AssistScript{}
	if e.floor != 1000 && e.floor != 100 && !(e.floor == 1006 && w.hasItem(e, 2477)) && (e.floor < 10601 || e.floor > 10605) || !w.residentIslandQuestReady(e) {
		return none, 0
	}
	r := e.aiActor.resident
	if r.lastScript == mineID && w.now().Before(r.lastScriptUntil) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: mineID}) {
		return none, 0
	}
	a := w.mineEntry(e)
	if a.Reason != "" || w.residentDiscretionaryGold(e) < a.GoldBudget {
		return none, 0
	}
	return w.residentMineReadiness(e, a)
}

func (w *World) residentMineReadiness(e *entity, a proto.AssistScript) (proto.AssistScript, float64) {
	none := proto.AssistScript{}
	ore := w.countItem(e, 2471)
	// Area 239 covers the ore hunt, not the five enemies blocking entry.
	// Check before committing to the trip, even with a permit in hand.
	if ore == 0 || mineEastOfRock(e) {
		rock := w.mineRock()
		if rock == nil || !w.npcEnemyValid(rock) {
			return none, 0
		}
		if (e.floor != 10603 || !rock.hidden()) && w.guardAttackRisk(e, rock, "落石") != "" {
			return none, 0
		}
	}
	if ore >= 5 {
		return a, 6
	}
	pet := w.petAt(e, e.pets.Battle)
	if pet == nil || pet.HP <= 0 || w.residentDownBlocked(e, 239) || w.residentSharedTrainingDanger(e, 239) {
		return none, 0
	}
	if a.ID == mineID && e.floor == 100 && !w.hasItem(e, 2477) && ore == 0 && max(abs(e.x-412), abs(e.y-337)) > 20 {
		return none, 0
	}
	return a, 5
}

// Use the same exits and checkpoints as the five manual legs.
func (w *World) mineWalk(e *entity, t *playerAssistTask, start int, path []classicWalkPoint) {
	f := start
	r := activities.Route{Floor: e.floor, Action: "walk", FallbackCheckpoints: true}
	for _, p := range path {
		if f == e.floor {
			r.At = activities.Point{p.x, p.y}
			r.To = p.to
			if p.to != 0 {
				break
			}
			r.Checkpoints = append(r.Checkpoints, r.At)
		}
		if p.to != 0 {
			f = p.to
		}
	}
	if r.To == 0 && len(r.Checkpoints) > 0 {
		r.Checkpoints = r.Checkpoints[:len(r.Checkpoints)-1]
	}
	w.walkPlayerAssistRouteStep(e, t, r, aiWaypoint{x: r.At[0], y: r.At[1], exitFloor: r.To}, func() {})
}
func (w *World) mineNPC(e *entity, x, y int, digest string) *entity {
	for _, n := range w.floors[e.floor] {
		if n.x == x && n.y == y && n.npc != nil && fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) == digest {
			return n
		}
	}
	return nil
}
func (w *World) mineTalk(e *entity, t *playerAssistTask, n *entity, action string) {
	t.answering = true
	result := e.captureResidentNPC()
	defer func() { t.answering = false; e.residentNPC = nil }()
	w.runAssistDialogue(e, t, activities.Step{Target: activities.Route{Floor: e.floor, At: activities.Point{n.x, n.y}, Action: action}, DialogueEvent: -1, DialogueType: "exchange"}, n, result)
	if e.window != nil && e.window.npc == n.id {
		w.dismissWindow(e)
	}
}
func (w *World) stepMine(e *entity, t *playerAssistTask) {
	stop := func(s string) { w.finishPlayerAssistTask(e, "stopped", s) }
	m := t.mine
	k := w.countItem(e, 2471)
	a := w.mineEntry(e)
	if a.Reason != "" {
		stop(a.Reason)
		return
	}
	if k < m.ore || m.book != w.hasItem(e, 2477) {
		stop("权利书或矿石已变动，请重新确认")
		return
	}
	m.ore = k
	if w.tickGuardRecovery(e, t) {
		return
	}
	if p, s := e.fieldRecoveryPolicy(); s.paused {
		w.pausePlayerAssistUntil(e, s.pauseTrigger, "请先恢复体力", assistResumeCondition{encounterHP: p.resumeAt})
		return
	}
	t.sendStatus(e, "running", a.Steps[0], false)
	approach := func(x, y, radius int) bool {
		goal := aiWaypoint{x: x, y: y, radius: radius}
		if goal.reached(e.x, e.y) {
			return true
		}
		w.walkPlayerAssistRoute(e, t, activities.Route{Floor: e.floor, At: activities.Point{x, y}, Action: "walk"}, goal)
		return false
	}
	switch e.floor {
	case 1006:
		w.mineWalk(e, t, 1006, []classicWalkPoint{{10, 20, 1000}})
	case 1000, 100:
		if e.floor == 1000 || max(abs(e.x-411), abs(e.y-337)) > 6 {
			w.mineWalk(e, t, 1000, mineShop)
			return
		}
		if a.GoldBudget > 0 {
			if !approach(411, 337, 0) {
				return
			}
			o := w.mineOffer()
			if o.shop == nil || o.good.price != a.GoldBudget || t.goldRemaining != o.good.price || isResident(e) && w.residentDiscretionaryGold(e) < o.good.price {
				stop("请核对柜台和权利书费用")
				return
			}
			gold := e.char.Gold
			if !w.buyActivityShopItem(e, o) || !w.hasItem(e, 2477) || e.char.Gold != gold-o.good.price {
				stop("权利书购买失败")
				return
			}
			m.book = true
			t.goldRemaining = 0
			return
		}
		if !approach(411, 339, 0) {
			return
		}
		n := w.mineGate()
		if n == nil || n.hidden() {
			stop("请核对入口")
			return
		}
		w.mineTalk(e, t, n, "gate")
		if e.floor != 10601 {
			stop("未能进入矿坑")
		}
	case 10601, 10602:
		w.mineWalk(e, t, 10601, mineLower)
	case 10603:
		// A restart or the native revival timer can put the rock back
		// between the worker and the second stop, even after the gift.
		east := mineEastOfRock(e)
		if k == 0 || east {
			rock := w.mineRock()
			if rock == nil {
				stop("请核对落石")
				return
			}
			if !rock.hidden() {
				if m.challenged {
					stop("落石未移开，请重新挑战")
					return
				}
				x := 41
				if east {
					x = 43
				}
				if !approach(x, 24, 0) {
					return
				}
				if w.npcEnemyBusy(rock) {
					w.waitForAssistGuard(e, rock)
					return
				}
				if w.belowEncounterHP(e, 65) {
					w.pausePlayerAssistUntil(e, w.encounterHPReason(e, 65), "请恢复体力再挑战落石", assistResumeCondition{encounterHP: 65})
					return
				}
				m.rock = rock
				w.mineTalk(e, t, rock, "battle")

				if e.fight == nil || e.fight.room.npc != rock {
					stop("未能挑战落石")
					return
				}
				m.challenged = true
				return
			}
			m.challenged = false
		}
		if k == 0 {
			if !approach(45, 23, 1) {
				return
			}
			n := w.mineNPC(e, 45, 23, "8e8e9e7ce8e2c1d89227d2309e70f9cec0a227e48c14a20cdba924e7bfdfadaa")
			if n == nil || n.hidden() {
				stop("请核对矿工")
				return
			}
			w.mineTalk(e, t, n, "exchange")
			if w.countItem(e, 2471) != 1 {
				stop("矿工未交付首块矿石")
			}
			return
		}
		if k < 5 {
			if e.x != 33 || e.y != 10 {
				w.mineWalk(e, t, 10603, mineSecond)
				return
			}
			r := mineSite
			if !w.activityEncounterEnabled(e, r) || w.residentDownBlocked(e, 239) {
				stop("请检查驱魔和遇敌设置")
				return
			}
			if w.belowEncounterHP(e, 40) {
				w.pausePlayerAssistUntil(e, w.encounterHPReason(e, 40), "请先恢复体力", assistResumeCondition{encounterHP: 40})
				return
			}
			w.assistStationary(e, &t.nextEncounter)
			return
		}
		fallthrough
	case 10604, 10605:
		if e.floor != 10605 || e.x != 40 || e.y != 36 {
			w.mineWalk(e, t, 10603, mineExchange)
			return
		}
		n := w.mineNPC(e, 42, 36, "04f3a2c42cf88f191b5e2ae499ea170bf330660024fdcba73e54123126873895")
		if n == nil || n.hidden() {
			stop("请核对鉴定家")
			return
		}
		w.mineTalk(e, t, n, "exchange")
		if w.countItem(e, 2471) == k-5 && w.countItem(e, 2474) == 1 {
			w.finishPlayerAssistTask(e, "done", "获得一张采石鉴定书")
			return
		}
		stop("请核对鉴定结果")
	}
}
