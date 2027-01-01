package world

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"sa/server/internal/activities"
)

// Script checkpoints (#657, #659). An interrupted script records where it
// stopped: the program, the step, the native quest state and a progress mark.
// Residents keep it in their save when the roster pauses them; a human's
// assist task keeps it in the store when the player goes offline. On return
// the same checks decide whether the checkpoint is still valid and whether
// the script continues from it, restarts, or goes back to the decision layer.
// Both saves only add new keys, so an older binary ignores them.

const (
	// A checkpoint that sat longer than this starts over.
	residentCheckpointMaxAge = 2 * time.Hour
	assistCheckpointMaxAge   = 24 * time.Hour
	// After this many interruptions in a row without progress the script
	// goes back to the decision layer.
	scriptCheckpointHandback = 3
	// A run blocked or retrying within this window counts as stuck: a
	// roster pause ends it instead of keeping its checkpoint.
	residentScriptBlockedWindow = 5 * time.Minute
)

type scriptCheckpointFrame struct {
	Script  string `json:"script"`
	PC      int    `json:"pc"`
	Lines   int    `json:"lines"` // the program's length, so an edited program is not resumed mid-way
	Version string `json:"version"`
}

type scriptCheckpoint struct {
	Program       string    `json:"program"`
	Title         string    `json:"title,omitempty"`
	Step          int       `json:"step"` // 1-based, as shown to the player
	StepTitle     string    `json:"stepTitle,omitempty"`
	Floor         int       `json:"floor"`
	X             int       `json:"x"`
	Y             int       `json:"y"`
	EndEvents     string    `json:"endEvents,omitempty"`
	NowEvents     string    `json:"nowEvents,omitempty"`
	Progress      string    `json:"progress,omitempty"`
	Interruptions int       `json:"interruptions,omitempty"` // in a row, without progress
	SavedAt       time.Time `json:"savedAt"`

	WalkPurpose string                `json:"walkPurpose,omitempty"`
	Resident    *residentScriptResume `json:"resident,omitempty"`
	Assist      *assistTaskResume     `json:"assist,omitempty"`

	guarded checkpointGuard // #713: in memory only, never saved
}

// checkpointGuard measures how long a peer's advice really kept a paused
// Genou step waiting (#713). The hold table keeps only the latest end, which
// cannot tell a hold that was prolonged all along from one that ran out while
// the resident was away. Time is counted once, only while the hold was live,
// and never ahead of the clock, so the unguarded age never goes down.
//
// It lives and dies with its checkpoint. A roster pause keeps the checkpoint
// object; a restart reads it back without this record, and the step then ages
// from SavedAt as before.
type checkpointGuard struct {
	past              time.Duration // spans that have ended
	from, seen, until time.Time     // the current span, last seen live at seen
}

// settle closes a span that ran out, or that was withdrawn before its end.
func (g *checkpointGuard) settle(now, hold time.Time) {
	end := g.until
	switch {
	case g.until.IsZero():
		return
	case !now.Before(g.until):
	case hold.Before(g.until):
		end = g.seen // nothing shows that it lasted any longer
	default:
		g.seen = now
		return
	}
	g.past += end.Sub(g.from)
	g.from, g.seen, g.until = time.Time{}, time.Time{}, time.Time{}
}

// guard records that a live hold keeps this native Genou step waiting.
func (cp *scriptCheckpoint) guard(now, hold time.Time) {
	if cp == nil || cp.Resident == nil || cp.Resident.ActivityID != genouQuestID || cp.Resident.GenouStep == nil {
		return
	}
	g := &cp.guarded
	g.settle(now, hold)
	if !hold.After(now) {
		return
	}
	if g.until.IsZero() {
		g.from = now
	}
	g.seen, g.until = now, hold
}

// guardedFor is the guarded part of the checkpoint's age up to now.
func (cp *scriptCheckpoint) guardedFor(now, hold time.Time) time.Duration {
	g := &cp.guarded
	g.settle(now, hold)
	if g.until.IsZero() {
		return g.past
	}
	return g.past + now.Sub(g.from)
}

// newScriptCheckpoint records the character's place and native progress.
// The caller fills in the executor's own state.
func (w *World) newScriptCheckpoint(e *entity, program, title string, step int) *scriptCheckpoint {
	return &scriptCheckpoint{Program: program, Title: title, Step: max(1, step),
		Floor: e.floor, X: e.x, Y: e.y, EndEvents: e.char.EndEvents, NowEvents: e.char.NowEvents,
		Progress: scriptProgressMark(e), SavedAt: w.now()}
}

