package world

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const residentScriptRetries = 5
const residentBranchLoop = "分支循环没有原生动作或等待"

type residentScriptFrame struct {
	script *activities.Script
	pc     int
}

type residentScriptEntry struct {
	program *activities.Script
	anchor  activities.Point
	trial   bool
}

type residentScriptBrief struct {
	Title       string   `json:"title"`
	Purpose     string   `json:"purpose"`
	LegacyNotes []string `json:"legacyNotes,omitempty"`
	Line        int      `json:"line,omitempty"`
	Step        string   `json:"step,omitempty"`
	RetryCount  int      `json:"retryCount,omitempty"`
	WaitSeconds int      `json:"waitSeconds,omitempty"`
}

func scriptBrief(program *activities.Script, line int) residentScriptBrief {
	return residentScriptBrief{Title: program.Title, Purpose: program.Purpose, LegacyNotes: program.LegacyNotes, Line: line}
}

func (r *residentScriptRun) status(now time.Time) residentScriptBrief {
	brief := scriptBrief(r.script, r.script.Line(r.pc))
	if r.arrival != nil {
		brief.Step = fmt.Sprintf("到站采猎 · 已遇敌 %d 场", r.huntBattles)
		return brief
	}
	if r.pc >= 0 && r.pc < len(r.script.Code) {
		line := r.script.Code[r.pc]
		if len(line) > 0 {
			switch line[0] {
			case "walkpos", "chmap":
				brief.Step = "走向 (" + scriptArg(line, 1) + "," + scriptArg(line, 2) + ")"
				if detour, use := goldCaveWaypoint(r.script.ID, r.script.Code, r.pc); use {
					brief.Step = fmt.Sprintf("走向 (%d,%d)", detour[0], detour[1])
				}
			case "waitdlg":
				brief.Step = "等待 NPC 窗口"
			case "waitmap":
				brief.Step = "等待进入地图 " + scriptArg(line, 1)
			case "delay":
				brief.Step = "按脚本短暂停留"
			default:
				brief.Step = "执行 " + line[0]
			}
		}
	}
	deadline := time.Time{}
	if now.Before(r.retry) {
		brief.Step, brief.RetryCount = "重试前等待 · "+r.retryReason, r.retries
		deadline = r.retry
	} else if r.waitPC == r.pc {
		deadline = r.waitUntil
	}
	if deadline.After(now) {
		brief.WaitSeconds = int((deadline.Sub(now) + time.Second - 1) / time.Second)
	}
	return brief
}

func (w *World) residentScriptContext(e *entity) (*residentScriptBrief, []residentScriptBrief) {
	if run := e.aiActor.resident.script; run != nil {
		brief := scriptBrief(run.script, run.script.Line(run.pc))
		return &brief, nil
	}
	if brief := residentNativeRouteStatus(e.aiActor.resident); brief != nil {
		return brief, nil
	}
	var choices []residentScriptBrief
	for _, entry := range w.aiActors.scriptStarts[e.floor] {
		if max(abs(entry.anchor[0]-e.x), abs(entry.anchor[1]-e.y)) > 12 {
			continue
		}
		brief := scriptBrief(entry.program, 0)
		if p := entry.program; p.Category == "练级" && p.StartItem != "" && w.contractItemCount(e, activities.ContractItem{Name: p.StartItem}) == 0 {
			if steps, blocked := w.residentScriptPreparation(e, p); blocked != nil {
				brief.Step = blocked.Detail
			} else if len(steps) > 0 {
				brief.Step = steps[0].describe()
			}
		}
		choices = append(choices, brief)
		if len(choices) == 3 {
			break
		}
	}
	return nil, choices
}

type residentScriptExperience struct {
	Until                     time.Time
	Useful                    bool
	Seconds, Gold, XP, Levels int
	InputValue, SpentPets     int
	StoredPets                int
	Deaths, CasualtyCost      int
	Rebirths                  int
	SpentMainPet              bool
	ItemIDs                   []int
	Pets                      []string
	QuestChanged              bool
	// FailLine and FailStreak count runs that ended on the same program line
	// for the same reason, one after another (#660). Each repeat keeps the
	// program off the resident's choices longer; a useful run clears them.
	FailLine   string `json:",omitempty"`
	FailStreak int    `json:",omitempty"`
}

type residentActivityBlockStreak struct {
	frame  residentScriptFrame
	reason string
	count  int
}

type residentScriptRun struct {
	bagRecovery     *residentBagRecovery // nil outside the isolated opt-in
	stwTrial        *stwTrial
	samugir         sceneryTalk
	cavePets        *petBlessing // live pair only, never a saved exchange authorization
	flight          *ledgerFlightReceipt
	paidBagResume   *residentPaidBagFlight
	shinkuFlight    *residentTrainingLoadout // actual paid departure on this run
	occupiedPaused  bool
	gateRetryPaused bool      // Same trip prevented from leaving before a new attempt.
	occupiedSince   time.Time // temporary player occupancy at an ordinary walk target
	bridgeAttempted bool
	toothAssigned   bool // Only an explicit assignment authorizes this one guardian.
	fordAssigned    bool // A manual Ford hunt bypasses autonomous fare holds.
	arrival         *arrivalJob
	fish            *katanCatch
	experienceDraft *experienceScriptDraft
	residentScriptFrame
	entryID                    string
	crossedHeldGate            bool // This run may return through the same gate and continue.
	ledgerPlanNoted            bool
	ledgerOutcomeNoted         bool
	recruitment                *residentRecruitment
	travelQuest                string
	walkGear                   walkAccessory
	activityID                 string
	activityBlock              string
	heroEntryBlock             residentActivityBlockStreak
	heroEntryResupplying       bool
	activityGrace              bool
	entryFloor                 int
	observedFloor              int
	expectedActivityArrival    int
	earnedXP, earnedLevels     int
	deaths, casualtyCost       int
	deathHoldUntil             time.Time // Already recorded during the battle, before the script pauses.
	storedPets                 int
	entryGold                  int
	freightResult              *int
	freightParent              string
	freightPickupPaused        bool
	huntAnchor                 aiWaypoint
	huntCaught                 bool
	huntBattles, huntSightings int
	huntTravelBattles          int
	huntAttempts               int
	battlesCompleted           int
	battleWaitCursor           int
	encounterStart             int
	entryRebirth               int
	entryEvents, entryActive   string
	entryAt                    time.Time
	entryItems                 map[int]int
	entryPetNames              map[string]int
	entryBattlePet, entryMount *Pet
	practice                   activityPracticeSelection
	stack                      []residentScriptFrame
	vars                       map[string]string
	expires, waitUntil, retry  time.Time
	waitPC                     int
	acted                      bool
	returnedHome               bool
	retries, stagnant          int
	retryReason                string
	retryFrame                 residentScriptFrame
	equipmentPause             residentScriptFrame // only set on a checked ifitem fallthrough
	help                       *assistHelpRequest
	helpUsed                   bool
	lastNPC                    residentNPCResult
	rejectedNPCReply           residentScriptFrame
	lastFloor                  int
	lastPoint                  activities.Point
	backtrack                  bool
	patrolFloor                int
	patrolPoint                activities.Point
	patrolEncounter            *data.EncountArea
	assistNext                 time.Time
	assistTrace                []assistRouteMove
	assistEntry                assistRoutePoint
	assistJourneyInterrupted   bool
	craftTask                  *playerAssistTask
	protect, walk, fast        bool
	stationaryWithoutItem      bool
	mountChosen, battleChosen  bool
	battleOrder, rideOrder     *scriptPetOrder
	catch                      bool
	escapeEncounters           bool
	regularEncounters          bool
	suppressWaterBreath        bool
	recovery                   *fieldRecovery
	temporaryRecovery          bool
	encounterRecovery          encounterRecoveryState
	encounterPausedAt          time.Time
	catchNames                 string
	catchLevel, catchHP        int
	resumed                    *scriptCheckpoint // the checkpoint this run continues (#657)
	blockedAt                  time.Time         // last task block or retry: a stuck run keeps no checkpoint (#657)
}

