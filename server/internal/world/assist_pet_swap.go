package world

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// Automatic pet swap outside battle (#623), part of the shared assist that
// human players and AI residents both use. The assist only decides when to
// swap; the swap itself is the ordinary pet-state request (requestPetState),
// exactly what a player does by opening the pet window between battles.
// Nothing here runs during a battle.

// petSwapPolicy is the adjustable part. Humans send it with AssistConfig;
// residents start from residentPetSwapDefaults and may tune the same fields.
type petSwapPolicy struct {
	enabled bool
	hp      int   // swap when the battle pet's HP% is below this; 0 turns the check off
	loyalty int   // swap when its loyalty is below this; 0 turns the check off
	down    bool  // swap a pet that fell in the last battle before the next one
	quality bool  // residents only: swap a pet diagnosed as too weak for this area (#610)
	ride    bool  // the ride pet may be touched: dismounted to fight, or relieved when it is also the battle pet
	order   []int // preferred pet slots, first is best; empty ranks by level, HP and loyalty
}

type petSwapState struct {
	petSwapPolicy
	fallen      *Pet      // the battle pet that fell in the last battle, until it is replaced or recovers
	last        time.Time // when the assist last swapped
	declined    time.Time // when a resident's swap last found no pet fit for the area (#652)
	declinedFor string    // the pet and reason of that note, so a long wait notes once
	judged      time.Time // when a resident's pet was last compared with the area
	defaults    bool      // a resident's starting values have been filled in
}

const (
	// petSwapCooldown is the shortest time between two automatic swaps.
	petSwapCooldown = time.Minute
	// A replacement has to clear the trigger lines by these margins, so the
	// pet just taken out cannot come straight back and two worn pets do not
	// take turns every battle.
	petSwapHPMargin      = 20
	petSwapLoyaltyMargin = 10
	// With the HP line off a replacement still needs half its HP, the level
	// below which a fallen pet counts as not yet recovered.
	petSwapRecoveredHP = 50
	// petSwapDeclineNote is how often a resident notes again that the same
	// pet still has no replacement that holds the area (#652).
	petSwapDeclineNote = 30 * time.Minute
)

func petSwapPolicyFrom(c proto.AssistConfig) petSwapPolicy {
	p := petSwapPolicy{
		enabled: c.PetSwap, hp: max(0, min(95, c.PetSwapHP)), loyalty: max(0, min(100, c.PetSwapLoyalty)),
		down: c.PetSwapDown, quality: c.PetSwapQuality, ride: c.PetSwapRide,
	}
	for _, slot := range c.PetSwapOrder {
		if slot >= 0 && slot < PetSlots && !slices.Contains(p.order, slot) {
			p.order = append(p.order, slot)
		}
	}
	return p
}

// EnableResidentPetSwap lets residents use the assist's automatic pet swap
// with defaults drawn from their disposition (#623). Without it residents
// keep their own pet choice only. Call after loading the roster, before
// starting World.Run.
func (w *World) EnableResidentPetSwap() {
	if w.aiActors != nil {
		w.aiActors.petSwap = true
	}
}

// residentPetSwapDefaults are a resident's starting values. A cautious
// resident relieves its pet earlier, a bold one later; the owner's own habit
// of healing at 30% in battle is the middle setting (#532).
func residentPetSwapDefaults(d residentDisposition) petSwapPolicy {
	hp := 30
	switch {
	case d.Risk <= 1:
		hp = 40
	case d.Risk >= 3:
		hp = 20
	}
	return petSwapPolicy{enabled: true, hp: hp, loyalty: residentSafeBattleLoyalty, down: true, quality: true}
}

// assistPetSwap returns the swap settings in force for e, or nil when the
// assist must leave its pets alone.
func (w *World) assistPetSwap(e *entity) *petSwapState {
	st := &e.assist.petSwap
	if e.aiActor == nil {
		if !st.enabled {
			return nil
		}
		return st
	}
	r := e.aiActor.resident
	if r == nil || w.aiActors == nil || !w.aiActors.petSwap {
		return nil
	}
	if !st.defaults {
		st.petSwapPolicy, st.defaults = residentPetSwapDefaults(r.disposition), true
	}
	// A pet the resident put out on purpose stays out: one it is training
	// up, one a script chose, or one a native route needs.
	if !st.enabled || w.pendingCavePair(e) || r.practicePet != nil || r.script != nil && r.script.battleChosen ||
		residentRouteNeedsPet(residentNativeRouteByID(r.nativeRouteID)) ||
		w.residentLevelsPet(e, w.petAt(e, e.pets.Battle)) {
		return nil
	}
	return st
}