// scriptProgressMark changes when the character makes native progress:
// quest flags, character experience, or any pet's level or experience.
func scriptProgressMark(e *entity) string {
	pets := 0
	if e.pets != nil {
		for _, pet := range e.pets.Pets {
			if pet != nil {
				pets += pet.Level*1_000_000 + pet.Exp
			}
		}
	}
	return e.char.EndEvents + "|" + e.char.NowEvents + "|" + strconv.Itoa(e.char.Level) + "|" +
		strconv.Itoa(e.char.Exp) + "|" + strconv.Itoa(pets)
}

// countInterruption continues the count of the checkpoint the run resumed
// from when nothing has changed since, and starts a new count otherwise.
func (cp *scriptCheckpoint) countInterruption(resumed *scriptCheckpoint) {
	cp.Interruptions = 1
	if resumed != nil && resumed.Program == cp.Program && resumed.Progress == cp.Progress {
		// Walking between checkers changes neither experience nor quest flags.
		if (sotWalkCheckpoint(resumed) || resumed.WalkPurpose != "") && (cp.Step != resumed.Step || cp.Floor != resumed.Floor || cp.X != resumed.X || cp.Y != resumed.Y) {
			return
		}
		cp.Interruptions = resumed.Interruptions + 1
	}
}

func (cp *scriptCheckpoint) stalled() bool { return cp.Interruptions >= scriptCheckpointHandback }

func (cp *scriptCheckpoint) expired(now time.Time, limit time.Duration) bool {
	return cp.SavedAt.IsZero() || now.Sub(cp.SavedAt) > limit
}

func (cp *scriptCheckpoint) questChanged(e *entity) bool {
	return cp.EndEvents != e.char.EndEvents || cp.NowEvents != e.char.NowEvents
}

func (cp *scriptCheckpoint) prompt() string {
	text := fmt.Sprintf("上次的脚本「%s」停在第 %d 步", cp.Title, cp.Step)
	title := cp.StepTitle
	if cp.Program == radishID && cp.Step == 3 {
		title = radishReturnTitle
	}
	if title != "" {
		text += "（" + title + "）"
	}
	return text + "，是否继续？"
}

// activityStepNumber is the 1-based position of a native quest step in its
// plan, or 1 when the step is not one of the plan's stages.
func activityStepNumber(plan activities.Plan, step activities.Step) int {
	for i, stage := range plan.Stage {
		if stage.Title == step.Task {
			return i + 1
		}
	}
	return 1
}

// residentScriptResume is what a resident's interpreter needs to continue a
// program at the line it stopped: the call stack, the variables, the switches
// set by earlier lines and the entry measurements its outcome is judged by.
type residentScriptResume struct {
	GenouStep             *genouStepCheckpoint    `json:"genouStep,omitempty"`
	OrdersKnown           bool                    `json:"ordersKnown,omitempty"`
	BattleOrder           *scriptPetOrder         `json:"battleOrder,omitempty"`
	RideOrder             *scriptPetOrder         `json:"rideOrder,omitempty"`
	CavePair              string                  `json:"cavePair,omitempty"`
	Frames                []scriptCheckpointFrame `json:"frames"` // outermost first, the running frame last
	Vars                  map[string]string       `json:"vars,omitempty"`
	ActivityID            string                  `json:"activity,omitempty"`
	TravelQuest           string                  `json:"travelQuest,omitempty"`
	RemainingSeconds      int                     `json:"remaining"`
	EntryFloor            int                     `json:"entryFloor"`
	EntryGold             int                     `json:"entryGold"`
	EntryRebirth          int                     `json:"entryRebirth,omitempty"`
	EntryEvents           string                  `json:"entryEvents,omitempty"`
	EntryActive           string                  `json:"entryActive,omitempty"`
	EntryAt               time.Time               `json:"entryAt"`
	EntryItems            map[int]int             `json:"entryItems,omitempty"`
	EntryPetNames         map[string]int          `json:"entryPets,omitempty"`
	EarnedXP              int                     `json:"earnedXP,omitempty"`
	EarnedLevels          int                     `json:"earnedLevels,omitempty"`
	BattlesCompleted      int                     `json:"battles,omitempty"`
	CasualtyCost          int                     `json:"casualtyCost,omitempty"`
	ActivityGrace         bool                    `json:"activityGrace,omitempty"`
	Protect               bool                    `json:"protect,omitempty"`
	PatrolPoint           *activities.Point       `json:"patrolPoint,omitempty"`
	Walk                  bool                    `json:"walk,omitempty"`
	Fast                  bool                    `json:"fast,omitempty"`
	Catch                 bool                    `json:"catch,omitempty"`
	EscapeEncounters      bool                    `json:"escape,omitempty"`
	Acted                 bool                    `json:"acted,omitempty"`
	RegularEncounters     bool                    `json:"regular,omitempty"`
	SuppressWaterBreath   bool                    `json:"noWaterBreath,omitempty"`
	StationaryWithoutItem bool                    `json:"stationary,omitempty"`
	CatchNames            string                  `json:"catchNames,omitempty"`
	CatchLevel            int                     `json:"catchLevel,omitempty"`
	CatchHP               int                     `json:"catchHP,omitempty"`
}

