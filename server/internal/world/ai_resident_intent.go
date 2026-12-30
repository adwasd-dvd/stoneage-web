package world

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// Only a native purchase made by this fallback may carry the walk
// past reranking. A replacement intent drops the entire receipt.
type residentHeroFallback struct {
	ranking *[13]residentBid
	goal    string
	until   time.Time
}

// The gate can still be finishing after the funding deadline. Only the
// same live script may carry the consumed ticket through that short wait.
type residentHeroGateWait struct {
	run     *residentScriptRun
	ranking *[13]residentBid
	ready   time.Time
}

type residentHeroRescue struct {
	gateWait     *residentHeroGateWait
	fare         time.Time
	landed       bool
	recheckUntil time.Time // Nonzero only while waiting one turn for a rescue slot.
}

// Only the next decision can redeem the exact ticket bought by this dispatch.
// Never persist a spending bid or move its deadline to make the flight.
type residentHeroTakeoff struct {
	res            *residentWorkResume
	ticket         *Item
	program        *activities.Script
	deadline, fare time.Time
}

type residentIntent struct {
	heroTakeoff *residentHeroTakeoff
	heroStorage *rescueStorageTrip // Live deposit for this selection only.
	// The current selection alone can carry this purchase into a free gate walk.
	heroFeather   *Item
	heroSlotWait  *time.Time // One counter wait per selection. Never saved.
	heroFallback  *residentHeroFallback
	heroDeparture *residentHeroDeparture
	heroGate      bool
	heroRescue    *residentHeroRescue // Consumed ticket for a free local walk only. Never saved.
	heroReload    *time.Time          // original fare deadline, free walk only
	MarketReturn  bool                `json:"marketReturn,omitempty"`
	// Retain only a non-spending activity, never old bids or authorizations.
	AfterCraft string                 `json:"afterCraft,omitempty"`
	Goal       string                 `json:"goal"`
	Reason     string                 `json:"reason"`
	Until      time.Time              `json:"until"`
	Ranking    *[13]residentBid       `json:"ranking,omitempty"`
	State      *residentDecisionState `json:"state,omitempty"`

	genouReload *residentGenouTrip
	genou       *residentGenouEntry // Live purchase only. Never restored from a saved intent.
}

type residentBid struct {
	fareSale        bool // One selected market walk, never a general or persisted sale order.
	marefiaCost     int
	bagOnly         bool   // A training bag remedy never authorizes selling pets or opening a stall.
	questSeconds    int    // World-only estimate for the selected native quest.
	marefiaLeg      string // Live departure only.
	practiceFeather *Item  // Only the carried ticket selected by this live bid.
	practiceGoals   [PetSlots]*Pet
	trainingPets    trainingPair // Live offer only. Re-evaluate the pair after reload.
	trainee         *Pet         // Live MM bid only. Re-evaluate after reload or pet replacement.
	blessing        *petBlessing
	shinzoStorage   *shinzoStorageTrip
	shinzoSavings   int
	Recipe          int `json:"recipe,omitempty"`
	transfer        *residentTransfer
	freightProof    *residentWorkResume   // observation only, never a spend authorization
	fundedDispatch  *residentWorkResume   // Only on the applied quest intent, never on the stored bid.
	freightFiller   *residentWorkFiller   // only on a dispatched earning bid
	Goal            string                `json:"goal,omitempty"`
	Reason          string                `json:"reason,omitempty"`
	Rate            float64               `json:"rate"`
	Quest           string                `json:"quest,omitempty"`
	Script          string                `json:"script,omitempty"`
	Base            *float64              `json:"base,omitempty"`
	Factors         []residentScoreFactor `json:"factors,omitempty"`
}

const residentGuide = `公开攻略：渔村村外开荒，按练级传送员的等级和通行条件选区。人宠同练看人物、骑宠、战宠最低等级，保留原阵容。海洞先找队友并确认通行。低耐久先吃肉，野外迷路或需要回村补给时，先用免费的「返回记录点」回已记录的村庄。携带货物或限制回城的任务物品、战斗中、作为队员时可能无法返回；保留物品，确认羽毛可用且落点合适，或沿已知道路步行回村。有货可回村出售。抓到的宠先比较能力和成长，有任务可以领宠，有加工技能和材料才做装备。先自用，闲置品可出售，交换优先缺的补给和装备。成年礼、五兄弟、MM和转生各有路线，任一条都可作为阶段目标。评分：练级看经验/分钟，有经验的胜场和升级加分，死亡和倒宠扣分，安全撤退只计耗时。帮助队友、完成任务、培养主力和有用的交易加分。转生时可选择快转或留点，六转140级才一起核算时间和基础点。`

func (w *World) residentOptions(e *entity) []string {
	r := e.aiActor.resident
	options := []string{"train", "explore"}
	hp, mp := w.maxHPMP(e)
	if r.returning || r.defeats > 0 || (e.char.HP >= 0 && e.char.HP*5 < hp*3) ||
		(e.char.MP*5 < mp*3 && w.residentHasHealingSpirit(e)) || residentFullBag(e) ||
		(!r.livelihoodDue().IsZero() && e.char.HP >= 0 && e.char.HP*5 < hp*4 && e.char.Gold >= w.residentCashReserve(e)) {
		options = append(options, "rest")
	}
	if !r.returning && !noPartyFloor(e.floor) && e.party == nil && e.char.Level >= 6 {
		options = append(options, "team")
	}
	if !r.returning && (e.floor == 20401 || e.floor == 4000 && e.eventNow(6) ||
		e.floor == 200 && (max(abs(e.x-98), abs(e.y-425)) <= 32 || e.eventNow(6) && max(abs(e.x-300), abs(e.y-640)) <= 32)) &&
		!e.eventDone(6) && e.pets.free() >= 0 {
		options = append(options, "quest")
	}
	if _, _, ready := residentCraftMaterials(e); ready && !r.returning && !w.now().Before(r.nextCraft) &&
		(w.residentCrafter(e) != nil || e.floor == r.circuit.villageFloor || e.floor == r.circuit.petShopFloor) {
		options = append(options, "craft")
	} else if _, ok := w.wellCraftChoice(e); ok {
		options = append(options, "craft")
	}
	if !r.returning && (w.residentMeatOffer(e, r.circuit.marketFloor, false).shop != nil ||
		w.residentGearOffer(e, r.circuit.gearShopFloor, false).shop != nil ||
		w.residentGearOffer(e, r.circuit.accessoryShopFloor, false).shop != nil || w.residentSalePetSlot(e) >= 0) {
		options = append(options, "market")
	}
	return options
}

func (w *World) setResidentIntent(e *entity, goal, reason string) bool {
	return w.setResidentIntentRanking(e, goal, reason, nil, nil)
}

func (w *World) shinkuDepartureReady(e *entity, bid residentBid) bool {
	if bid.Goal != "quest" || bid.Quest != "shinku-cave" || e.floor != fishingVillage ||
		!e.eventNow(40) || w.hasItem(e, 2706) || w.now().Before(e.aiActor.resident.nextPetQuest) ||
		w.residentQuestFeatherCount(e, "feather:3300") == 0 {
		return false
	}
	plan, ok := playerAssistPlan(playerQuestPrefix + bid.Quest)
	if !ok {
		return false
	}
	_, ready := w.residentQuestTravelQuote(e, plan)
	return ready
}

func (w *World) setResidentIntentRanking(e *entity, goal, reason string, ranking *[13]residentBid, state *residentDecisionState) bool {
	r := e.aiActor.resident
	if r == nil || ranking == nil && !slices.Contains(w.residentOptions(e), goal) || r.returning && goal != "rest" {
		return false
	}
	text := []rune(strings.Join(strings.Fields(reason), " "))
	reason = string(text[:min(len(text), 100)])
	if goal == "rest" || goal == "market" && ranking == nil && (e.floor == fishingOutskirts || residentDungeonAt(e.floor) != nil) {
		r.returning = true
	}
	r.alternateSpot = goal == "explore"
	changed := r.intent.Goal != goal || r.intent.Ranking != nil && ranking != nil &&
		r.intent.Ranking[0].Script != ranking[0].Script
	duration := 4 * time.Minute
	r.shinkuSale = nil
	if ranking != nil {
		duration = 30 * time.Second
		// One bounded window for the walk to the feather counter and departure.
		if goal == "quest" && ranking[0].Quest == "shinku-cave" {
			if storage, ok := w.shinkuStock(e); ok {
				duration = 4 * time.Minute
				ticket := &ticketStorage{ranking: ranking, deposits: len(storage.deposit), fee: storage.fee, withdraw: len(storage.withdraw) > 0}
				r.stockTrip = &residentStockTrip{ticket: ticket, until: w.now().Add(duration)}
			} else if w.shinkuDepartureReady(e, ranking[0]) {
				duration = 2 * time.Minute
			} else if d := w.shinkuSaleWindow(e, ranking[0]); d > 0 {
				r.shinkuSale = &shinkuSaleTrip{ranking: ranking, remaining: 3 - w.freeBagSlots(e)}
				duration = d
			}
		}
	}
	after := ""
	if goal == "craft" && ranking != nil && residentSelectedBid(residentIntent{Goal: goal, Ranking: ranking}).Recipe == wellAxe {
		switch r.intent.Goal {
		case "train", "explore":
			after = r.intent.Goal
		case "craft":
			if residentSelectedBid(r.intent).Recipe == wellAxe {
				after = r.intent.AfterCraft
			}
		}
	}
	r.intent = residentIntent{MarketReturn: goal == "market" && r.returning, AfterCraft: after, Goal: goal, Reason: reason, Until: w.now().Add(duration), Ranking: ranking, State: state}
	// A normal, already accepted rescue can follow its own deposit. Never
	// lengthen a work-ledger dispatch or an alternative from another bid.
	if goal == "quest" && ranking != nil && e.eventNow(63) && needsHeroStorage(e) {
		bid := residentSelectedBid(r.intent)
		if bid.Quest == "hero-island-entry" && bid.Script == residentHeroIslandEntryScript.ID && bid.fundedDispatch == nil && bid.freightProof == nil {
			r.intent.heroStorage = &rescueStorageTrip{ranking: ranking, initial: r.intent.Until}
		}
	}
	if changed {
		w.recordAIProfile(e.aiActor, "打算", fmt.Sprintf("%s · %s", residentIntentName(goal), reason))
	}
	w.saveAIActor(e)
	return true
}