// residentLevelsPet reports a pet the resident is levelling on purpose: its
// practice pet, or the pet its Abu practice plan is still raising. Such a
// pet may fight an area well above it; that is the point (#652).
func (w *World) residentLevelsPet(e *entity, pet *Pet) bool {
	r := e.aiActor.resident
	if d := r.doctorTraining; d != nil && d.atCamp && pet == d.pet && w.game.Battle != nil &&
		w.doctorAtCamp(e, w.game.Battle.AreaAt(e.floor, e.x, e.y)) {
		return true
	}
	return pet != nil && (pet == r.practicePet ||
		pet == r.abuPracticePet && r.abuPracticeTarget > pet.Level && w.now().Before(r.abuPracticeRouteUntil))
}

// residentPetSwapArea is the encounter area the resident fights in next: the
// area of the battle it is joining, else the one it stands in, else its
// training target. Nil when none is known.
func (w *World) residentPetSwapArea(e *entity) *data.EncountArea {
	if room := e.aiActor.resident.petChoiceRoom; room != nil {
		return room.practiceArea
	}
	if w.game.Battle == nil {
		return nil
	}
	if area := w.game.Battle.AreaAt(e.floor, e.x, e.y); area != nil && area.ProbMax > 0 {
		return area
	}
	if t := &e.aiActor.resident.training; t.assigned || !t.start.IsZero() {
		if area := w.residentEncounterArea(t.area); area != nil && area.ProbMax > 0 {
			return area
		}
	}
	return nil
}

// residentPetFightsAt is the residents' one judgement of whether a pet can
// fight at an area (#652). The assist's swap and the resident's own pet
// choice both use it, so neither undoes the other. It compares the pet with
// the area's monsters, never with the character: the level check
// (residentPetFitsArea) and the stat duel (#610) that the decision point
// already uses. A pet the resident is levelling on purpose always fits; an
// unknown area fits nothing else.
func (w *World) residentPetFightsAt(e *entity, pet *Pet, area *data.EncountArea) bool {
	if w.residentLevelsPet(e, pet) {
		return true
	}
	if pet == nil || area == nil {
		return false
	}
	return w.residentPetFitsArea(e, pet, area) && w.residentPetQualityAgainst(e, pet, area).fits()
}

// residentSwapCandidate is the resident's own answer to which pets the
// assist may send out, in place of a player's pet window setting: a pet its
// rules let fight that holds the area it fights in next (#652).
func (w *World) residentSwapCandidate(e *entity, slot int) bool {
	return w.residentSwapBlock(e, slot) == ""
}

func (w *World) residentSwapBlock(e *entity, slot int) string {
	if !w.residentBattlePetAvailable(e, slot) {
		return "状态或用途受限"
	}
	if w.residentSeaReadinessBlocks(e, slot) {
		return "未备好海路"
	}
	p, area := w.petAt(e, slot), w.residentPetSwapArea(e)
	if !w.residentPetFightsAt(e, p, area) {
		if area == nil {
			return "区域未知"
		}
		return "不适合此区"
	}
	return ""
}

// residentSeaReadinessBlocks reports that on a sea route the current pet is
// ready for it and the pet in slot is not, so neither the assist nor the
// normal pet choice sends it out.
func (w *World) residentSeaReadinessBlocks(e *entity, slot int) bool {
	r := e.aiActor.resident
	onSeaRoute := e.floor == 31401 || r.trainingRoute == &residentDungeons[2] || w.now().Before(r.seaPetPrepUntil)
	return onSeaRoute && !r.returning && w.residentSeaPetRouteReady(e, e.pets.Battle) && !w.residentSeaPetRouteReady(e, slot)
}

// residentPetChoiceScore is what the resident's normal pet choice ranks a
// pet by: its battle value, raised by speed affinity with the resident and
// its team while it trains or fights as a team. The assist ranks residents'
// replacements by the same score, so the normal choice finds nothing better
// to swap to afterwards (#652).
// It returns the scorer and whether speed counts.
func (w *World) residentPetChoiceScore(e *entity) (func(pet *Pet) (fit, affinity, score int), bool) {
	r := e.aiActor.resident
	tempo := r.intent.Goal == "train" || r.intent.Goal == "team" || residentOwnTeam(e)
	own := 0
	if tempo {
		own, _ = w.residentMeleeSpeeds(e)
	}
	return func(pet *Pet) (fit, affinity, score int) {
		fit = w.residentBattlePetValue(e, pet)
		if tempo {
			affinity = w.residentMeleePetAffinity(e, pet, own)
		}
		return fit, affinity, fit * (1000 + affinity) / 1000
	}, tempo
}