// residentScriptCheckpointable leaves out runs whose state lives outside the
// interpreter: a recruited team, a craft order, a capture hunt, freight with
// its account, and a run that already lost a battle.
func residentScriptCheckpointable(run *residentScriptRun) bool {
	return residentCheckpointExclusion(run) == ""
}

func residentCheckpointExclusion(run *residentScriptRun) string {
	switch {
	case run == nil || run.script == nil || run.entryID == "":
		return "缺少脚本信息"
	case run.deaths != 0:
		return "途中战斗倒下"
	case run.recruitment != nil:
		return "组队状态无法续接"
	case run.craftTask != nil:
		return "制作订单无法续接"
	case run.fish != nil:
		return "卡坦捉鱼需按当前委托重新选鱼"
	case run.arrival != nil:
		return "到站后的行动无法续接"
	case run.entryID == residentCaptureScript.ID:
		return "捕捉过程无法续接"
	case residentFreightProgram(run.entryID):
		return "货运账目无法随断点恢复"
	}
	return ""
}

// residentScriptCheckpoint records where the run stands now, or nil when the
// run cannot be continued later. describe also names the native quest step,
// which the frequent saves skip.
func (w *World) residentScriptCheckpoint(e *entity, run *residentScriptRun, describe bool) *scriptCheckpoint {
	if !residentScriptCheckpointable(run) || !validScriptOrders(e.pets, run.battleOrder, run.rideOrder) {
		return nil
	}
	frames := make([]scriptCheckpointFrame, 0, len(run.stack)+1)
	for _, frame := range append(slices.Clip(run.stack), run.residentScriptFrame) {
		if frame.script == nil || frame.script.ID == "" {
			return nil
		}
		frames = append(frames, scriptCheckpointFrame{Script: frame.script.ID, PC: frame.pc, Lines: len(frame.script.Code), Version: fmt.Sprintf("%x", experienceSourceVersion(frame.script))})
	}
	title := run.script.Title
	if program := w.aiActors.scripts[run.entryID]; program != nil {
		title = program.Title
	}
	step, stepTitle := run.script.Line(run.pc), ""
	if describe && run.activityID != "" {
		for _, plan := range residentActivities {
			if plan.ID == run.activityID {
				if current, ok := w.residentActivityStep(e, plan); ok {
					step, stepTitle = activityStepNumber(plan, current), current.Task
				}
				break
			}
		}
	}
	cp := w.newScriptCheckpoint(e, run.entryID, title, step)
	cp.StepTitle = stepTitle
	cp.countInterruption(run.resumed)
	cp.Resident = &residentScriptResume{Frames: frames, Vars: maps.Clone(run.vars),
		OrdersKnown: true, BattleOrder: run.battleOrder.snapshot(), RideOrder: run.rideOrder.snapshot(),
		CavePair: run.cavePets.caveStamp(), ActivityID: run.activityID, TravelQuest: run.travelQuest,
		RemainingSeconds: max(0, int(run.expires.Sub(w.now())/time.Second)),
		EntryFloor:       run.entryFloor, EntryGold: run.entryGold, EntryRebirth: run.entryRebirth,
		EntryEvents: run.entryEvents, EntryActive: run.entryActive, EntryAt: run.entryAt,
		EntryItems: maps.Clone(run.entryItems), EntryPetNames: maps.Clone(run.entryPetNames),
		EarnedXP: run.earnedXP, EarnedLevels: run.earnedLevels, BattlesCompleted: run.battlesCompleted,
		CasualtyCost:  run.casualtyCost,
		ActivityGrace: run.activityGrace, Protect: run.protect, Walk: run.walk, Fast: run.fast, Catch: run.catch,
		Acted: run.acted, EscapeEncounters: run.escapeEncounters, RegularEncounters: run.regularEncounters,
		SuppressWaterBreath: run.suppressWaterBreath, StationaryWithoutItem: run.stationaryWithoutItem,
		CatchNames: run.catchNames, CatchLevel: run.catchLevel, CatchHP: run.catchHP}
	if run.activityID == genouQuestID {
		if p, ok := playerAssistPlan(playerQuestPrefix + genouQuestID); ok {
			if step, ok := w.residentActivityStep(e, p); ok && step.Target.Action != "" {
				stamp := genouCheckpointStep(e, p, step)
				cp.Resident.GenouStep = &stamp
			}
		}
	}
	// A patrol belongs to the checkpoint floor. Never carry an old map's
	// coordinates into a new map or resurrect a stopped patrol.
	if run.patrolFloor != 0 && run.patrolFloor == cp.Floor && (run.walk || run.fast || run.protect) {
		point := run.patrolPoint
		cp.Resident.PatrolPoint = &point
	}
	return cp
}

