package world

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"sa/server/internal/activities"
)

const (
	residentExperienceBoard          = "experience"
	residentSupplyExperienceVersion  = 1
	residentSupplyExperienceBudget   = 10000
	residentSupplyExperienceAttempts = 2
	residentSupplyMemoryLimit        = 8
)

type residentSupplyExperienceKey struct {
	Version   int    `json:"version"`
	Revision  string `json:"revision"`
	Program   string `json:"program"`
	Floor     int    `json:"floor"`
	LevelBand int    `json:"levelBand"`
	Step      int    `json:"step"`
	Item      int    `json:"item"`
	Count     int    `json:"count"`
	ShopFloor int    `json:"shopFloor"`
}

type residentSupplyExperiencePost struct {
	// Anonymous evidence floors. Witness identities stay in memory only.
	goodFloor, failedFloor int
	Key                    residentSupplyExperienceKey `json:"key"`
	FloorName              string                      `json:"floorName"`
	ShopFloorName          string                      `json:"shopFloorName"`
	ItemName               string                      `json:"itemName"`
	MinCost                int                         `json:"minCost"`
	MaxCost                int                         `json:"maxCost"`
	Reliable               bool                        `json:"reliable"`
}

type residentSupplyExperienceAttempt struct {
	key    residentSupplyExperienceKey
	bank   *residentDecisionExperience
	run    *residentScriptRun
	at     time.Time
	source string
	post   int
	quote  int
	paid   int
	bought bool
	ticket *Item // Only for a direct, single-ticket planner flight.

	promoted bool // This attempt supplied the independent witness, not merely a matching flight.
}

type residentSupplyMemory struct {
	paid                  int
	at                    time.Time
	purchased, progressed bool
}