func residentIntentName(goal string) string {
	switch goal {
	case "train":
		return "沿用实测练级点"
	case "explore":
		return "试新的练级路线"
	case "rest":
		return "回村补给"
	case "team":
		return "找队友一起练级"
	case "quest":
		return "推进任务"
	case "craft":
		return "准备合成装备"
	case "market":
		return "出售闲置货物"
	case "freight":
		return "运货赚钱"
	case "forage":
		return "村外打猎补给"
	case "help":
		return "帮助附近玩家"
	case "pet":
		return "培养或捕捉宠物"
	case "script":
		return "试跑流程脚本"
	case "build":
		return "分配能力点"
	}
	return goal
}

// The two fixed residents have an explicit player-led leveling campaign.
// Optional sales must not replace training exploration while their basic
// funds and inventory capacity are healthy.
func residentCampaignProfile(e *entity) bool {
	if e == nil || e.aiActor == nil || e.aiActor.resident == nil {
		return false
	}
	profile := e.aiActor.key == "ai-player:v1:1:reef" || e.aiActor.key == "ai-player:v1:1:shell"
	return profile && !(e.char.Trans >= 5 && e.char.Level >= 140)
}

func (w *World) residentCampaignNeedsSale(e *entity, state residentDecisionState) bool {
	if !residentCampaignProfile(e) {
		return true
	}
	return w.residentCashShortfall(e) > 0 || state.ReviewShortfall > 0 || state.FreeBag < 1 ||
		state.Spendable < state.Reserve
}

func (w *World) fixedResidentLeveling(e *entity) bool {
	return w.aiActors != nil && w.aiActors.fixedLevelingCampaign && residentCampaignProfile(e) && e.char.Level < 70
}

func (w *World) residentCampaignGoalAllowed(e *entity, state residentDecisionState, goal, scriptID string, needsSupport bool) bool {
	if !w.fixedResidentLeveling(e) {
		return true
	}
	switch goal {
	case "train", "explore", "team", "rest", "build":
		return true
	case "pet", "craft":
		return needsSupport
	case "market":
		return w.residentCampaignNeedsSale(e, state)
	case "forage", "freight":
		return state.Spendable < state.Reserve && state.ReviewShortfall > 0
	case "script":
		program := w.aiActors.scripts[scriptID]
		return program != nil && (program.Category == "练级" || needsSupport && program.Category == "抓宠")
	default:
		return false
	}
}

// Return true only when reconsidering the previous gap started an actual
// supply task, so callers must not run a second action on this tick.
func (w *World) chooseResidentIntent(e *entity) bool {
	r := e.aiActor.resident
	now := w.now()
	// A clinic or shop decision could not price the next MM leg.
	if (r.intent.Goal == "train" || r.intent.Goal == "explore") && w.deferTrainingForMM(e) {
		r.intent.Until, r.nextIntent = now, now
	}
	if e.floor == fishingOutskirts && (r.intent.Goal == "" || r.intent.Goal == "pet") && r.script == nil && r.sharedAssist == nil && w.prepareKatanCrossing(e, residentSelectedBid(r.intent).trainee) {
		return true
	}
	if r.intent.Goal == "pet" && r.script == nil && r.sharedAssist == nil {
		bid := residentSelectedBid(r.intent)
		if e.floor == 5000 && bid.marefiaLeg == mmFordSupply && w.prepareQuarryPractice(e, bid.trainee) {
			return true
		}
		if e.floor == 10103 && w.prepareKinzoCrossing(e, bid.trainee) {
			return true
		}
		waiting := bid.marefiaLeg == mmAirportFare && e.floor == 6000
		if m := bid.trainee; !waiting && m != nil && (m.Level == m.LimitLevel || poruRaised(e, m) && bid.marefiaLeg != "") {
			r.intent.Until, r.nextIntent = now, now
		}
	}
	// A bid made inside a shop cannot have compared the flight. Requote
	// after leaving, but keep a competing winner if this ticket was priced.
	if e.floor == fishingVillage && (r.intent.Goal == "explore" || r.intent.Goal == "train") && e.pets != nil && e.inv != nil && w.hasItem(e, 13065) {
		if _, m, block := journeyPet(e); block == "" && poruRaised(e, m) && (r.intent.Ranking == nil || !slices.ContainsFunc(r.intent.Ranking[:], func(b residentBid) bool { return b.marefiaLeg == mmAirportFeather && b.trainee == m })) {
			if _, leg := w.residentMarefiaLeg(e); leg == mmAirportFeather {
				r.intent.Until, r.nextIntent = now, now
			}
		}
	}
	// Selling battle drops can make room to continue a capped MM trip.
	if e.floor == fishingVillage && r.intent.Goal == "market" {
		if _, leg := w.residentMarefiaLeg(e); leg == mmAirportFeather {
			r.intent.Until, r.nextIntent = now, now
		}
	}
	// A cap raise invalidates the previous scenery bid. A spent ticket
	// and the end of the approach likewise hand control back to the planner.
	if (e.floor == 4000 || e.floor == 20301) && (r.intent.Goal == "pet" || r.intent.Goal == "explore" || r.intent.Goal == "train") && residentSelectedBid(r.intent).marefiaLeg != mmKelFeather {
		if _, leg := w.residentMarefiaLeg(e); leg == mmKelFeather || (leg == mmKelStock || leg == mmKelMedicine) && residentSelectedBid(r.intent).marefiaLeg != leg {
			r.intent.Until, r.nextIntent = now, now
		}
	}
	if b := residentSelectedBid(r.intent); e.floor == 1000 && (b.marefiaLeg == mmKelFeather || b.marefiaLeg == mmKelStock) || (e.floor == 4000 || e.floor == 1000) && b.marefiaLeg == mmKelMedicine {
		r.intent.Until, r.nextIntent = now, now
	}
	b := residentSelectedBid(r.intent)
	if trip := fordTicketLeg(b.marefiaLeg); (e.floor == 5000 || e.floor == 5106) && b.marefiaLeg == mmFordTicket || trip != nil && e.floor == trip.start {
		r.intent.Until, r.nextIntent = now, now
	}
	if (e.floor == 5000 && b.marefiaLeg == mmQuarryReturn || e.floor == 3000 && b.marefiaLeg == mmKelStock || e.floor == 3400 && b.marefiaLeg == mmBlueStock || e.floor == 5000 && b.marefiaLeg == mmFordSupply) && r.sharedAssist == nil {
		r.intent.Until, r.nextIntent = now, now
	}
	if b.marefiaLeg != mmQuarryTicket && w.quarryAtHome(e) && (r.intent.Goal == "pet" || r.intent.Goal == "train" || r.intent.Goal == "explore") {
		// Reconsider once after gearing up. If another bid won against
		// this ticket, keep the resident's choice.
		ranked := r.intent.Ranking != nil && slices.ContainsFunc(r.intent.Ranking[:], func(option residentBid) bool {
			return option.marefiaLeg == mmQuarryTicket && option.trainee == cappedQuarryPet(e)
		})
		if _, leg := w.residentMarefiaLeg(e); !ranked && leg == mmQuarryTicket {
			r.intent.Until, r.nextIntent = now, now
		}
	}
	if b.marefiaLeg != mmFordTicket && e.pets != nil && fordDepartureFloor(e.floor) {
		if _, m, block := journeyPet(e); block == "" && fordStage(e, m) {
			if _, leg := w.residentMarefiaLeg(e); leg == mmFordTicket || leg == mmBlueStock && b.marefiaLeg != mmBlueStock {
				r.intent.Until, r.nextIntent = now, now
			}
		}
	}
	// After a reload the saved trip can outlive the cap increase.
	if (mmPracticeFloor(e) || e.floor == 1200 || e.floor == 10103 || e.floor == 5542 || e.floor == 5540) && r.script == nil && r.sharedAssist == nil {
		bid := residentSelectedBid(r.intent)
		if bid.marefiaLeg == mmPoruReturn || bid.marefiaLeg == mmFourthWalk || bid.marefiaLeg == mmFinalWalk || bid.marefiaLeg == mmRedWalk || bid.marefiaLeg == mmDeepWalk || bid.marefiaLeg == mmDanaWalk || bid.marefiaLeg == mmFordWalk || bid.marefiaLeg == mmKelReturn || bid.Script == mmKelFromCamp || bid.Script == mmKelVillage || bid.Script == mmAirportWalk || r.intent.Goal == "pet" && bid.trainee == nil {
			if slot := w.residentPetPracticeOffer(e); slot >= 0 {
				r.intent.Until, r.nextIntent = now, now
			}
		}
	}
	// Reconsider completed journeys when their saved intent outlives the trip.
	if r.sharedAssist == nil && r.script == nil && w.hasItem(e, 2474) {
		q := residentSelectedBid(r.intent).Quest
		if q == flowerDeparture && e.floor == 2000 && w.hasItem(e, 13061) || q == mineID && e.floor == 10605 || q == yamTripID && (e.floor == 1000 || e.floor == 1400 && w.hasItem(e, 13070) && w.hasItem(e, 13072)) || q == yamPlan && e.eventDone(5) {
			r.intent.Until, r.nextIntent = now, now
		}
	}
	// Release the saved mail bid on delivery. The next trip still has to win.
	if e.floor == 1300 && r.script == nil && r.sharedAssist == nil && e.eventDone(38) && residentSelectedBid(r.intent).Quest == marjuPlan {
		r.intent.Until, r.nextIntent = now, now
	}
	// Once the last Meng gift is received, a saved outbound bid can
	// no longer make progress. Let the resident score the trip home.
	if e.floor == 1200 && r.sharedAssist == nil && e.eventDone(9) && residentSelectedBid(r.intent).Quest == mengID {
		r.intent.Until, r.nextIntent = now, now
	}
	// A completed Sadon exchange may still own a saved intent. Let all
	// options compete again before a fallback sends the resident elsewhere.
	if e.floor == 1112 && r.sharedAssist == nil && e.eventDone(13) && residentSelectedBid(r.intent).Quest == sadonID {
		r.intent.Until, r.nextIntent = now, now
	}
	// A saved return bid is obsolete once the resident has room to mine.
	if e.floor == 1000 && r.sharedAssist == nil && residentSelectedBid(r.intent).Quest == samugirStoreID {
		if slots, _ := w.mineRequirements(e); w.freeBagSlots(e) >= slots {
			r.intent.Until, r.nextIntent = now, now
		}
	}
	// The approach bid has served its purpose once Marju and both fares are available, even after a reload.
	if e.floor == 1300 && r.sharedAssist == nil && residentSelectedBid(r.intent).Quest == marjuApproachID && w.hasItem(e, 13072) && w.hasItem(e, 13061) {
		r.intent.Until, r.nextIntent = now, now
	}
	// A saved dragon exchange bid is obsolete as soon as the award is held.
	if e.floor == 20807 && e.eventDone(17) && dragonChoice(residentSelectedBid(r.intent).Quest) != nil && r.sharedAssist == nil {
		r.intent.Until, r.nextIntent = now, now
	}
	// A short boss fight may leave the previous journey active. Reopen
	// scoring on arrival, or after loading an old pointer-free exchange.
	if e.floor == spiritKingFloor && (now.Before(r.intent.Until) || now.Before(r.nextIntent)) {
		bid := residentSelectedBid(r.intent)
		if bid.blessing == nil && (bid.Quest == petBlessingQuest || outsideKingRoom(e) && w.residentPetBlessing(e) != nil) {
			r.intent.Until, r.nextIntent = now, now
		}
	}
	// A king victory and the wind-room exit both change the active quest
	// before the previous decision expires. Rerank at the actual landing.
	if e.floor == 30691 || e.floor == 30695 {
		quest := residentSelectedBid(r.intent).Quest
		if e.floor == 30691 && quest == sealHuntQuest && w.skyEligible(e) ||
			e.floor == 30695 && quest == skyQuest && w.darkTrialReady(e) {
			r.intent.Until, r.nextIntent = now, now
		}
	}
	// A proven shop return may skip just these two obsolete scene clocks
	// for this call. Keep the original deadlines until native ranking runs.
	held := now.Before(r.intent.Until) || now.Before(r.nextIntent)
	recheck := w.takeResidentGearShopRecheck(e, held)
	if r.returning || held && !recheck {
		return false
	}
	if r.intent.genou != nil && w.continuePaidGenou(e) {
		return true
	}
	r.nextIntent = now.Add(30 * time.Second)
	state := w.residentDecisionState(e)
	ranking := w.rankResidentActionsObserved(e, state, r.practiceRankingTrace, recheck && w.residentGearReturnOwnLevelGap(e))
	if w.residentLedgerPlannerEnabled() && r.workLedger != nil && !r.workLedger.fromPreviousLife(e) &&
		w.residentLedgerPlanReady(e, r.workLedger) {
		if w.revisitLedgerSupply(e, r.workLedger, ranking[0], state) {
			return true
		}
		if i := w.residentLedgerPlanWishBid(e, r.workLedger, r.workLedger.residentLedgerPlanPreferredWish(), ranking, state); i > 0 {
			promoteResidentLedgerBid(ranking, i)
		}
	}
	if w.setResidentIntentRanking(e, ranking[0].Goal, ranking[0].Reason, ranking, &state) {
		w.aiActors.ruleDecisions++
		w.noteResidentGearShopRanking(e)
	}
	return false
}

