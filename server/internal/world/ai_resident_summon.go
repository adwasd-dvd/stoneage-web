package world

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

// Party summon tiers (#495). A summon starts with same-level residents and
// widens step by step while slots stay open, so a requester finds company
// whenever the roster can supply it.
//
//	tier 1  0–30 s   online residents within max(5, min(15, Lv/10)) levels
//	tier 2  30–60 s  online residents within ±20, then paused residents in range
//	tier 3  60–90 s  online residents within ±40, then paused residents in range
//	tier 4  90 s+    keep tier 3; with the sparring flag on, a human requester
//	                 also gets up to two temporary residents at its own level
//
// Every responder decides with the ordinary resident checks (task, script,
// commission, freight, reachability). Residents far below the requester also
// decline training summons they could not survive.
const (
	summonTierSameLevel = 1
	summonTierWide      = 2
	summonTierWidest    = 3
	summonTierExtreme   = 4

	summonTierStep     = 30 * time.Second
	summonArrivalWait  = 90 * time.Second
	summonSparringMax  = 2
	summonSparringBase = 2000000000
	// A released sparring resident waits this long for its human to invite or
	// summon it again before it is recalled (owner decision 12-09).
	summonSparringLinger = 90 * time.Second
)

// ResidentSummonStats are aggregate research counters for party summons.
// Sparring residents are counted here only; they never enter the roster,
// behavior score, elimination or saves.
type ResidentSummonStats struct {
	Requests         int                        `json:"requests"`
	Filled           int                        `json:"filled"`
	Expired          int                        `json:"expired"`
	JoinedByTier     [summonTierExtreme + 1]int `json:"joined_by_tier"`
	Woken            int                        `json:"woken"`
	SparringCreated  int                        `json:"sparring_created"`
	SparringRecalled int                        `json:"sparring_recalled"`
	SparringBattles  int                        `json:"sparring_battles"`
	SparringXP       int                        `json:"sparring_xp"`
	HabitSessions    int                        `json:"habit_sessions"` // human play samples recorded
}

// EnableSummonSparring allows tier 4 to create temporary residents for a human
// summon. Off by default because it changes the online population.
func (w *World) EnableSummonSparring() {
	if w.aiActors != nil {
		w.aiActors.summonSparring = true
	}
}

func summonBaseSpan(level int) int {
	return max(5, min(15, level/10))
}

func summonLevelSpan(level, tier int) int {
	base := summonBaseSpan(level)
	switch {
	case tier >= summonTierWidest:
		return max(base, 40)
	case tier == summonTierWide:
		return max(base, 20)
	}
	return base
}

func summonLevelRange(leader *entity, tier int) (int, int) {
	span := summonLevelSpan(leader.char.Level, tier)
	return max(1, leader.char.Level-span), min(MaxLevel, leader.char.Level+span)
}

// summonLevelFits applies the tier range and the resident's own safety rule:
// for training, a resident more than the base span below and under half the
// requester's level declines.
func summonLevelFits(leaderLevel, level, tier int, train bool) bool {
	diff := abs(level - leaderLevel)
	if diff > summonLevelSpan(leaderLevel, tier) {
		return false
	}
	return !train || diff <= summonBaseSpan(leaderLevel) || level >= leaderLevel || level*2 >= leaderLevel
}

func summonLevelAccepts(leader, peer *entity, tier int, train bool) bool {
	if !summonLevelFits(leader.char.Level, peer.char.Level, tier, train) {
		return false
	}
	// Outside the same-level tier a training recruit must bring a battle pet.
	return !train || tier == summonTierSameLevel || abs(peer.char.Level-leader.char.Level) <= summonBaseSpan(leader.char.Level) ||
		peer.pets.Battle >= 0 && peer.pets.Pets[peer.pets.Battle] != nil
}

