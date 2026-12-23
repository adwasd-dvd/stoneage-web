package world

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

const (
	residentProbationPeriod       = 25 * time.Minute
	residentLifeGrace             = 45 * time.Minute
	residentWarningDrop           = 24
	residentFailureDrop           = 48
	residentReviewLoss            = 12
	residentReviewGain            = 8
	residentCashStallPeriod       = 20 * time.Minute
	residentCriticalPoints        = -120
	residentCriticalReviews       = 3
	residentCashMaterialShortfall = 15
	residentFinalSalePeriod       = 4 * time.Minute
)

type residentCashWatch struct {
	Since     time.Time `json:"since"`
	Points    float64   `json:"points"`
	Shortfall int       `json:"shortfall"`
}

type residentLivelihood struct {
	Generation     int                `json:"generation"`
	Started        time.Time          `json:"started"`
	Best           float64            `json:"best"`
	RiskPeak       *float64           `json:"riskPeak,omitempty"`
	Warned         time.Time          `json:"warned,omitzero"`
	Due            time.Time          `json:"due,omitzero"`
	ReviewPoints   *float64           `json:"reviewPoints,omitempty"`
	CashWatch      *residentCashWatch `json:"cashWatch,omitempty"`
	CashWarning    bool               `json:"cashWarning,omitempty"`
	StalledReviews int                `json:"stalledReviews,omitempty"`
	FinalSaleUntil time.Time          `json:"finalSaleUntil,omitzero"`
	// Reincarnation (#531): scheduled negative and bottom elimination.
	Reincarnate *residentReincarnation `json:"reincarnate,omitempty"`
}

func (watch *residentCashWatch) improving(shortfall int) bool {
	return shortfall <= 0 || watch.Shortfall-shortfall >= min(50, max(5, (watch.Shortfall+3)/4))
}

func (l *residentLivelihood) update(now time.Time, points float64, shortfall int) string {
	shortCash := shortfall >= residentCashMaterialShortfall
	if l.Started.IsZero() {
		l.Started, l.Best = now, points
		return "baseline"
	}
	l.Best = max(l.Best, points)
	peak := l.Best
	if l.RiskPeak != nil {
		peak = max(*l.RiskPeak, points)
		if peak != *l.RiskPeak {
			l.RiskPeak = &peak
		}
	}
	drop := peak - points
	// Early careers and residents already in negative territory keep the
	// absolute floor. A mature, positive career can absorb ordinary variance.
	warningDrop := max(residentWarningDrop, peak*.05)
	failureDrop := max(residentFailureDrop, peak*.10)
	reviewLoss := max(residentReviewLoss, peak*.025)
	if !l.Warned.IsZero() {
		if l.CashWarning && l.CashWatch != nil {
			if !shortCash {
				l.clearReview()
				l.CashWatch = nil
				return "cash-improved"
			}
			if l.CashWatch.improving(shortfall) {
				l.CashWatch = &residentCashWatch{Since: now, Points: points, Shortfall: shortfall}
				l.StalledReviews = 0
				l.beginReview(now, points)
				return "cash-progress"
			}
			if now.Before(l.Due) {
				return ""
			}
			if l.ReviewPoints != nil && points-*l.ReviewPoints < residentReviewGain {
				if drop >= warningDrop {
					return "retire"
				}
				if points <= residentCriticalPoints {
					// A deeply negative career with a persistent cash
					// deficit cannot stay on review indefinitely.
					l.StalledReviews = min(residentCriticalReviews, l.StalledReviews+1)
					if l.StalledReviews >= residentCriticalReviews {
						return "retire"
					}
				} else {
					l.StalledReviews = 0
				}
			} else {
				l.StalledReviews = 0
			}
			l.beginReview(now, points)
			return "cash-extended"
		}
		if drop < warningDrop {
			l.clearReview()
			return "recovered"
		}
		if l.ReviewPoints == nil {
			l.beginReview(now, points)
			return "renewed"
		}
		if now.Before(l.Due) {
			return ""
		}
		change := points - *l.ReviewPoints
		if shortCash {
			if change < residentReviewGain {
				return "retire"
			}
			l.beginReview(now, points)
			return "extended"
		}
		if drop >= failureDrop && change <= -reviewLoss {
			return "retire"
		}
		l.clearReview()
		l.RiskPeak = &points
		return "stabilized"
	}
	if now.Sub(l.Started) >= residentLifeGrace &&
		(drop >= failureDrop || drop >= warningDrop && shortCash) {
		l.beginReview(now, points)
		l.CashWatch = nil
		return "warn"
	}
	switch {
	case !shortCash:
		l.CashWatch = nil
	case l.CashWatch == nil || l.CashWatch.improving(shortfall):
		l.CashWatch = &residentCashWatch{Since: now, Shortfall: shortfall, Points: points}
	case now.Sub(l.Started) >= residentLifeGrace && now.Sub(l.CashWatch.Since) >= residentCashStallPeriod:
		l.beginReview(now, points)
		l.CashWarning = true
		return "cash-warn"
	}
	return ""
}