func (w *World) acceptResidentScoredAdvice(e *entity, goal, reason string) bool {
	if goal == "" {
		return false
	}
	r := e.aiActor.resident
	if r.intent.Ranking == nil {
		return w.setResidentIntent(e, goal, reason)
	}
	if goal == "rest" && slices.Contains(w.residentOptions(e), goal) {
		return w.setResidentIntent(e, goal, reason)
	}
	for _, candidate := range r.intent.Ranking {
		if candidate.Goal == goal && candidate.Rate >= r.intent.Ranking[0].Rate-residentChoiceNearTie {
			ranking := *r.intent.Ranking
			for i := range ranking {
				if ranking[i].Goal == goal {
					copy(ranking[1:i+1], ranking[:i])
					ranking[0] = candidate
					break
				}
			}
			return w.setResidentIntentRanking(e, goal, reason, &ranking, r.intent.State)
		}
	}
	return false
}

// A scalar observation of a single native menu, never a bid or spend grant.
// Only chooseResidentIntent can receive the resident's optional test sink.
type residentPracticeRankingTrace struct {
	calls                                           int
	freeGates                                       [5]bool // successive native short-circuit gates
	free, fixedPair, keepQuest                      bool
	quest, previousQuest                            string
	questRaw                                        float64
	questStage                                      residentQuestStageTrace
	questHigh, continuationChecked, continuing      bool
	practiceChecked, practiceGenerated, practiceWon bool
	beforePractice, afterPractice, afterFusion      residentPracticePetSlot
	fusionRaw                                       float64
	fusionWon                                       bool
	nativeGoal, nativePetScript                     string
	nativePetListed                                 bool

	gearOwnLevelGap, nearFreshQuest, freshQuestDeferred bool
}

// Filled only from the quest offer already evaluated by the native ranker.
// A travel quote's synthetic accept is not an observed activity phase.
type residentQuestStageTrace struct {
	phase, routeAction     string
	event, targetFloor     int
	active, done           bool
	observed, quotedTravel bool
}

type residentPracticePetSlot struct {
	present bool
	value   float64
}

func observeResidentPracticePetSlot(choices []residentChoice) residentPracticePetSlot {
	for _, c := range choices {
		if c.goal == "pet" {
			return residentPracticePetSlot{true, c.value}
		}
	}
	return residentPracticePetSlot{}
}

// Value is expected net points per minute. Setup costs (walking, supplies,
// and the risk of having to retry) reduce the expected return.
func (w *World) rankResidentActions(e *entity, state residentDecisionState) *[13]residentBid {
	return w.rankResidentActionsObserved(e, state, nil, false)
}