func (r *residentScriptRun) isPatrolEncounter(area *data.EncountArea) bool {
	return r.patrolEncounter != nil && area != nil &&
		r.patrolEncounter.Floor == area.Floor && r.patrolEncounter.Index == area.Index
}

func (w *World) LoadAIResidentScripts(path string) (int, error) {
	programs, err := activities.LoadScripts(path)
	if err != nil {
		return 0, err
	}
	imported := len(programs)
	for _, p := range programs {
		normalizeChinuiArrival(p)
		normalizeLegacyFlight(p)
	}
	programs = withKakScenery(programs)
	programs = w.withMMFlight(withBlueScenery(programs))
	programs = withKinzoScenery(w.stitchAssistScripts(programs))
	programs = w.withKinzoCrossings(programs)
	programs = w.withMineScenery(programs)
	beforeScenery := len(programs)
	programs = w.withKatanScenery(programs)
	programs = w.withSamugirScenery(programs)
	if len(programs) == beforeScenery+2 {
		programs = w.withKatanFromCamp(programs)
	}
	programs = w.withKelFromCamp(programs)
	programs = w.withFordPractice(programs)
	programs = w.withMarefiaJourney(programs)
	// The public way out remains valid when a source walk is missing.
	programs = w.appendWellReturn(w.withWellRoute(programs))
	programs = w.withAbuVisits(programs)
	programs = w.withAirlineFish(programs)
	programs = w.withDragonCaveWalks(programs)
	programs = w.withGiiruWalks(programs)
	programs = w.withSouthWalk(programs)
	programs = w.withRexWalks(programs)
	programs = w.withAntelopeWalks(programs)
	programs = w.withShinzoWalks(programs)
	programs = w.withMineWalks(programs)
	programs = w.withSOTFirstWalk(programs)
	programs = w.withSOTMiddleWalks(programs)
	programs = w.withSOTApproach(programs)
	programs = w.withSealRoutes(programs)
	programs = w.withSkyLinks(programs)
	programs = w.withSigReturn(programs)
	programs = w.withSadonWalks(programs)
	programs = w.withGemWalks(programs)
	programs = w.withMMCaveRoads(programs)
	programs = w.withDanaPractice(programs)
	programs = w.withRedPractice(programs)
	programs = w.withDoctorWalks(programs)
	programs = w.withMarefiaHunts(programs)
	programs = w.withMengWalks(programs)
	programs = w.withMarlonWalks(programs)
	programs = w.withYamWalks(programs)
	w.assistPrograms = programs
	w.loadImportedAssistRoutes(programs)
	w.loadScript2AssistRoutes(programs)
	w.loadScriptContractTallies(programs)
	if w.aiActors == nil {
		return imported, nil
	}
	programs = withResidentHeroMounts(withResidentFordMounts(programs))
	programs = append(programs, &residentRebirthScript, &residentForageScript, &residentFreightScript, &residentJiajiaFreightScript,
		&residentCaptureScript, &residentFoobaScript, &residentFoobaFatherScript, &residentMarjuScript, &residentYamScript, &residentMouseScript, &residentHekiseiScript, &residentForestryPermitScript, &residentHeroShellScript, &residentShellFlowerScript,
		&residentHeroIslandEntryScript, &residentHeroIslandRescueScript, &residentHeroWaterStoneScript, &residentHeroKameiPoleScript, &residentHeroWindStoneScript, &residentHeroFireStoneScript, &residentHeroFourStonesScript,
		&escortScript, &trainingPrincessScript, &kiddScript, &ringScript, &residentLovePower, &residentLoveHeart, &residentKrakenScript, &residentKugaVisitScript, &residentKugaScript, &residentSaltScript, &residentDarkCaveEntryScript,
		&residentDarkCaveMazeScript, &residentDarkCaveUpperScript)
	w.assistPrograms = programs
	// A replacement library can change item requirements without changing its size.
	w.aiActors.bagKeep = nil
	w.aiActors.scripts = make(map[string]*activities.Script, len(programs))
	w.aiActors.activityScripts = make(map[string]*activities.Script)
	w.aiActors.scriptStarts = make(map[int][]residentScriptEntry)
	w.aiActors.scriptReviews = make(map[residentScriptFrame]time.Time)
	byID := make(map[string]*activities.Script, len(programs))
	for _, p := range programs {
		byID[p.ID] = p
	}
	for _, p := range programs {
		// Residents reach this spot through their own risk-scored practice bid.
		if doctorWalk(p.ID) || mmPracticeWalk(p.ID) || p.ID == mmSocketWalk {
			continue
		}
		if d, ok := w.importedAssistRoutes[p.ID]; ok && d.craft != nil && d.craft.remote != nil {
			approved := *p
			approved.Code = [][]string{{"craft_route"}}
			approved.RunMinutes = 15
			approved.Entries = append(slices.Clone(p.Entries),
				activities.ScriptEntry{Floor: d.floor, Anchor: d.script.Destination.At},
				activities.ScriptEntry{Floor: d.craft.remote.floor, Anchor: d.craft.remote.counter})
			p = &approved
		}
		trial := residentScriptTrialReady(p) && !hasManualSegment(p, byID)
		// Only the pinned crossing compiler has replaced the source pause with
		// a native gate. Ordinary pauses still need a human.
		if _, ok := villageCrossings[p.ID]; ok {
			trial = w.importedAssistRoutes[p.ID].program == p && w.residentSharedAssistProgram(p) && residentTrialInstructions(p, true)
		}
		w.aiActors.scripts[p.ID] = p
		if trial && len(p.Code) == 1 && len(p.Code[0]) == 2 && p.Code[0][0] == "activity" {
			w.aiActors.activityScripts[p.Code[0][1]] = p
		}
		for _, alias := range p.Aliases {
			w.aiActors.scripts[alias] = p
		}
		for _, entry := range p.Entries {
			if floor := w.game.Floors[entry.Floor]; floor != nil && floor.In(entry.Anchor[0], entry.Anchor[1]) {
				w.aiActors.scriptStarts[entry.Floor] = append(w.aiActors.scriptStarts[entry.Floor], residentScriptEntry{program: p, anchor: entry.Anchor, trial: trial})
			}
		}
	}
	if raw, err := os.ReadFile(path); err == nil {
		version := sha256.Sum256(raw)
		key := fmt.Sprintf("resident-script-evidence:v1:%d:%x", w.aiActors.line, version[:12])
		if w.game.FishingMarket != nil {
			key += ":fishing-area"
		}
		if err := w.readResidentScriptEvidence(key); err != nil {
			w.log.Warn("读取居民脚本经验失败", "error", err)
		}
	}
	w.loadLearnedAssistRoutes()
	return imported, nil
}