func (l *residentLivelihood) beginReview(now time.Time, points float64) {
	l.Warned, l.Due, l.ReviewPoints = now, now.Add(residentProbationPeriod), &points
}

func (l *residentLivelihood) clearReview() {
	l.Warned, l.Due, l.ReviewPoints = time.Time{}, time.Time{}, nil
	l.CashWarning = false
	l.StalledReviews = 0
	l.FinalSaleUntil = time.Time{}
}

func (r *aiResident) livelihoodDue() time.Time {
	if r.livelihood == nil {
		return time.Time{}
	}
	return r.livelihood.Due
}

func (w *World) residentCashShortfall(e *entity) int {
	r := e.aiActor.resident
	shortfall := w.residentCashReserve(e) + r.credit.Principal - e.char.Gold
	if account := r.freightAccount; account.Cargo != 0 && account.Units > 0 {
		// Carrying a purchased shipment ties up working capital. A sale
		// only counts as earnings after native delivery settles it.
		shortfall -= account.Deposit * min(account.Units, w.countItem(e, account.Cargo)) / account.Units
	}
	return shortfall
}

func (w *World) stepResidentCashReturn(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	if r.livelihood == nil || !r.livelihood.CashWarning || w.residentCashShortfall(e) <= 0 ||
		e.busy() || e.party != nil || e.bus != nil || r.script != nil || residentHasFreight(e) {
		return false
	}
	before := e.floor
	if w.stepResidentDannaSupplySale(e) || w.stepResidentTearSeaRetreat(e) {
		if before == 1100 && e.floor == fishingOutskirts {
			// Leaving Koao is only one leg. Without the return intent
			// the next training decision can take the same door back in.
			r.returning = true
			r.nativeRouteID, r.nativeRouteStep, r.trainingRoute = "", 0, nil
		}
		return true
	}
	if now.Before(r.nextCashReturn) {
		return false
	}
	circuit := r.circuit
	if e.floor == circuit.villageFloor || e.floor == circuit.homeFloor || e.floor == circuit.clinicFloor ||
		residentShopInterior(e) {
		return false
	}
	home := w.elderPos(e)
	if home.Floor != circuit.homeFloor && home.Floor != circuit.villageFloor {
		return false
	}
	if e.floor == fishingOutskirts {
		hp, _ := w.maxHPMP(e)
		if w.residentForageAvailable(e, decisionHP(e.char.HP, hp)) {
			return false
		}
		// Stay near a usable village gate so the normal walk into town
		// can handle treatment, trade or loading freight.
		door := circuit.returnVillage[r.doorOffset]
		if max(abs(e.x-door.x), abs(e.y-door.y)) <= 18 {
			return false
		}
	}
	if w.residentAwaitingFirstEncounter(e) {
		return false
	}
	r.nextCashReturn = now.Add(30 * time.Second)
	w.resetResidentAtRecordPoint(e, "生计观察：附近缺少可做的生意，按原生规则回记录点找活")
	if e.floor == before {
		// Keep the native restrictions and let ordinary walking or quest
		// recovery keep running in the meantime.
		return false
	}
	r.nativeRouteID, r.nativeRouteStep, r.trainingRoute = "", 0, nil
	r.intent, r.nextIntent = residentIntent{}, time.Time{}
	w.saveAIActor(e)
	return true
}

