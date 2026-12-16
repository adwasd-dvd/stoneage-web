package world

import (
	"crypto/sha256"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const maxAssistPlanParts = 8
const assistPlannedPrefix = "assist-planned-"

// AssistScriptPlanPreview exposes ordered catalog IDs, choices per clause,
// and the same contract information as the assist selector.
type AssistScriptPlanPreview struct {
	Parts      []string
	Candidates [][]string
	Preview    proto.AssistScript
	Gap        string
}

type assistScriptPlan struct {
	AssistScriptPlanPreview
	destination residentTrainingDestination
	segments    []assistPlannedSegment
}

type assistPlannedSegment struct {
	id      string
	endStep int // exclusive
}

// AssistScriptPlanReceipt identifies the original part at the current
// executor cursor and how many parts have finished their contract.
type AssistScriptPlanReceipt struct {
	PlanID    string
	ScriptID  string
	Completed int
	Total     int
	RouteStep int
	State     string
	Reason    string
	Detail    string
}

func (task *playerAssistTask) planReceipt() (AssistScriptPlanReceipt, bool) {
	t := task.training
	if t == nil || len(t.chain) == 0 {
		return AssistScriptPlanReceipt{}, false
	}
	result := task.result()
	r := AssistScriptPlanReceipt{PlanID: playerTrainingID(t.destination), Total: len(t.chain),
		State: string(result.State), Reason: string(result.Reason), Detail: result.Detail}
	start := 0
	for i, segment := range t.chain {
		if t.step < segment.endStep || i == len(t.chain)-1 && result.State != assistTaskCompleted {
			r.ScriptID, r.RouteStep = segment.id, min(t.step, segment.endStep)-start
			break
		}
		r.Completed++
		start = segment.endStep
	}
	return r, true
}

// activeScriptPlanProgress reads the same chain fields for players and
// residents on the world loop. A saved offer alone is not an active plan.
// Missing progress says nothing about other activities.
func (e *entity) activeScriptPlanProgress() (AssistScriptPlanReceipt, bool) {
	if e.assistTask == nil {
		return AssistScriptPlanReceipt{}, false
	}
	return e.assistTask.planReceipt()
}

// A handback records a past interruption, not current activity or permission
// to resume. Keep free-form executor details out of the read model.
type scriptPlanHandback struct {
	ScriptID                    string
	Completed, Total, RouteStep int
	Reason                      assistTaskReason
	At                          time.Time
}

func (e *entity) lastScriptPlanHandback() (scriptPlanHandback, bool) {
	if e.aiActor == nil || e.aiActor.resident == nil {
		return scriptPlanHandback{}, false
	}
	h := &e.aiActor.resident.sharedAssistHandback
	if h.planEntity != e || h.planTask == nil {
		return scriptPlanHandback{}, false
	}
	r, ok := h.planTask.planReceipt()
	if !ok {
		return scriptPlanHandback{}, false
	}
	return scriptPlanHandback{
		ScriptID: r.ScriptID, Completed: r.Completed, Total: r.Total,
		RouteStep: r.RouteStep, Reason: h.reason, At: h.at,
	}, true
}

// AssistScriptPlanProgress reads the receipt for the player's active chain.
func (w *World) AssistScriptPlanProgress(charID int) (receipt AssistScriptPlanReceipt, ok bool) {
	w.Do(func() {
		if e := w.players[charID]; e != nil && e.aiActor == nil {
			receipt, ok = e.activeScriptPlanProgress()
		}
	})
	return
}

// PreviewAssistScriptPlan reads either a goal or a selector's ordered IDs.
func (w *World) PreviewAssistScriptPlan(charID int, goal string, parts []string) AssistScriptPlanPreview {
	result := AssistScriptPlanPreview{Gap: "角色无法预览辅助"}
	w.Do(func() {
		e := w.players[charID]
		if e == nil || e.aiActor != nil {
			return
		}
		if len(parts) > 0 {
			result = w.previewAssistScriptParts(e, parts).AssistScriptPlanPreview
			return
		}
		result = w.planAssistScripts(e, goal).AssistScriptPlanPreview
	})
	return result
}

// ConfirmAssistScriptPlan starts the order explicitly selected by a player.
// Status and ordinary assist controls belong to the same task executor.
func (w *World) ConfirmAssistScriptPlan(charID int, parts []string) (started bool, detail string) {
	detail = "角色无法启动辅助"
	w.Do(func() {
		e := w.players[charID]
		if e == nil || e.aiActor != nil {
			return
		}
		task, result := w.startAssistScriptPlan(e, parts, true, nil, 0)
		started, detail = task != nil, result.Detail
	})
	return
}

// planAssistScripts accepts ordered Chinese goal clauses or exact catalog
// IDs (including IDs supplied by the ledger). Unresolved clauses leave the
// entire plan unexecutable.
func (w *World) planAssistScripts(e *entity, request string) assistScriptPlan {
	var plan assistScriptPlan
	if utf8.RuneCountInString(request) > 256 {
		plan.Gap = "目标过长"
		return plan
	}
	request = strings.TrimSpace(request)
	if p := w.aiActorsScript(request); p != nil {
		return w.previewAssistScriptParts(e, []string{p.ID})
	}
	if rest, ok := strings.CutPrefix(request, "从"); ok {
		if place, goal, found := strings.Cut(rest, "出发"); found {
			if strings.TrimSpace(place) != w.assistFloorName(e.floor) {
				plan.Gap = "角色当前地图与指定出发地不同"
				return plan
			}
			request = strings.TrimLeft(goal, "，, ")
		}
	}
	clauses := strings.Split(strings.NewReplacer("，", "\n", ",", "\n", "；", "\n", "然后", "\n", "再去", "\n去", "再", "\n").Replace(request), "\n")
	if len(clauses) > maxAssistPlanParts {
		plan.Gap = "连做段数过多"
		return plan
	}
	var parts []string
	for _, clause := range clauses {
		query := strings.TrimSpace(clause)
		if query == "" {
			continue
		}
		for _, prefix := range []string{"先", "去", "补齐", "补充", "补", "到"} {
			query = strings.TrimSpace(strings.TrimPrefix(query, prefix))
		}
		if query == "" {
			continue
		}
		ids := w.assistGoalMatches(query)
		plan.Candidates = append(plan.Candidates, ids)
		switch len(ids) {
		case 0:
			plan.Gap = "脚本库缺少目标：" + query
		case 1:
			parts = append(parts, ids[0])
		default:
			if plan.Gap == "" {
				plan.Gap = "请选择目标对应的脚本：" + query
			}
		}
	}
	if plan.Gap != "" {
		return plan
	}
	resolved := w.previewAssistScriptParts(e, parts)
	resolved.Candidates = plan.Candidates
	return resolved
}

func (w *World) assistGoalMatches(query string) []string {
	var exact, partial []string
	lowerQuery := strings.ToLower(query)
	for _, p := range w.assistPrograms {
		if strings.EqualFold(p.ID, query) {
			return []string{p.ID}
		}
		if strings.EqualFold(p.Title, query) || strings.EqualFold(sceneryTitle(p), query) {
			exact = append(exact, p.ID)
			continue
		}
		if p.Contract == nil {
			continue
		}
		fields := append([]string{p.Title}, w.contractProducesText(p.Contract.Produces)...)
		if slices.ContainsFunc(fields, func(field string) bool {
			return strings.Contains(strings.ToLower(field), lowerQuery)
		}) {
			partial = append(partial, p.ID)
		}
	}
	if len(exact) > 0 {
		partial = exact
	}
	slices.Sort(partial)
	return slices.Compact(partial)
}

func (w *World) previewAssistScriptParts(e *entity, parts []string) (plan assistScriptPlan) {
	plan.Parts = slices.Clone(parts)
	if len(parts) == 0 || len(parts) > maxAssistPlanParts {
		plan.Gap = "请选择一至八段脚本"
		return
	}
	byID := make(map[string]*activities.Script, len(w.assistPrograms))
	for _, p := range w.assistPrograms {
		byID[p.ID] = p
	}
	for _, id := range parts {
		if p := byID[id]; p != nil {
			byID[id] = w.villagePlanPart(p)
		}
		if p := byID[id]; p == nil || p.Contract == nil || p.Unavailable != "" {
			plan.Gap = "目录缺少可校验的脚本：" + id
			return
		}
	}
	p := byID[parts[0]]
	if len(parts) > 1 {
		digest := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
		id := fmt.Sprintf("%s%x", assistPlannedPrefix, digest[:12])
		for byID[id] != nil {
			id += "-"
		}
		var err error
		p, err = activities.Stitch(activities.StitchSpec{ID: id, Title: "脚本连做", Parts: parts}, byID)
		if err != nil {
			plan.Gap = err.Error()
			return
		}
	}
	plan.Preview = proto.AssistScript{ID: p.ID, Title: p.Title, Category: p.Category}
	w.describeScriptContract(e, p, &plan.Preview)
	plan.Preview.GoldBudget = p.Contract.Consumes.Gold
	if start := p.Requirements().At; start != nil && e.floor != start.Floor {
		plan.Preview.Missing = append(plan.Preview.Missing, "请先到起点："+w.assistFloorName(start.Floor))
	}
	seen := make(map[string]bool)
	endStep := 0
	for i, id := range parts {
		part := byID[id]
		if warning := w.skyRingWarning(e, id); warning != "" {
			if e.aiActor != nil {
				plan.Gap = warning
				return
			}
			// Both manual and suggested chains show Needs before confirmation.
			// A changed inventory invalidates the saved preview.
			plan.Preview.Needs = append([]string{warning}, plan.Preview.Needs...)
		}
		if gap := validateAssistPlanScript(id, byID, seen, 0); gap != "" {
			plan.Gap = gap
			return
		}
		route, err := w.compileScript2Route(part, byID)
		if err != nil {
			plan.Gap = fmt.Sprintf("%s：%s", part.Title, err)
			return
		}
		if assistPlanResourceAction(route.Steps) {
			plan.Gap = part.Title + "：共用路线执行器缺少该段资源动作"
			return
		}
		endStep += len(route.Steps)
		plan.segments = append(plan.segments, assistPlannedSegment{id: id, endStep: endStep})
		if len(parts) > 1 && part.Goal != nil {
			plan.Gap = part.Title + "：独立目标段暂不能嵌入连做"
			return
		}
		if i < len(parts)-1 {
			if route.Destination.Encounter > 0 || part.Contract.Produces.XP {
				plan.Gap = part.Title + "：训练或目标段只能排在末尾"
				return
			}
			start := byID[parts[i+1]].Requirements().At
			end := route.Destination
			if end.Floor != start.Floor || !w.assistPlanJoinReachable(e, end, start.Anchor) {
				plan.Gap = part.Title + "：实际终点无法步行接到下一段起点"
				return
			}
		}
	}
	route, err := w.compileScript2Route(p, byID)
	if err != nil {
		plan.Gap = err.Error()
		return
	}
	if len(route.Steps) != endStep {
		plan.Gap = "拼接后的步骤无法映射到原脚本"
		return
	}
	plan.destination = residentTrainingDestination{name: p.Title, level: max(1, p.Requirements().CharLevel),
		floor: route.Destination.Floor, anchor: aiWaypoint{x: route.Destination.At[0], y: route.Destination.At[1]},
		script: route, program: p}
	plan.Preview.Native = true
	_, plan.Preview.Reason = w.planTrainingObstruction(e, plan.destination)
	return
}

// A plan cannot accept the standalone catalog's level override.
func (w *World) planTrainingObstruction(e *entity, d residentTrainingDestination) (assistTaskReason, string) {
	code, detail := w.playerTrainingObstruction(e, d)
	if e.aiActor != nil || code != assistReasonUnavailable || e.char.Level >= d.level {
		return code, detail
	}
	// An unavailable encounter area takes precedence over the level check.
	if !playerAssistTransport(d) && (w.game.Battle == nil || w.Rules.EncounterRate <= 0) {
		return code, detail
	}
	if p := d.program; p != nil && p.Contract != nil {
		detail = fmt.Sprintf("连做要求人物达到 %d 级，当前 %d 级", d.level, e.char.Level)
		if slices.Contains(p.Contract.Requires.Events, 4) && !e.eventDone(4) {
			detail += "，还需完成成人礼"
		}
	}
	return code, detail
}

// Compiled routes can require resources omitted from the catalog contract.
func assistPlanResourceAction(steps []activities.NativeRouteStep) bool {
	for _, step := range steps {
		switch step.Action {
		case activities.RouteBuy, activities.RouteUseTicket, activities.RouteUseFeather, activities.RouteGate:
			return true
		}
	}
	return false
}

// Validate the actual calls as well as each top-level ID. A composite
// can otherwise hide an unavailable or repeated child from the preview.
func validateAssistPlanScript(id string, byID map[string]*activities.Script, seen map[string]bool, depth int) string {
	if sotCDetourRoute(id) {
		return "请单独启动萨岛 C 线第九站带路，到站答题换石后再选下一段"
	}
	if sotDWalkStep(id) != 0 {
		return "请单独启动萨岛 D 线带路，到站答题换石后再选下一段"
	}
	if kinzoLevel(id) != 0 {
		return kinzoStart
	}
	if seen[id] {
		return "连做重复使用脚本或存在循环：" + id
	}
	if depth > 4 || len(seen) >= 64 {
		return "连做组合超过执行限制"
	}
	p := byID[id]
	if p == nil || p.Contract == nil || p.Unavailable != "" {
		return "目录缺少可校验的脚本：" + id
	}
	seen[id] = true
	c := p.Contract
	if c.Consumes.Gold != 0 || len(c.Consumes.Items) > 0 || len(c.Produces.Items) > 0 ||
		len(c.Produces.Events) > 0 || len(c.Produces.Supplies) > 0 || len(c.Produces.Pets) > 0 {
		return p.Title + "：共用路线执行器缺少该段资源动作"
	}
	if depth > 0 && p.Goal != nil {
		return p.Title + "：组合内的独立目标段暂不能连做"
	}
	for _, line := range p.Code {
		if len(line) > 0 && line[0] == "run" {
			if gap := validateAssistPlanScript(scriptArg(line, 1), byID, seen, depth+1); gap != "" {
				return gap
			}
		}
	}
	return ""
}

func (w *World) assistPlanJoinReachable(e *entity, end activities.RouteDestination, next activities.Point) bool {
	if end.At == next {
		return true
	}
	walker := *e
	walker.floor = end.Floor
	return len(w.findAIResidentPath(&walker, end.At[0], end.At[1], aiWaypoint{x: next[0], y: next[1]}, 400, false)) > 0
}

// startAssistScriptPlan rechecks the confirmed order against current world
// state. The resident caller supplies its ledger authorization for each
// part and the current spending limit.
func (w *World) startAssistScriptPlan(e *entity, parts []string, confirmed bool, authorized func(string) bool, goldLimit int) (*playerAssistTask, assistTaskResult) {
	fail := func(reason assistTaskReason, detail string) (*playerAssistTask, assistTaskResult) {
		return nil, assistTaskResult{State: assistTaskFailed, Reason: reason, Detail: detail}
	}
	if e == nil || w.players[e.id] != e || e.aiActor != nil && e.aiActor.resident == nil {
		return fail(assistReasonUnavailable, "角色无法启动辅助")
	}
	if len(parts) == 0 || len(parts) > maxAssistPlanParts {
		return fail(assistReasonUnavailable, "请选择一至八段脚本")
	}
	if e.aiActor == nil {
		if !confirmed {
			return fail(assistReasonConfirmation, "请先确认连做顺序及费用")
		}
	} else {
		for _, id := range parts {
			if authorized == nil || !authorized(id) {
				return fail(assistReasonUnavailable, "台账任务未授权脚本："+id)
			}
		}
		goldLimit = min(goldLimit, w.residentDiscretionaryGold(e))
	}
	plan := w.previewAssistScriptParts(e, parts)
	if plan.Gap != "" {
		return fail(assistReasonUnavailable, plan.Gap)
	}
	if d := plan.destination; e.floor != d.program.Requirements().At.Floor {
		return fail(assistReasonPath, "请先到连做脚本的起始地图")
	}
	if plan.Preview.GoldBudget > goldLimit {
		return fail(assistReasonBudget, "连做超出石币预算")
	}
	d := plan.destination
	if code, detail := w.planTrainingObstruction(e, d); code != "" {
		return fail(code, detail)
	}
	command := proto.AssistTaskControl{ID: d.program.ID, GoldLimit: goldLimit}
	if e.aiActor == nil {
		task, result := w.startAssistTaskDestination(e, command, nil, &d)
		if task != nil {
			task.training.chain = plan.segments
		}
		return task, result
	}
	run, result := w.holdResidentAssistDestination(e, command, d.name, nil, &d)
	if run == nil {
		return nil, result
	}
	e.aiActor.resident.sharedAssistHandback.planTask = nil
	run.task.training.chain = plan.segments
	return run.task, result
}

const residentAssistPlanResumeWindow = 10 * time.Minute

// resumeResidentAssistScriptPlan accepts only the exact task handed back
// by this entity. The caller reauthorizes the order against the ledger.
func (w *World) resumeResidentAssistScriptPlan(e *entity, task *playerAssistTask, authorized func(string) bool) bool {
	if e == nil || w.players[e.id] != e || e.aiActor == nil || e.aiActor.resident == nil || task == nil {
		return false
	}
	r := e.aiActor.resident
	handback := &r.sharedAssistHandback
	if handback.planTask != task || handback.planEntity != e || w.now().Sub(handback.at) >= residentAssistPlanResumeWindow ||
		e.assistTask != nil || r.sharedAssist != nil || r.script != nil || e.busy() || e.isFollower() || e.window != nil {
		return false
	}
	t := task.training
	for _, segment := range t.chain {
		if authorized == nil || !authorized(segment.id) {
			return false
		}
	}
	d := t.destination
	floor := d.floor
	if t.step < len(d.script.Steps) {
		floor = d.script.Steps[t.step].Floor
	}
	if e.floor != floor {
		return false
	}
	if code, _ := w.script2StartBlock(e, d, false); code != "" {
		return false
	}
	*handback = residentSharedAssistHandback{}
	r.sharedAssist = &residentSharedAssist{entity: e, task: task, id: d.program.ID, title: d.name, startedAt: w.now()}
	e.assist.stopStationary()
	e.assistTask = task
	w.resumePlayerAssistTask(e, task, "从连做暂停的原步骤继续")
	r.sharedAssist.lastResult = task.result()
	return true
}

// AssistPlan keeps explicit catalog selection separate from single-script
// controls. The plan ID binds the order, not permission to spend resources.
func (w *World) AssistPlan(charID int, req proto.AssistPlanReq) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil || e.aiActor != nil {
			return
		}
		reply := &proto.AssistPlanResult{CheckSeq: req.CheckSeq}
		previous := e.pendingPlan
		e.pendingPlan = nil
		defer e.client.Send(reply)
		if req.Action == "hub" || req.Action == "confirm-hub" {
			w.assistHubRequest(e, req, previous, reply)
			return
		}
		if req.Action == "prepare" && len(req.Parts) == 1 {
			plan := w.prepareAssistTarget(e, req.Parts[0])
			reply.Parts, reply.Preview, reply.Gap = plan.Parts, plan.Preview, plan.Gap
			if plan.Gap == "" {
				e.pendingPlan = &plan.Preview
			}
			return
		}
		// A three-part confirmation is only valid for an automatically
		// prepared transfer. Rebuild it from the last target at this position.
		if len(req.Parts) == 3 && req.Action == "confirm" {
			reply.Parts = req.Parts
			if previous == nil || previous.ID != req.PlanID {
				reply.Gap = "中转方案已失效，请重新检查起点"
				return
			}
			current := w.prepareAssistTarget(e, req.Parts[2])
			if current.Gap != "" || !slices.Equal(current.Parts, req.Parts) || !reflect.DeepEqual(*previous, current.Preview) {
				reply.Gap = "中转方案已变化，请重新检查起点"
				return
			}
			task, result := w.startAssistScriptPlan(e, current.Parts, true, nil, 0)
			reply.Started = task != nil
			if !reply.Started {
				reply.Gap = result.Detail
			}
			return
		}
		if len(req.Parts) != 2 {
			reply.Gap = "请选择两段脚本"
			return
		}
		plan := w.previewAssistScriptParts(e, req.Parts)
		reply.Parts, reply.Preview, reply.Gap = plan.Parts, plan.Preview, plan.Gap
		if plan.Gap != "" {
			return
		}
		switch req.Action {
		case "preview":
			e.pendingPlan = &plan.Preview
			return
		case "confirm":
			if previous == nil || req.PlanID != plan.Preview.ID || !reflect.DeepEqual(*previous, plan.Preview) {
				reply.Gap = "连做顺序已变化，请重新预览"
				return
			}
			task, result := w.startAssistScriptPlan(e, req.Parts, true, nil, 0)
			reply.Started = task != nil
			if !reply.Started {
				reply.Gap = result.Detail
			}
		default:
			reply.Gap = "未知连做操作"
		}
	})
}