func (w *World) stepResidentScript(e *entity) bool {
	p, r, now := e.aiActor, e.aiActor.resident, w.now()
	if run := r.script; run != nil && run.entryID == residentCaptureScript.ID && run.huntCaught {
		w.finishResidentScript(e, "通过原生捕获收下 Lv.1 "+run.catchNames, true)
		return true
	}
	if r.script != nil && r.script.deaths > 0 {
		r.returning = true
		w.finishResidentScript(e, "战斗倒下，先撤回补给", false)
		return false
	}
	run := r.script
	if run == nil {
		return false
	}
	if f := run.paidBagResume; f != nil && (!f.holdsTicket(w, e, now) || len(w.contractShortfalls(e, run.script.Requirements())) != 0) {
		w.finishResidentScript(e, "已付原步骤的道具或条件已变化", false)
		return false
	}
	if run.bagRecovery != nil && run.bagRecovery.parked {
		return w.stepResidentBagRecovery(e, run)
	}
	// Check even on the boss landing where a completed leg has no next step.
	if run.cavePets != nil && !run.cavePets.stillTravelling(e) {
		r.nextPetQuest = now.Add(residentCampaignRecallRetry)
		w.finishResidentScript(e, "转宠途中同行宠物已变化，停止本次行程", false)
		return true
	}
	if step := sotCWalkStep(run.entryID); step > 0 && hasFlag(run.entryEvents, 17) && run.entryItems[2574+step] == 1 && !sotCHolds(e, step) {
		w.finishResidentScript(e, "请核对萨岛 C 线检查石和单人状态", false)
		return false
	}
	if !w.sotDWalkAllowed(e, run.entryID) {
		w.finishResidentScript(e, sotDStoneHint, false)
		return false
	}
	if req := run.recruitment; req != nil {
		if w.residentRecruitments[e] == req {
			return true
		}
		if req.joined < req.count || !residentOwnTeam(e) || partyMax-1-residentRecruitmentSlots(e) < req.count {
			w.finishResidentScript(e, "召集队伍未到齐，暂停原路线", false)
			return false
		}
	}
	if run.arrival != nil && e.fight == nil && run.arrival.done(w, e, run) {
		return w.stepArrival(e, run)
	}
	if run.activityID == "hero-island-entry" && w.aiActors.fixedLevelingCampaign && residentCampaignProfile(e) {
		onPublicRoute := e.floor == fishingVillage || e.floor == fishingOutskirts
		if r.returning && onPublicRoute && !run.heroEntryResupplying {
			if plan, ok := playerAssistPlan("quest:" + run.activityID); ok {
				step, _ := w.nativeActivityStep(e, plan)
				_, run.heroEntryResupplying = w.residentHeroEntryWalk(e, plan, step, false)
			}
		}
		if run.heroEntryResupplying && !now.Before(run.expires) {
			return w.expireResidentScript(e, run)
		}
		if r.returning && run.heroEntryResupplying {
			run.heroEntryBlock = residentActivityBlockStreak{}
			// The shared clinic script cannot claim a resident whose entry
			// script is paused here. Visit the same nurse in this script,
			// then let the normal return scheduler finish resting at home.
			c := r.circuit
			if !r.clinicVisited && w.residentReturnNeedsClinic(e) {
				switch e.floor {
				case c.villageFloor:
					w.walkAIResident(e, c.enterClinic[r.doorOffset])
					return true
				case c.clinicFloor:
					if !c.nurse.reached(e.x, e.y) {
						w.walkAIResident(e, c.nurse)
						return true
					}
					w.residentClinic(e)
					r.clinicVisited = true // one attempt per trip
					return true
				}
			}
			return false
		}
		if run.heroEntryResupplying {
			if e.floor == r.circuit.homeFloor || e.floor == r.circuit.clinicFloor || e.floor == r.circuit.marketFloor {
				return false
			}
			run.heroEntryResupplying = false
			if onPublicRoute {
				run.observedFloor = e.floor
			}
		}
	}
	if r.returning || run.recruitment == nil && !residentCanRunActivityWithParty(e, run.activityID) {
		if run.pendingFreightPickup(e) {
			why := "组队中，暂不揽货"
			if r.returning {
				why = "正在返村补给"
			}
			w.pauseResidentPickup(e, run, why)
			return false
		}
		const reason = "先处理补给或队伍活动"
		if r.returning && w.suspendResidentRiteWalk(e, run) {
			// Settle any planner receipt against this instance. Resuming
			// the native quest later must not re-use that dispatch.
			w.noteResidentWorkScriptEnd(e, run, reason, false, false)
			return false
		}
		w.finishResidentScript(e, reason, false)
		return false
	}

	if run.entryID == residentCaptureScript.ID && run.casualtyCost > 0 {
		w.rememberResidentScriptOutcome(e, false)
		w.finishResidentScript(e, "试抓时出现战斗损失，重新评估路线和战宠 · "+w.residentScriptOutcomeText(w.observeResidentScriptOutcome(e)), false)
		return false
	}
	if run.observedFloor != e.floor && run.expectedActivityArrival != e.floor && !run.expectsArrival(e) {
		if run.pendingFreightPickup(e) {
			w.pauseResidentPickup(e, run, fmt.Sprintf("揽货途中意外换图（%d → %d）", run.observedFloor, e.floor))
			return false
		}
		w.finishResidentScript(e, fmt.Sprintf("角色从地图 %d 转移到 %d，暂停原路线", run.observedFloor, e.floor), false)
		return false
	}
	// The expected map can arrive while diagnosis is pending. Discard the
	// request and let the ordinary wait instruction verify arrival itself.
	if q := run.help; q != nil && q.plan.Checkpoint.Action == "waitmap" &&
		q.plan.Checkpoint.TargetFloor == e.floor && run.retryFrame == run.residentScriptFrame && run.expectsArrival(e) {
		run.help = nil
	}
	if run.help != nil && run.help.choice != "walking" {
		if !w.stepInterpreterHelp(e, run) {
			return false
		}
		if run.help.choice != "walking" {
			return true
		}
		// A retry may cross the map on its very first move. Dispatch it
		// below, under the same map/NPC bookkeeping as every other step.
	}
	if run.arrival != nil {
		return w.stepArrival(e, run)
	}
	run.patrolEncounter = nil
	run.expectedActivityArrival = 0
	startFloor := e.floor
	defer func() {
		if e.floor != startFloor {
			run.lastNPC = residentNPCResult{}
		}
		run.observedFloor = e.floor
	}()
	_, encounterRecovery := e.fieldRecoveryPolicy()
	if run.holdWildBattleWait(e, now, encounterRecovery.paused) {
		return true
	}
	if !now.Before(run.expires) {
		return w.expireResidentScript(e, run)
	}
	p.goal = fmt.Sprintf("%s · 脚本第 %d 行", run.script.Title, run.script.Line(run.pc))
	if now.Before(run.retry) {
		p.goal += " · " + run.retryReason
		return true
	}
	if run.backtrack {
		run.backtrack = false
		if e.floor == run.lastFloor {
			goal := aiWaypoint{x: run.lastPoint[0], y: run.lastPoint[1]}
			if !goal.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, goal, 8)) != 0 {
				w.walkAIResident(e, goal)
				run.backtrack = !goal.reached(e.x, e.y)
				return true
			}
		}
	}
	for range 16 {
		if run.pc < 0 {
			w.retryResidentScript(e, "跳转越出脚本范围", "")
			return r.script != nil
		}
		if run.pc >= len(run.script.Code) {
			if run.leaveFrame() {
				continue
			}
			if w.beginArrival(e, run) {
				return true
			}
			if retryScenery(run.entryID) && run.script.ID == run.entryID {
				detail, raised, retry := w.trySceneryTalk(e, run.script, &run.samugir)
				if retry {
					return true
				}
				w.finishResidentScript(e, detail, raised)
				if run.samugir.crowded == sceneryCrowdLimit {
					p.nextStep = now.Add(sceneryLastObservation)
					return true
				}
				return false
			}
			w.finishResidentScript(e, "脚本已走到末尾", true)
			return false
		}
		line := run.script.Code[run.pc]
		if len(line) == 0 {
			run.pc++
			continue
		}
		run.stagnant++
		if run.stagnant > 640 {
			w.retryResidentScript(e, residentBranchLoop, "")
			return r.script != nil
		}
		var feather *Item
		before, floor := 0, e.floor
		if d := r.experienceDraft; d != nil && line[0] == "useitem" && d.spec.Source == run.entryID {
			_, feather = w.residentScriptNamedItem(e, scriptArg(run.args(e, line[1:]), 0))
			if feather != nil && feather.ID == d.spec.Item {
				before = w.countItem(e, feather.ID)
			}
		}
		acted := w.executeResidentScriptLine(e, run, line[0], line[1:])
		if before > 0 && r.script == run {
			w.experienceFeatherUse(e, run, feather, before, floor)
		}
		if acted {
			// A handback for an occupied tile consumes this decision, even
			// after suspending cleared the script. Keep the checkpoint in place.
			return r.script != nil || run.occupiedPaused
		}
	}
	return true
}