func (w *World) reviewResidentLivelihood(e *entity) bool {
	p, now := e.aiActor, w.now()
	r := p.resident
	if p.sparring {
		return false // temporary summon residents stay out of scores and careers
	}
	w.settleResidentScore(e)
	w.settleResidentBBSScore(e)
	if now.Before(r.nextLifeReview) {
		return false
	}
	inResidentTeam := e.party != nil
	if inResidentTeam {
		leader := e.party.slots[0]
		if leader == nil || leader.aiActor == nil || leader.aiActor.resident == nil || leader.aiActor.owner != nil ||
			!residentOwnTeam(leader) {
			return false
		}
	} else if p.owner != nil {
		return false
	}
	if r.livelihood == nil {
		r.livelihood = &residentLivelihood{Generation: 1}
	}
	life := r.livelihood
	before := *life
	if !life.CashWarning && (r.nextLifeReview.IsZero() || now.Sub(r.nextLifeReview) > time.Minute) {
		life.CashWatch = nil
	}
	r.nextLifeReview = now.Add(30 * time.Second)
	// The cash review watches earned points, so spending at the exchange does
	// not read as a loss. It guides recovery and no longer ends a career.
	points := r.earnedPoints()
	shortfall := w.residentCashShortfall(e)
	result := life.update(now, points, shortfall)
	negativeChanged := r.trackNegative(now)
	w.runResidentEliminationRound()
	if all := w.aiActors.reincarnateAll; all != nil && !all[p.key] && life.Reincarnate == nil {
		all[p.key] = true
		life.Reincarnate = &residentReincarnation{Cause: "测试再投胎", Reason: "隔离回放：全部再投胎一次", At: now}
		w.recordAIProfile(p, "测试再投胎", life.Reincarnate.Reason)
	}
	if w.reviewResidentReincarnation(e) {
		return true
	}
	switch result {
	case "warn", "renewed", "cash-warn":
		continuing := ""
		if inResidentTeam {
			continuing = "这趟组队继续，离队后重新安排个人生计。"
		} else if script := r.script; script != nil && now.Before(script.expires) &&
			(script.entryID == residentFreightScript.ID || script.entryID == residentForageScript.ID) {
			continuing = "先完成正在做的「" + script.script.Title + "」，按实际收款结算。"
		} else {
			r.intent, r.nextIntent = residentIntent{}, time.Time{}
			r.nativeRouteID, r.trainingRoute, r.path = "", nil, nil
			if r.script != nil && !residentHasFreight(e) {
				w.finishResidentScript(e, "进入生计观察，重新评估这趟行程", false)
			}
		}
		w.recordAIProfile(p, "生计警告", fmt.Sprintf("现有 %.1f 行为分、%d 石币，补给和还款还缺 %d 石币。%s接下来 25 分钟优先做有把握的事。定时淘汰时行为分为负或排名末位会结束本生涯，由新角色接替。",
			r.netPoints(), e.char.Gold, max(0, shortfall), continuing))
	case "recovered":
		w.recordAIProfile(p, "生计恢复", fmt.Sprintf("现有 %.1f 行为分和 %d 石币，结束生计观察", points, e.char.Gold))
	case "stabilized":
		w.recordAIProfile(p, "生计恢复", fmt.Sprintf("本次观察行为分变动 %+.1f，现金足以承担补给，结束观察", points-*before.ReviewPoints))
	case "extended":
		w.recordAIProfile(p, "生计复核", fmt.Sprintf("本次观察行为分变动 %+.1f，现金还不足，继续观察 25 分钟", points-*before.ReviewPoints))
	case "cash-improved":
		if !inResidentTeam {
			r.intent, r.nextIntent = residentIntent{}, time.Time{}
		}
		w.recordAIProfile(p, "生计恢复", fmt.Sprintf("补给金缺口还剩 %d 石币，期间行为分变动 %+.1f，已低于生计警戒线，重新选择行动。",
			max(0, shortfall), points-before.CashWatch.Points))
	case "cash-progress":
		w.recordAIProfile(p, "生计复核", fmt.Sprintf("补给和还款缺口从 %d 降到 %d 石币，给 25 分钟继续增加储备。",
			before.CashWatch.Shortfall, shortfall))
	case "cash-extended":
		if life.StalledReviews > 0 {
			w.recordAIProfile(p, "生计复核", fmt.Sprintf("补给金还缺 %d 石币，连续 %d/%d 次未改善，下一轮优先挣补给钱。",
				shortfall, life.StalledReviews, residentCriticalReviews))
		} else {
			w.recordAIProfile(p, "生计复核", fmt.Sprintf("补给金还缺 %d 石币，继续安排挣钱和补给。", shortfall))
		}
	case "retire":
		// The review ended without improvement. Only the reincarnation rules end
		// a career now, so try a quoted sale or keep guiding recovery.
		if !w.deferResidentRetirementForSale(e, shortfall) {
			life.beginReview(now, points)
			life.StalledReviews, life.FinalSaleUntil = 0, time.Time{}
			w.recordAIProfile(p, "生计复核", fmt.Sprintf("本次观察未见改善，补给和还款还缺 %d 石币，继续优先挣补给钱。", max(0, shortfall)))
		}
	}
	if before != *life || negativeChanged {
		w.saveAIActor(e)
	}
	return false
}