// tickAssistPetSwap swaps the battle pet when one of the enabled checks says
// so and an eligible pet is carried. It reports whether it swapped.
func (w *World) tickAssistPetSwap(e *entity) bool {
	if e.trainingPets() {
		return false
	}
	if t := e.assistTask; t != nil && t.state == "running" && (t.fishPractice != nil || t.mm != nil || t.mmParent != nil) {
		return false
	}
	if e.kind != "player" || e.pets == nil || e.busy() || e.window != nil {
		return false // never during a battle, a trade or an open window
	}
	st := w.assistPetSwap(e)
	if st == nil {
		return false
	}
	now := w.now()
	if !st.last.IsZero() && now.Sub(st.last) < petSwapCooldown {
		return false
	}
	current := w.petAt(e, e.pets.Battle)
	if current != nil && e.pets.Battle == e.pets.Ride && !st.ride {
		return false // the mount that also fights is the player's own arrangement
	}
	reason, slot, area := w.petSwapReason(e, st, current), -1, -1
	if reason == "" {
		if slot, area = w.residentQualitySwap(e, st, current); slot < 0 {
			return false
		}
		reason = residentPetQualityName
	}
	if slot < 0 {
		var blocked petSwapBlocks
		if slot = w.petSwapCandidate(e, st, &blocked); slot < 0 {
			// No pet holds the area: no swap. The resident's own plan decides
			// what to do instead (heal, retreat or move). The note is written
			// once per pet and reason, again after petSwapDeclineNote.
			name := "战宠"
			if current != nil {
				name = current.displayName()
			}
			if why := name + reason; e.aiActor != nil && (why != st.declinedFor || now.Sub(st.declined) >= petSwapDeclineNote) {
				st.declined, st.declinedFor = now, why
				w.recordAIProfile(e.aiActor, "战宠", fmt.Sprintf("自动换宠：%s%s，但没有能打此区的替补，不换，交回自己决定（%s）", name, reason, blocked.summary()))
			}
			return false
		}
	}
	next := e.pets.Pets[slot]
	if slot == e.pets.Ride && !w.requestPetRide(e, -1) {
		return false
	}
	if !w.requestPetState(e, slot, "battle") {
		return false
	}
	if current != nil && e.aiActor == nil {
		// The pet taken out waits again (待), so it comes back into the
		// rotation once it has recovered (#623: a displaced pet becomes 待).
		w.requestPetState(e, slices.Index(e.pets.Pets[:], current), "standby")
	}
	st.last, st.fallen = now, nil
	if area >= 0 {
		// Kept against the residents' normal pet choice the same way the
		// decision point keeps its pet_swap (#617).
		e.aiActor.resident.petSwap = &residentPetSwapHold{pet: next, area: area, until: now.Add(residentPetSwapHoldFor)}
	}
	text := fmt.Sprintf("换上%s出战", next.displayName())
	if current != nil {
		text = fmt.Sprintf("%s%s，换上%s出战", current.displayName(), reason, next.displayName())
	}
	if e.aiActor != nil {
		w.recordAIProfile(e.aiActor, "战宠", "自动换宠："+text)
	} else {
		w.sysMsg(e, "【辅助】"+text, colorYellow)
	}
	return true
}

// petSwapReason names why the current battle pet should be relieved, or ""
// when it should stay. A missing battle pet is only filled after a fall: a
// player who fights without a pet keeps doing so.
func (w *World) petSwapReason(e *entity, st *petSwapState, current *Pet) string {
	if fallen := st.fallen; fallen != nil {
		held := slices.Contains(e.pets.Pets[:], fallen)
		recovered := fallen.HP*100 >= petSwapRecoveredHP*w.petMaxHP(fallen)
		switch {
		case !held || current != nil && current != fallen || current == fallen && recovered:
			st.fallen = nil
		case st.down:
			return "倒下了"
		}
	}
	if current == nil || current.Away {
		return ""
	}
	if st.hp > 0 && current.HP*100 < st.hp*w.petMaxHP(current) {
		return "HP 偏低"
	}
	if st.loyalty > 0 && w.petLoyalty(e, current) < st.loyalty {
		return "忠诚偏低"
	}
	return ""
}