// A long gathering route can exhaust the default five minutes before
// reaching its last map. Budget one second per walk and a minute for map
// changes and encounters. Arrival resets its own deadline separately.
func residentScriptDuration(p *activities.Script) time.Duration {
	if p.RunMinutes == 5 && fullToothRoute(p) {
		return 10 * time.Minute
	}
	if p.RunMinutes > 0 {
		return time.Duration(min(p.RunMinutes, 20)) * time.Minute
	}
	const minimum = 5 * time.Minute
	if _, ok := arrivalFor(p); !ok {
		return minimum
	}
	travel := time.Minute
	for _, line := range p.Code {
		if scriptArg(line, 0) == "walkpos" {
			travel += time.Second
		}
	}
	return min(20*time.Minute, max(minimum, travel))
}

func (w *World) startResidentScript(e *entity, p *activities.Script) {
	r := e.aiActor.resident
	duration := residentScriptDuration(p)
	if p == &residentFreightScript && r.freightRoadSeconds > 0 {
		duration = max(duration, min(40*time.Minute, time.Duration(r.freightRoadSeconds)*time.Second+5*time.Minute))
	}
	if p == &residentJiajiaFreightScript {
		if plan, travel := w.residentJiajiaFreightReady(e); plan.legs > 0 {
			duration = max(duration, time.Duration(travel+plan.legs*residentFreightFlightSeconds+5*60)*time.Second)
		}
	}
	r.intent.genou = nil // A script has taken ownership of the next action.
	r.script = w.newResidentScriptRun(e, p, duration)
	if res := r.dispatchReceipt; res != nil {
		w.observeFreightDispatch(e, res)
	}
	if cp := r.scriptCheckpoint; cp != nil && cp.Program == p.ID {
		r.scriptCheckpoint = nil // a fresh start of the same program replaces its checkpoint
	}
	r.lastScript = p.ID
	w.aiActors.activeScriptTrials++
	text := p.Title
	if p.Purpose != "" {
		text += " · " + p.Purpose
	}
	w.recordAIProfile(e.aiActor, "脚本开始", text)
}

func (w *World) newResidentScriptRun(e *entity, p *activities.Script, duration time.Duration) *residentScriptRun {
	run := &residentScriptRun{residentScriptFrame: residentScriptFrame{script: p}, vars: make(map[string]string),
		entryID: p.ID, entryFloor: e.floor, observedFloor: e.floor, waitPC: -1,
		assistEntry: assistRoutePoint{e.floor, e.x, e.y},
		entryGold:   e.char.Gold, entryRebirth: e.char.Trans,
		entryEvents: e.char.EndEvents, entryActive: e.char.NowEvents, entryAt: w.now(),
		entryItems: residentScriptItemCounts(e), entryPetNames: residentScriptPetCounts(e),
		entryBattlePet: w.petAt(e, e.pets.Battle), entryMount: w.petAt(e, e.pets.Ride),
		expires: w.now().Add(duration)}
	// Start travel scripts in escape mode. A later explicit setting still
	// wins, and checkpoints preserve that decision with the existing flag.
	run.escapeEncounters = slices.ContainsFunc(p.Code, func(line []string) bool {
		switch scriptArg(line, 0) {
		case "walkpos", "chmap", "run", "call", "activity", "settle_freight", "settle_jiajia_freight", "hunt_baby", "craft_route":
			return true
		}
		return false
	})
	// Keep the current loadout on the approach, including an empty battle
	// slot. Auto-selection must not expose an untested reserve to travel fights.
	if _, ok := arrivalFor(p); ok && e.party == nil && e.aiActor.owner == nil {
		run.escapeEncounters, run.battleChosen = true, true
	}
	if len(p.Code) == 1 && len(p.Code[0]) == 2 && p.Code[0][0] == "activity" {
		run.activityID = p.Code[0][1]
	}
	return run
}