// openFor counts the slots still free for self, excluding self's own reservation.
func (req *residentRecruitment) openFor(self *aiActorProfile) int {
	waking := len(req.waking)
	if _, ok := req.waking[self]; ok && self != nil {
		waking--
	}
	return req.count - req.joined - len(req.coming) - waking
}

func (w *World) bindSummonResponder(leader *entity, req *residentRecruitment, peer *entity) {
	for _, other := range w.residentRecruitments {
		delete(other.waking, peer.aiActor)
	}
	req.coming[peer] = w.now().Add(summonArrivalWait)
}

func (w *World) dropSummonResponder(leader *entity, req *residentRecruitment, peer *entity, detail string) {
	delete(req.coming, peer)
	peer.aiActor.resident.recruitmentLeader = nil
	req.refused[peer.aiActor] = true
	w.reportResidentRecruitment(leader, "gathering", detail)
}

func (w *World) summonWaking(p *aiActorProfile) bool {
	for _, req := range w.residentRecruitments {
		if _, ok := req.waking[p]; ok {
			return true
		}
	}
	return false
}

// advanceSummon widens an unfilled summon and, from tier 2, fills the
// remaining slots from paused residents, then from sparring residents.
func (w *World) advanceSummon(leader *entity, req *residentRecruitment, now time.Time) {
	for p, deadline := range req.waking {
		if !now.Before(deadline) || p.suspended {
			delete(req.waking, p)
			req.refused[p] = true
		}
	}
	w.rebindLingeringSparring(leader, req)
	if req.openFor(nil) <= 0 {
		return
	}
	tier := min(summonTierExtreme, summonTierSameLevel+int(now.Sub(req.started)/summonTierStep))
	if tier > req.tier {
		req.tier = tier
		low, high := summonLevelRange(leader, tier)
		detail := fmt.Sprintf("同级居民不足，范围放宽到 Lv.%d–%d", low, high)
		if tier == summonTierExtreme {
			detail = fmt.Sprintf("仍缺 %d 人，保持 Lv.%d–%d 继续等候", req.openFor(nil), low, high)
			if !w.aiActors.summonSparring || leader.aiActor != nil {
				detail += "（未开启陪练补员）"
			}
		}
		w.reportResidentRecruitment(leader, "gathering", detail)
	}
	if req.tier >= summonTierWide {
		w.wakeSummonResidents(leader, req, now)
	}
	if req.tier == summonTierExtreme {
		w.createSummonSparring(leader, req, now)
	}
}

// wakeSummonResidents brings paused fishing-circuit residents in the current
// range back online, closest level first. A woken resident cannot be paused
// until it answers, so it only comes online when the active roster has room or
// a pausable resident yields its place first; otherwise the summon waits.
func (w *World) wakeSummonResidents(leader *entity, req *residentRecruitment, now time.Time) {
	open := req.openFor(nil)
	if open <= 0 || w.residentPace == nil {
		return
	}
	train := req.purpose == "train"
	var candidates []*aiActorProfile
	for _, p := range w.aiActors.profiles {
		if p.resident == nil || !p.suspended || p.entity != nil || req.refused[p] || w.summonWaking(p) ||
			p.resident.circuit == nil || p.resident.circuit.villageFloor != fishingVillage || p.commission.ID != 0 ||
			!summonLevelFits(leader.char.Level, p.char.Level, req.tier, train) {
			continue
		}
		candidates = append(candidates, p)
	}
	slices.SortFunc(candidates, func(a, b *aiActorProfile) int {
		if c := cmp.Compare(abs(a.char.Level-leader.char.Level), abs(b.char.Level-leader.char.Level)); c != 0 {
			return c
		}
		return cmp.Compare(a.key, b.key)
	})
	for _, p := range candidates[:min(open, len(candidates))] {
		if !w.admitSummonWake() {
			if !req.wakeBlocked {
				req.wakeBlocked = true
				w.reportResidentRecruitment(leader, "gathering", "在线名册已满且暂无可让位的居民，继续等候")
			}
			return
		}
		req.wakeBlocked = false
		p.suspended = false
		p.nextStep = now
		req.waking[p] = now.Add(summonArrivalWait)
		req.woken++
		w.aiActors.summons.Woken++
		w.recordAIProfile(p, "召集上线", fmt.Sprintf("从暂停名册上线，响应 Lv.%d 的召集", leader.char.Level))
		w.reportResidentRecruitment(leader, "gathering", "已从暂停名册请来一名等级相近的居民")
	}
}