func (w *World) deferResidentRetirementForSale(e *entity, shortfall int) bool {
	r, now := e.aiActor.resident, w.now()
	life := r.livelihood
	if !life.FinalSaleUntil.IsZero() {
		return now.Before(life.FinalSaleUntil)
	}
	if shortfall < residentCashMaterialShortfall || e.busy() || e.party != nil || e.bus != nil ||
		r.script != nil || residentHasFreight(e) {
		return false
	}
	offer, entrance := w.residentBestTownSale(e)
	proceeds := offer.cashValue(shortfall)
	if offer.shop == nil || shortfall-proceeds >= residentCashMaterialShortfall {
		return false
	}
	eta, ok := w.residentTownSaleETA(e, offer.shop, entrance)
	if !ok || eta > residentFinalSalePeriod {
		return false
	}
	life.FinalSaleUntil = now.Add(residentFinalSalePeriod)
	reason := fmt.Sprintf("向%s出售现有货物，预计收 %d 石币", offer.shop.name, proceeds)
	state := w.residentDecisionState(e)
	ranking := &[13]residentBid{{Goal: "market", Reason: reason, Rate: 8}}
	if !r.returning && w.setResidentIntentRanking(e, "market", reason, ranking, &state) {
		r.intent.Until = life.FinalSaleUntil
	}
	w.recordAIProfile(e.aiActor, "生计复核", fmt.Sprintf("%s，给 %d 分钟按实际到账结算",
		reason, int(residentFinalSalePeriod.Minutes())))
	return true
}

func residentGenerationID(line, slot, generation int) int64 {
	return int64(600000000 + (generation-2)*6400000 + (line-1)*64 + slot)
}