// Work backwards from the selected route. Only suggest a free, runnable
// connector, with the same join and consent checks as a hand-picked chain.
func (w *World) prepareAssistTarget(e *entity, id string) assistScriptPlan {
	none := assistScriptPlan{AssistScriptPlanPreview: AssistScriptPlanPreview{Parts: []string{id}, Gap: "未找到可到达起点的免费路线，请按提示准备后再运行。"}}
	target := w.importedAssistRoutes[id].program
	if target == nil || target.Contract == nil {
		return none
	}
	start := target.Requirements().At
	if start == nil || start.Floor == e.floor {
		return none
	}
	var best assistScriptPlan
	for _, p := range w.assistPrograms {
		if p.ID == id || p.Contract == nil || p.Category == activities.SegmentCategory || p.Unavailable != "" {
			continue
		}
		end := p.Contract.Produces.At
		if end == nil || end.Floor != start.Floor {
			continue
		}
		from := p.Requirements().At
		if from == nil || from.Floor != e.floor || w.importedAssistRoutes[p.ID].script == nil {
			continue
		}
		plan := w.previewAssistScriptParts(e, []string{p.ID, id})
		if plan.Gap != "" || plan.Preview.Reason != "" || len(plan.Preview.Missing) != 0 || plan.Preview.GoldBudget != 0 {
			continue
		}
		if best.destination.script == nil || len(plan.destination.script.Steps) < len(best.destination.script.Steps) {
			best = plan
		}
	}
	if best.destination.script != nil {
		return best
	}
	return w.prepareWalkingTransfer(e, target, start.Floor, none)
}

