package world

import "sa/server/internal/activities"

const (
	mmFordWalk       = "mm-journey-ford-practice"
	mmFordTicket     = "mm-ford-practice-ticket"
	mmBlueTicket     = "mm-blue-ticket"
	fordPublicAdvice = "一代 MM 解限到 45 后，" + fordAdvice + blueAdvice + "去福村用 13065，练满去奇喀喀用 13066。两种羽毛仅限单人，带货或携带 2609、2704 时勿飞。"
	fordAdvice       = "从福尔德村出发，到 30104（20,40）附近练至 45 级。野怪约 44–46 级，先检查战力和人宠补给。"
	blueAdvice       = "换回主战宠，单人从奇喀喀村出发。人物须满 65 级并完成成人礼。"
)

var fordAnchor = aiWaypoint{x: 20, y: 40}

// Cut the transport road at both ends. Never enter Dana or run later actions.
func (w *World) withFordPractice(programs []*activities.Script) []*activities.Script {
	for _, p := range programs {
		if p.ID != "s2-219ba97dbc1e" {
			continue
		}
		if w.game == nil || p.Floor != 5001 || p.Unavailable != "" || p.Composite() || p.Goal != nil || p.Contract == nil || p.StartFeather != 0 {
			return programs
		}
		req, cost := p.Requirements(), p.Contract.Consumes
		if req.At == nil || req.At.Floor != 5001 || req.At.Anchor != (activities.Point{21, 16}) ||
			req.CharLevel != 0 || req.MaxLevel != 0 || req.Pet != nil || req.Gold != 0 ||
			req.FreeBag != 0 || req.FreePetSlots != 0 || len(req.Items)+len(req.Events)+len(req.Gates) != 0 ||
			cost.Gold != 0 || len(cost.Items) != 0 {
			return programs
		}
		road, err := w.compileScript2Route(p, nil)
		if err != nil {
			return programs
		}
		var path []classicWalkPoint
		for _, s := range road.Steps {
			if s.Action != activities.RouteWalk && s.Action != activities.RouteWarp || s.WalkOverride != (activities.Point{}) || s.ProtectPoint {
				return programs
			}
			if len(path) == 0 {
				if s.Floor == 5001 {
					continue
				}
				if s.Floor != 5000 || s.At != (activities.Point{50, 28}) || s.Action != activities.RouteWalk {
					return programs
				}
			}
			if s.Action == activities.RouteWarp && !(s.Floor == 5000 && s.To == 300 || s.Floor == 300 && s.To == 30104) {
				return programs
			}
			path = append(path, classicWalkPoint{s.At[0], s.At[1], s.To})
			if s.Floor == 30104 && s.Action == activities.RouteWalk && s.At == (activities.Point{fordAnchor.x, fordAnchor.y}) {
				n := len(programs)
				w.classicWalkBuilder(&programs, "MM · ", fordAdvice)(mmFordWalk, "40–44 级 · 福村到练宠点", 5000, path)
				if len(programs) > n {
					programs[n].Contract.Requires.WildLevel = req.WildLevel
					programs[n].Folder = "玛蕾菲雅 › 带MM看风景脚本"
				}
				break
			}
		}
		break
	}
	return programs
}

func fordStage(e *entity, m *Pet) bool {
	return m != nil && !m.Away && m.Owner == e.char.ID && m.TempNo == transPetRebel && m.Level >= 40 && m.Level < 45 && m.LimitLevel == 45
}

func fordTraining(e *entity, m *Pet) bool { return e.floor == 30104 && fordStage(e, m) }

func (w *World) blueTicket(e *entity) int { return w.marefiaSoloFeather(e, 13066, "0 3400 63 48") }

func (w *World) fordHint(e *entity) (string, string) {
	switch e.floor {
	case 30104, 300, 5000:
		if e.floor == 30104 && max(abs(e.x-fordAnchor.x), abs(e.y-fordAnchor.y)) <= 2 {
			return "", "已到练宠点。" + fordAdvice
		}
		d := w.importedAssistRoutes[mmFordWalk]
		if d.script != nil {
			if _, _, ok := w.nativeTrainingRouteStep(e, d, -1); ok {
				return mmFordWalk, fordAdvice
			}
		}
		return "", "请检查福村起点（50,28）或回到原路线。" + fordAdvice
	}
	if w.kelFlightBlocked(e) {
		return "", kelNoFlight + fordAdvice
	}
	if w.importedAssistRoutes[mmFordWalk].script != nil && w.airportFeatherSlot(e) >= 0 {
		return "", "可手动使用福尔德单人羽毛（13065）。" + fordAdvice
	}
	return "", "请自行前往福村。" + fordAdvice
}

