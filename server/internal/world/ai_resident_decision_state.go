package world

import (
	"strings"
	"time"

	"sa/server/internal/data"
)

type residentDecisionState struct {
	Total                                    float64 `json:"total"`
	Spent                                    float64 `json:"spent,omitempty"`
	Training                                 float64 `json:"training"`
	Aid, Trade, Milestones                   int
	Level, Rebirth                           int
	Career                                   string
	HP, MP                                   int
	Charm                                    int                   `json:"charm"`
	PetForecasts                             []residentPetForecast `json:"petForecasts,omitempty"`
	Attack, Defense, Speed                   int
	CombatAttack, CombatDefense, CombatSpeed int
	Unspent, FreeBag, Gold, Spendable        int
	Reserve, Debt                            int
	ProbationDue                             time.Time
	CashObservation                          bool
	ReviewShortfall                          int      `json:"reviewShortfall,omitempty"`
	ReviewPoints                             *float64 `json:"reviewPoints,omitempty"`
	CriticalReviewsLeft                      int      `json:"criticalReviewsLeft,omitempty"`
	Recovery, Energy, Gear, Feathers         int
	Weapon, HealingSpirit, Mounted           bool
	MountHPPercent                           int `json:"mountHPPercent,omitempty"`
	RiderDamagePercent                       int `json:"riderDamagePercent,omitempty"`
	MountAbsorptionPercent                   int `json:"mountAbsorptionPercentOfRiderMaxHP,omitempty"`
	Pet                                      string
	PetLevel, PetHP, PetFit                  int
	PetAttack, PetDefense, PetSpeed          int
	PetLoyalty, PetMaxHP, PetTeamHeal        int
	PetMeasuredGrowth                        []int `json:"petMeasuredGrowthAtkDefSpeedHPx100,omitempty"`
}