func (w *World) replaceResidentCareer(e *entity, points float64) bool {
	p, now := e.aiActor, w.now()
	r := p.resident
	// Wait for the character's own activities and obligations to settle.
	if r.livelihood.Generation >= 200 || p.owner != nil || e.party != nil || e.busy() || e.bus != nil ||
		e.fm.Name != "" || r.credit.Principal > 0 || residentHasFreight(e) {
		return false
	}
	for _, other := range w.aiActors.profiles {
		if other.resident != nil && other.resident.credit.Principal > 0 && other.resident.credit.Lender == p.key {
			return false
		}
	}
	for _, pet := range e.pets.Pets {
		if pet != nil && (pet.Away || pet.MailItem != nil) {
			return false
		}
	}

	generation := r.livelihood.Generation + 1
	old := e.char
	old.Floor, old.X, old.Y, old.Dir = e.floor, e.x, e.y, e.dir
	old.Items, old.Pets = e.inv.String(), e.pets.String()
	retired := w.aiActorSnapshot(e, old)
	ending := fmt.Sprintf("第 %d 生涯结束 · Lv.%d／%d 转 · %.1f 行为分 · %d 石币", generation-1, old.Level, old.Trans, points, old.Gold)
	if why := r.livelihood.Reincarnate; why != nil {
		ending += " · " + why.Cause + "：" + why.Reason
	}
	retired.History = appendAIMilestone(retired.History, aiActorMilestone{At: now.Unix(), Kind: "居民退役", Text: ending})
	retired.settleBehaviorScore(now)

	id := residentGenerationID(w.aiActors.line, p.residentSlot, generation)
	if w.players[int(id)] != nil {
		return false
	}
	fresh := store.Character{ID: id, Name: old.Name, Sprite: old.Sprite, Face: old.Face, Hometown: old.Hometown,
		Level: 1, Vital: 8, Str: 8, Tgh: 7, Dex: 7, Earth: 10, Charm: data.InitialCharm,
		Gold: 100, HP: -1, MP: -1, Elder: -1}
	inv := &inventory{}
	if def := w.game.Items[0]; def != nil && def.Type <= data.ItemBow {
		inv[data.SlotArm] = w.newItem(def)
	}
	if bd := w.game.Battle; bd != nil {
		if enemy := bd.Enemies[p.starterPet]; enemy != nil && bd.Temps[enemy.TempNo] != nil {
			fresh.Pets = w.StarterPetBag(p.starterPet, id)
		}
	}
	bag := parsePets(fresh.Pets)
	fresh.Items = inv.String()
	chooseAIActorBattlePet(bag, true, &fresh)
	fresh.Pets = bag.String()

	successor := newAIResident(r.index)
	successor.circuit = r.circuit
	successor.disposition = newResidentDisposition(fmt.Sprintf("%s:career:%d", p.key, generation))
	if w.aiActors.personalAgents {
		successor.disposition = r.disposition
	}
	successor.livelihood = &residentLivelihood{Generation: generation, Started: now}
	successor.behaviorScore = &residentBehaviorScore{}
	// The gift pet's grade rises with each reincarnation; the resident picks it
	// after logging in.
	if w.aiActors.scoreV2 {
		successor.ledger.Score = newResidentScoreBook(now, fresh.Level, fresh.Trans, fresh.Floor)
	}
	gifts := w.addResidentStarterGifts(w.residentPetCatalog(), &successor.ledger, inv, generation-1)
	if why := r.livelihood.Reincarnate; why != nil && why.Gift != 0 {
		successor.ledger.GiftPick = why.Gift
	}
	fresh.Items = inv.String()
	born := fmt.Sprintf("第 %d 生涯以 Lv.1 出生，重新挣钱、养宠和练级", generation)
	if len(gifts) > 0 {
		born += " · 新手礼物：" + strings.Join(gifts, "、")
	}
	history := appendAIMilestone(slices.Clone(retired.History), aiActorMilestone{At: now.Unix(), Kind: "新生涯", Text: born})
	// The work ledger reviews the ended life before the wishes carry over (#615).
	if ledger, lesson := w.reincarnateResidentWorkLedger(e, successor.disposition, fmt.Sprintf("%s:career:%d", p.key, generation), fresh.ID); ledger != nil {
		successor.workLedger = ledger
		if w.aiActors.personalAgents && r.workLedger.Agent != nil && w.residentLedgerMode() == residentLedgerOn {
			lessons := r.workLedger.Agent.Lessons
			lessons.LifeReviews++
			ledger.Agent = &personalMemory{Lessons: lessons}
		}
		if lesson != "" {
			history = appendAIMilestone(history, aiActorMilestone{At: now.Unix(), Kind: "台账", Text: lesson})
		}
	}
	next := aiActorSave{Character: fresh, Goal: "开始新生涯", History: history, PetCareInitialized: true,
		Disposition: &successor.disposition, Livelihood: successor.livelihood, BehaviorScore: successor.behaviorScore,
		BehaviorLedger: successor.ledger.clone(), WorkLedger: successor.workLedger.clone()}
	archiveJSON, err := json.Marshal(retired)
	if err != nil {
		return false
	}
	nextJSON, err := json.Marshal(next)
	if err != nil {
		return false
	}

	// Persist the full old character and install its replacement together.
	// The save queue drains existing writes first. The world still owns the
	// actor until commit succeeds, so failure leaves the current life intact.
	archive := fmt.Sprintf("retired-resident:v1:%s:%d", p.key, generation-1)
	done := make(chan error, 1)
	w.saves <- func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		done <- w.db.CommitResidentExchange(ctx, archive, string(archiveJSON), p.key, string(nextJSON))
	}
	if err := <-done; err != nil {
		w.log.Warn("居民换代存档失败", "profile", p.key, "error", err)
		return false
	}
	if r.script != nil {
		w.aiActors.activeScriptTrials--
		r.script = nil
	}
	p.retiring = true
	w.removeAIActor(p)
	p.retiring = false
	// Only settle discarded attempts after the replacement succeeds.
	// With the ledger off, the successor retains the previous ledger.
	if w.residentLedgerMode() != residentLedgerOff {
		w.aiActors.workLedgerStats.endLifeResumes(r.workLedger)
	}
	p.char, p.resident, p.history, p.goal = fresh, successor, history, next.Goal
	p.petCareInitialized = true
	p.nextStep, p.pacedStep = now.Add(3*time.Second), time.Time{}
	p.nextPersonal, p.personalWait = time.Time{}, time.Time{}
	p.nextChat, p.nextPlan, p.modelCalls = time.Time{}, time.Time{}, [3]time.Time{}
	return true
}
