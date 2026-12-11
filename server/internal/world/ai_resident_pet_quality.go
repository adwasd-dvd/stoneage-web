package world

import (
	"fmt"
	"math"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// Pet quality (#610). A pet's level says little about how it fights: two
// pets of the same level can differ widely in attack, defense, agility and
// HP, because each template grows at its own rate. The level check
// (residentPetFitsArea) therefore lets a high-level but weak pet into areas
// it cannot hold. This file estimates, from the pet's actual stats and the
// area's monsters as the server creates them, whether the pet wins its
// fights there, and names the gap "宠物素质不足" for the decision point.
//
// Reference: monster stats follow ENEMY_createEnemy + CHAR_complianceParameter
// (battle.NewEnemy, battle.Derive) at the expected growth rate; a hit
// follows the mean of BATTLE_DamageCalc's normal attack under
// _BATTLE_NEWPOWER (battle.damageWithDefense). The one-on-one exchange
// itself is an estimate: GMSV has no "can this pet hold this area" rule.

const (
	residentGapPetQuality   = "pet_quality"
	residentCheckPetQuality = "pet_quality"
	residentPetQualityName  = "宠物素质不足"

	// Pet downs at one area that close it for the resident (#610).
	residentPetDownBlockCount  = 3
	residentPetDownBlockWindow = 30 * time.Minute
)

type residentCombatStats struct {
	atk, def, quick, hp float64
	attr                [4]int // 地水火风, as the fighter enters battle (#652)
}

func (w *World) residentPetCombatStats(pet *Pet) residentCombatStats {
	d, attr := w.petDerive(pet)
	for i := range attr {
		attr[i] = max(0, min(100, pet.Attr[i]+attr[i])) // as petFighter
	}
	return residentCombatStats{atk: float64(d.Atk), def: float64(d.Def), quick: float64(d.Quick), hp: float64(d.HP), attr: attr}
}

// residentTypicalEnemyStats are a monster's stats at a level with the
// expected growth rate: NewEnemy's ±2 averages out and its 10 random points
// add 2.5 to each rate on average.
func residentTypicalEnemyStats(t *data.EnemyTemp, level int) residentCombatStats {
	grow := float64((level-1)*t.LvUpPoint + t.InitNum)
	var b [4]float64
	for k := range b {
		b[k] = grow * (float64(t.Base[k]) + 2.5)
	}
	d := battle.Derive(b[0], b[1], b[2], b[3])
	return residentCombatStats{atk: float64(d.Atk), def: float64(d.Def), quick: float64(d.Quick), hp: float64(d.HP), attr: t.Attr}
}

// residentExpectedHit is the mean normal-attack damage of BATTLE_DamageCalc
// (_BATTLE_NEWPOWER: defense counts 70%).
func residentExpectedHit(atk, def float64) float64 {
	def *= .7
	switch {
	case def > atk:
		return .5
	case atk < def*8/7:
		return max(.5, atk/32)
	default:
		return 2 * (atk - def)
	}
}

// residentPetWinsDuel reports whether the pet knocks the monster out before
// it is knocked out, trading normal attacks one-on-one; the faster side
// strikes first on a tie. Each hit carries BATTLE_AttrCalc's element
// factor (#652).
func residentPetWinsDuel(pet, monster residentCombatStats) bool {
	need := math.Ceil(monster.hp / (residentExpectedHit(pet.atk, monster.def) * battle.AttrFactor(pet.attr, monster.attr)))
	last := math.Ceil(pet.hp / (residentExpectedHit(monster.atk, pet.def) * battle.AttrFactor(monster.attr, pet.attr)))
	return need < last || need == last && pet.quick >= monster.quick
}

// residentPetQualityCheck is a pet's estimate against one area: the share of
// the area's monster weight it beats one-on-one, and the usual monster.
type residentPetQualityCheck struct {
	winPercent int
	level      int
	typical    residentCombatStats
	known      bool
}

func (w *World) residentPetQualityAgainst(e *entity, pet *Pet, area *data.EncountArea) residentPetQualityCheck {
	var out residentPetQualityCheck
	if pet == nil || area == nil || w.game.Battle == nil {
		return out
	}
	bd := w.game.Battle
	own := w.residentPetCombatStats(pet)
	var total, won, levels float64
	var sum residentCombatStats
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
			stats := residentTypicalEnemyStats(template, max(1, level))
			weight := float64(area.GroupProbs[i] * group.Probs[j])
			total += weight
			levels += weight * float64(level)
			sum.atk += weight * stats.atk
			sum.def += weight * stats.def
			sum.quick += weight * stats.quick
			sum.hp += weight * stats.hp
			if residentPetWinsDuel(own, stats) {
				won += weight
			}
		}
	}
	if total <= 0 {
		return out
	}
	out.known = true
	out.winPercent = int(100 * won / total)
	out.level = int(levels / total)
	out.typical = residentCombatStats{atk: sum.atk / total, def: sum.def / total, quick: sum.quick / total, hp: sum.hp / total}
	return out
}