func (w *World) rankResidentActionsObserved(e *entity, state residentDecisionState, trace *residentPracticeRankingTrace, gearOwnLevelGap bool) *[13]residentBid {
	r, now := e.aiActor.resident, w.now()
	options := w.residentOptions(e)
	trainingRate, observedTraining := w.residentLocalTrainingEstimate(e)
	var scriptID string
	trainReason := "在安全的遇敌区试练，按这次的真实经验调整"
	if observedTraining {
		trainReason = "沿用附近近期实测的练级净收益"
	}
	exploreReason := "预留赶路时间，寻找更有效的练级点"
	noPractice := now.Before(r.training.noPracticeUntil) && e.floor == r.training.noPracticeFloor &&
		max(abs(e.x-r.training.noPracticeAt.x), abs(e.y-r.training.noPracticeAt.y)) < 12
	if noPractice {
		trainingRate, observedTraining = 0, false
		trainReason = "已查看附近地形和遇敌区，暂时没有能到达的适级练级点"
	} else if w.Rules.EncounterRate <= 0 || w.game.Battle != nil &&
		!slices.ContainsFunc(w.aiActors.training[e.floor], func(area data.EncountArea) bool {
			return area.ProbMax > 0 && len(area.Groups) > 0
		}) {
		trainingRate, observedTraining = 0, false
		trainReason = "当前地图没有遇敌区"
	}
	exploreRate := max(1.2, trainingRate-1)
	if note := r.deferredHunt; note != nil && note.Floor == e.floor && now.Before(note.Until) {
		trainReason += "，增强战力后再考虑捕获 Lv.1 " + note.Name
	}
	routeAvailable := false
	if w.game.Battle != nil {
		if route, ok := w.residentNativeTrainingDestination(e); ok {
			routeAvailable = true
			exploreReason = "备好补给后走「" + route.name + "」练级脚本"
			if residentRouteNeedsPet(route.script) {
				if slot := w.residentRoutePetSlot(e, route.script); slot >= 0 && slot != e.pets.Battle {
					exploreReason = "换上" + e.pets.Pets[slot].displayName() + "，再走「" + route.name + "」练级脚本"
				}
			}
		} else if e.floor == fishingOutskirts && !now.Before(r.retryTrainingRoute) &&
			!residentHasFreight(e) && w.Rules.EncounterRate > 0 {
			if route := w.residentWalkingTrainingRoute(e, false, false); route != nil {
				routeAvailable = true
				exploreReason = "沿已知入口去「" + route.name + "」寻找适级怪物"
			}
		}
		if !routeAvailable && noPractice {
			exploreRate = .5
			exploreReason = "附近已找过，重新探路需要额外时间"
		}
	}
	readyToTrain := (observedTraining || routeAvailable) && state.canResumeTraining()
	if routeAvailable && readyToTrain {
		exploreRate = max(2.4, exploreRate)
	}
	choices := []residentChoice{
		{"train", trainReason, trainingRate},
		{"explore", exploreReason, exploreRate},
	}
	bestQuest := residentChoice{goal: "quest"}
	var timedID string
	var timedChoice residentChoice
	var timedSeconds int
	var timedStage residentQuestStageTrace
	var timedFresh bool
	bestQuestID := ""
	var shinzoSavings int
	blessing := w.residentPetBlessing(e)
	if blessing != nil {
		bestQuestID = petBlessingQuest
		bestQuest = residentChoice{"quest", "精灵王 · 用本人 79 级 MM 为主战宠转生", 5}
	}
	finishMM := w.deferTrainingForMM(e)
	if !now.Before(r.nextPetQuest) {
		rebirthReady := w.fixedResidentReadyForRebirth(e)
		for _, plan := range residentActivities {
			if w.deferIslandForMM(e, plan.ID) || finishMM && !residentRebirthCavePlan(plan.ID) && residentSelectedBid(r.intent).Quest != plan.ID {
				continue
			}
			if rebirthReady && !residentRebirthCavePlan(plan.ID) {
				continue
			}
			if plan.ID == "genou-cave" && now.Before(r.nativeRouteFees[genouDeathHoldKey]) {
				continue
			}
			if plan.ID == "hero-island-entry" && w.deferSamugirRescue(e) {
				continue
			}
			if !residentCanRunActivityWithParty(e, plan.ID) || w.residentQuestFinished(e, plan) ||
				w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: plan.ID}) {
				continue
			}
			if program := w.aiActors.activityScripts[plan.ID]; program != nil {
				if outcome := r.scriptExperience[program.ID]; !outcome.Useful && now.Before(outcome.Until) {
					continue
				}
			}
			var bid residentChoice
			var seconds int
			step, local := w.residentActivityStep(e, plan)
			local = local && step.Blocked == ""
			fresh := false
			if local {
				remedies, blocked := w.residentActivityStartCheck(e, plan, step)
				if blocked != nil && (blocked.Kind != shortfallGold || !w.canBidToEarn(e)) {
					continue // the route ahead has a gap nothing fills (#660)
				}
				fresh = gearOwnLevelGap && freshGearReturnQuestOffer(e, plan, step, blocked == nil && len(remedies) == 0)
				bid, seconds = w.timedQuestOpportunity(e, plan, step, state)
				// A just-completed transfer may keep its chosen commission
				// within the same half-point margin as scored advice.
				if plan.ID == shellFlowerPlan && bid.value > 0 && e.floor == 2000 && w.northFlowerReady(e) && w.hasItem(e, 13061) && residentSelectedBid(r.intent).Quest == flowerDeparture {
					// The transfer includes the walk to Yayoi. Keep its counter
					// valuation on arrival, but report the actual walking time.
					counter := *e
					counter.x, counter.y = step.Target.At[0], step.Target.At[1]
					bid.value = w.residentQuestOpportunity(&counter, plan, step, state).value + 0.5
				}
			} else {
				quote, ok := w.residentQuestTravelQuote(e, plan)
				market := plan.ID == "shinku-cave" && e.floor == fishingVillage && quote.needsBagSpace
				warehouse := false
				if plan.ID == "shinku-cave" && e.floor == fishingVillage {
					if stock, can := w.shinkuStock(e); can {
						warehouse, market, ok = true, false, true
						quote = residentQuestFare{cost: stock.fee + stock.ticketCost}
					}
				}
				if market {
					_, quote, ok = w.shinkuMarket(e)
				}
				if !ok && (quote.goldGap == nil || !w.canBidToEarn(e)) {
					continue
				}
				bid, seconds = w.timedQuestOpportunity(e, plan, activities.Step{Phase: "accept", Target: activities.Route{
					At: activities.Point{e.x, e.y},
				}}, state)
				bid.value -= .2 + min(.6, .6*float64(quote.cost)/float64(max(1, state.Spendable)))
				bid.reason = fmt.Sprintf("%s · 采购及前往任务入口还需 %d 石币", plan.Title, quote.cost)
				if market || warehouse {
					// Allow a minute for the extra round trip before pricing the quest.
					bid.value *= float64(seconds) / float64(seconds+60)
					seconds += 60
					if warehouse {
						bid.reason += "，先到仓库整理道具和羽毛"
					} else {
						bid.reason += "，先去市场出售余粮腾出道具栏"
					}
				}
				// Give a funded, already accepted rebirth leg the normal quest
				// ceiling. Other needs, ledger blocks and campaign rules still apply.
				if ok && plan.ID == "dark-cave-entry" && quote.cost > 0 && bid.value > 0 && w.mmCavePriority(e) {
					bid.value = 6
					bid.reason += "，原战宠与满石 MM 已就绪"
				}
				if ok && plan.ID == "shinku-cave" && e.floor == fishingVillage && e.eventNow(40) && !w.hasItem(e, 2706) && w.residentQuestFeatherCount(e, "feather:3300") > 0 && w.residentQuestFeatherCount(e, "feather:30502") == 0 {
					bid.value = 6
					bid.reason += "，优先接回已接的转生任务"
				}
			}
			if bid.value > bestQuest.value {
				bestQuestID, bestQuest = plan.ID, bid
				timedID, timedChoice, timedSeconds, timedFresh = plan.ID, bid, seconds, fresh
				if trace != nil {
					timedStage = residentQuestStageTrace{observed: true, event: plan.Event, quotedTravel: !local}
					if plan.Event > 0 {
						timedStage.active, timedStage.done = e.eventNow(plan.Event), e.eventDone(plan.Event)
					}
					if local {
						timedStage.phase, timedStage.routeAction, timedStage.targetFloor = step.Phase, step.Target.Action, step.Target.Floor
					}
				}
			}
		}
	}
	if bestQuest.value < 3.4 && r.marlonPrep == nil {
		if _, ok := w.planMarlonDeparture(e); ok {
			bestQuestID = marlonQuest
			bestQuest = residentChoice{"quest", "备好两格宠栏和奇喀喀村羽毛，前往马伦家", 3.4}
		}
	}
	if (e.floor == 3400 || e.floor == 3412 || e.floor == 3406) && r.marlon == nil && w.marlonReady(e) {
		value := 4.0
		if w.hasItem(e, 2456) {
			value += 1.5
		}
		if value > bestQuest.value {
			bestQuestID = marlonQuest
			bestQuest = residentChoice{"quest", "奇喀喀附近有马伦委托，捕获专用宠换属性葡萄", value}
		}
	}
	if bestQuest.value < 5 {
		id := w.shinzoBidLeg(e)
		if id == "" && bestQuest.value < 3.2 {
			shinzoSavings = w.shinzoSavingsTarget(e)
			if shinzoSavings > 0 {
				id = shinzoStart
			}
		}
		if id != "" {
			score := 5.0
			// The trip back to Grandma is still in progress after event 69 closes.
			if !e.eventNow(69) && !(id == shinzoGrandma && e.floor == 5000) {
				score = 3.2
			}
			if bestQuest.value < score {
				bestQuestID = shinzoQuest
				bestQuest = residentChoice{"quest", "找新藏 · " + w.importedAssistRoutes[id].name, score}
			}
		}
	}
	if bestQuest.value < 5 && w.sealHuntReady(e) {
		bestQuestID = sealHuntQuest
		bestQuest = residentChoice{"quest", "封印之间 · 收集材料与穿戴灵力护铠", 5}
	}
	if bestQuest.value < 5 && w.sealApproachReady(e) {
		bestQuestID = sealQuest
		bestQuest = residentChoice{"quest", "封印之间 · 前往精灵王大厅", 5}
	}
	if bestQuest.value < 5 && w.sigReady(e) {
		bestQuestID = sigQuest
		bestQuest = residentChoice{"quest", "伊甸地下通道 · 黑色的旗与拉斯基", 5}
	}
	if bestQuest.value < 5 && w.skyEligible(e) && !w.belowEncounterHP(e, 65) {
		bestQuestID = skyQuest
		bestQuest = residentChoice{"quest", "天空之岛 · 四界守护与戒指", 5}
	}
	if bestQuest.value < 5 && w.darkTrialReady(e) {
		bestQuestID = darkTrialQuest
		bestQuest = residentChoice{"quest", "完成暗之界柯黑穆肯的考验", 5}
	}
	if bestQuest.value < ranchWorkValue && w.residentRanchReady(e) {
		bestQuestID = ranchID
		bestQuest = residentChoice{"quest", ranchTitle, ranchWorkValue}
	}
	if bestQuest.value < 4.2 && w.residentRadishTradeReady(e) {
		bestQuestID = radishTradeID
		bestQuest = residentChoice{"quest", radishTradeTitle, 4.2}
	}
	if bestQuest.value < 4 && w.residentRadishReady(e) {
		bestQuestID = radishID
		bestQuest = residentChoice{"quest", radishTitle, 4}
	}
	if a, v := w.residentOre(e); v > bestQuest.value {
		bestQuestID = a.ID
		bestQuest = residentChoice{"quest", a.Title, v}
	}
	// Continue a saved trip instead of switching to its standalone
	// delivery step. All other quests keep their normal ranking.
	if a, v := w.residentDreamTrip(e); v > bestQuest.value || v > 0 && e.aiActor.goal == "辅助 · "+dreamTitle && strings.HasPrefix(bestQuestID, "dream-deliver-") {
		bestQuestID = a.ID
		bestQuest = residentChoice{"quest", a.Title, v}
	}
	if a, v := w.residentAntelope(e); v > bestQuest.value {
		bestQuestID = a.ID
		bestQuest = residentChoice{"quest", a.Title, v}
	}
	if trip := w.planMarjuDeparture(e, state); trip.value > bestQuest.value {
		bestQuestID = marjuApproachID
		title := "从卡坦步行到霍特尔，备好羽毛找马祖送信"
		if trip.direct {
			title = "萨顿交件后备票直飞霍特尔，找马祖送信"
		} else if e.floor == 1300 || e.floor == 1302 {
			title = "在霍特尔备票，找马祖送信"
		}
		bestQuest = residentChoice{"quest", title, trip.value}
	}
	if plan := w.planMengDeparture(e); plan.value > 0 {
		if plan.value > bestQuest.value {
			bestQuestID = mengDeparture
			bestQuest = residentChoice{"quest", "采石鉴定后从寄放店备票，去渔村接梦德委托", plan.value}
		}
	} else if a, v := w.residentMeng(e); v > bestQuest.value {
		bestQuestID = a.ID
		bestQuest = residentChoice{"quest", a.Title, v}
	}
	// Match stepAIResident: when the rite is already the best available
	// quest, don't start a new mine trip in its place. Keep paid trips
	// and ore deliveries eligible for their normal scores.
	riteFirst := bestQuestID == "adult-rite" && w.aiActors.adaptiveTraining && e.char.Level >= 60 &&
		!e.eventDone(4) && !w.residentContinuingSOT(e) && e.floor == 1000 && !w.hasItem(e, 2477) && !w.hasItem(e, 2471)
	if trip := w.planFlowerDeparture(e); trip.value > bestQuest.value {
		bestQuestID = flowerDeparture
		bestQuest = residentChoice{"quest", "送斧后回渔村，备萨村票接弥生委托", trip.value}
	}
	if trip := w.planYamDeparture(e); trip.value > 0 {
		if trip.value > bestQuest.value {
			bestQuestID = yamDeparture
			bestQuest = residentChoice{"quest", "马祖送信后取寄放票飞到卡坦送斧", trip.value}
		}
	} else if a, v := w.residentYamTrip(e); v > bestQuest.value && !(bestQuestID == flowerDeparture && e.floor == 1400 && w.hasItem(e, 13061)) {
		// North 34 needs the Samugir ticket after picking up the shell in Marina.
		// The optional Yam return would spend it before the exchange.
		bestQuestID = a.ID
		bestQuest = residentChoice{"quest", a.Title, v}
	}
	if a, v := w.residentSamugirStore(e); v > bestQuest.value {
		bestQuestID = a.ID
		bestQuest = residentChoice{"quest", a.Title, v}
	}
	if a, v := w.residentMine(e); !riteFirst && v > bestQuest.value {
		bestQuestID = a.ID
		bestQuest = residentChoice{"quest", a.Title, v}
	}
	if _, ticketBid := w.southTicketOffer(e, state); ticketBid.value > bestQuest.value {
		bestQuestID, bestQuest = southTickets, ticketBid
	}
	if _, ticketBid := w.jajaReturnOffer(e, state); ticketBid.value > bestQuest.value {
		bestQuestID, bestQuest = jajaReturnTicket, ticketBid
	}
	if trip := w.karutaDeparture(e, state); trip.value > bestQuest.value {
		bestQuestID, bestQuest = karutaDepartureID, residentChoice{"quest", trip.reason, trip.value}
	}
	if plan := w.planMineDeparture(e); plan.value > bestQuest.value {
		bestQuestID = mineDeparture
		bestQuest = residentChoice{"quest", "备好去萨村的羽毛，采矿换鉴定书", plan.value}
	}
	if plan := w.planCedarDeparture(e); plan.value > bestQuest.value {
		bestQuestID = cedarDeparture
		bestQuest = residentChoice{"quest", "备齐乌鲁力和加加羽毛，找巴尔办证后可伐木换手环和 20000 石币", plan.value}
	}
	if a, v := w.residentCedar(e); v > bestQuest.value {
		bestQuestID = a.ID
		bestQuest = residentChoice{"quest", a.Title, v}
	}
	if a, v := w.residentDragon(e); v > bestQuest.value {
		bestQuestID = a.ID
		bestQuest = residentChoice{"quest", a.Title, v}
	}
	if a, v := w.residentGems(e); v > bestQuest.value {
		bestQuestID = a.ID
		bestQuest = residentChoice{"quest", a.Title, v}
	}
	// At the Ford approach both fresh trips score 4.5. The tower can
	// lead through Five Brothers to the hunt, whereas the hunt skips both.
	if a, v := w.residentCompass(e); v > bestQuest.value || (v == bestQuest.value &&
		a.ID == compassWalk && bestQuestID == antelopeID &&
		!e.eventNow(28) && !e.eventDone(28) && w.brothersFollowUp(e) > 0) {
		bestQuestID = a.ID
		bestQuest = residentChoice{"quest", a.Title, v}
	}
	if plan := w.planSadonDeparture(e); plan.value > bestQuest.value {
		bestQuestID = sadonDeparture
		bestQuest = residentChoice{"quest", "梦德领奖后从记录点取票，去柯奥接萨顿委托", plan.value}
	}
	if a, v := w.residentSadon(e); v > bestQuest.value {
		bestQuestID = a.ID
		bestQuest = residentChoice{"quest", a.Title, v}
	}
	if a, v := w.residentRex(e); v > bestQuest.value {
		bestQuestID = a.ID
		bestQuest = residentChoice{"quest", a.Title, v}
	}
	// Prefer ranch when both flights are ready. Recheck bag space and fare after payroll.
	if a, v := w.residentJan(e); v > bestQuest.value && !(e.floor == 20401 && bestQuestID == ranchID) {
		bestQuestID = a.ID
		bestQuest = residentChoice{"quest", a.Title, v}
	}
	if a, v := w.residentGoayaMail(e); v > bestQuest.value {
		bestQuestID = a.ID
		bestQuest = residentChoice{"quest", a.Title, v}
	}
	if a, v := w.residentHaro(e); v > bestQuest.value {
		bestQuestID = a.ID
		bestQuest = residentChoice{"quest", a.Title, v}
	}
	if entry, value := w.residentSOT(e); value > bestQuest.value {
		bestQuestID = entry.ID
		bestQuest = residentChoice{"quest", entry.Title, value}
	}
	if entry, value := w.residentJOT(e); value > bestQuest.value {
		bestQuestID = entry.ID
		bestQuest = residentChoice{"quest", entry.Title + "，沿途答题换宠物和物品", value}
	}
	if choice := w.residentDoctorChoice(e); choice.value > bestQuest.value {
		bestQuestID, bestQuest = doctorQuest, choice
	}
	if bestQuest.value < 3.6 && e.floor == 100 && e.eventNow(35) {
		if d := w.planKatanDelivery(e); d != nil {
			bestQuestID = katanDeliveryQuest
			bestQuest = residentChoice{"quest", "向卡坦交付本次委托的两只 25 级恐龙", 3.6}
		}
	}
	if bestQuest.value < katanSecondValue && w.katanSamTrip(e) != nil {
		bestQuestID = katanCrossing
		bestQuest = residentChoice{"quest", "带上已捕的任务鱼，经萨村去海底洞窟抓另一只鱼", katanSecondValue}
	}
	if bestQuest.value < katanSecondValue && w.katanDepartureSlot(e, katanDeparture) >= 0 {
		bestQuestID = katanDeparture
		bestQuest = residentChoice{"quest", "用奇喀喀羽毛出发，捉第二批克邦凯斯", katanSecondValue}
	}
	if bestQuest.value < katanSecondValue && w.katanDepartureSlot(e, katanFirstDeparture) >= 0 {
		bestQuestID = katanFirstDeparture
		bestQuest = residentChoice{"quest", "用奇喀喀羽毛出发，捉首批邦恩吉", katanSecondValue}
	}
	if bestQuest.value < 3.5 && w.katanRequest(e) != nil {
		bestQuestID = katanFishQuest
		bestQuest = residentChoice{"quest", "向附近的卡坦接取收集四种鱼的委托", 3.5}
	}
	// Specialist offers (including the mine permit) are evaluated
	// after native activities. Retain the actual eligible cave bid,
	// never fabricate a quote or a ticket after a defeat.
	if finishMM && !residentRebirthCavePlan(bestQuestID) && bestQuestID != residentSelectedBid(r.intent).Quest {
		if timedID == "dark-cave-entry" && timedChoice.value > 0 && w.mmCavePriority(e) {
			bestQuestID, bestQuest = timedID, timedChoice
		} else {
			bestQuest = residentChoice{}
			bestQuestID = ""
		}
	}
	if bestQuest.value > 0 {
		choices = append(choices, bestQuest)
	}
	needsSupport := w.residentTrainingSupportNeed(e) != nil
	fordeSupport := e.floor == 5000 && needsSupport && !routeAvailable
	if slices.Contains(options, "team") && !now.Before(r.nextSocial) && (!noPractice || routeAvailable || needsSupport) &&
		(e.floor == fishingOutskirts || residentDungeonAt(e.floor) != nil || e.floor == 300 && needsSupport || fordeSupport) {
		if peer := w.residentSocialPeer(e); peer != nil {
			self, selfPet := w.residentMeleeSpeeds(e)
			ally, allyPet := w.residentMeleeSpeeds(peer)
			match := residentPairAffinity(self, selfPet, ally, allyPet)
			reason := "预计组队分摊风险并提高刷怪效率"
			teamRate := max(1.1, trainingRate*.8)
			if needsSupport {
				reason = "请战力足够的队友带练，再评估原先打不动的路线"
				teamRate = max(teamRate, 2.5)
			}
			if match >= 55 {
				reason += "，附近队友出手速度相近，容易集中打同一只怪"
			}
			choices = append(choices, residentChoice{"team", reason, teamRate +
				.18*float64(r.familiarity(peer.aiActor.key)) + float64(match)/200})
		}
	}
	if peer, _, _, points := w.residentAidOffer(e); points > 0 {
		choices = append(choices, residentChoice{"help", "预计实际恢复队友耐久，扣除一份补给和赶路成本",
			float64(points-1) / (1 + float64(chebyshev(e, peer))*.2)})
	}
	recipe := residentClothingRecipe
	if slices.Contains(options, "craft") {
		value, reason := w.residentCraftOpportunity(e, w.residentCrafter(e), state, residentClothingRecipe, []int{11881, 11841})
		if plan, ok := w.wellCraftChoice(e); ok {
			recipe = wellAxe
			value, reason = w.residentCraftOpportunity(e, plan.crafter, state, recipe, wellHerb().Example.Inputs)
			reason = "缺武器，尝试合成斧头1，" + reason
			if len(plan.missing) != 0 {
				reason += "，进井补一份双子草 26 石币"
			}
			value += 2
		}
		if value > 0 {
			choices = append(choices, residentChoice{"craft", reason, value})
		}
	}
	if value, reason := w.residentMarketValue(e, state); value > 0 {
		cover := w.shinzoSaleCoversFare(e)
		if cover {
			value += 3
		}
		// Ticket preparation already makes room. Preserve independent cash needs.
		covered := false
		if bestQuestID == "shinku-cave" && state.ReviewShortfall <= 0 && w.residentCashShortfall(e) <= 0 {
			_, storage := w.shinkuStock(e)
			covered = storage || w.shinkuSaleWindow(e, residentBid{Goal: "quest", Quest: bestQuestID}) > 0
		}
		if cover || !covered && w.residentCampaignNeedsSale(e, state) {
			choices = append(choices, residentChoice{"market", reason, value})
		}
	}
	freightScriptID := ""
	if w.aiActors.residentRescue {
		value, reason := w.residentFreightOpportunity(e, state)
		if farValue, farReason := w.residentJiajiaFreightOpportunity(e, state); farValue > value {
			value, reason, freightScriptID = farValue, farReason, residentJiajiaFreightScript.ID
		} else if value > 0 && w.residentFreightScriptReady(e) {
			freightScriptID = residentFreightScript.ID
		}
		if value > 0 {
			choices = append(choices, residentChoice{"freight", reason, value})
		}
	}
	if !readyToTrain && state.Spendable < state.Reserve && w.residentForageAvailable(e, state.HP) {
		choices = append(choices, residentChoice{"forage", "用村口低风险的原生遇敌攒肉，留作口粮，多余的回村卖钱", 2.4})
	}
	program, value := w.residentScriptOffer(e, state)
	transfer, rate := w.residentTransferOffer(e, state)
	if transfer != nil && rate > value {
		scriptID = transfer.last.ID
		choices = append(choices, residentChoice{"script", transfer.first.Title + " → " + transfer.last.Title + "，继续" + residentLedgerQuestTitle(transfer.objective), rate})
	} else if program != nil {
		scriptID = program.ID
		reason := fmt.Sprintf("「%s」 · %s", program.Title, program.Purpose)
		if target, ok := arrivalFor(program); ok && w.residentFirstMountRoute(e, target) {
			reason = fmt.Sprintf("寻找首只骑宠 · 我能骑%s，去捕捉 Lv.1 幼宠培养忠诚度 · %s", target.pet, program.Title)
		}
		if level := sceneryLevel(program.ID); level != 0 {
			reason = fmt.Sprintf("MM 已到 %d 级上限，走「%s」到景点对话", level, program.Title)
		}
		if residentScriptIsTransport(program) {
			_, note, _ := w.residentTransportOpportunity(e, program, state)
			reason += " · " + note
		}
		if outcome := r.scriptExperience[program.ID]; outcome.Seconds > 0 && now.Before(outcome.Until) {
			reason += " · 上次" + w.residentScriptOutcomeText(outcome)
		} else if _, note, checked := w.residentKnownScriptCraft(e, program, state); checked {
			reason += " · " + note
		}
		choices = append(choices, residentChoice{"script", reason, value})
	}
	if slices.Contains(options, "rest") && !w.residentNeedsCheapRecovery(e) {
		if state.HP < 35 || r.defeats >= 2 {
			choices = append(choices, residentChoice{"rest", "耐久过低或连续战败，先处理补给", 7})
		} else if !state.ProbationDue.IsZero() && state.HP < 80 && state.Gold >= state.Reserve {
			choices = append(choices, residentChoice{"rest", "生计观察中，先花现有预算恢复耐久", 6.5})
		}
	}
	deposit := w.residentBackupStorageSlot(e)
	var trainee *Pet
	var campReason string
	var campID int
	practice := w.residentPetPracticeOffer(e)
	returnPet, ticket := w.katanPracticeReturn(e)
	journeyPetCandidate, leg := w.residentMarefiaLeg(e)
	abuPractice := w.residentAbuPetPractice(e)
	captureScriptReady := abuPractice.target == 0 && deposit < 0 && w.residentCaptureScriptReady(e)
	huntSlots := 2
	if captureScriptReady {
		huntSlots = 1
	}
	_, hunt := w.residentBabyHuntOffer(e, huntSlots)
	if journeyPetCandidate != nil || ticket >= 0 || hunt != "" || practice >= 0 || abuPractice.target > 0 || w.residentCanRecruitBackup(e) || deposit >= 0 {
		rate := 1.3
		reason := "估算主力战宠成长和捕获机会"
		if r.disposition.Style == "养宠" {
			rate = 2.6
		}
		if practice >= 0 {
			pet := e.pets.Pets[practice]
			reason = "回出生村外的安全怪区试养" + pet.displayName() + "，实测成长后再决定是否出战"
			rate = max(rate, 1.8)
			if target := w.residentPetPracticeTarget(e, pet); target > 6 {
				reason = fmt.Sprintf("继续培养%s到 Lv.%d，接上阿布补练", pet.displayName(), target)
				if camp, ok := w.residentMountCamp(e, practice); ok {
					reason = fmt.Sprintf("到%s培养%s到 Lv.%d，复查培养收益", camp.name, pet.displayName(), target)
					campReason, campID = reason, w.campReference(e, practice, camp)
				}
				rate = max(rate, 3.5)
			}
		}
		if _, mount := w.residentWildMountOffer(e); hunt != "" && mount == hunt {
			reason = "附近有和角色相配的 1 级骑宠，可以抓来培养"
			rate += 1.6
		}
		if w.residentCanRecruitBackup(e) {
			reason = "主战宠不可靠，去阿布洞窟找能立即出战的替补"
			if !w.residentNeedsReplacementPet(e) {
				reason = "目前战宠打不动，去阿布洞窟比较并捕捉更强战宠"
			}
			rate = max(rate, 3.8)
		}
		if deposit >= 0 {
			reason = fmt.Sprintf("宠物栏已满，花 %d 石币寄放闲置的%s，腾出位置找战宠替补",
				petPoolCost(e), e.pets.Pets[deposit].displayName())
			rate = max(rate, 4)
		}
		if abuPractice.target > 0 {
			reason = fmt.Sprintf("去%s补练%s，先追到 Lv.%d 再评估下一练级点",
				w.game.Floors[abuPractice.floor].Name, state.Pet, abuPractice.target)
			if abuPractice.forSeaLoyalty {
				reason = fmt.Sprintf("去阿布洞窟把%s练到 Lv.%d（还需 %d 级），预计忠诚达到海洞要求",
					state.Pet, abuPractice.target, max(1, abuPractice.target-state.PetLevel))
			}
			rate = max(rate, 3.2)
			if route := abuPractice.nextRoute; route != nil {
				reason = fmt.Sprintf("去阿布洞窟把%s练到 Lv.%d，预计可接「%s」",
					state.Pet, abuPractice.target, route.Title)
				rate = max(rate, 4.2)
			}
		}
		if needsSupport && state.HP >= 75 && state.ReviewShortfall <= 0 &&
			(hunt != "" || practice >= 0 || abuPractice.target > 0) {
			if hunt != "" && practice < 0 && abuPractice.target == 0 {
				reason = "去核实过的点找" + hunt + "，先培养和比较成长，再决定是否替换战宠或乘骑"
			}
			reason = "为打不动的练级路线投资战力 · " + reason
			rate = max(rate, 4.8)
		}
		// Compete as a pet bid. Don't attach a nearby capture script to this goal.
		if practice >= 0 && w.residentMarefiaTrainee(e, e.pets.Pets[practice]) {
			trainee = e.pets.Pets[practice]
			reason, rate = marefiaPracticeGoal(trainee), 6
		} else if ticket >= 0 {
			trainee = returnPet
			reason, rate = "用已有单人羽毛回萨村，"+marefiaPracticeGoal(trainee), 6
		} else if journeyPetCandidate != nil {
			trainee = journeyPetCandidate
			rate = 6
			switch leg {
			case mmQuarryReturn:
				reason = mmQuarryReturnAdvice
				if e.floor != 6000 {
					reason = "沿已付费的海底通路继续到福村，不再付费。"
				}
			case mmFordTicket:
				reason = "使用福村单人羽毛，带 MM 入洞练级"
				if trainee.LimitLevel >= 65 {
					reason = "使用达那单人羽毛，带 MM 入洞练级"
				}
			case mmFourthWalk:
				reason = "七层未通过带练检查，沿原路去深红四层练宠"
			case mmFinalWalk, mmRedWalk, mmDeepWalk, mmDanaWalk, mmFordWalk:
				reason = practiceTripFor(trainee.LimitLevel).training()
			case mmForestTicket, mmQinuiTicket, mmQuarryTicket, mmDoorTicket, mmMineTicket, mmPoolTicket:
				reason = "使用已有单人羽毛，" + fordTicketLeg(leg).advice
			case forestID, qinuiID, mmQuarryFull, mmDoorFull, mineSceneryID, mmPool:
				reason = fordTripFor(trainee.Level).advice
			case mmBlueTicket:
				reason = "使用奇喀喀单人羽毛，准备去碧青洞窟"
			case blueSceneryID:
				reason = "陪 MM 通过看门人去碧青看风景"
			case mmKinzoFeather:
				reason = "使用已有加加村单人羽毛，换主战宠过近藏桥"
			case mmKelFeather:
				reason = "使用已有萨村单人羽毛，带一代 MM 去坑道练级"
			case mmKatanApproach:
				reason = mmKatanApproachHint
			case mmKelReturn:
				reason = "带一代 MM 从萨村去柯尔克坑道练级"
			case mmFordSupply:
				_, q := w.mmFordSupplyEntry(e)
				reason = q.description()
			case mmAirportFeather:
				reason = "使用已有福尔德羽毛，带一代 MM 前往乘机点"
			case flightStop:
				reason = "带一代 MM 从福村前往奇努伊乘机点"
			case mmAirportFare:
				reason = "花 1000 石币乘机去米兰达，带一代 MM 看风景"
				if poruRaised(e, trainee) {
					reason = "花 1000 石币乘机回波拉岛练 MM"
				}
			case mmPoruReturn:
				reason = "下机后直接带一代 MM 去波拉岛练宠点"
			case mmBlueStock:
				reason = blueStockAdvice
			case mmKelMedicine:
				a, _ := w.kelMedicine(e)
				reason = a.Purpose
			case mmKelStock:
				a, _ := w.kelEntry(e)
				reason = a.Purpose
			case mmKaluTransfer:
				a, _ := w.kaluEntry(e)
				reason = a.Purpose
			case mmKaluWalk:
				reason = "陪一代 MM 去卡鲁它那看风景"
			case mmKaluDirect:
				reason = "使用已有卡鲁它那单人羽毛，带一代 MM 看风景"
			case mmKaluViaJaja:
				reason = "使用已有加加村单人羽毛，带一代 MM 步行去卡鲁它那"
			case mmAirportWalk:
				reason = "下机后带一代 MM 到机场看风景"
			default:
				reason = fmt.Sprintf("带 %d 级 MM 经近藏桥去看风景", trainee.Level)
			}
		}
		choices = append(choices, residentChoice{"pet", reason, rate})
	}
	pairBid := false
	noTrainee := trainee == nil
	noTicket := noTrainee && ticket < 0
	noJourney := noTicket && journeyPetCandidate == nil
	noDeposit := noJourney && deposit < 0
	freePractice := noDeposit && abuPractice.target == 0
	var practiceGoals [PetSlots]*Pet
	fixedPair := freePractice && w.residentPairPractice(e)
	// Self-selected practice fills idle time. Do not let personality or
	// camp bonuses displace a committed or higher-priority quest.
	const practiceRate = 3.5
	questHigh := bestQuest.value >= practiceRate
	var previousQuest string
	var continuing bool
	continuationChecked := !questHigh && bestQuestID != ""
	if continuationChecked {
		previousQuest = residentSelectedBid(r.intent).Quest
		continuing = bestQuestID == previousQuest
	}
	keepQuest := questHigh || continuing
	nearFreshQuest := questHigh && timedFresh && bestQuestID == timedID && bestQuest == timedChoice &&
		bestQuestID != residentSelectedBid(r.intent).Quest && bestQuest.value <= practiceRate+residentChoiceNearTie
	practiceChecked := freePractice && !fixedPair && (!keepQuest || nearFreshQuest)
	if practiceChecked {
		practiceGoals, _ = w.residentPracticeGoals(e)
	}
	practiceGenerated := fixedPair || practiceGoals != [PetSlots]*Pet{}
	if trace != nil {
		trace.calls++
		trace.freeGates = [5]bool{noTrainee, noTicket, noJourney, noDeposit, freePractice}
		trace.free, trace.fixedPair, trace.keepQuest = freePractice, fixedPair, keepQuest
		trace.quest, trace.previousQuest, trace.questRaw = bestQuestID, previousQuest, bestQuest.value
		if timedID != "" && bestQuestID == timedID && bestQuest == timedChoice {
			trace.questStage = timedStage
		}
		trace.questHigh, trace.continuationChecked, trace.continuing = questHigh, continuationChecked, continuing
		trace.practiceChecked, trace.practiceGenerated = practiceChecked, practiceGenerated
		trace.gearOwnLevelGap, trace.nearFreshQuest = gearOwnLevelGap, nearFreshQuest
		trace.beforePractice = observeResidentPracticePetSlot(choices)
	}
	if practiceGenerated {
		offer := residentChoice{"pet", "到渔村传送点带练当前骑宠和战宠，十胜后再评估", practiceRate}
		if !fixedPair {
			offer.reason = "从当前等级带练未达标的自养宠物，十胜后再评估"
		} else if e.char.Level < MaxLevel {
			offer.reason = "按人物和双宠的最低等级共同练级，达标后再评估"
		}
		i := slices.IndexFunc(choices, func(c residentChoice) bool { return c.goal == "pet" })
		if i < 0 {
			choices = append(choices, offer)
			pairBid = true
		} else if choices[i].value < offer.value {
			choices[i] = offer
			pairBid = true
		}
	}
	if trace != nil {
		trace.afterPractice = observeResidentPracticePetSlot(choices)
		trace.practiceWon = pairBid
	}
	// Fusion is another way to get a pet (#584): it takes the pet goal when
	// it is worth more than catching or practice right now.
	fusionBid := false
	fusionValue, fusionReason := w.residentFusionOpportunity(e, state)
	if fusionValue > 0 {
		i := slices.IndexFunc(choices, func(c residentChoice) bool { return c.goal == "pet" })
		if i < 0 {
			choices = append(choices, residentChoice{"pet", fusionReason, fusionValue})
			fusionBid = true
		} else if fusionValue > choices[i].value {
			choices[i] = residentChoice{"pet", fusionReason, fusionValue}
			fusionBid = true
		}
	}
	if trace != nil {
		trace.fusionRaw, trace.fusionWon = fusionValue, fusionBid
		trace.afterFusion = observeResidentPracticePetSlot(choices)
	}
	if state.Unspent >= 6 {
		buildRate := 3 + min(3.5, float64(state.Unspent)/4)
		if needsSupport {
			buildRate += 1
		}
		choices = append(choices, residentChoice{"build", fmt.Sprintf("按游玩风格分配剩下的 %d 点，提升后续战斗表现", state.Unspent),
			buildRate})
	}
	ranking := new([13]residentBid)
	// Requote per village decision. No persistent claim on earnings or
	// permission to spend. A quest with its own savings plan takes precedence.
	fare := w.residentMountFare(e)
	for i, choice := range choices {
		bid := residentBid{Goal: choice.goal, Reason: choice.reason, Rate: choice.value, Base: &choice.value}
		if choice.goal == "craft" {
			bid.Recipe = recipe
		}
		if choice.goal == "quest" {
			bid.Quest = bestQuestID
			if bestQuestID == shinzoQuest {
				bid.shinzoSavings = shinzoSavings
				if shinzoSavings == 0 {
					bid.shinzoStorage = w.planShinzoStorage(e)
				}
			}
			// A later specialist bid can replace the scored quest.
			if bestQuestID == timedID && choice == timedChoice {
				bid.questSeconds = timedSeconds
			}
			if bestQuestID == petBlessingQuest {
				bid.blessing = blessing
			}
			if program := w.aiActors.activityScripts[bestQuestID]; program != nil {
				bid.Script = program.ID
			}
		}
		if choice.goal == "script" {
			bid.Script = scriptID
			if transfer != nil && rate > value {
				bid.transfer = transfer
			}
		}
		if choice.goal == "forage" && w.residentForageScriptReady(e) {
			bid.Script = residentForageScript.ID
		}
		if choice.goal == "freight" {
			bid.Script = freightScriptID
		}
		if choice.goal == "pet" && fusionBid {
			bid.Script = residentFusionScript.ID
		} else if choice.goal == "pet" && pairBid && !fixedPair {
			bid.Script, bid.practiceGoals = trainingCampaignID, practiceGoals
		} else if choice.goal == "pet" && pairBid {
			bid.Script = petTrainingID
			if e.char.Level < MaxLevel {
				bid.Script = trioTrainingID
			}
			bid.trainingPets = w.selectedTrainingPair(e)
		} else if choice.goal == "pet" && trainee != nil {
			bid.trainee = trainee
			if trainee == journeyPetCandidate {
				w.quoteMarefiaLeg(e, &bid, trainee, leg)
			}
			if ticket >= 0 && trainee == returnPet {
				bid.practiceFeather = e.inv[ticket]
			}
		} else if choice.goal == "pet" && hunt != "" && captureScriptReady {
			bid.Script = residentCaptureScript.ID
			bid.Reason += "，附近可寻找 Lv.1 " + hunt
		}
		bid.Factors = state.factors(bid.Goal, bid.Quest)
		if campID > 0 && bid.Goal == "pet" && bid.Script == "" && bid.trainee == nil && strings.HasSuffix(bid.Reason, campReason) {
			label := fmt.Sprintf("同类宠升级实战帖 #%d", campID)
			bid.Reason += "，参考" + label
			bid.Factors = append(bid.Factors, residentScoreFactor{label, 0.25})
		}
		if factor, ok := w.kinzoContinuity(e, bid, state); ok {
			bid.Factors = append(bid.Factors, factor)
		}
		if delta := state.livelihoodAdjustment(bid.Goal, readyToTrain); delta != 0 {
			bid.Factors = append(bid.Factors, residentScoreFactor{"生计与补给预算", delta})
		}
		if delta := state.recoveryAdjustment(bid.Goal, observedTraining, now); delta != 0 {
			label := "生计观察 · 优先稳定收益"
			if state.ReviewShortfall > 0 && (bid.Goal == "market" || bid.Goal == "forage" || bid.Goal == "freight" || bid.Goal == "craft") {
				label = fmt.Sprintf("生计观察 · 补给和还款缺 %d 石币", state.ReviewShortfall)
				if state.CriticalReviewsLeft == 1 {
					label += " · 最后一次恢复机会"
				}
			}
			bid.Factors = append(bid.Factors, residentScoreFactor{label, delta})
		}
		if factor, ok := w.residentEarnFactor(e, choice.goal); ok {
			bid.Factors = append(bid.Factors, factor)
		} else if fare.Delta > 0 {
			switch choice.goal {
			case "market", "freight", "forage", "train":
				bid.Factors = append(bid.Factors, fare)
			}
		}
		if preference := r.disposition.scoreAdjustment(choice.goal); preference != 0 {
			bid.Factors = append(bid.Factors, residentScoreFactor{"性格偏好", preference})
		}
		for _, factor := range bid.Factors {
			bid.Rate += factor.Delta
		}
		ranking[i] = bid
	}
	slices.SortStableFunc(ranking[:len(choices)], func(a, b residentBid) int { return cmp.Compare(b.Rate, a.Rate) })
	w.deferBlockedResidentBids(e, ranking) // #615
	if finishMM {
		_ = slices.DeleteFunc(ranking[:], func(b residentBid) bool {
			return b.Goal == "train" || b.Goal == "explore" || b.Goal == "script"
		})
	}
	if w.fixedResidentLeveling(e) {
		needsSupport := w.residentTrainingSupportNeed(e) != nil
		count := 0
		for _, bid := range ranking[:len(choices)] {
			if !w.residentCampaignGoalAllowed(e, state, bid.Goal, bid.Script, needsSupport) {
				continue
			}
			ranking[count] = bid
			count++
		}
		clear(ranking[count:])
	}
	if nearFreshQuest && pairBid && !fusionBid && !finishMM {
		practiceID := trainingCampaignID
		if fixedPair {
			practiceID = trioTrainingID
		}
		// The active work ledger can still veto either action. Do not bring
		// a deferred/blocked practice bid forward through this comparison.
		practiceBlocked := w.residentWorkBlocked(e, residentBid{Goal: "pet", Script: practiceID})
		if !practiceBlocked && !w.residentWorkBlocked(e, ranking[0]) {
			deferred := deferFreshGearReturnQuest(ranking, bestQuestID)
			if trace != nil {
				trace.freshQuestDeferred = deferred
			}
		}
	}
	if trace != nil {
		trace.nativeGoal = ranking[0].Goal
		for _, bid := range ranking {
			if bid.Goal == "pet" {
				trace.nativePetListed, trace.nativePetScript = true, bid.Script
				break
			}
		}
	}
	return ranking
}