func (r *residentScriptRun) expectsArrival(e *entity) bool {
	if r.pc < 0 || r.pc >= len(r.script.Code) {
		return false
	}
	for _, line := range r.script.Code[r.pc:min(r.pc+10, len(r.script.Code))] {
		if len(line) == 0 || line[0] == "delay" {
			continue
		}
		args := r.args(e, line[1:])
		switch line[0] {
		case "waitmap":
			return scriptArg(args, 0) == strconv.Itoa(e.floor)
		case "wait":
			return scriptArg(args, 0) == "地图" && scriptArg(args, 1) == strconv.Itoa(e.floor)
		default:
			return false
		}
	}
	return false
}

func (w *World) assignResidentScript(e *entity, name string) string {
	if e.aiActor == nil || e.aiActor.resident == nil {
		return "只能给在线居民安排脚本。"
	}
	p, r := e.aiActor, e.aiActor.resident
	if !w.aiActors.adaptiveTraining || p.owner != nil || r.returning || e.busy() || e.party != nil {
		return "居民正忙，等他行动结束后再安排脚本。"
	}
	if r.script != nil || r.sharedAssist != nil || e.assistTask != nil || w.aiActors.activeScriptTrials >= 6 {
		return "居民已有脚本，或同时试跑的名额已满。"
	}
	program := w.aiActors.scripts[name]
	if program == nil {
		for id, candidate := range w.aiActors.scripts {
			if id != candidate.ID || candidate.Title != name {
				continue
			}
			if program != nil {
				return "有同名脚本，请用脚本编号。"
			}
			program = candidate
		}
	}
	if program == nil {
		return "找不到已导入的脚本。"
	}
	if hint := w.mmFlightBlock(e, program.ID); hint != "" {
		return hint
	}
	if !w.sotDWalkStart(e, program.ID) {
		return sotDStoneHint
	}
	if kinzoWrongBank(e, program.ID) {
		return kinzoStart
	}
	if w.residentWaitingForGate(e, program.ID) {
		return "已在等待洞口开放，届时将继续原脚本。"
	}
	if program.Unavailable != "" {
		return program.Unavailable
	}
	if isSeaPass(program.ID) {
		if !w.residentScriptTripReady(e, program) {
			if _, ok := villageCrossings[program.ID]; ok {
				return "请单人到出发村，留足补给后另备 300 石币通行费。"
			}
			return "须单人在南岛海底关卡，留足补给后有 300 石币可用。"
		}
		if w.startResidentSharedAssist(e, program.ID, program.Title) {
			return "已安排居民试跑：" + program.Title
		}
		return "南岛海底关卡暂时无法启动。"
	}
	if route, learned := w.learnedRoutes[program.ID]; learned {
		start := route.Trace[0].From
		if e.floor != start.Floor || max(abs(e.x-start.X), abs(e.y-start.Y)) > 8 {
			return "居民尚未到达已验证路线的起点附近。"
		}
	}
	if why := w.arrivalDeparture(e, program); why != "" {
		return why
	}
	if program == &residentRebirthScript && w.residentRebirthNPC(e) == nil {
		return "居民须到精灵王附近并满足人物转生条件。"
	}
	if program == &residentForageScript && !w.residentForageScriptReady(e) {
		return "居民需要处于现金观察，有明显补给金缺口，且能到达安全采猎点。"
	}
	if program == &residentFreightScript && !w.residentFreightScriptReady(e) {
		return "居民须在揽货点附近，有可盈利的报价、保证金和空背包格，并留足补给金。"
	}
	if program == &residentJiajiaFreightScript {
		if plan, _ := w.residentJiajiaFreightReady(e); plan.legs == 0 {
			return "居民须能到渔村并留足补给金、两村羽毛和包裹保证金。首次满包至少需净可支配 12145 石币。"
		}
	}
	if program == &residentCaptureScript {
		if name, ok := w.startResidentCapture(e, true); ok {
			return "已安排附近的原生捕宠：" + name
		}
		return "居民须有附近已核实的捕宠点、所需道具、合适状态和宠物栏空位。"
	}
	if len(program.Entries) > 0 {
		for _, entry := range program.Entries {
			if e.floor == entry.Floor {
				if !w.residentScriptTripReady(e, program) {
					if why := w.mmDoorBlock(e, program.ID); why != "" {
						return why
					}
					if residentDepositSpecies(program) != "" {
						return "没有可寄放的同名闲置宠物，或仓库、预算不足。"
					}
					return "居民还没有目的地的羽毛，或留足补给后买不起。"
				}
				if missing := w.contractShortfalls(e, departureRequirements(e, program)); len(missing) > 0 {
					return "居民需要先准备：" + describeShortfalls(missing) + "。"
				}
				if program.ID == sotApproach || isDreamGuide(program.ID) || abuVisitWalk(program.ID) || program.ID == wellRouteID || program.ID == wellReturnID || program.ID == sotEleventhWalk || program.ID == sotDMine {
					if !w.startResidentSharedAssist(e, program.ID, program.Title) {
						return program.Title + "未启动，请确认居民在所选路线的起点。"
					}
					return "已安排居民试跑：" + program.Title
				}
				w.startAssignedResidentScript(e, program)
				return "已安排居民试跑：" + program.Title
			}
		}
		return "居民尚未到达脚本所需地图。"
	}
	if missing := w.contractShortfalls(e, departureRequirements(e, program)); len(missing) > 0 {
		return "居民需要先准备：" + describeShortfalls(missing) + "。"
	}
	w.startAssignedResidentScript(e, program)
	return "已安排在当前位置试跑：" + program.Title
}

// Explicit assignments keep the same permissions with or without a map entry.
func (w *World) startAssignedResidentScript(e *entity, program *activities.Script) {
	w.startResidentScript(e, program)
	run := e.aiActor.resident.script
	run.toothAssigned = fullToothRoute(program) || program.ID == toothRoute+"-3"
	run.fordAssigned = program.ID == fordBrachios
}

// Entering the island keeps the shell and sets no quest bit.
func (w *World) residentReachedHeroIsland(e *entity, run *residentScriptRun) bool {
	plan, ok := playerAssistPlan("quest:hero-island-entry")
	return ok && e.floor != run.entryFloor && plan.CompletionFloor > 0 && w.nativeActivityComplete(e, plan)
}