func (w *World) residentFordLeg(e *entity) (*Pet, string) {
	slot, m, block := journeyPet(e)
	if block != "" || m == nil || m.TempNo != transPetRebel || m.EnemyID != 1479 || m.LimitLevel != 45 || !e.eventDone(70) || !w.hasItem(e, 19624) || e.pets.Battle == slot || !w.residentBattlePetAvailable(e, e.pets.Battle) {
		return nil, ""
	}
	hp, mp := w.maxHPMP(e)
	if e.char.HP*4 < hp*3 || e.char.MP*2 < mp {
		return nil, ""
	}
	if m.Level == 45 {
		if e.char.Level < 65 || !e.eventDone(4) || !w.marefiaRouteReady(e, blueSceneryID, 3400, 21201) || w.pickSceneryPet(e, 45, 21201, true).pet != m {
			return nil, ""
		}
		d := w.importedAssistRoutes[blueSceneryID]
		at := *e
		switch e.floor {
		case 30104:
			ticket := w.blueTicket(e)
			if w.kelFlightBlocked(e) || ticket < 0 || !w.aiWalkable(3400, 63, 48) {
				return nil, ""
			}
			at = afterPracticeFlight(e, ticket, 3400, 63, 48)
		case 3400, 200, 21201:
		default:
			return nil, ""
		}
		if !w.residentScriptReadyWithSpace(&at, d.program, 0) {
			return nil, ""
		}
		if e.floor == 30104 {
			if !w.practiceLandingReady(&at, d) {
				return nil, ""
			}
			return m, mmBlueTicket
		}
		if _, _, ok := w.nativeTrainingRouteStep(e, d, -1); ok {
			return m, blueSceneryID
		}
		return nil, ""
	}
	if !fordStage(e, m) || w.residentRecoverySlotFor(e, true, false, 1) < 0 || !w.marefiaRouteReady(e, mmFordWalk, 5000, 30104) {
		return nil, ""
	}
	at := *e
	at.floor, at.x, at.y = 30104, fordAnchor.x, fordAnchor.y
	if w.residentPetPracticeOffer(&at) != slot {
		return nil, ""
	}
	d := w.importedAssistRoutes[mmFordWalk]
	switch e.floor {
	case 3300:
		ticket := w.airportFeatherSlot(e)
		if w.kelFlightBlocked(e) || ticket < 0 {
			return nil, ""
		}
		landing := afterPracticeFlight(e, ticket, 5000, 45, 53)
		if w.practiceLandingReady(&landing, d) {
			return m, mmFordTicket
		}
	case 5000, 300, 30104:
		if id, _ := w.fordHint(e); id == mmFordWalk {
			return m, id
		}
	}
	return nil, ""
}

// The scheduler chooses a battle pet before field care. A hard hit can
// invalidate the practice bid itself. Preserve the trainee for one recovery
// action while training if the resident has appropriate supplies.
func (w *World) fordCarePending(e *entity) bool {
	if e.floor != 30104 || e.party != nil || e.aiActor.owner != nil || e.busy() || e.window != nil || e.assistTask != nil || e.char.HP == 0 {
		return false
	}
	r := e.aiActor.resident
	m := r.practicePet
	if r.intent.Goal != "pet" || r.script != nil || r.returning || m == nil || m != w.petAt(e, e.pets.Battle) ||
		!w.residentBattlePetAvailable(e, e.pets.Battle) || !w.residentMarefiaTrainee(e, m) {
		return false
	}
	hp, _ := w.maxHPMP(e)
	if e.char.HP >= 0 && e.char.HP*4 < hp*3 {
		return w.residentRecoverySlot(e, true, false) >= 0
	}
	return m.HP*4 < w.petMaxHP(m)*3 && w.residentRecoverySlotFor(e, true, false, w.petMaxHP(m)-m.HP) >= 0
}

// Once the veteran is back, spend a ration for the next leg only if
// restoring the resident would leave a usable ticket and a viable route.
func (w *World) prepareBlueDeparture(e *entity, hp, mp int) bool {
	hurt := e.char.HP > 0 && e.char.HP*4 < hp*3
	if !hurt && e.char.MP*2 >= mp || e.char.HP == 0 || e.inv == nil || w.blueTicket(e) < 0 {
		return false
	}
	// Do not spend a single-resource ration on an impossible departure.
	if e.char.MP*2 < mp && w.residentRecoverySlot(e, false, false) < 0 {
		return false
	}
	if hurt && w.residentRecoverySlot(e, true, false) < 0 {
		if i, _, _ := w.residentHealingSpirit(e, hp-e.char.HP, e.char.MP, false, false); i < 0 {
			return false
		}
	}
	at := *e
	at.char.HP, at.char.MP = hp, mp
	if _, leg := w.residentMarefiaLeg(&at); leg != mmBlueTicket {
		return false
	}
	return w.prepareResidentFieldRecovery(e, hp, hurt, e.char.MP*2 < mp, true)
}

// On the departure tick the normal strength ranking can immediately put a
// well-grown MM back in battle. Keep a fit veteran for this handoff only.
func (w *World) keepBlueVeteran(e *entity) bool {
	if e.floor != 30104 && e.floor != 3400 || e.party != nil || e.aiActor.owner != nil || e.aiActor.resident.petChoiceRoom != nil ||
		e.aiActor.resident.returning || e.inv == nil || e.pets == nil || e.aiActor.resident.intent.Goal != "pet" {
		return false
	}
	d := w.importedAssistRoutes[blueSceneryID]
	if w.aiActors == nil || !w.aiActors.expeditions || d.program == nil || d.program.Unavailable != "" || d.script == nil || d.floor != 21201 {
		return false
	}
	slot, m, block := journeyPet(e)
	if block != "" || m == nil || m.TempNo != transPetRebel || m.EnemyID != 1479 || m.Level != 45 || m.LimitLevel != 45 || slot == e.pets.Battle ||
		!w.residentBattlePetAvailable(e, e.pets.Battle) || !e.eventDone(70) || !w.hasItem(e, 19624) || !e.eventDone(4) || e.char.Level < 65 {
		return false
	}
	if e.floor == 30104 && (w.blueTicket(e) < 0 || w.kelFlightBlocked(e)) {
		return false
	}
	veteran := e.pets.Pets[e.pets.Battle]
	return veteran.HP*2 >= w.petMaxHP(veteran) && w.petLoyalty(e, veteran) >= residentSafeBattleLoyalty
}