// A capture or material destination can still be a plain walk. Require the
// same program instance the panel compiled, not just a matching ID or title.
// This affects deadline recovery, not how the scheduler values a trip.
func (w *World) residentDeadlineRoute(p *activities.Script) bool {
	if residentScriptIsTransport(p) {
		return true
	}
	d, ok := w.importedAssistRoutes[p.ID]
	return ok && d.program == p && d.script != nil && d.craft == nil &&
		p.Contract != nil && p.Goal == nil && !p.Composite() &&
		(p.Category == "抓宠" || p.Category == "素材")
}

// A route can outlast its trial slot (#749). Only a moving route that
// advanced its cursor can yield here. Preserve the interpreter's next line,
// never restart a completed interaction or extend a retry in place.
func (w *World) suspendExpiredTransport(e *entity, run *residentScriptRun) bool {
	if e.aiActor.resident.scriptCheckpoint != nil || run.script == nil ||
		!w.residentDeadlineRoute(run.script) || run.activityID != "" || len(run.stack) != 0 ||
		run.entryID != run.script.ID || run.pc <= 0 || run.pc >= len(run.script.Code) ||
		run.assistEntry == (assistRoutePoint{e.floor, e.x, e.y}) || run.backtrack || run.retries != 0 {
		return false
	}
	switch scriptArg(run.script.Code[run.pc], 0) {
	case "walkpos", "chmap", "waitmap":
	default:
		return false
	}
	if cp := run.resumed; cp != nil {
		if cp.Resident == nil || len(cp.Resident.Frames) != 1 || run.pc <= cp.Resident.Frames[0].PC {
			return false
		}
	}
	return w.suspendResidentScript(e, "本次脚本时段结束")
}

// A native rite walk is driven by event 4 and the current map. A trip
// home for supplies can interrupt the approach without invalidating it.
func (cp *scriptCheckpoint) riteWalk() bool {
	return cp != nil && cp.Floor == fishingOutskirts && cp.Resident != nil &&
		cp.Resident.ActivityID == "adult-rite" && len(cp.Resident.Frames) == 1 &&
		cp.Resident.Frames[0].Script == cp.Program && cp.Resident.Frames[0].PC == 0
}

func (w *World) suspendResidentRiteWalk(e *entity, run *residentScriptRun) bool {
	r := e.aiActor.resident
	if run.activityID != "adult-rite" || e.floor != fishingOutskirts || r.activityFloor != e.floor || run.observedFloor != e.floor ||
		run.assistEntry == (assistRoutePoint{e.floor, e.x, e.y}) || run.pc != 0 || len(run.stack) != 0 ||
		run.script == nil || w.aiActors.activityScripts[run.activityID] != run.script || w.aiActors.scripts[run.entryID] != run.script || run.entryID != run.script.ID ||
		r.scriptCheckpoint != nil || run.help != nil || run.retries != 0 || !w.now().Before(run.expires) ||
		e.party != nil || e.aiActor.owner != nil || e.busy() || e.char.HP == 0 || r.defeats != 0 || run.casualtyCost != 0 || e.eventDone(4) {
		return false
	}
	return w.suspendResidentScript(e, "成人礼途中回村补给")
}

