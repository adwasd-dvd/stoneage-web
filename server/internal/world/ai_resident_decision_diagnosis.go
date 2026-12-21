package world

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// Diagnosis for the "no suitable training spot" decision point (#523, #530
// roadmap phase 4): for each candidate spot, the checks it fails, and the
// gaps those checks add up to. See ai_resident_decision.go.

// Gaps aggregate failing checks into what the resident lacks.
const (
	residentGapPet      = "pet_weak"
	residentGapChar     = "char_weak"
	residentGapLoyalty  = "loyalty"
	residentGapSupplies = "supplies"
	residentGapBag      = "bag"
	residentGapGear     = "gear"
	residentGapRoute    = "route"
)

// Checks name the failing test of one candidate spot.
const (
	residentCheckRouteLevel = "route_level"
	residentCheckPetLevel   = "pet_level"
	residentCheckLoyalty    = "loyalty"
	residentCheckSupplies   = "hp_supplies"
	residentCheckDanger     = "danger"
	residentCheckReach      = "reachability"
	residentCheckBag        = "bag_full"
	residentCheckGear       = "gear"
	residentCheckXP         = "xp"
	residentCheckOK         = "ok"
)

type residentCheckFailure struct {
	Check  string `json:"check"`
	Gap    string `json:"gap"`
	Detail string `json:"detail,omitempty"`
}

// residentSpotCheck is one candidate spot and the checks it failed, first
// failure first. A spot that passed has the single check "ok".
type residentSpotCheck struct {
	Spot     string                 `json:"spot"`
	Level    int                    `json:"level,omitempty"`
	Failures []residentCheckFailure `json:"failures"`
	rate     float64
	lower    *residentLowerSpot
	// qualityArea is set when the battle pet's level fits but its stats
	// do not (#610): another owned pet may fit it.
	qualityArea *data.EncountArea
}

type residentGapCount struct {
	Gap   string `json:"gap"`
	Spots int    `json:"spots"`
}

// residentLowerSpot is a reachable training candidate: an ordinary spot the
// waiting logic did not reach, or a lower-tier one (lower is set).
type residentLowerSpot struct {
	name      string
	floor     int
	area      int
	anchor    aiWaypoint
	transport *trainingTransportStop
	rate      float64
	xph       float64
	source    string
	risk      string
	lower     bool
}

type residentTrainingDiagnosis struct {
	Reason     string                 `json:"reason"`
	Level      int                    `json:"level"`
	Remote     bool                   `json:"remote,omitempty"`
	Resident   []residentCheckFailure `json:"resident,omitempty"`
	Spots      []residentSpotCheck    `json:"spots"`
	Gaps       []residentGapCount     `json:"gaps"`
	candidates []residentLowerSpot
	unlock     map[string]float64
	// qualityAreas are the areas that named the pet quality gap.
	qualityAreas []*data.EncountArea
	// disobedient marks a battle pet below the safe loyalty line of 20,
	// which attacks its owner or runs in most turns (BATTLE_PetLoyalCheck).
	disobedient bool
}

func (d residentTrainingDiagnosis) gapNames() []string {
	names := make([]string, 0, len(d.Gaps))
	for _, g := range d.Gaps {
		names = append(names, g.Gap)
	}
	return names
}

func (d residentTrainingDiagnosis) hasGap(gap string) bool {
	return slices.ContainsFunc(d.Gaps, func(g residentGapCount) bool { return g.Gap == gap })
}

// residentDecisionProbe stands the diagnosis where training starts: a
// resident waiting in the village is judged from its exit landing, like the
// gate layover recheck.
func (w *World) residentDecisionProbe(e *entity) *entity {
	r := e.aiActor.resident
	c := r.circuit
	if e.floor != c.villageFloor || len(c.leaveVillage) == 0 {
		return e
	}
	exit := c.leaveVillage[r.doorOffset%len(c.leaveVillage)]
	landing, ok := w.game.WarpAt(e.floor, exit.x, exit.y)
	if !ok || landing.ToFloor != fishingOutskirts {
		return e
	}
	probe := *e
	probe.floor, probe.x, probe.y = landing.ToFloor, landing.ToX, landing.ToY
	return &probe
}