func (w *World) residentSocialPeer(e *entity) *entity {
	var peer *entity
	best := 0
	now := w.now()
	speed, petSpeed := w.residentMeleeSpeeds(e)
	need := w.residentTrainingSupportNeed(e)
	fordeSupport := e.floor == 5000 && need != nil
	radius := ViewRadius
	if fordeSupport {
		radius += 4
	}
	for _, other := range w.floors[e.floor] {
		distance := chebyshev(e, other)
		if distance > radius || !residentSupportPeerAvailable(e, other) ||
			now.Before(other.aiActor.resident.nextSocial) {
			continue
		}
		hp, _ := w.maxHPMP(other)
		if other.char.HP >= 0 && other.char.HP*5 < hp*3 {
			continue
		}
		if need == nil && abs(e.char.Level-other.char.Level) > 8 ||
			need != nil && w.residentTrainingSupportAttack(other, *need) < need.requiredSupport() {
			continue
		}
		if fordeSupport {
			goal := aiWaypoint{x: other.x, y: other.y, radius: 1}
			if distance > 1 && len(w.searchAIResidentPath(e, e.x, e.y, goal, radius)) == 0 {
				continue
			}
			if w.previewResidentFordePairPractice(e, other) == nil {
				continue
			}
		}
		ally, allyPet := w.residentMeleeSpeeds(other)
		score := e.aiActor.resident.familiarity(other.aiActor.key) - distance +
			residentPairAffinity(speed, petSpeed, ally, allyPet)/20
		if peer == nil || score > best || score == best && other.id < peer.id {
			peer, best = other, score
		}
	}
	return peer
}