// suspendResidentScript keeps a running script's checkpoint when the roster
// pauses the resident (#657). It reports false when the run cannot be kept;
// the caller then ends it as before.
func (w *World) suspendResidentScript(e *entity, reason string) bool {
	return w.trySuspendResidentScript(e, reason) == ""
}

// Return the actual refusal at decision time, including near the retry cutoff.
func (w *World) trySuspendResidentScript(e *entity, reason string) string {
	r := e.aiActor.resident
	run := r.script
	if why := w.residentPauseExclusion(run); why != "" {
		return why
	}
	cp := w.residentScriptCheckpoint(e, run, true)
	if cp == nil {
		return "脚本步骤信息不完整"
	}
	r.scriptCheckpoint = cp
	w.aiActors.scriptResume.Suspended++
	w.recordAIProfile(e.aiActor, "脚本暂停", fmt.Sprintf("%s · %s · 已记下断点：第 %d 步，回来后接着做", cp.Title, reason, cp.Step))
	run.practice.restore(w, e)
	r.script = nil
	w.restoreWalkGear(e, run)
	e.aiActor.goal = ""
	w.aiActors.activeScriptTrials--
	w.saveAIActor(e)
	return ""
}

// residentCheckpointProblem names why a checkpoint cannot continue, or ""
// when it can. wait reports a temporary obstacle: keep the checkpoint and try
// on a later step.
func (w *World) residentCheckpointProblem(e *entity, cp *scriptCheckpoint) (problem string, wait bool) {
	r := e.aiActor.resident
	resume := cp.Resident
	switch {
	case resume == nil || len(resume.Frames) == 0:
		return "断点缺少脚本位置", false
	case cp.expired(w.now().Add(-cp.guardedFor(w.now(), r.nativeRouteFees[genouDeathHoldKey])), residentCheckpointMaxAge):
		return "断点已超过两小时", false
	case !resume.validScriptPets(e.pets):
		return "脚本指定的战宠或骑宠已变化", false
	case resume.ActivityID == genouQuestID && (resume.GenouStep == nil || resume.GenouStep.Life != e.char.ID || resume.EntryRebirth != e.char.Trans || resume.GenouStep.Flags != genouStepFlags(e)):
		return "玄黄原位置或任务进度不能核实，请重新评估", false
	case resume.ActivityID == genouQuestID && w.genouResumeCooling(e, residentBid{Quest: genouQuestID}, w.now()):
		return "", true
	case cp.riteWalk() && (e.char.HP == 0 || r.defeats != 0 || resume.CasualtyCost != 0 || resume.EntryRebirth != e.char.Trans ||
		w.residentActivityCoolingAfterDeath(e, w.aiActors.scripts[cp.Program])):
		return "成人礼途中战损或转生，重新评估", false
	case r.returning && cp.riteWalk():
		return "", true
	case r.returning:
		return "需要先撤回补给", false
	case e.busy() || e.party != nil || e.assistTask != nil || r.sharedAssist != nil:
		return "", true
	}
	if sotWalkCheckpoint(cp) {
		if why := w.residentSOTCheckpointProblem(e, cp); why != "" {
			return why, false
		}
		if len(resume.Frames) != 1 || resume.Frames[0].Script != cp.Program || resume.ActivityID != "" {
			return "请核对萨岛路线和断点步骤", false
		}
	}
	for _, frame := range resume.Frames {
		program := w.aiActors.scripts[frame.Script]
		if program == nil || len(program.Code) != frame.Lines || frame.Version != fmt.Sprintf("%x", experienceSourceVersion(program)) || frame.PC < 0 || frame.PC > len(program.Code) {
			return "脚本已更新或不再可用", false
		}
		if !resume.OrdersKnown && w.unknownPetOrder(program) {
			return "旧断点未记录脚本指定的战宠或骑宠", false
		}
	}
	if entry := w.aiActors.scripts[cp.Program]; entry == nil || entry.Unavailable != "" {
		return "脚本已不再可用", false
	}
	if residentRebirthCavePlan(resume.ActivityID) {
		if resume.CavePair != "" && (e.window != nil || w.now().Before(r.nextPetQuest)) {
			return "", true
		}
		// The character path must not silently replace a pet trip or vice versa.
		if resume.CavePair == "invalid" || resume.CavePair != w.residentBlessingCandidate(e, nil).caveStamp() {
			return "转宠行程的目标宠或 MM 已变化", false
		}
	}
	if resume.ActivityID != "" {
		// A native quest continues from the character's own quest flags,
		// so a changed flag only moves it to the next native step.
		for _, plan := range residentActivities {
			if plan.ID != resume.ActivityID {
				continue
			}
			if w.nativeActivityComplete(e, plan) {
				return "原生任务已完成", false
			}
			step, ok := w.residentActivityStep(e, plan)
			if plan.ID == genouQuestID {
				if !ok || *resume.GenouStep != genouCheckpointStep(e, plan, step) {
					return "玄黄原步骤已变化，请重新评估", false
				}
				if e.floor != cp.Floor || max(abs(e.x-cp.X), abs(e.y-cp.Y)) > 20 {
					return "", true
				}
			}
			switch {
			case ok && step.Blocked != "" && step.Lack != nil:
				// Short of something the resident can fetch (a feather, an
				// item): keep the checkpoint until it is ready (#659).
				return "", true
			case !ok || step.Blocked != "":
				return "原生任务当前无法接续", false
			}
			if cp.riteWalk() {
				if e.aiActor.owner != nil || residentFullBag(e) || w.belowEncounterHP(e, 50) {
					return "成人礼补给条件未满足", false
				}
				if remedies, blocked := w.residentActivityStartCheck(e, plan, step); blocked != nil || len(remedies) != 0 {
					return "成人礼路线需重新准备", false
				}
			}
			return "", false
		}
		return "原生任务已不存在", false
	}
	if cp.questChanged(e) {
		return "任务进度已变化", false
	}
	if e.floor != cp.Floor || max(abs(e.x-cp.X), abs(e.y-cp.Y)) > 20 {
		return "角色已离开断点位置", false
	}
	return "", false
}