// residentRemoteFromHub reports a resident away from its village circuit and
// the fishing island, outside a dungeon or a native route: a remote village
// such as Forde, Jiajia or a far field.
func (w *World) residentRemoteFromHub(e *entity) bool {
	r := e.aiActor.resident
	c := r.circuit
	switch e.floor {
	case c.villageFloor, c.homeFloor, c.clinicFloor, c.marketFloor, c.gearShopFloor, c.accessoryShopFloor,
		c.petShopFloor, fishingOutskirts, fishingVillage:
		return false
	}
	return residentDungeonAt(e.floor) == nil && r.nativeRouteID == "" && r.trainingRoute == nil
}

func (w *World) diagnoseResidentTraining(e *entity, reason string) residentTrainingDiagnosis {
	d := residentTrainingDiagnosis{Reason: reason, Level: e.char.Level, unlock: map[string]float64{}}
	d.Remote = w.residentRemoteFromHub(e)
	d.Resident = w.residentGlobalTrainingChecks(e, d.Remote)
	if pet := w.petAt(e, e.pets.Battle); pet != nil && w.residentBattlePetAvailable(e, e.pets.Battle) {
		d.disobedient = w.petLoyalty(e, pet) < residentSafeBattleLoyalty
	}
	probe := w.residentDecisionProbe(e)
	counts := map[string]int{}
	add := func(spot residentSpotCheck) {
		gaps := map[string]bool{}
		for _, f := range spot.Failures {
			if f.Gap != "" {
				gaps[f.Gap] = true
			}
		}
		for gap := range gaps {
			counts[gap]++
		}
		// A spot blocked by a single gap tells what fixing that gap is worth.
		if len(gaps) == 1 {
			for gap := range gaps {
				d.unlock[gap] = max(d.unlock[gap], spot.rate)
			}
		}
		if spot.lower != nil {
			d.candidates = append(d.candidates, *spot.lower)
		}
		if spot.qualityArea != nil {
			d.qualityAreas = append(d.qualityAreas, spot.qualityArea)
		}
		d.Spots = append(d.Spots, spot)
	}
	// Native routes report their own rejection; classify each one.
	var checks []residentStallAttempt
	w.inspectResidentNativeTraining(probe, &checks)
	for _, check := range checks {
		f := classifyResidentRouteCheck(check.Result, check.Detail)
		add(residentSpotCheck{Spot: check.Direction, Failures: []residentCheckFailure{f}, rate: residentDecisionTrainingPrior})
	}
	if w.game.Battle != nil {
		seen := map[int]bool{}
		consider := func(name string, level, event int, area *data.EncountArea, stop *trainingTransportStop) {
			if area == nil || seen[area.Index] || level > e.char.Level+15 {
				return
			}
			seen[area.Index] = true
			add(w.residentCheckTrainingArea(e, probe, name, level, event, area, stop))
		}
		// Transport stops first: the same area reached by the transport is
		// a usable option, not a cross-map route.
		for _, stop := range trainingTransportStops {
			consider(stop.name, stop.level, stop.event, w.trainingTransportArea(stop), &stop)
		}
		for _, dest := range residentTrainingDestinations {
			if dest.script == nil {
				consider(dest.name, dest.level, 0, w.game.Battle.AreaAt(dest.floor, dest.anchor.x, dest.anchor.y), nil)
			}
		}
		for _, area := range w.aiActors.training[probe.floor] {
			x, y := clamp(probe.x, area.X1, area.X2), clamp(probe.y, area.Y1, area.Y2)
			if max(abs(probe.x-x), abs(probe.y-y)) > residentDecisionLocalRange {
				continue
			}
			name := fmt.Sprintf("%s遇敌区 %d", w.floorName(probe.floor), area.Index)
			consider(name, 0, 0, &area, nil)
		}
	}
	for _, f := range d.Resident {
		counts[f.Gap]++
	}
	for gap, n := range counts {
		d.Gaps = append(d.Gaps, residentGapCount{Gap: gap, Spots: n})
	}
	slices.SortFunc(d.Gaps, func(a, b residentGapCount) int {
		return cmp.Or(cmp.Compare(b.Spots, a.Spots), cmp.Compare(a.Gap, b.Gap))
	})
	// Keep the most informative spots for the model and the history: the
	// nearest-level failures first.
	slices.SortStableFunc(d.Spots, func(a, b residentSpotCheck) int {
		return cmp.Compare(abs(a.Level-e.char.Level), abs(b.Level-e.char.Level))
	})
	if len(d.Spots) > residentDecisionSpotLimit {
		d.Spots = d.Spots[:residentDecisionSpotLimit]
	}
	slices.SortFunc(d.candidates, func(a, b residentLowerSpot) int { return cmp.Compare(b.rate, a.rate) })
	return d
}