func (w *World) residentTrainingSupportNeed(e *entity) *residentTrainingLoadout {
	var latest residentTrainingSample
	for _, sample := range e.aiActor.resident.training.known {
		if sample.UnsafeLoadout != nil && sample.UnsafeUntil.After(latest.UnsafeUntil) &&
			w.residentRecentTrainingDanger(e, sample) {
			latest = sample
		}
	}
	return latest.UnsafeLoadout
}

func (w *World) recordResidentMessage(sender, receiver *entity, channel, message string) {
	if !w.RecordAIHistory || sender.aiActor == nil {
		return
	}
	peer := ""
	if receiver != nil {
		peer = receiver.name
	}
	p := sender.aiActor
	p.history = appendAIMilestone(p.history, aiActorMilestone{At: w.now().Unix(), Kind: channel, Peer: peer, Text: message})
	w.saveAIActor(sender)
}

func (w *World) residentSocialStep(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	if r.returning || r.script != nil || residentHasFreight(e) || e.party != nil || noPartyFloor(e.floor) ||
		now.Before(r.nextSocial) {
		return false
	}
	needsSupport := w.residentTrainingSupportNeed(e) != nil
	fordeSupport := e.floor == 5000 && needsSupport
	if (r.intent.Goal != "team" || now.After(r.intent.Until)) && !(needsSupport && (r.training.gateLayover || fordeSupport)) {
		return false
	}
	var peer *entity
	if rally := r.fordeGather; rally != nil && rally.leader == e {
		peer = rally.peer
	} else {
		peer = w.residentSocialPeer(e)
	}
	if peer == nil && fordeSupport {
		return false
	}
	if peer != nil && chebyshev(e, peer) > 1 {
		goal := aiWaypoint{x: peer.x, y: peer.y, radius: 1}
		if len(w.searchAIResidentPath(e, e.x, e.y, goal, ViewRadius+4)) > 0 {
			w.walkAIResident(e, goal)
			return true
		}
		peer = nil
	}
	if !now.Before(w.aiActors.nextPublicResidentChat) && !now.Before(e.muteUntil) {
		w.aiActors.nextPublicResidentChat = now.Add(75 * time.Second)
		message := "附近有人一起练级吗？"
		if sample := r.training.latestShare; sample != nil && sample.Floor == e.floor && now.Before(sample.Until) {
			if detail := w.residentPracticeMessage(*sample); detail != "" {
				message = detail + "。附近有人一起练级吗？"
			}
		}
		channel := "near"
		if peer == nil && e.char.Level >= w.Rules.WorldLevel && e.char.Trans >= w.Rules.WorldTrans &&
			e.char.Fame >= 2*w.Rules.WorldFame && now.Sub(e.worldSentAt) > worldChatGap {
			channel = "world"
		}
		w.chatLocked(e.id, channel, message, 0, 4)
		w.recordResidentMessage(e, nil, "公开喊话", message)
	}
	if peer == nil {
		r.nextSocial = now.Add(45 * time.Second)
		return false
	}
	var fordePractice *residentFordePractice
	if fordeSupport {
		fordePractice = w.previewResidentFordePairPractice(e, peer)
		if fordePractice == nil {
			return false
		}
	}
	r.nextSocial = now.Add(8 * time.Minute)
	w.residentTell(e, peer, "要一起打几场吗？包里有补给的话就出发。")
	w.residentTell(peer, e, "行，我跟上，打几场看看。")
	peer.aiActor.resident.nextSocial = now.Add(8 * time.Minute)
	w.attachCompanion(e, peer.aiActor)
	e.fs |= fsParty
	if e.party != nil && slices.Contains(e.party.slots[:], peer) {
		w.postResidentBBSEvent(e, residentBBSBoardTeam, residentBBSPartyEvent(ResidentBBSEventPair, e, peer))
	}
	r.residentTeamUntil = now.Add(5 * time.Minute)
	r.residentTeamTravelUntil = now.Add(30 * time.Minute)
	if fordePractice != nil {
		r.supportPeers = [2]*entity{peer}
		w.beginResidentFordePractice(e, fordePractice)
	} else {
		w.improveResidentBattlePet(e)
		w.improveResidentBattlePet(peer)
	}
	w.saveAIActor(e)
	w.saveAIActor(peer)
	return true
}