func (w *World) expireResidentScript(e *entity, run *residentScriptRun) bool {
	if w.resolveResidentActivityDeadline(e, run) {
		return e.aiActor.resident.script != nil
	}
	if w.suspendExpiredTransport(e, run) {
		return true // yield this turn without starting another activity
	}
	if !run.occupiedSince.IsZero() {
		run.occupiedPaused = true
		w.finishResidentScript(e, "途经点有玩家停留，本次带路时段结束", false)
		return true
	}
	outcome := w.observeResidentScriptOutcome(e)
	useful := outcome.QuestChanged
	if run.activityID == "" {
		useful = useful || len(outcome.Pets) > 0 || len(outcome.ItemIDs) > 0 ||
			outcome.StoredPets > 0 || outcome.Levels > 0 || outcome.XP > 0 || outcome.Gold > 0
	}
	if run.entryID == residentHeroIslandEntryScript.ID {
		useful = w.residentReachedHeroIsland(e, run)
	}
	if run.entryID == residentForageScript.ID {
		useful = outcome.Gold > 0
	}
	if residentFreightProgram(run.entryID) {
		useful = run.freightResult != nil && *run.freightResult > 0
	}
	if run.entryID == residentCaptureScript.ID {
		useful = run.huntCaught
	}
	w.rememberResidentScriptOutcome(e, useful)
	if useful {
		w.publishResidentAssistRoute(e, run, false)
	}
	w.finishResidentScript(e, "本次脚本时段结束 · "+w.residentScriptOutcomeText(outcome), false)
	return false
}

func (w *World) finishResidentScript(e *entity, reason string, complete bool) {
	w.finishResidentScriptWithNote(e, reason, complete, "")
}

// Keep the history note out of the ledger's reason classifier.
func (w *World) finishResidentScriptWithNote(e *entity, reason string, complete bool, note string) {
	r := e.aiActor.resident
	run := r.script
	run.handBackInterpreterHelp()
	kind := "脚本暂停"
	useful := false
	if complete {
		kind = "脚本结束"
		raised := run.samugir.pet != nil && run.samugir.pet.LimitLevel == min(sceneryLevel(run.entryID)+5, 79)
		if level := sceneryLevel(run.entryID); !raised && level != 0 && run.script.ID == run.entryID {
			var detail string
			detail, raised = w.residentSceneryArrival(e, run.script, level)
			if detail != "" {
				reason += " · " + detail
			}
		}
		outcome := w.observeResidentScriptOutcome(e)
		travel := residentScriptIsTransport(run.script)
		useful = raised || outcome.XP > 0 || outcome.Levels > 0 || outcome.Rebirths > 0 || outcome.Gold > 0 || len(outcome.Pets) > 0 ||
			len(outcome.ItemIDs) > 0 || outcome.StoredPets > 0 || outcome.QuestChanged || travel && e.floor != run.entryFloor
		if run.entryID == residentHeroIslandEntryScript.ID {
			useful = w.residentReachedHeroIsland(e, run)
		}
		if run.entryID == residentForageScript.ID {
			useful = outcome.Gold > 0
		}
		if residentFreightProgram(run.entryID) {
			useful = run.freightResult != nil && *run.freightResult > 0
		}
		if run.entryID == residentCaptureScript.ID {
			useful = run.huntCaught
		}
		if len(run.script.Code) == 1 && scriptArg(run.script.Code[0], 0) == "activity" &&
			residentRebirthCavePlan(scriptArg(run.script.Code[0], 1)) && e.floor != run.entryFloor {
			useful = true
		}
		if run.arrival != nil {
			useful = run.arrival.done(w, e, run)
		}
		w.rememberResidentScriptOutcome(e, useful)
		w.settleExperienceDraft(e, run)
		reason += " · " + w.residentScriptOutcomeText(outcome)
		if program := w.aiActors.scripts[run.entryID]; program != nil && program.Contract != nil {
			measure := measureScriptRun(e, run.entryGold, run.entryItems, w.now().Sub(run.entryAt).Minutes())
			reason += " · " + w.noteScriptContractRun(program, measure)
		}
		if useful {
			w.publishResidentAssistRoute(e, run, true)
		} else {
			reason += " · 未见原生进展，暂缓重复试跑"
		}
	} else if run.deaths > 0 {
		outcome := w.observeResidentScriptOutcome(e)
		w.rememberResidentScriptOutcome(e, false)
		reason += " · " + w.residentScriptOutcomeText(outcome) + " · 25 分钟后再评估"
	}
	if run.arrival != nil {
		w.aiActors.arrivals.record(run, complete && useful)
		if s, ok := mmHunts[run.entryID]; ok && complete && useful && run.arrival.item == s.Item && run.arrival.at(e) && run.arrival.done(w, e, run) {
			r.mmSocket = &mmSocketTrip{actor: e, hunt: s, until: w.now().Add(time.Minute)}
		}
		if complete && useful && run.arrival.item != 0 && run.arrival.done(w, e, run) && r.workLedger != nil {
			for i := range r.workLedger.Blocked {
				b := &r.workLedger.Blocked[i]
				if b.Reason == residentBlockItem && b.filling(w.now()) && b.Filler.Bid.Script == run.entryID && (b.NeedItem.ID == run.arrival.item || b.NeedItem.ID == run.arrival.secondItem) && w.residentWorkGapClosed(e, b) {
					b.materialTrip = run.entryID
				}
			}
		}
	}
	if run.arrival != nil && run.arrival.item != 0 {
		reason += fmt.Sprintf(" · 目标区遇敌 %d 场", run.huntBattles)
	} else if run.entryID == residentCaptureScript.ID || run.arrival != nil {
		reason += fmt.Sprintf(" · 赶路遇敌 %d 场、目标区遇敌 %d 场、出现目标 %d 场、执行捕捉 %d 次",
			run.huntTravelBattles, run.huntBattles, run.huntSightings, run.huntAttempts)
	}
	reason += w.finishSTWTrial(e, run, complete && useful)
	w.recordAIProfile(e.aiActor, kind, run.script.Title+" · "+reason+note)
	if !complete {
		// A paused quest or script is not offered again by the decision
		// point for a while: in the #570 replay one native quest that could
		// not continue was chosen again and again.
		id := residentOptionActivity + ":script"
		if len(run.script.Code) == 1 && scriptArg(run.script.Code[0], 0) == "activity" {
			id = residentOptionActivity + ":quest"
		}
		r.decision.markUnavailable(id, w.now())
	}
	w.failResidentSupplyRun(e, run)
	bag := run.paidBagResume
	if bag != nil {
		w.clearResidentWorkBlock(e, bag.ledger, bag.key, w.now())
		run.paidBagResume = nil
	}
	w.noteResidentWorkScriptEnd(e, run, reason, complete, useful)
	if bag != nil {
		w.abandonPaidBagFlight(e, bag, reason)
	}
	run.practice.restore(w, e)
	if a := r.activityReview; a != nil && a.run == run {
		// Pending diagnostics may still arrive. Drop the script and make
		// this ticket permanently ineligible, including after a resume.
		a.run = nil
		a.deadline = time.Time{}
	}
	// A missing-supply checkpoint can retain this exact run for a later retry.
	run.releaseTemporaryRecovery()
	r.script = nil
	w.restoreWalkGear(e, run)
	e.aiActor.goal = ""
	r.nextScriptTrial = w.now().Add(4 * time.Minute)
	r.katanConnection = nil
	if complete && useful && run.fish != nil && run.huntCaught && run.fish.floor == 200 && run.fish.at(e) {
		for i, pet := range e.pets.Pets {
			if pet != nil && pet.TempNo == run.fish.temp && w.katanQuestPet(e, i) {
				r.katanConnection = pet
				r.katanUntil = r.nextScriptTrial
				r.intent.Until, r.nextIntent = w.now(), w.now()
				break
			}
		}
	}
	r.lastScriptUntil = w.now().Add(20 * time.Minute)
	if run.entryID == residentCaptureScript.ID {
		r.nextBabyHunt = w.now().Add(7 * time.Minute)
	}
	w.aiActors.activeScriptTrials--
	if complete && useful && run.entryID == residentShellFlowerScript.ID {
		w.offerNorthAbu(e)
	}
	// Retire only the scored leg we actually finished, so the next normal
	// decision can exchange the stone before leaving the checker.
	if complete && sotWalkForBid(residentSelectedBid(r.intent).Quest) == run.entryID && run.entryID != "" {
		r.intent.Until, r.nextIntent = w.now(), w.now()
	}
	if complete && run.cavePets != nil {
		r.intent.Until, r.nextIntent = w.now(), w.now()
	}
	if complete && run.travelQuest != "" && w.transportArrived(e, run.script) {
		if run.entryID == jiajiaMountFlight && run.travelQuest == jiajiaMountHunt {
			w.resumeMountHunt(e)
		} else {
			w.resumeTravelObjective(e, run.travelQuest, run.script.StartFeather > 0)
		}
	}
	w.saveAIActor(e)
}

