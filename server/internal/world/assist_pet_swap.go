package world

import (
	"cmp"
	"fmt"
	"slices"
	"time"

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
	fallen   *Pet      // the battle pet that fell in the last battle, until it is replaced or recovers
	last     time.Time // when the assist last swapped
	judged   time.Time // when a resident's pet was last compared with the area
	defaults bool      // a resident's starting values have been filled in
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
	if !st.enabled || r.practicePet != nil || r.script != nil && r.script.battleChosen ||
		residentRouteNeedsPet(residentNativeRouteByID(r.nativeRouteID)) {
		return nil
	}
	return st
}

// tickAssistPetSwap swaps the battle pet when one of the enabled checks says
// so and an eligible pet is carried. It reports whether it swapped.
func (w *World) tickAssistPetSwap(e *entity) bool {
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
		if slot = w.petSwapCandidate(e, st); slot < 0 {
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
	if !st.quality || current == nil || e.aiActor == nil || e.aiActor.resident == nil || w.game.Battle == nil ||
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
	p := w.petAt(e, slot)
	if p == nil || slot == e.pets.Battle || p.Away || p.incubating() || p.Guard || p.CommissionID != 0 || p.HP <= 0 {
		return false
	}
	if slot == e.pets.Ride && !st.ride {
		return false
	}
	if e.aiActor != nil {
		// Residents have no pet window to tick; their own rules say which
		// pets may fight (never the mount, a standby or a kept pet).
		if !w.residentBattlePetAvailable(e, slot) {
			return false
		}
	} else if e.pets.Standby&(1<<slot) == 0 {
		// A player's candidates are the pets set to 待 (standby): the 人物
		// tab's 等待状态智能上战 switch (#623, owner layout 2026-12-11).
		return false
	}
	needHP := petSwapRecoveredHP
	if st.hp > 0 {
		needHP = min(100, st.hp+petSwapHPMargin)
	}
	if p.HP*100 < needHP*w.petMaxHP(p) {
		return false
	}
	return st.loyalty <= 0 || w.petLoyalty(e, p) >= st.loyalty+petSwapLoyaltyMargin
}

// petSwapCandidate picks the pet to send out: the player's order first, then
// level, HP share and loyalty. It returns -1 when no carried pet is eligible.
func (w *World) petSwapCandidate(e *entity, st *petSwapState) int {
	var slots []int
	for slot := range e.pets.Pets {
		if w.petSwapEligible(e, st, slot) {
			slots = append(slots, slot)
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
	return slices.MinFunc(slots, func(a, b int) int {
		pa, pb := e.pets.Pets[a], e.pets.Pets[b]
		return cmp.Or(
			cmp.Compare(rank(a), rank(b)),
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