func (w *World) expireResidentTrainingTeam(e *entity, now time.Time) {
	r := e.aiActor.resident
	if !r.returning && now.Before(r.residentTeamUntil) {
		return
	}
	if !r.returning && now.Sub(r.lastMoved) <= 30*time.Second &&
		(r.trainingRoute != nil || r.nativeRouteID != "") {
		_, originalTeam := residentSupportTrainingMembers(e)
		advanced := originalTeam && r.supportRoute != "" && r.supportRoute == r.nativeRouteID &&
			r.nativeRouteStep > r.supportTravelStep
		if advanced {
			r.supportTravelStep = r.nativeRouteStep
			if !now.Before(r.residentTeamTravelUntil) {
				r.residentTeamTravelUntil = now.Add(5 * time.Minute)
			}
		}
		if now.Before(r.residentTeamTravelUntil) {
			r.residentTeamUntil = now.Add(5 * time.Minute)
			if r.residentTeamTravelUntil.Before(r.residentTeamUntil) {
				r.residentTeamUntil = r.residentTeamTravelUntil
			}
			w.recordAIProfile(e.aiActor, "队伍续期", "仍在原生练级路线赶路，一起走到下一个路标")
			w.saveAIActor(e)
			return
		}
	}
	w.leaveParty(e, true)
	r.supportPeers, r.supportRoute = [2]*entity{}, ""
	r.supportPracticeArea = nil
	r.residentTeamUntil, r.residentTeamTravelUntil = time.Time{}, time.Time{}
	w.recordAIProfile(e.aiActor, "散队", "练级队约定时间到或需要补给，先各自行动")
	w.saveAIActor(e)
}