func (w *World) residentDecisionState(e *entity) residentDecisionState {
	r, stats := e.aiActor.resident, w.stats(e)
	fighter := w.residentBattleBuild(e, stats)
	combat := fighter.EffectivePhysicalStats()
	s := residentDecisionState{
		Training: r.training.points, Aid: r.helpPoints, Trade: r.tradeMerit.Points,
		Level: e.char.Level, Rebirth: e.char.Trans, Career: w.residentCareer(e).Name,
		HP: decisionHP(e.char.HP, stats.MaxHP), MP: 100 * min(e.char.MP, stats.MaxMP) / max(1, stats.MaxMP),
		Charm: stats.Charm, Attack: stats.Atk, Defense: stats.Def, Speed: stats.Quick, Unspent: e.char.Points,
		CombatAttack: combat.Atk, CombatDefense: combat.Def, CombatSpeed: combat.Quick,
		FreeBag: w.freeBagSlots(e), Gold: e.char.Gold, Spendable: w.residentDiscretionaryGold(e),
		Reserve: w.residentCashReserve(e), Debt: r.credit.Principal,
		Weapon: w.weapon(e) != nil, HealingSpirit: w.residentHasHealingSpirit(e),
	}
	if fighter.Ride != nil && fighter.Ride.HP > 0 {
		s.Mounted = true
		s.MountHPPercent = decisionHP(fighter.Ride.HP, fighter.Ride.MaxHP)
		rider, total := fighter.RiderDamageShare()
		s.RiderDamagePercent = 100 * rider / total
		riderHP := s.HP * stats.MaxHP / 100
		s.MountAbsorptionPercent = min(100, 100*residentMountAbsorption(&fighter, riderHP)/max(1, stats.MaxHP))
	}
	s.ProbationDue = r.livelihoodDue()
	s.CashObservation = r.livelihood != nil && r.livelihood.CashWarning
	for _, points := range r.milestones {
		s.Milestones += points
	}
	s.Spent = r.ledger.Spent
	s.Total = s.Training + float64(s.Aid+s.Trade+s.Milestones) - s.Spent
	if !s.ProbationDue.IsZero() {
		s.ReviewShortfall = max(0, w.residentCashShortfall(e))
		if s.CashObservation && s.ReviewShortfall > 0 && s.Total <= residentCriticalPoints {
			s.CriticalReviewsLeft = max(1, residentCriticalReviews-r.livelihood.StalledReviews)
		}
		if baseline := r.livelihood.ReviewPoints; baseline != nil {
			change := s.Total + s.Spent - *baseline
			s.ReviewPoints = &change
		}
	}
	if pet := w.petAt(e, e.pets.Battle); pet != nil && !pet.Away {
		derived, _ := w.petDerive(pet)
		s.Pet, s.PetLevel = pet.displayName(), pet.Level
		s.PetHP, s.PetMaxHP = decisionHP(pet.HP, derived.HP), derived.HP
		s.PetFit, s.PetLoyalty = w.residentBattlePetValue(e, pet), w.petLoyalty(e, pet)
		s.PetAttack, s.PetDefense, s.PetSpeed = derived.Atk, derived.Def, derived.Quick
		s.PetTeamHeal = w.residentPetHealPower(pet)
		if measuredResidentGrowth(pet) {
			s.PetMeasuredGrowth = w.petExt(pet).Real
		}
	}
	for slot, pet := range e.pets.Pets {
		if pet == nil || pet.Away || pet.CommissionID != 0 {
			continue
		}
		forecast := w.residentPetForecast(pet)
		forecast.Slot = slot
		s.PetForecasts = append(s.PetForecasts, forecast)
	}
	for slot, item := range e.inv {
		def := w.itemDef(item)
		if def == nil {
			continue
		}
		if slot < data.EquipSlots {
			s.Gear++
			continue
		}
		if def.Field != 2 && isEnergyRecovery(def) {
			s.Energy += item.count()
		}
		if residentTravelFeather(def) {
			s.Feathers += item.count()
		}
		if residentMeat(def) || def.UseFunc == "ITEM_useRecovery" &&
			(strings.Contains(def.Argument, "体") || strings.Contains(def.Argument, "全")) {
			s.Recovery += item.count()
		}
	}
	return s
}

func (s residentDecisionState) recoveryAdjustment(goal string, observedTraining bool, now time.Time) float64 {
	if s.ProbationDue.IsZero() {
		return 0
	}
	if s.ReviewShortfall > 0 {
		pressure := 1.25 + min(1, float64(s.ReviewShortfall)/float64(max(1, s.Reserve)))
		if s.ProbationDue.Sub(now) <= 8*time.Minute {
			pressure += .75
		}
		if s.CriticalReviewsLeft == 1 {
			pressure += .6
		}
		switch goal {
		case "market", "forage", "freight":
			return pressure
		case "craft":
			return -pressure
		}
	}
	switch goal {
	case "train":
		if observedTraining {
			return .85
		}
	case "team", "build":
		return .75
	case "explore", "script":
		return -.9
	}
	return 0
}

func decisionHP(current, maximum int) int {
	if current < 0 {
		return 100
	}
	return 100 * min(current, maximum) / max(1, maximum)
}

func (s residentDecisionState) canResumeTraining() bool {
	return s.Gold >= s.Reserve+s.Debt && s.HP >= 80 &&
		(s.Level < 8 || s.PetHP >= 60 && s.PetLoyalty >= residentSafeBattleLoyalty) &&
		(s.Recovery >= 2 || s.HealingSpirit && (s.MP >= 40 || s.Energy > 0))
}

type residentScoreFactor struct {
	Label string  `json:"label"`
	Delta float64 `json:"delta"`
}