// resumeResidentScript continues a paused resident's script from its
// checkpoint. An invalid checkpoint is dropped and the decision layer picks
// the next activity; a script interrupted again and again without progress
// is handed back to the decision layer as well.
func (w *World) resumeResidentScript(e *entity) bool {
	r := e.aiActor.resident
	cp := r.scriptCheckpoint
	if cp == nil || r.script != nil {
		return false
	}
	now := w.now()
	if abuVisitWalk(cp.Program) || cp.WalkPurpose != "" {
		return w.resumeResidentSupplyWalk(e, cp)
	}
	if cp.stalled() {
		r.scriptCheckpoint = nil
		w.handBackResidentScript(e, cp, now)
		return false
	}
	if cp.Program == sotDMine || cp.Program == sotEleventhWalk && cp.Assist != nil {
		return w.resumeResidentSOTGate(e, cp)
	}
	problem, wait := w.residentCheckpointProblem(e, cp)
	// A full roster delays valid resumes, but must not hide stale
	// checkpoints from the training gate's next route check.
	if wait || (problem == "" && w.aiActors.activeScriptTrials >= 6) {
		return false
	}
	r.scriptCheckpoint = nil
	if problem != "" {
		w.aiActors.scriptResume.Dropped++
		w.recordAIProfile(e.aiActor, "断点失效", cp.Title+" · "+problem+" · 交给决策层重新安排")
		return false
	}
	resume := cp.Resident
	entry := w.aiActors.scripts[cp.Program]
	frames := make([]residentScriptFrame, len(resume.Frames))
	for i, frame := range resume.Frames {
		frames[i] = residentScriptFrame{script: w.aiActors.scripts[frame.Script], pc: frame.PC}
	}
	remaining := max(time.Duration(resume.RemainingSeconds)*time.Second, 3*time.Minute)
	run := w.newResidentScriptRun(e, entry, remaining)
	run.residentScriptFrame, run.stack = frames[len(frames)-1], frames[:len(frames)-1]
	run.acted = resume.Acted
	if resume.BattleOrder != nil {
		run.battleChosen, run.battleOrder = true, resume.BattleOrder
	}
	if resume.RideOrder != nil {
		run.mountChosen, run.rideOrder = true, resume.RideOrder
	}
	if resume.Vars != nil {
		run.vars = maps.Clone(resume.Vars)
	}
	run.activityID, run.travelQuest = resume.ActivityID, resume.TravelQuest
	if residentRebirthCavePlan(run.activityID) && resume.CavePair != "" {
		run.bindCavePets(w.residentBlessingCandidate(e, nil))
	}
	run.entryFloor, run.entryGold, run.entryRebirth = resume.EntryFloor, resume.EntryGold, resume.EntryRebirth
	run.entryEvents, run.entryActive, run.entryAt = resume.EntryEvents, resume.EntryActive, resume.EntryAt
	if resume.EntryItems != nil {
		run.entryItems = maps.Clone(resume.EntryItems)
	}
	if resume.EntryPetNames != nil {
		run.entryPetNames = maps.Clone(resume.EntryPetNames)
	}
	run.earnedXP, run.earnedLevels, run.battlesCompleted = resume.EarnedXP, resume.EarnedLevels, resume.BattlesCompleted
	run.casualtyCost = resume.CasualtyCost
	run.activityGrace, run.protect, run.walk, run.fast, run.catch = resume.ActivityGrace, resume.Protect, resume.Walk, resume.Fast, resume.Catch
	run.escapeEncounters, run.regularEncounters = resume.EscapeEncounters, resume.RegularEncounters
	run.suppressWaterBreath, run.stationaryWithoutItem = resume.SuppressWaterBreath, resume.StationaryWithoutItem
	run.catchNames, run.catchLevel, run.catchHP = resume.CatchNames, resume.CatchLevel, resume.CatchHP
	if resume.PatrolPoint != nil && cp.Floor == e.floor && (run.walk || run.fast || run.protect) {
		run.patrolFloor, run.patrolPoint = cp.Floor, *resume.PatrolPoint
	}
	run.resumed = cp
	// ItemMoveLocked immediately saves the actor. Publish the frame first so
	// that save includes both the checkpoint and the normal bag layout.
	r.script = run
	if !w.equipVillageWalk(e, entry, run) {
		r.script = nil
		w.aiActors.scriptResume.Dropped++
		w.recordAIProfile(e.aiActor, "断点失效", cp.Title+" · 交通所需首饰不可用")
		return false
	}
	r.lastScript = cp.Program
	w.aiActors.activeScriptTrials++
	w.aiActors.scriptResume.Resumed++
	text := fmt.Sprintf("%s · 从断点第 %d 步继续", cp.Title, cp.Step)
	if cp.StepTitle != "" {
		text += "（" + cp.StepTitle + "）"
	}
	if cp.Interruptions > 1 {
		text += fmt.Sprintf(" · 已连续中断 %d 次", cp.Interruptions)
	}
	w.recordAIProfile(e.aiActor, "脚本续跑", text)
	return true
}