// Only plain walks may be inserted as transfer legs. Check both the
// catalogue endpoint and the compiled landing before joining two routes.
func (w *World) prepareWalkingTransfer(e *entity, target *activities.Script, floor int, none assistScriptPlan) assistScriptPlan {
	type leg struct {
		id    string
		steps int
	}
	first := make(map[int][]leg)
	last := make(map[int][]leg)
	for _, p := range w.assistPrograms {
		if p.ID == target.ID || p.Category != "交通" || p.Contract == nil || p.Goal != nil || p.Unavailable != "" {
			continue
		}
		from, to := p.Contract.Requires.At, p.Contract.Produces.At
		if from == nil || to == nil || from.Floor == to.Floor || from.Floor == floor || to.Floor == e.floor || from.Floor != e.floor && to.Floor != floor {
			continue
		}
		r := w.importedAssistRoutes[p.ID].script
		if r == nil || r.Destination.Encounter != 0 || r.TravelBudget != 0 || len(r.Steps) == 0 || r.Steps[0].Floor != from.Floor || r.Destination.Floor != to.Floor || r.Destination.At != to.Anchor {
			continue
		}
		if slices.ContainsFunc(r.Steps, func(step activities.NativeRouteStep) bool {
			return step.Action != activities.RouteWalk && step.Action != activities.RouteWarp && step.Action != activities.RouteEscapeWild
		}) {
			continue
		}
		l := leg{p.ID, len(r.Steps)}
		if from.Floor == e.floor && to.Floor != floor {
			first[to.Floor] = append(first[to.Floor], l)
		}
		if to.Floor == floor && from.Floor != e.floor {
			last[from.Floor] = append(last[from.Floor], l)
		}
	}
	type pair struct {
		a, b  string
		steps int
	}
	var pairs []pair
	for via, starts := range first {
		for _, a := range starts {
			for _, b := range last[via] {
				pairs = append(pairs, pair{a.id, b.id, a.steps + b.steps})
			}
		}
	}
	slices.SortFunc(pairs, func(a, b pair) int {
		if a.steps != b.steps {
			return a.steps - b.steps
		}
		if a.a != b.a {
			return strings.Compare(a.a, b.a)
		}
		return strings.Compare(a.b, b.b)
	})
	// Bound the number of route compiles on the world loop.
	for _, c := range pairs[:min(len(pairs), 16)] {
		plan := w.previewAssistScriptParts(e, []string{c.a, c.b, target.ID})
		if plan.Gap == "" && plan.Preview.Reason == "" && len(plan.Preview.Missing) == 0 && plan.Preview.GoldBudget == 0 && w.transferEntriesReachable(e, plan) {
			return plan
		}
	}
	return none
}