func (w *World) residentTell(sender, receiver *entity, message string) {
	if receiver.fs&fsTell == 0 {
		return
	}
	receiver.client.Send(&proto.ChatMsg{Channel: "tell", FromID: sender.id, From: sender.name, Text: message, Color: colorWhite})
	w.recordResidentMessage(sender, receiver, "私信", message)
}

func residentOwnTeam(e *entity) bool {
	if !e.isLeader() || e.aiActor.resident.residentTeamUntil.IsZero() {
		return false
	}
	for _, member := range e.party.slots[1:] {
		if member != nil && (member.aiActor == nil || member.aiActor.owner != e) {
			return false
		}
	}
	return true
}

// Quote against the current inventory. Both the ordinary auction and
// focused training recheck the quote at dispatch, including ticket identity.
func (w *World) quoteMarefiaLeg(e *entity, bid *residentBid, trainee *Pet, leg string) {
	bid.marefiaLeg = leg
	if leg == mmBlueStock {
		a, q := w.blueEntry(e)
		bid.marefiaCost = a.GoldBudget
		bid.practiceFeather = q.ford
	}
	if leg == mmKelMedicine {
		a, _ := w.kelMedicine(e)
		bid.marefiaCost = a.GoldBudget
	}
	if leg == mmKelStock {
		a, q := w.kelEntry(e)
		bid.practiceFeather, bid.marefiaCost = q.flight, a.GoldBudget
	}
	if leg == mmKaluTransfer {
		q, _ := w.kaluOrder(e)
		bid.practiceFeather, bid.marefiaCost = q.ticket, q.price
	}
	if leg == mmFordSupply {
		_, q := w.mmFordSupplyEntry(e)
		bid.marefiaCost = q.total()
	}
	if leg == mmKinzoFeather {
		if i := w.jajaFeather(e); i >= 0 {
			bid.practiceFeather = e.inv[i]
		}
	}
	if leg == mmKelFeather {
		if i := w.samugirPracticeTicket(e); i >= 0 {
			bid.practiceFeather = e.inv[i]
		}
	}
	if leg == mmKaluDirect || leg == mmKaluViaJaja {
		if _, i := w.kaluFeather(e); i >= 0 {
			bid.practiceFeather = e.inv[i]
		}
	}
	if trip := fordTicketLeg(leg); trip != nil {
		if i := trip.ticket(w, e); i >= 0 {
			bid.practiceFeather = e.inv[i]
		}
	}
	if leg == mmFordTicket {
		if i := practiceTripFor(trainee.LimitLevel).site().ticket(w, e); i >= 0 {
			bid.practiceFeather = e.inv[i]
		}
	} else if leg == mmAirportFeather {
		if i := w.mirandaDepartureSlot(e); i >= 0 {
			bid.practiceFeather = e.inv[i]
		}
	}
}