func (w *World) floorName(floor int) string {
	if f := w.game.Floors[floor]; f != nil {
		return f.Name
	}
	return fmt.Sprint(floor)
}

// residentGlobalTrainingChecks are the resident-level checks every spot shares.
func (w *World) residentGlobalTrainingChecks(e *entity, remote bool) []residentCheckFailure {
	var out []residentCheckFailure
	hp, _ := w.maxHPMP(e)
	if e.char.HP >= 0 && e.char.HP*5 < hp*4 {
		out = append(out, residentCheckFailure{residentCheckSupplies, residentGapSupplies,
			fmt.Sprintf("人物 HP %d%% 需≥80%%", 100*max(0, e.char.HP)/max(1, hp))})
	}
	if w.freeBagSlots(e) < 3 {
		out = append(out, residentCheckFailure{residentCheckBag, residentGapBag, fmt.Sprintf("背包空位 %d 需≥3", w.freeBagSlots(e))})
	}
	if !w.residentBattlePetAvailable(e, e.pets.Battle) {
		out = append(out, residentCheckFailure{residentCheckPetLevel, residentGapPet, "没有可出战的宠物"})
	} else if pet := w.petAt(e, e.pets.Battle); pet != nil {
		if pet.HP*4 < w.petMaxHP(pet)*3 {
			out = append(out, residentCheckFailure{residentCheckSupplies, residentGapSupplies,
				fmt.Sprintf("战宠 HP %d%% 需≥75%%", 100*max(0, pet.HP)/max(1, w.petMaxHP(pet)))})
		}
		if loyalty := w.petLoyalty(e, pet); loyalty < residentSeaMinPetLoyalty {
			out = append(out, residentCheckFailure{residentCheckLoyalty, residentGapLoyalty,
				fmt.Sprintf("战宠忠诚 %d 需≥%d", loyalty, residentSeaMinPetLoyalty)})
		}
	}
	if e.inv[data.SlotArm] == nil || e.inv[data.SlotBody] == nil {
		out = append(out, residentCheckFailure{residentCheckGear, residentGapGear, "缺武器或护甲"})
	}
	if remote && !w.residentHubTravelReady(e) {
		out = append(out, residentCheckFailure{residentCheckReach, residentGapRoute, "身在外地，没有回枢纽村的羽毛，记录点也不在枢纽村"})
	}
	return out
}

// classifyResidentRouteCheck maps a native route rejection to a check and gap.
func classifyResidentRouteCheck(result, detail string) residentCheckFailure {
	text := result + " " + detail
	f := residentCheckFailure{Check: residentCheckReach, Gap: residentGapRoute, Detail: strings.TrimSpace(result + " " + detail)}
	has := func(words ...string) bool {
		return slices.ContainsFunc(words, func(s string) bool { return strings.Contains(text, s) })
	}
	switch {
	case has("人物等级低于"):
		f.Check, f.Gap = residentCheckRouteLevel, residentGapChar
	case has("背包"):
		f.Check, f.Gap = residentCheckBag, residentGapBag
	case has("忠诚"):
		f.Check, f.Gap = residentCheckLoyalty, residentGapLoyalty
	case has("耐久不足", "HP"):
		f.Check, f.Gap = residentCheckSupplies, residentGapSupplies
	case has("石币不足", "补买"):
		f.Check, f.Gap = residentCheckSupplies, residentGapSupplies
	case has("危险", "战败", "近期失败"):
		f.Check, f.Gap = residentCheckDanger, residentGapChar
		if has("战宠", "宠物") {
			f.Gap = residentGapPet
		}
	case has("战宠", "宠物", "海路安全"):
		f.Check, f.Gap = residentCheckPetLevel, residentGapPet
	case has("实测收益"):
		f.Check, f.Gap = residentCheckXP, residentGapRoute
	case has("风险与经验预估"):
		f.Check, f.Gap = residentCheckXP, residentGapChar
	}
	return f
}

// residentAreaMonsterLevel is the usual monster level of an area, weighted by
// encounter group and enemy probabilities.
func (w *World) residentAreaMonsterLevel(e *entity, area *data.EncountArea) int {
	bd := w.game.Battle
	total, sum := 0, 0
	for i, gid := range area.Groups {
		group := bd.Groups[gid]
		if group == nil || area.GroupProbs[i] <= 0 || group.AppearItem > 0 && !w.hasItem(e, group.AppearItem) ||
			group.HideItem > 0 && w.hasItem(e, group.HideItem) {
			continue
		}
		for j, id := range group.Enemies {
			enemy := bd.Enemies[id]
			if enemy == nil || group.Probs[j] <= 0 {
				continue
			}
			weight := area.GroupProbs[i] * group.Probs[j]
			total += weight
			sum += weight * (enemy.LvMin + enemy.LvMax) / 2
		}
	}
	return sum / max(1, total)
}