func residentSupplyRevision(p *activities.Script) string {
	raw, _ := json.Marshal(p)
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func (w *World) residentSupplySharingEnabled() bool {
	return w.residentLedgerExperienceEnabled() && w.residentBBSEnabled()
}

func (w *World) planResidentSupplyExperience(e *entity, p *activities.Script, r residentScriptRemedy) *residentSupplyExperienceAttempt {
	return w.supplyExperienceAt(e, p, r, w.residentItemContinuation(e, p))
}

// A planner may still repair the original block after the ordinary filler expired.
func (w *World) supplyExperienceAt(e *entity, p *activities.Script, r residentScriptRemedy, checkpoint *residentItemCheckpoint) *residentSupplyExperienceAttempt {
	if !w.residentSupplySharingEnabled() || !e.aiActor.resident.canStartSupply(w.now()) || r.kind != remedyBuy || r.good.def == nil || r.npc == nil ||
		r.count != 1 || r.good.price < 0 || r.good.price > residentSupplyExperienceBudget ||
		r.good.price > w.residentDiscretionaryGold(e)/10 || w.aiActors.scripts[p.ID] != p {
		return nil
	}
	if checkpoint == nil || checkpoint.run.pc < 0 || checkpoint.run.pc >= len(p.Code) ||
		scriptArg(p.Code[checkpoint.run.pc], 0) != "useitem" {
		return nil
	}
	now := w.now()
	key := residentSupplyExperienceKey{
		Version: residentSupplyExperienceVersion, Revision: residentSupplyRevision(p), Program: p.ID,
		Floor: e.floor, LevelBand: (e.char.Level - 1) / 5, Step: checkpoint.run.pc + 1,
		Item: r.good.def.ID, Count: r.count, ShopFloor: r.npc.floor,
	}
	bank := e.aiActor.resident.decision.experienceFor(e)
	if bank.supply != nil || now.Before(bank.supplyRetry) {
		return nil
	}
	if now.Before(bank.supplyWindow) && bank.supplyTries >= residentSupplyExperienceAttempts {
		return nil
	}
	source, postID := "exploration", 0
	if memory, found := bank.recentSupply(key, now); found {
		switch {
		case memory.progressed:
			source = "personal"
		case memory.purchased:
			source = "lead"
		}
	}
	if source != "personal" {
		if post := w.residentSupplyExperiencePost(key, now); post != nil &&
			post.Failed == 0 && post.Experience.MinCost == r.good.price && post.Experience.MaxCost == r.good.price &&
			w.aiActors.bbs.experienceWitnesses[post.ID][e.aiActor.key] == "" {
			source, postID = "lead", post.ID
			if w.aiActors.bbs.experienceWitnesses[post.ID] != nil {
				source = "shared"
			}
		}
	}
	return &residentSupplyExperienceAttempt{key: key, bank: bank, run: checkpoint.run, at: now,
		source: source, post: postID, quote: r.good.price}
}

// The executor can reject an order synchronously through onFail. Only
// register the trial after it has accepted the order.
func (w *World) registerResidentSupplyExperience(a *residentSupplyExperienceAttempt, started bool) {
	if a == nil {
		return
	}
	if !started {
		w.bumpSpotDiag("experience:unverified:not_started")
		return
	}
	if !a.at.Before(a.bank.supplyWindow) {
		a.bank.supplyWindow = a.at.Add(time.Hour)
		a.bank.supplyTries = 0
	}
	a.bank.supply = a
	a.bank.supplyTries++
	w.bumpSpotDiag("experience:trial:" + a.source)
}

func (w *World) residentSupplyExperiencePost(key residentSupplyExperienceKey, now time.Time) *ResidentBBSPost {
	for i := len(w.aiActors.bbs.posts) - 1; i >= 0; i-- {
		post := w.aiActors.bbs.posts[i]
		age := now.Sub(time.Unix(post.Created, 0))
		if post.Experience != nil && post.Experience.Key == key && age >= 0 && age < residentBBSFresh {
			return post
		}
	}
	return nil
}

func (w *World) residentSupplyExperienceCurrent(e *entity, a *residentSupplyExperienceAttempt) bool {
	return a != nil && w.residentSupplySharingEnabled() && a.bank.supply == a &&
		a.bank.life == residentExperienceLifeOf(e) && e.aiActor.resident.decision.experience == a.bank
}

func (w *World) noteResidentSupplyExperiencePurchase(e *entity, a *residentSupplyExperienceAttempt, line supplyLine, spent int) {
	if w.residentSupplyExperienceCurrent(e, a) && !a.bought && line.good.def != nil &&
		line.good.def.ID == a.key.Item && line.count == a.key.Count && spent >= 0 && spent <= a.quote {
		a.bought, a.paid = true, spent
	}
}

func (w *World) residentSupplyStepItem(e *entity, run *residentScriptRun, name string) (int, int) {
	bank := e.aiActor.resident.decision.experience
	if bank == nil || bank.supply == nil || bank.supply.run != run || bank.supply.key.Step != run.pc+1 {
		return 0, 0
	}
	_, item := w.residentScriptNamedItem(e, name)
	if def := w.itemDef(item); def != nil {
		count := w.countItem(e, def.ID)
		// Rebuilt inventories and same-ID replacements can still fly, but
		// their consumption cannot verify the original purchase.
		if ticket := bank.supply.ticket; ticket != nil && (ticket != item || count != 1) {
			return 0, 0
		}
		return def.ID, count
	}
	return 0, 0
}

// Only a native useitem receipt on the exact interrupted run settles success.
func (w *World) settleResidentSupplyStep(e *entity, run *residentScriptRun, itemID, before int) {
	bank := e.aiActor.resident.decision.experience
	if bank == nil || bank.supply == nil {
		return
	}
	a := bank.supply
	if a.run != run || a.key.Step != run.pc+1 {
		return
	}
	now := w.now()
	switch {
	case !now.Before(run.expires) || now.Sub(a.at) > residentLedgerResumeWindow:
		w.abandonResidentSupplyExperience(e, a, "expired")
		return
	case !a.bought || itemID != a.key.Item || before <= 0:
		w.abandonResidentSupplyExperience(e, a, "unmatched_item")
		return
	case w.aiActors.scripts[a.key.Program] != run.script || residentSupplyRevision(run.script) != a.key.Revision:
		w.abandonResidentSupplyExperience(e, a, "changed_script")
		return
	}
	if !w.takeResidentSupplyExperience(e, a) {
		return
	}
	progressed := before > w.countItem(e, itemID)
	a.bank.rememberResidentSupply(a.key, residentSupplyMemory{at: now, paid: a.paid, purchased: a.bought, progressed: progressed})
	result := ResidentBBSResultGood
	if !progressed {
		a.bank.supplyRetry = now.Add(15 * time.Minute)
		result = ResidentBBSResultFail
	}
	w.bumpSpotDiag("experience:" + a.source + ":" + result)
	post := w.residentBBSPost(a.post)
	if post != nil && (post.Experience == nil || post.Experience.Key != a.key ||
		now.Unix() < post.Created || !now.Before(time.Unix(post.Created, 0).Add(residentBBSFresh))) {
		post = nil
	}
	// Attribution and evidence are separate. A personal retry can correct
	// the existing guide without becoming a forum adoption.
	if post == nil && (progressed || a.post == 0) {
		post = w.residentSupplyExperiencePost(a.key, now)
	}
	if progressed && post == nil && !w.residentBBSLineBusy(now) {
		payload := &residentSupplyExperiencePost{Key: a.key, FloorName: w.assistFloorName(a.key.Floor),
			ShopFloorName: w.assistFloorName(a.key.ShopFloor), MinCost: a.paid, MaxCost: a.paid}
		if def := w.game.Items[a.key.Item]; def != nil {
			payload.ItemName = def.Name
		}
		post = &ResidentBBSPost{Board: residentExperienceBoard, AuthorName: "匿名居民", Created: now.Unix(),
			Succeeded: 1, Experience: payload}
		w.publishResidentBBS(post)
		if post.ID == 0 {
			return
		}
	}
	if post == nil || post.Experience == nil {
		return
	}
	candidate := progressed && post.ID == a.post && a.post > 0 && !post.Experience.Reliable &&
		post.Failed == 0 && post.Succeeded > 0 && !post.supplyPriceDiffers(a.paid) &&
		w.aiActors.bbs.experienceWitnesses[post.ID][e.aiActor.key] == ""
	w.recordResidentSupplyWitness(e, post, result, a.paid)
	a.promoted = candidate && post.Experience.Reliable
}

func (w *World) recordResidentSupplyWitness(e *entity, post *ResidentBBSPost, result string, paid int) {
	bbs := w.aiActors.bbs
	if bbs.experienceWitnesses == nil {
		bbs.experienceWitnesses = make(map[int]map[string]string)
	}
	witnesses := bbs.experienceWitnesses[post.ID]
	if witnesses == nil {
		witnesses = make(map[string]string)
		bbs.experienceWitnesses[post.ID] = witnesses
	}
	// Deduplicate by resident, including across rebirth in the same world.
	prior := witnesses[e.aiActor.key]
	// Even a witness we cannot retain can disprove the quoted price.
	wider := result == ResidentBBSResultGood &&
		(paid < post.Experience.MinCost || paid > post.Experience.MaxCost)
	if wider {
		post.Experience.MinCost = min(post.Experience.MinCost, paid)
		post.Experience.MaxCost = max(post.Experience.MaxCost, paid)
	}
	overflow := prior == "" && len(witnesses) >= residentBBSRing
	if overflow && result == ResidentBBSResultFail {
		// We can prove one non-consumption, but cannot distinguish
		// independent reports from retries without retaining identities.
		post.Experience.failedFloor = max(post.Experience.failedFloor, 1)
		if post.Failed == 0 {
			post.Failed = 1
			w.saveResidentBBSPost(post)
		}
		return
	}
	if prior == result || overflow {
		if wider {
			w.saveResidentBBSPost(post)
		}
		return
	}
	witnesses[e.aiActor.key] = result
	good, failed := 0, 0
	for _, outcome := range witnesses {
		if outcome == ResidentBBSResultGood {
			good++
		} else {
			failed++
		}
	}
	// Witnesses may overlap across restarts. Keep the previous totals as
	// floors, but require fresh independent successes before trusting a guide.
	post.Succeeded = max(post.Experience.goodFloor, good)
	post.Failed = max(post.Experience.failedFloor, failed)
	post.Experience.Reliable = good >= 2 && post.Failed < 2
	w.saveResidentBBSPost(post)
}

// Detach once, even if an old callback arrives after the resident changed lives.
// An accepted order counts against the attempt budget, but only a matching
// native receipt may change the guide, personal memory, or retry cooldown.
func (w *World) takeResidentSupplyExperience(e *entity, a *residentSupplyExperienceAttempt) bool {
	if a == nil || a.bank.supply != a {
		return false
	}
	current := w.residentSupplyExperienceCurrent(e, a)
	a.bank.supply = nil
	return current
}

func (w *World) abandonResidentSupplyExperience(e *entity, a *residentSupplyExperienceAttempt, reason string) {
	if w.takeResidentSupplyExperience(e, a) {
		w.bumpSpotDiag("experience:unverified:" + reason)
	}
}

func (w *World) expireResidentSupplyExperience(e *entity) {
	bank := e.aiActor.resident.decision.experience
	if bank != nil && bank.supply != nil && (!w.now().Before(bank.supply.run.expires) ||
		w.now().Sub(bank.supply.at) > residentLedgerResumeWindow) {
		w.abandonResidentSupplyExperience(e, bank.supply, "expired")
	}
}

// Ending the run without a receipt leaves the idea unverified.
func (w *World) failResidentSupplyRun(e *entity, run *residentScriptRun) {
	bank := e.aiActor.resident.decision.experience
	if bank != nil && bank.supply != nil && bank.supply.run == run {
		w.abandonResidentSupplyExperience(e, bank.supply, "interrupted")
	}
}

func (bank *residentDecisionExperience) recentSupply(key residentSupplyExperienceKey, now time.Time) (residentSupplyMemory, bool) {
	m, ok := bank.supplyMemory[key]
	return m, ok && m.purchased && !now.Before(m.at) && now.Sub(m.at) < residentBBSFresh
}

func (bank *residentDecisionExperience) rememberResidentSupply(key residentSupplyExperienceKey, result residentSupplyMemory) {
	if bank.supplyMemory == nil {
		bank.supplyMemory = make(map[residentSupplyExperienceKey]residentSupplyMemory)
	}
	if _, exists := bank.supplyMemory[key]; !exists && len(bank.supplyMemory) >= residentSupplyMemoryLimit {
		var oldest residentSupplyExperienceKey
		at := result.at
		for k, v := range bank.supplyMemory {
			if !v.at.After(at) {
				oldest, at = k, v.at
			}
		}
		delete(bank.supplyMemory, oldest)
	}
	bank.supplyMemory[key] = result
}