func (w *World) resumeMountHunt(e *entity) {
	r := e.aiActor.resident
	r.intent.Until, r.nextIntent = w.now(), w.now()
	r.mountHuntUntil = w.now().Add(2 * time.Minute)
	if p := w.jiajiaMountReady(e); p != nil {
		state := w.residentDecisionState(e)
		reason := "已抵达加加村，继续抓首只骑宠贝鲁卡"
		ranking := &[13]residentBid{{Goal: "script", Script: p.ID, Reason: reason, Rate: residentFirstMountValue}}
		if w.setResidentIntentRanking(e, "script", reason, ranking, &state) {
			return
		}
	}
	r.mountHuntUntil = time.Time{}
}

func (w *World) resumeTravelObjective(e *entity, objective string, flight bool) {
	if objective == katanPracticeTrip {
		r := e.aiActor.resident
		r.intent.Until, r.nextIntent = w.now(), w.now()
		return
	}
	for _, plan := range residentActivities {
		if plan.ID != objective {
			continue
		}
		if step, ok := w.residentActivityStep(e, plan); ok && step.Blocked == "" && (flight || !w.residentQuestFinished(e, plan) && w.walkQuestReady(e, plan, step)) {
			state := w.residentDecisionState(e)
			value := w.residentQuestOpportunity(e, plan, step, state)
			ranking := &[13]residentBid{{Goal: "quest", Quest: plan.ID, Reason: value.reason, Rate: value.value}}
			w.setResidentIntentRanking(e, "quest", "已抵达，继续"+plan.Title, ranking, &state)
		}
		break
	}
}

func (w *World) retryResidentScript(e *entity, reason, branch string) {
	r, now := e.aiActor.resident, w.now()
	run := r.script
	if run.retryFrame != run.residentScriptFrame {
		run.retryFrame, run.retries = run.residentScriptFrame, 0
	}
	run.retries++
	run.retryReason = reason
	run.blockedAt = now
	run.waitPC, run.stagnant = -1, 0
	if run.retries < residentScriptRetries {
		w.aiActors.scriptHelp.Routing.InterpreterRetries++
		if branch != "" && run.jump(branch) {
			run.retry = now.Add(time.Second)
			return
		}
		run.backtrack = true
		run.retry = now.Add(time.Duration(run.retries) * time.Second)
		return
	}
	if w.parkResidentBagRecovery(e, run, reason) {
		return
	}
	// Keep a recoverable item shortage in the ledger's normal supply path.
	// A route failure hold would prevent both the filler and its queued resume.
	if w.residentScriptCanHandBackMissingItem(e, run, reason) {
		w.aiActors.scriptHelp.Routing.InterpreterItemHandbacks++
		w.finishResidentScript(e, reason, false)
		if b := r.workLedger.block("script:" + run.entryID); b != nil && b.Reason == residentBlockItem && b.At.Equal(now) {
			b.checkpoint = &residentItemCheckpoint{run: run, floor: e.floor}
		}
		return
	}
	w.aiActors.scriptHelp.Routing.InterpreterChecks++
	if w.askInterpreterHelp(e, run) {
		return
	}
	w.blockResidentScript(e, run, reason)
}

// Only the public failure category, location and stage facts survive script
// exit for model review. Never send command operands or NPC dialogue.
type residentScriptReview struct {
	Event     string          `json:"event"`
	Guide     *questKnowledge `json:"questKnowledge,omitempty"`
	life      int64
	trans     int
	protected bool
}

func (w *World) scriptReviewSnapshot(e *entity, run *residentScriptRun, reason string) *residentScriptReview {
	action := "脚本指令"
	if run.pc >= 0 && run.pc < len(run.script.Code) {
		switch op := scriptArg(run.script.Code[run.pc], 0); op {
		case "activity", "walkpos", "chmap", "waitmap", "button", "talk", "w", "npc_keyword", "waitdlg", "useitem", "call":
			action = op
		}
	}
	category := residentBlockReasonFor(reason)
	if category == "" {
		category = "未分类"
	}
	a := &residentScriptReview{
		Event: fmt.Sprintf("任务排查｜第 %d 行 [%s]｜地图 %d (%d,%d)｜连续五次：%s", run.script.Line(run.pc), action, e.floor, e.x, e.y, category),
		life:  e.char.ID, trans: e.char.Trans,
	}
	if id := run.questGuideID(); id != "" {
		a.Guide = w.questKnowledgeFor(e, id)
		if plan, ok := playerAssistPlan(playerQuestPrefix + strings.TrimPrefix(id, playerQuestPrefix)); ok && plan.ID == heroWaterStonePlan {
			step, ok := w.residentActivityStep(e, plan)
			a.protected = ok && step.ProtectedHandIn
		}
	}
	return a
}

func (w *World) blockResidentScript(e *entity, run *residentScriptRun, reason string) {
	r, now := e.aiActor.resident, w.now()
	review := w.scriptReviewSnapshot(e, run, reason)
	w.recordAIProfile(e.aiActor, "脚本卡关", run.script.Title+" · "+review.Event)
	w.shareResidentScriptFailure(e, run, reason)
	previous := r.scriptExperience[run.entryID]
	w.rememberResidentScriptOutcome(e, false)
	w.holdRepeatedResidentScriptFailure(e, run, reason, previous)
	if !now.Before(w.aiActors.scriptReviews[run.retryFrame]) {
		if w.aiActors.scriptReviews == nil {
			w.aiActors.scriptReviews = make(map[residentScriptFrame]time.Time)
		}
		w.aiActors.scriptReviews[run.retryFrame] = now.Add(20 * time.Minute)
		r.review, r.scriptReview = review.Event, review
	}
	w.finishResidentScript(e, reason, false)
	// Leave a repeatedly blocked route through the same record-point action
	// used by the game's logout menu. It retains the native safety checks.
	if w.game.FishingMarket != nil {
		w.resetResidentAtRecordPoint(e, "脚本重试用尽，已按原生规则返回记录点")
	}
}