// residentAreaXPPerFight estimates the character XP of one usual fight.
func (w *World) residentAreaXPPerFight(e *entity, area *data.EncountArea) float64 {
	bd := w.game.Battle
	var total, sum float64
	for i, gid := range area.Groups {
		group := bd.Groups[gid]
		if group == nil || area.GroupProbs[i] <= 0 || group.AppearItem > 0 && !w.hasItem(e, group.AppearItem) ||
			group.HideItem > 0 && w.hasItem(e, group.HideItem) {
			continue
		}
		for j, id := range group.Enemies {
			enemy := bd.Enemies[id]
			if enemy == nil || group.Probs[j] <= 0 {
				continue
			}
			template := bd.Temps[enemy.TempNo]
			if template == nil {
				continue
			}
			level := (enemy.LvMin + enemy.LvMax) / 2
			earned := battle.KillExp(data.EnemyExp(enemy, template, level), e.char.Level, level)
			weight := float64(area.GroupProbs[i] * group.Probs[j])
			total += weight
			sum += weight * float64(earned)
		}
	}
	enemies := max(1, float64(area.EnemyMax+1)/2)
	return sum / max(1, total) * enemies
}

// residentAreaGain estimates an area's gain in resident score per minute (the
// ranking's scale) and its character XP per hour, from the resident's own
// sample, then other residents' comparable samples, then the encounter table.
func (w *World) residentAreaGain(e *entity, area *data.EncountArea) (rate, xph float64, source string) {
	now := w.now()
	sample := e.aiActor.resident.training.known[area.Index]
	if sample.Spot != nil && sample.Base != nil && sample.Base.Pace > 0 && sample.Base.Pace == w.residentIdleSpeed(now) && sample.Floor == area.Floor && !sample.Avoid && abs(sample.Level-e.char.Level) < 3 &&
		!sample.MeasuredAt.IsZero() && now.Sub(sample.MeasuredAt) < 6*time.Hour {
		return sample.Base.Score, sample.Base.XPPerMinute * 60, "measured"
	}
	current := w.residentPracticeConditions(e)
	var scores, xps float64
	count := 0
	for _, report := range w.aiActors.practiceReports[[2]int{area.Floor, area.Index}] {
		if report.Author != e.aiActor.key && report.Sample.Spot != nil && now.Before(report.Sample.Until) &&
			comparableResidentPractice(current, report.Sample) {
			scores += report.Sample.Base.Score
			xps += report.Sample.Base.XPPerMinute * 60
			count++
		}
	}
	if count > 0 {
		return scores / float64(count), xps / float64(count), "shared"
	}
	perFight := w.residentAreaXPPerFight(e, area)
	xph = perFight * residentDecisionFightsPerHour
	need := 100.0
	if next := w.game.Battle.NextLevelExp(e.char.Level); next > 0 {
		need = float64(next)
	}
	// progressPoints weighs 1% of a level at .28; wins that earn real XP add
	// the training score's win bonus.
	rate = .28 * 100 * xph / need / 60
	if perFight >= 2 {
		rate += .8
	}
	return rate * residentDecisionEstimateShare, xph, "estimate"
}