// residentPetQualityFits reports whether the pet beats at least half the
// area's monster weight one-on-one, the same half rule as the level check.
func (q residentPetQualityCheck) fits() bool {
	return !q.known || q.winPercent*2 >= 100
}

// residentBattlePetQualityGap names the quality gap of the current battle
// pet at an area: empty when its level does not fit (that is the level gap)
// or when its stats hold. A resident without a usable battle pet is judged
// on the character alone.
func (w *World) residentBattlePetQualityGap(e *entity, area *data.EncountArea) string {
	if !w.residentBattlePetAvailable(e, e.pets.Battle) {
		return ""
	}
	pet := w.petAt(e, e.pets.Battle)
	if !w.residentPetFitsArea(e, pet, area) {
		return ""
	}
	q := w.residentPetQualityAgainst(e, pet, area)
	if q.fits() {
		return ""
	}
	own := w.residentPetCombatStats(pet)
	return fmt.Sprintf("%s：战宠 Lv.%d 等级够，但面板（攻%d 防%d 敏%d HP%d）一对一只胜过此区约 %d%% 的怪（常见约 Lv.%d 攻%d 防%d 敏%d HP%d）",
		residentPetQualityName, pet.Level, int(own.atk), int(own.def), int(own.quick), int(own.hp), q.winPercent,
		q.level, int(q.typical.atk), int(q.typical.def), int(q.typical.quick), int(q.typical.hp))
}

// residentPetSwapFor finds an owned pet that can fight now and holds an area
// the current battle pet does not, preferring the highest win share.
func (w *World) residentPetSwapFor(e *entity, area *data.EncountArea) (int, bool) {
	best, bestWin := -1, -1
	for slot, pet := range e.pets.Pets {
		if pet == nil || slot == e.pets.Battle || !w.residentBattlePetAvailable(e, slot) ||
			w.petLoyalty(e, pet) < residentSafeBattleLoyalty || pet.HP*4 < w.petMaxHP(pet)*3 ||
			!w.residentPetFitsArea(e, pet, area) {
			continue
		}
		q := w.residentPetQualityAgainst(e, pet, area)
		if q.known && q.fits() && q.winPercent > bestWin {
			best, bestWin = slot, q.winPercent
		}
	}
	return best, best >= 0
}

// residentPetSwapHold keeps a pet_swap choice against the normal pet choice
// (improveResidentBattlePet), which ranks pets without the target area and
// would otherwise swap straight back. It holds while the swapped pet is still
// out, healthy and loyal, and the resident's training target has not moved to
// another area; the first failed check ends it for good.
type residentPetSwapHold struct {
	pet   *Pet
	area  int
	until time.Time
}

const residentPetSwapHoldFor = 2 * time.Hour

func (w *World) residentPetSwapHolds(e *entity) bool {
	r := e.aiActor.resident
	h := r.petSwap
	if h == nil {
		return false
	}
	pet := w.petAt(e, e.pets.Battle)
	t := &r.training
	if pet != h.pet || !w.now().Before(h.until) || !w.residentBattlePetAvailable(e, e.pets.Battle) ||
		pet.HP*2 < w.petMaxHP(pet) || w.petLoyalty(e, pet) < residentSafeBattleLoyalty ||
		(t.assigned || !t.start.IsZero()) && t.area != h.area || w.residentHeadsElsewhere(e, h.area) {
		r.petSwap = nil
		return false
	}
	return true
}

// residentHeadsElsewhere reports a move already under way to another area:
// a replacement anchor, a training transport stop or a native route. The
// move entries write these before the resident sets off (Codex on #617).
func (w *World) residentHeadsElsewhere(e *entity, area int) bool {
	r := e.aiActor.resident
	t := &r.training
	other := func(a *data.EncountArea) bool { return a != nil && a.Index != area }
	if t.replacementFloor != 0 && w.game.Battle != nil &&
		other(w.game.Battle.AreaAt(t.replacementFloor, t.replacement.x, t.replacement.y)) {
		return true
	}
	if t.gateLayover && t.gateTransport.floor != 0 && other(w.trainingTransportArea(t.gateTransport)) {
		return true
	}
	if route := residentNativeRouteByID(r.nativeRouteID); route != nil && route.Destination.Encounter != area {
		return true
	}
	return false
}

// Pet exchange (#608) and fusion (#584) also fix a pet quality gap. They are
// not offered at the decision point yet; residentPetQualityHooks is where
// they will add their options.
var residentPetQualityHooks []func(w *World, e *entity, d residentTrainingDiagnosis) []residentDecisionOption