const residentScriptDeathHold = 25 * time.Minute

func (w *World) rememberResidentScriptOutcome(e *entity, useful bool) {
	r, now := e.aiActor.resident, w.now()
	id := r.script.entryID
	if id == "" {
		return
	}
	if r.scriptExperience == nil {
		r.scriptExperience = make(map[string]residentScriptExperience)
	}
	maps.DeleteFunc(r.scriptExperience, func(_ string, outcome residentScriptExperience) bool {
		// A failure streak outlives its hold by a day, so the next failure
		// on the same line is still counted as a repeat.
		keep := outcome.Until
		if outcome.FailStreak > 0 {
			keep = keep.Add(residentScriptFailMemory)
		}
		return !now.Before(keep)
	})
	duration := time.Hour
	if useful {
		duration = 4 * time.Hour
		if id == residentHeroIslandEntryScript.ID {
			// Match the regular repeat delay even if another script runs in between.
			duration = 20 * time.Minute
		}
	}
	outcome := w.observeResidentScriptOutcome(e)
	if outcome.Deaths > 0 {
		duration, useful = residentScriptDeathHold, false
	}
	outcome.Until, outcome.Useful = now.Add(duration), useful
	if r.script.activityID == "shinku-cave" && e.aiActor.owner == nil {
		if useful || outcome.QuestChanged || outcome.XP > 0 || outcome.Levels > 0 || outcome.Rebirths > 0 ||
			!e.eventNow(40) || e.eventDone(40) || w.hasItem(e, 2706) {
			r.shinkuLoss = nil
		} else if build := r.script.shinkuFlight; build != nil && outcome.Deaths > 0 {
			r.shinkuLoss = &residentAreaLoss{at: now, loadout: *build, party: 1}
		}
	}
	if outcome.Deaths > 0 && !r.script.deathHoldUntil.IsZero() {
		outcome.Until = r.script.deathHoldUntil
	}
	// A later free arrival may replace this result. Keep the paid
	// deadline separately, even when the experience table is full.
	if id == residentHeroIslandEntryScript.ID && outcome.InputValue > 0 {
		r.rememberHeroFare(outcome.Until)
	}
	if _, known := r.scriptExperience[id]; !known && len(r.scriptExperience) >= 24 {
		return
	}
	r.scriptExperience[id] = outcome
}

const (
	residentScriptFailMemory  = 24 * time.Hour
	residentScriptFailHoldMax = 24 * time.Hour
)

// holdRepeatedResidentScriptFailure stops a resident from going back to a
// program that keeps failing on the same line for the same reason (#660):
// the hold after a used-up retry grows from one hour to three, nine and at
// most a day while the failures repeat, the reason is kept in the history,
// and the decision layer chooses something else meanwhile.
func (w *World) holdRepeatedResidentScriptFailure(e *entity, run *residentScriptRun, reason string, previous residentScriptExperience) {
	r, now := e.aiActor.resident, w.now()
	outcome, ok := r.scriptExperience[run.entryID]
	if !ok || run.entryID == "" {
		return
	}
	line := fmt.Sprintf("%s:%d|%s", run.script.ID, run.script.Line(run.pc), reason)
	streak := 1
	if previous.FailLine == line && !previous.Useful {
		streak = previous.FailStreak + 1
	}
	outcome.FailLine, outcome.FailStreak = line, streak
	if streak > 1 {
		hold := time.Hour
		for range streak - 1 {
			hold *= 3
		}
		hold = min(hold, residentScriptFailHoldMax)
		outcome.Until = now.Add(hold)
		w.recordAIProfile(e.aiActor, "脚本搁置", fmt.Sprintf("%s 第 %d 行连续 %d 次因同一原因失败（%s），%s 内不再选它，交回决策层另选",
			run.script.Title, run.script.Line(run.pc), streak, reason, formatResidentHold(hold)))
	}
	r.scriptExperience[run.entryID] = outcome
}

func formatResidentHold(d time.Duration) string {
	if d >= time.Hour {
		return fmt.Sprintf("%d 小时", int(d/time.Hour))
	}
	return fmt.Sprintf("%d 分钟", int(d/time.Minute))
}

func (r *residentScriptRun) jump(target string) bool {
	to, ok := r.script.Jump(r.pc, target)
	if ok {
		r.pc, r.waitPC = to, -1
	}
	return ok
}

func (r *residentScriptRun) leaveFrame() bool {
	if len(r.stack) == 0 {
		return false
	}
	last := len(r.stack) - 1
	r.residentScriptFrame = r.stack[last]
	r.stack = r.stack[:last]
	r.waitPC = -1
	return true
}

func (r *residentScriptRun) call(script *activities.Script, pc int) bool {
	if len(r.stack) >= 16 {
		return false
	}
	r.stack = append(r.stack, residentScriptFrame{script: r.script, pc: r.pc + 1})
	r.script, r.pc, r.waitPC = script, pc, -1
	return true
}

func (r *residentScriptRun) advance() {
	r.flight = nil
	r.occupiedSince = time.Time{}
	if r.retryFrame == r.residentScriptFrame {
		r.retryFrame, r.retries = residentScriptFrame{}, 0
	}
	r.pc++
	r.waitPC = -1
}

func scriptArg(args []string, i int) string {
	if i >= len(args) {
		return ""
	}
	return args[i]
}

func scriptNumber(value string) int {
	number, _ := strconv.Atoi(value)
	return number
}

func (r *residentScriptRun) args(e *entity, args []string) []string {
	var result []string
	var builtins map[string]string
	for i, arg := range args {
		if !strings.HasPrefix(arg, "@") {
			continue
		}
		if result == nil {
			result = append([]string(nil), args...)
			builtins = map[string]string{"@[人物名称]": e.name, "@[人物等级]": strconv.Itoa(e.char.Level), "@[人物血量]": strconv.Itoa(e.char.HP),
				"@[人物气力]": strconv.Itoa(e.char.MP), "@[地图编号]": strconv.Itoa(e.floor), "@[人物石币]": strconv.Itoa(e.char.Gold)}
			maps.Copy(builtins, r.vars)
		}
		if value, ok := builtins[strings.ToLower(arg)]; ok {
			result[i] = value
		}
	}
	if result != nil {
		return result
	}
	return args
}

// A composite can hide a manual handoff in any of its children.
// Keep it out of unattended trials until a resident can answer the prompt.
func hasManualSegment(p *activities.Script, byID map[string]*activities.Script) bool {
	if !p.Composite() {
		return false
	}
	code, err := script2Code(p, byID, 0)
	return err != nil || slices.ContainsFunc(code, func(line []string) bool { return scriptArg(line, 0) == "pause" })
}