func (w *World) residentCheckTrainingArea(e, probe *entity, name string, level, event int, area *data.EncountArea,
	stop *trainingTransportStop) residentSpotCheck {
	spot := residentSpotCheck{Spot: name, Level: level}
	fail := func(check, gap, detail string) {
		spot.Failures = append(spot.Failures, residentCheckFailure{check, gap, detail})
	}
	now := w.now()
	sample := e.aiActor.resident.training.known[area.Index]
	if e.char.Level < level {
		fail(residentCheckRouteLevel, residentGapChar, fmt.Sprintf("人物 Lv.%d 低于 %d", e.char.Level, level))
	}
	if event > 0 && !e.eventDone(event) {
		fail(residentCheckReach, residentGapRoute, "未完成前置任务")
	}
	if w.residentPetDownBlocked(e, area.Index) {
		fail(residentCheckDanger, residentGapPetQuality, residentPetQualityName+"：战宠在此连续倒下，暂停前往")
	} else if w.residentDownBlocked(e, area.Index) {
		fail(residentCheckDanger, residentGapChar, residentDownBlockReason)
	}
	switch {
	case w.residentTrainingAreaDanger(e, area, sample):
		gap := residentGapChar
		if sample.UnsafePetLoss {
			gap = residentGapPet
		}
		fail(residentCheckDanger, gap, residentTrainingDangerReason)
	case w.residentSharedTrainingDanger(e, area.Index):
		fail(residentCheckDanger, residentGapChar, "近一小时有战力不弱于当前配置的居民在此战败")
	}
	if sample.Avoid && abs(sample.Level-e.char.Level) < 3 && now.Before(sample.Until) {
		fail(residentCheckXP, residentGapRoute, "近期实测收益不足")
	}
	petFits := w.residentBattlePetFitsArea(e, area)
	if !petFits {
		fail(residentCheckPetLevel, residentGapPet, "战宠等级应付不了此区怪物")
	}
	quality := ""
	if petFits {
		if quality = w.residentBattlePetQualityGap(e, area); quality != "" {
			fail(residentCheckPetQuality, residentGapPetQuality, quality)
			spot.qualityArea = area
		}
	}
	lowerCandidate := false
	if !w.residentTrainingAreaFitsStandard(e, area) {
		monster := w.residentAreaMonsterLevel(e, area)
		switch {
		case w.residentTrainingAreaFitsWithin(e, area, 20, 1):
			lowerCandidate = true
			fail(residentCheckXP, residentGapRoute, fmt.Sprintf("怪物约 Lv.%d，经验低于标准，可作低一档练级区", monster))
		case monster > e.char.Level+18:
			fail(residentCheckRouteLevel, residentGapChar, fmt.Sprintf("怪物约 Lv.%d，高于人物 18 级以上", monster))
		default:
			fail(residentCheckXP, residentGapRoute, fmt.Sprintf("怪物约 Lv.%d，几乎没有经验", monster))
		}
	}
	spot.rate, _, _ = w.residentAreaGain(e, area)
	// A spot that fails only on its lower yield, and at most on the pet, is
	// a training candidate: an ordinary spot when it passed, or a lower-tier
	// one. Local areas do not gate on the pet, which only raises the risk.
	failures := len(spot.Failures)
	if !petFits {
		failures--
	}
	if quality != "" {
		failures--
	}
	if lowerCandidate {
		failures--
	}
	if failures > 0 {
		return spot
	}
	if !petFits && stop != nil {
		return spot // the transport checks the route pet as a gate
	}
	candidate := residentLowerSpot{name: name, floor: area.Floor, area: area.Index}
	if stop != nil {
		landing, check, gap, detail := w.residentTransportCandidate(e, *stop, lowerCandidate)
		if check != "" {
			fail(check, gap, detail)
			return spot
		}
		candidate.transport = &landing
	} else if area.Floor != probe.floor {
		fail(residentCheckReach, residentGapRoute, "不在当前地图，需走跨图路线")
		return spot
	} else {
		anchor, ok := w.residentAreaAnchor(probe, area, residentDecisionLocalRange)
		if !ok {
			fail(residentCheckReach, residentGapRoute, fmt.Sprintf("%d 步内走不到", residentDecisionLocalRange))
			return spot
		}
		candidate.anchor = anchor
	}
	candidate.rate, candidate.xph, candidate.source = w.residentAreaGain(e, area)
	candidate.risk = "low"
	// The pet quality gap is diagnosis only in phase 1 (#617): it names the
	// gap and its remedies but neither drops nor discounts a spot.
	if !petFits || !sample.PetDownAt.IsZero() && now.Sub(sample.PetDownAt) < residentPetLossWindow {
		candidate.risk = "medium"
		candidate.rate *= .8
	}
	candidate.lower = lowerCandidate
	if len(spot.Failures) == 0 {
		spot.Failures = []residentCheckFailure{{Check: residentCheckOK}}
	}
	spot.lower = &candidate
	return spot
}