// handBackResidentScript gives a script that keeps being interrupted without
// progress back to the decision layer, which then picks something else.
func (w *World) handBackResidentScript(e *entity, cp *scriptCheckpoint, now time.Time) {
	r := e.aiActor.resident
	w.aiActors.scriptResume.HandedBack++
	id := residentOptionActivity + ":script"
	if cp.Resident != nil && cp.Resident.ActivityID != "" {
		id = residentOptionActivity + ":quest"
	}
	r.decision.markUnavailable(id, now)
	if r.scriptExperience == nil {
		r.scriptExperience = make(map[string]residentScriptExperience)
	}
	if _, known := r.scriptExperience[cp.Program]; known || len(r.scriptExperience) < 24 {
		r.scriptExperience[cp.Program] = residentScriptExperience{Until: now.Add(time.Hour)}
	}
	r.nextScriptTrial = now.Add(4 * time.Minute)
	r.lastScriptUntil = now.Add(20 * time.Minute)
	w.recordAIProfile(e.aiActor, "脚本交回决策",
		fmt.Sprintf("%s · 连续 %d 次中断都没有进展，交回决策层另选", cp.Title, cp.Interruptions))
}

// residentScriptResumeStats counts checkpoint use for the world status;
// aggregate only.
type residentScriptResumeStats struct {
	Suspended  uint64 `json:"suspended"`
	Resumed    uint64 `json:"resumed"`
	Dropped    uint64 `json:"dropped"`
	HandedBack uint64 `json:"handed_back"`
}

func (w *World) residentPauseExclusion(run *residentScriptRun) string {
	if why := residentCheckpointExclusion(run); why != "" {
		return why
	}
	if !run.blockedAt.IsZero() && w.now().Before(run.blockedAt.Add(residentScriptBlockedWindow)) {
		return "近期遇阻，暂缓重试"
	}
	return ""
}