// residentQualitySwap is the residents' third check: the pet's level fits
// the encounter area the resident stands in but its stats do not hold it,
// and a carried pet does (#610, #617). It returns that pet's slot and the
// area, or -1.
func (w *World) residentQualitySwap(e *entity, st *petSwapState, current *Pet) (int, int) {
	if !st.quality || current == nil || w.keepKatanTrainee(e) || e.aiActor == nil || e.aiActor.resident == nil || w.game.Battle == nil ||
		w.now().Sub(st.judged) < petSwapCooldown || w.residentPetSwapHolds(e) {
		return -1, -1
	}
	st.judged = w.now() // the comparison walks the area's monsters; once a minute is enough
	area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	if area == nil || area.ProbMax <= 0 || w.residentBattlePetQualityGap(e, area) == "" {
		return -1, -1
	}
	slot, ok := w.residentPetSwapFor(e, area)
	if !ok || !w.petSwapEligible(e, st, slot) {
		return -1, -1
	}
	return slot, area.Index
}

// petSwapEligible reports whether the assist may send the pet in slot out.
func (w *World) petSwapEligible(e *entity, st *petSwapState, slot int) bool {
	return w.petSwapBlock(e, st, slot) == ""
}

// Each carried pet contributes only its first unmet condition. Format the
// counts only when the existing rate-limited resident note is due.
type petSwapBlocks [PetSlots]string

func (blocks petSwapBlocks) summary() string {
	var parts []string
	for i, why := range blocks {
		if why == "" || slices.Contains(blocks[:i], why) {
			continue
		}
		n := 1
		for _, other := range blocks[i+1:] {
			if why == other {
				n++
			}
		}
		parts = append(parts, fmt.Sprintf("%s%d只", why, n))
	}
	if len(parts) == 0 {
		return "没有其他宠物"
	}
	return strings.Join(parts, "、")
}

func (w *World) petSwapBlock(e *entity, st *petSwapState, slot int) string {
	p := w.petAt(e, slot)
	if p == nil || slot == e.pets.Battle {
		return "非候选位"
	}
	if p.Away || p.incubating() || p.Guard || p.CommissionID != 0 {
		return "状态或用途受限"
	}
	if p.HP <= 0 {
		return "已倒下"
	}
	if slot == e.pets.Ride && !st.ride {
		return "骑乘中"
	}
	if e.aiActor != nil {
		if why := w.residentSwapBlock(e, slot); why != "" {
			return why
		}
	} else if e.pets.Standby&(1<<slot) == 0 {
		return "未设为等待"
	}
	needHP := petSwapRecoveredHP
	if st.hp > 0 {
		needHP = min(100, st.hp+petSwapHPMargin)
	}
	if p.HP*100 < needHP*w.petMaxHP(p) {
		return "体力不足"
	}
	if st.loyalty > 0 && w.petLoyalty(e, p) < min(100, st.loyalty+petSwapLoyaltyMargin) {
		return "忠诚不足"
	}
	return ""
}

// petSwapCandidate picks the pet to send out: the player's order first, then
// level, HP share and loyalty. A resident ranks by the score its normal pet
// choice uses, so that choice does not swap straight back (#652). It returns -1 when no carried pet is eligible.
func (w *World) petSwapCandidate(e *entity, st *petSwapState, blocked *petSwapBlocks) int {
	var slots []int
	for slot := range e.pets.Pets {
		if e.pets.Pets[slot] == nil || slot == e.pets.Battle {
			continue
		}
		if why := w.petSwapBlock(e, st, slot); why == "" {
			slots = append(slots, slot)
		} else {
			blocked[slot] = why
		}
	}
	if len(slots) == 0 {
		return -1
	}
	rank := func(slot int) int {
		if i := slices.Index(st.order, slot); i >= 0 {
			return i
		}
		return len(st.order)
	}
	value := func(p *Pet) int { return 0 }
	if e.aiActor != nil {
		score, _ := w.residentPetChoiceScore(e)
		scores := map[*Pet]int{}
		for _, slot := range slots {
			p := e.pets.Pets[slot]
			_, _, scores[p] = score(p)
		}
		value = func(p *Pet) int { return scores[p] }
	}
	return slices.MinFunc(slots, func(a, b int) int {
		pa, pb := e.pets.Pets[a], e.pets.Pets[b]
		return cmp.Or(
			cmp.Compare(rank(a), rank(b)),
			cmp.Compare(value(pb), value(pa)),
			cmp.Compare(pb.Level, pa.Level),
			cmp.Compare(pb.HP*w.petMaxHP(pa), pa.HP*w.petMaxHP(pb)),
			cmp.Compare(w.petLoyalty(e, pb), w.petLoyalty(e, pa)),
			cmp.Compare(a, b),
		)
	})
}

// assistPetSwapHolds keeps a pet the assist just sent out against the
// residents' normal pet choice for the length of the swap cooldown.
func (w *World) assistPetSwapHolds(e *entity) bool {
	st := &e.assist.petSwap
	return !st.last.IsZero() && w.now().Sub(st.last) < petSwapCooldown
}