// admitSummonWake makes room for one woken resident within the admission
// limit. When the active roster is full it pauses one resident the admission
// pass could pause itself, lowest admission priority first. It reports false
// when no resident can yield.
func (w *World) admitSummonWake() bool {
	pace := w.residentPace
	var total, active int
	var donor *aiActorProfile
	for _, p := range w.aiActors.profiles {
		if p.resident == nil {
			continue
		}
		total++
		if p.suspended {
			continue
		}
		active++
		if !w.residentCanPause(p) {
			continue
		}
		if donor == nil || cmp.Or(cmp.Compare(pace.admissionPriority[p.key], pace.admissionPriority[donor.key]),
			cmp.Compare(w.residentRunsScript(p), w.residentRunsScript(donor)), cmp.Compare(p.key, donor.key)) < 0 {
			donor = p
		}
	}
	limit := pace.admissionLimit
	if limit == 0 {
		limit = residentAdmissionTarget(pace.hostLimit, total)
	}
	if active < limit {
		return true
	}
	if donor == nil || active > limit || w.residentScriptHold(donor) {
		return false // a script segment still running keeps its slot for a while (#657)
	}
	donor.suspended = true
	w.removeAIActor(donor)
	w.recordAIProfile(donor, "让位暂停", "在线名册已满，为召集上线的居民让出名额")
	return true
}

func (w *World) createSummonSparring(leader *entity, req *residentRecruitment, now time.Time) {
	roster := w.aiActors
	if !roster.summonSparring || leader.aiActor != nil || w.game.Battle == nil {
		return
	}
	want := min(req.openFor(nil), summonSparringMax-req.sparring, summonSparringMax-len(roster.sparring))
	created := 0
	for range want {
		p := w.newSummonSparring(leader)
		if p == nil {
			break
		}
		e := p.entity
		p.sparringFor = leader
		p.resident.recruitmentLeader = leader
		w.bindSummonResponder(leader, req, e)
		req.sparring++
		created++
		roster.sparring = append(roster.sparring, p)
		roster.summons.SparringCreated++
		w.recordAIProfile(p, "陪练生成", fmt.Sprintf("为 Lv.%d 真人召集临时生成，用完收回", leader.char.Level))
	}
	if created > 0 {
		w.reportResidentRecruitment(leader, "gathering", fmt.Sprintf("已安排 %d 名同级陪练居民前来会合", created))
	}
}

var summonSparringTemplates = [summonSparringMax]struct{ template, name string }{
	{"seabreeze", "陪练甲·AI"}, {"anchor", "陪练乙·AI"},
}