// The contract anchor may differ from the first actual movement. Check
// the executor's waypoints from the player's position and each true landing.
// Ignore temporary occupants, which the normal walking controller handles.
func (w *World) transferEntriesReachable(e *entity, plan assistScriptPlan) bool {
	if plan.destination.script == nil || len(plan.segments) < 2 || len(plan.segments) > 3 {
		return false
	}
	steps := plan.destination.script.Steps
	walker := *e
	cursor := 0
	for i, leg := range plan.segments {
		if leg.endStep <= cursor || leg.endStep > len(steps) {
			return false
		}
		moves := steps[cursor:leg.endStep]
		for len(moves) > 0 && moves[0].Action == activities.RoutePause {
			moves = moves[1:]
		}
		if len(moves) == 0 {
			return false
		}
		step := assistWalkTarget(moves[0])
		if step.Floor != walker.floor || step.Action != activities.RouteWalk && step.Action != activities.RouteWarp {
			return false
		}
		goal := nativeRouteWaypoint(step)
		if !goal.reached(walker.x, walker.y) && len(w.findAIResidentPath(&walker, walker.x, walker.y, goal, 400, false)) == 0 {
			return false
		}
		if i == len(plan.segments)-1 {
			return true
		}
		cursor = leg.endStep
		end := assistWalkTarget(steps[cursor-1])
		walker.floor, walker.x, walker.y = end.Floor, end.At[0], end.At[1]
		if end.Action == activities.RouteWarp {
			warp, ok := w.game.WarpAt(end.Floor, end.At[0], end.At[1])
			if !ok || warp.ToFloor != end.To || warp.Free != "" {
				return false
			}
			walker.floor, walker.x, walker.y = warp.ToFloor, warp.ToX, warp.ToY
		}
	}
	return false
}