// residentTransportCandidate checks that the fishing village's training
// transport can take the resident to this stop now, with the same landing
// rule the gate layover uses. A lower-tier stop is checked under the
// lower-tier rule the option would enable.
func (w *World) residentTransportCandidate(e *entity, stop trainingTransportStop, lower bool) (landing trainingTransportStop, check, gap, detail string) {
	r := e.aiActor.resident
	hp, _ := w.maxHPMP(e)
	home := w.elderPos(e)
	switch {
	case w.fishingTrainingTransport() == nil:
		return stop, residentCheckReach, residentGapRoute, "渔村练级传送员不可用"
	case e.floor != fishingVillage:
		return stop, residentCheckReach, residentGapRoute, "需回渔村找练级传送员"
	case e.char.HP >= 0 && e.char.HP*5 < hp*4:
		return stop, residentCheckSupplies, residentGapSupplies, "乘练级传送前人物 HP 需≥80%"
	case !w.residentTrainingTransportReady(e):
		return stop, residentCheckReach, residentGapRoute, "携带货物或限制传送的道具"
	case home.Floor != r.circuit.homeFloor && home.Floor != r.circuit.villageFloor:
		return stop, residentCheckReach, residentGapRoute, "记录点不在本村，传送后无法安全返回"
	}
	if lower {
		saved := r.waitCap.lowerTierUntil
		r.waitCap.lowerTierUntil = w.now().Add(time.Minute)
		defer func() { r.waitCap.lowerTierUntil = saved }()
	}
	if e.floor != stop.floor && w.residentWaterTransportBlocked(e, stop) {
		return stop, residentCheckReach, residentGapRoute, "上次因缺氧撤离，暂缓再去水下"
	}
	if e.floor != stop.floor && w.residentTrainingRideBlocked(e, stop) {
		return stop, residentCheckReach, residentGapRoute, "最近连续几次传送过去都没打上仗，暂缓再去"
	}
	landing, ok := w.residentTrainingFallbackLanding(e, stop)
	if !ok {
		return stop, residentCheckReach, residentGapRoute, "传送落点未通过路线、战宠或队伍检查"
	}
	return landing, "", "", ""
}

// residentAreaAnchor finds the nearest walkable tile of an area that the
// resident can reach without crossing an area closed by repeated downs.
func (w *World) residentAreaAnchor(e *entity, area *data.EncountArea, maxSteps int) (aiWaypoint, bool) {
	x, y := clamp(e.x, area.X1, area.X2), clamp(e.y, area.Y1, area.Y2)
	for distance := 0; distance <= 2; distance++ {
		for dx := -distance; dx <= distance; dx++ {
			for dy := -distance; dy <= distance; dy++ {
				if max(abs(dx), abs(dy)) != distance {
					continue
				}
				at := aiWaypoint{x: x + dx, y: y + dy}
				actual := w.game.Battle.AreaAt(e.floor, at.x, at.y)
				if actual == nil || actual.Index != area.Index || !w.residentWalkable(e, at.x, at.y) {
					continue
				}
				if w.residentPathReaches(e, at, maxSteps) {
					return at, true
				}
			}
		}
	}
	return aiWaypoint{}, false
}

// residentHubFeather reports a travel feather that lands in the resident's
// village, with the same conditions useResidentFeather applies.
func (w *World) residentHubFeather(e *entity) bool {
	if noWarpFloors[e.floor] || w.hasItemWhere(e, func(d *data.ItemDef) bool {
		return d.DropAtLogout || d.Type == data.ItemWares || d.ID == 2609 || d.ID == 2704
	}) {
		return false
	}
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		item := e.inv[slot]
		def := w.itemDef(item)
		if !residentTravelFeather(def) {
			continue
		}
		arg, uses := def.Argument, def.Uses
		if def.UseFunc == "ITEM_useWarpForNum" && item.Arg != "" {
			arg, uses = item.Arg, item.Uses
		}
		if def.UseFunc == "ITEM_useWarpForNum" && uses > 1 && warpRecordFloors[e.floor] == "" {
			continue
		}
		if p := strings.Fields(arg); len(p) >= 4 && data.Atoi(p[1]) == e.aiActor.resident.circuit.villageFloor &&
			w.aiWalkable(data.Atoi(p[1]), data.Atoi(p[2]), data.Atoi(p[3])) {
			return true
		}
	}
	return false
}

// residentRecordPointHub reports that the free record-point return lands in
// the resident's home circuit rather than where it already is.
func (w *World) residentRecordPointHub(e *entity) bool {
	c := e.aiActor.resident.circuit
	home := w.elderPos(e)
	return home.Floor != e.floor && (home.Floor == c.villageFloor || home.Floor == c.homeFloor) &&
		!noWarpFloors[e.floor] && e.party == nil &&
		!w.hasItemWhere(e, func(d *data.ItemDef) bool { return d.DropAtLogout })
}

func (w *World) residentHubTravelReady(e *entity) bool {
	return w.residentHubFeather(e) || w.residentRecordPointHub(e)
}