// newSummonSparring builds a level-matched resident the same way a new
// career starts (starter weapon, template pet, resident point distribution)
// and raises it to the requester's level. It is never saved.
func (w *World) newSummonSparring(leader *entity) *aiActorProfile {
	roster := w.aiActors
	slot := -1
	for i := range summonSparringMax {
		if !slices.ContainsFunc(roster.sparring, func(p *aiActorProfile) bool { return p.residentSlot == i }) {
			slot = i
			break
		}
	}
	if slot < 0 {
		return nil
	}
	spec := summonSparringTemplates[slot]
	ti := slices.IndexFunc(aiActorTemplates, func(t aiActorTemplate) bool { return t.key == spec.template })
	if ti < 0 {
		return nil
	}
	template := aiActorTemplates[ti]
	bd := w.game.Battle
	enemy := bd.Enemies[template.pet]
	if enemy == nil || bd.Temps[enemy.TempNo] == nil {
		return nil
	}
	id := int64(summonSparringBase + (roster.line-1)*summonSparringMax + slot)
	if w.players[int(id)] != nil {
		return nil
	}
	key := fmt.Sprintf("ai-player:v1:%d:sparring-%d", roster.line, slot)
	p := &aiActorProfile{key: key, role: "陪练", starterPet: template.pet, residentSlot: slot, sparring: true,
		petCareInitialized: true, resident: newAIResident(slot)}
	p.resident.circuit = w.fishingResidentCircuit()
	p.resident.disposition = newResidentDisposition(key)
	target := min(MaxLevel, max(1, leader.char.Level))
	c := store.Character{ID: id, Name: spec.name, Sprite: data.PlayerSprites[(ti*4)%len(data.PlayerSprites)], Hometown: 1,
		Level: 1, Vital: 8, Str: 8, Tgh: 7, Dex: 7, Earth: 10, Charm: data.InitialCharm, Gold: 100, HP: -1, MP: -1, Elder: -1}
	grow := &entity{char: c, aiActor: p}
	for grow.char.Level < target {
		grow.char.Level++
		grow.char.Points += w.Rules.LevelUpPoints
		w.distributeResidentPoints(grow, w.Rules.LevelUpPoints, grow.char.Level)
	}
	c = grow.char
	c.Charm = min(100, data.InitialCharm+CharmPerLevel*(target-1))
	inv := &inventory{}
	if def := w.game.Items[0]; def != nil && def.Type <= data.ItemBow {
		inv[data.SlotArm] = w.newItem(def)
	}
	if medicine := w.cheapestResidentMedicine(); medicine != nil {
		for range 3 {
			w.addItem(inv, w.newItem(medicine))
		}
	}
	c.Items = inv.String()
	fighter := battle.NewEnemy(battle.EnemySpec{Enemy: enemy, Temp: bd.Temps[enemy.TempNo], Level: 1}, battle.EnemySlot(0), bd.Skills, w.rnd)
	pet := petFromFighter(fighter, id)
	for pet.Level < min(target, petMaxLevel(pet)) {
		pet.Level++
		w.petLevelUp(pet)
		pet.addVariableAI(battle.AIFixPetLevelUp)
	}
	pet.HP = w.petMaxHP(pet)
	bag := parsePets("")
	bag.Pets[0] = pet
	p.char = c
	w.initializeAIActorPetCare(p, bag, false)
	p.petCareInitialized = true
	chooseAIActorBattlePet(bag, true)
	p.char.Pets = bag.String()

	circuit := p.resident.circuit
	e := w.spawnAIActor(p, &entity{floor: circuit.homeFloor, x: circuit.home.x, y: circuit.home.y}, 3)
	if e == nil {
		e = w.spawnAIActor(p, leader, 6)
	}
	if e == nil {
		return nil
	}
	e.fs |= fsParty
	p.nextStep = w.now()
	return p
}

func (w *World) cheapestResidentMedicine() *data.ItemDef {
	var medicine *data.ItemDef
	for _, def := range w.game.Items {
		if def.Cost > 0 && !def.DropAtLogout && !strings.HasPrefix(def.Name, "*") && isBattleRecovery(def) &&
			(medicine == nil || def.Cost < medicine.Cost || (def.Cost == medicine.Cost && def.ID < medicine.ID)) {
			medicine = def
		}
	}
	return medicine
}