// Each adjustment is bounded so that a strong observed opportunity can
// still beat a long-term preference, and a high balance does not keep
// rewarding the same activity indefinitely.
func (s residentDecisionState) factors(goal, quest string) []residentScoreFactor {
	var factors []residentScoreFactor
	add := func(label string, delta float64) {
		if delta != 0 {
			factors = append(factors, residentScoreFactor{label, delta})
		}
	}
	var earned float64
	var share float64
	switch goal {
	case "train", "explore":
		earned, share = s.Training, .48
	case "team", "help":
		earned, share = float64(s.Aid), .16
	case "market", "freight":
		earned, share = float64(s.Trade), .12
	case "quest", "pet", "craft", "script":
		earned, share = float64(s.Milestones), .24
	}
	if gross := s.Total + s.Spent; share != 0 && gross >= 10 {
		add("累计积分进度", min(.65, max(-.35, 1.8*(share-earned/gross))))
	}
	if s.Total < 0 {
		switch goal {
		case "train", "explore":
			add("累计净亏，降低冒险优先级", -.35)
		case "team", "craft", "pet":
			add("累计净亏，优先提高生存能力", .35)
		}
	}
	weakPet := s.Level >= 15 && (s.PetLevel == 0 || s.PetHP < 40 || s.PetFit < 20*s.Level)
	lowVitals := s.HP < 70 || s.HealingSpirit && s.MP < 30 && s.Energy == 0
	lowSupplies := s.Recovery < 2 && (!s.HealingSpirit || s.MP < 35 && s.Energy == 0)
	switch goal {
	case "train", "explore":
		if lowVitals {
			add("人宠续航不足", -.85)
		} else if lowSupplies && s.Level >= 15 {
			add("回复道具存量低", -.3)
		}
		if weakPet {
			add("主力战宠当前能力偏低", -.55)
		}
		if s.Level >= 15 && !s.Weapon {
			add("缺少武器", -.25)
		}
		if s.Mounted && s.MountHPPercent >= 35 {
			add("按原生分摊估算骑乘防护", .4*float64(s.MountAbsorptionPercent)/100)
		}
		if goal == "explore" && s.Feathers > 0 {
			add("有羽毛可缩短返程", .16)
		}
		if s.Level >= 15 {
			// Use the physical inputs after equipment and riding adjustments.
			expected := float64(4*s.Level + 60)
			add("战斗攻防与出手速度", min(.35, max(-.35, (float64(s.CombatAttack+s.CombatDefense+s.CombatSpeed)/expected-1)*.45)))
		}
		if s.Level >= 15 && s.Unspent >= 6 {
			add("还有较多能力点待分配", -.2)
		}
	case "team":
		if weakPet || lowSupplies {
			add("需要组队分担战斗压力", .35)
		}
	case "pet":
		if weakPet {
			add("补强主力战宠", .85)
		}
		if s.Career == "培养主力与装备" || s.Career == "准备转生" || s.Career == "六转后的冒险" {
			add("符合阶段养宠目标", .35)
		}
	case "craft":
		if s.Level >= 15 && (!s.Weapon || s.Gear < 3) {
			add("装备有空位或缺武器", .65)
		}
		if s.Career == "培养主力与装备" {
			add("符合阶段装备目标", .35)
		}
	case "market", "freight":
		if s.Level >= 12 && s.Spendable < 250 && lowSupplies {
			add("现金和补给都偏紧", .6)
		}
		if goal == "market" && s.FreeBag < 5 {
			add("需要清出背包空间", .55)
		}
	case "quest":
		if s.Career == "完成成人礼" && quest == "adult-rite" ||
			s.Career == fiveBrothersCareer && quest == "five-brothers" {
			add("推进当前生涯目标", .85)
		}
		if s.HP < 70 || weakPet {
			add("任务战斗准备不足", -.45)
		} else if quest == "ruri-cave" || quest == "shinku-cave" || quest == "genou-cave" {
			add("预先完成一项人物转生前置", 1.1)
		}
	case "help":
		if lowSupplies {
			add("自己的回复储备偏少", -.55)
		}
	}
	return factors
}