// rebindLingeringSparring lets a human's own released sparring residents
// answer a new summon from that human at once, reusing them instead of
// creating new ones. Only a resident still inside its linger window qualifies;
// from lingerUntil on it is due for recall even if the reclaim tick has not
// run yet.
func (w *World) rebindLingeringSparring(leader *entity, req *residentRecruitment) {
	if req == nil || leader.aiActor != nil {
		return
	}
	for _, p := range w.aiActors.sparring {
		e := p.entity
		if req.openFor(nil) <= 0 || e == nil || p.owner != nil || p.resident.recruitmentLeader != nil ||
			p.lingerUntil.IsZero() || !w.sparringBindable(p, leader) {
			continue
		}
		p.lingerUntil = time.Time{}
		p.resident.recruitmentLeader = leader
		w.bindSummonResponder(leader, req, e)
		req.sparring++
		w.recordAIProfile(p, "陪练回队", "原真人在等待期内再次召集，同一陪练回来会合")
		w.reportResidentRecruitment(leader, "gathering", e.name+" 正在回来会合")
	}
}

// sparringBindable reports whether leader may bind resident p. Ordinary
// residents always qualify. A sparring resident qualifies only for the human
// it was created for, and once released only strictly before lingerUntil:
// from then on it is due for recall even if the reclaim tick has not run.
// Every path that binds a sparring resident (re-summon, direct invite, party
// join) goes through this check.
func (w *World) sparringBindable(p *aiActorProfile, leader *entity) bool {
	return !p.sparring || p.sparringFor == leader && (p.lingerUntil.IsZero() || w.now().Before(p.lingerUntil))
}

// tickSummonSparring keeps sparring residents while they are on their way to
// a summon or in the requester's party. A released one waits
// summonSparringLinger for its human, still counting against the cap, and is
// then recalled.
func (w *World) tickSummonSparring(now time.Time) {
	roster := w.aiActors
	if len(roster.sparring) == 0 {
		return
	}
	kept := roster.sparring[:0]
	for _, p := range roster.sparring {
		e := p.entity
		if e != nil && (p.owner != nil || p.resident.recruitmentLeader != nil || e.busy()) {
			p.lingerUntil = time.Time{}
			kept = append(kept, p)
			continue
		}
		if e != nil && p.lingerUntil.IsZero() {
			p.lingerUntil = now.Add(summonSparringLinger)
			e.aiActor.goal = "等待原队长再次邀请"
		}
		if e != nil && now.Before(p.lingerUntil) {
			kept = append(kept, p)
			continue
		}
		if e != nil {
			w.recordAIProfile(p, "陪练收回", "离队后等待期满，陪练居民下线")
			w.removeAIActor(p)
		}
		roster.summons.SparringRecalled++
	}
	clear(roster.sparring[len(kept):])
	roster.sparring = kept
}

// noteSparringPractice counts the human-led battles a sparring resident took
// part in; the routes themselves go through the ordinary learning path.
func (w *World) noteSparringPractice(e *entity, xp int) {
	if e.aiActor == nil || !e.aiActor.sparring || xp <= 0 || e.aiActor.owner == nil || e.aiActor.owner.aiActor != nil {
		return
	}
	w.aiActors.summons.SparringBattles++
	w.aiActors.summons.SparringXP += xp
}

// summonShortfall explains an expired summon with aggregate reasons.
func (w *World) summonShortfall(leader *entity, req *residentRecruitment) string {
	var level, busy, party, other int
	for _, p := range w.aiActors.profiles {
		peer := p.entity
		if p.resident == nil || peer == nil || peer == leader || p.owner == leader {
			continue
		}
		switch {
		case peer.party != nil || p.owner != nil:
			party++
		case !summonLevelFits(leader.char.Level, peer.char.Level, req.tier, req.purpose == "train"):
			level++
		case p.resident.script != nil || p.commission.ID != 0 || p.resident.returning || residentHasFreight(peer) || peer.busy():
			busy++
		default:
			other++
		}
	}
	text := fmt.Sprintf("在线居民：等级不符 %d、有任务或忙碌 %d、已在队伍 %d、未响应或无法会合 %d", level, busy, party, other)
	if leader.aiActor == nil && !w.aiActors.summonSparring {
		text += "；陪练补员未开启"
	}
	return text
}
