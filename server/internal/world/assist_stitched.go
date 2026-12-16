package world

import (
	"fmt"
	"slices"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

// Chain step states on the assist panel: the part's own requirements hold
// now, an earlier part supplies what it lacks, or something is still missing.
const (
	chainReady    = "ready"
	chainSupplied = "supplied"
	chainMissing  = "missing"
)

// stitchAssistScripts adds the shipped stitched scripts whose parts the
// library holds (#540). They join the library as composites, so the panel
// and the shared executor treat them like an imported composite.
func (w *World) stitchAssistScripts(programs []*activities.Script) []*activities.Script {
	specs, err := activities.StitchSpecs()
	if err != nil {
		w.log.Warn("拼接脚本定义读取失败", "err", err)
		return programs
	}
	stitched, err := activities.StitchLibrary(specs, programs)
	if err != nil {
		w.log.Warn("拼接脚本无法衔接，已跳过其余拼接", "err", err)
	}
	if len(stitched) > 0 {
		w.log.Info("拼接脚本已加入脚本库", "scripts", len(stitched))
	}
	return append(programs, stitched...)
}

// Only the original level in a material gate belongs in the mandatory
// checklist. The route preview separately offers any higher recommendation.
func playerCatalogRequirements(e *entity, p *activities.Script) activities.ContractRequires {
	req := playerScriptRequirements(e, p)
	if e.aiActor == nil && p.Category == "素材" && p.Contract != nil && len(req.Gates) > 0 && p.Contract.Requires.CharLevel > 0 && !p.Composite() && p.Goal == nil {
		req.CharLevel = p.Contract.Requires.CharLevel
	}
	return req
}

// describeScriptContract fills a panel entry from a program's contract: its
// status, the full needs, consumes and produces, what is still missing and,
// for a composite, each part in order with whether it is ready.
func (w *World) describeScriptContract(e *entity, p *activities.Script, entry *proto.AssistScript) {
	if p.Contract == nil {
		return
	}
	entry.Contract = "契约" + p.Contract.Status
	// Only compiled native routes can offer a level confirmation. A client
	// script or plan preview still enforces its combined minimum.
	requirements := playerScriptRequirements
	if entry.Native {
		requirements = playerCatalogRequirements
	}
	req := requirements(e, p)
	entry.Needs = w.contractNeedsText(req)
	entry.Consumes = w.contractConsumesText(p.Contract.Consumes)
	entry.Produces = w.contractProducesText(p.Contract.Produces)
	entry.Products = nil
	for _, item := range p.Contract.Produces.Items {
		w.addAssistProduct(entry, item.ID)
	}
	entry.Missing = nil
	for _, s := range w.contractShortfalls(e, req) {
		entry.Missing = append(entry.Missing, s.Detail)
	}
	if p.Composite() {
		entry.Chain = w.contractChain(e, p)
	}
}

// contractChain checks each part as the run reaches it. Items follow the
// running count CombineContracts keeps (activities.ItemFlow): the bag now,
// minus what earlier parts consume, plus what they produce, with each
// part's needs and consumption aggregated the same way. A part short of an
// item at that point is missing, with how many; one with enough only because
// an earlier part produced some is supplied; otherwise the bag covers it.
// Quest flags an earlier part produces and the start place an earlier part
// reaches are supplied too; anything else is checked against the character.
func (w *World) contractChain(e *entity, p *activities.Script) []proto.AssistChainStep {
	// Each part as Stitch combines it: its contract with the older
	// per-program requirements merged in. A goal segment runs after the
	// parts and is counted with the same flow.
	parts := make([]*activities.Script, len(p.Segments))
	partContracts := make([]*activities.ScriptContract, len(p.Segments))
	var contracts []*activities.ScriptContract
	for i, id := range p.Segments {
		if part := w.aiActorsScript(id); part != nil && part.Contract != nil {
			c := *part.Contract
			c.Requires = routeRequirements(part)
			parts[i], partContracts[i] = part, &c
			contracts = append(contracts, &c)
		}
	}
	var goal *activities.ScriptContract
	if p.Goal != nil {
		goal = p.Goal.Contract()
		contracts = append(contracts, goal)
	}
	flow := activities.NewItemFlow(contracts, func(item activities.ContractItem) int { return w.contractItemCount(e, item) }, e.char.Gold)
	var steps []proto.AssistChainStep
	var producedEvents []int
	for i, id := range p.Segments {
		part := parts[i]
		step := proto.AssistChainStep{ID: id, Title: id}
		if part == nil {
			step.State, step.Detail = chainMissing, "脚本库里没有这一段的契约"
			steps = append(steps, step)
			continue
		}
		step.Title = part.Title
		contract := partContracts[i]
		req := contract.Requires
		if req.At != nil {
			step.Route = w.assistFloorName(req.At.Floor)
		}
		if end := part.Contract.Produces.At; end != nil {
			step.Route += " → " + w.assistFloorName(end.Floor)
		}
		var supplied []string
		if i > 0 && req.At != nil {
			supplied = append(supplied, "起点由上一段到达")
		}
		w.contractChainCheck(e, flow, contract, producedEvents, supplied, &step)
		steps = append(steps, step)
		producedEvents = append(producedEvents, part.Contract.Produces.Events...)
	}
	if goal != nil {
		step := proto.AssistChainStep{ID: "goal", Title: "目标段：" + goal.Produces.Goal}
		var supplied []string
		if len(steps) > 0 {
			supplied = append(supplied, "在上一段的终点遇敌")
		}
		w.contractChainCheck(e, flow, goal, producedEvents, supplied, &step)
		steps = append(steps, step)
	}
	return steps
}

// contractChainCheck sets one chain step's state: its items and gold against
// the running flow, then the rest of its requirements against the character.
func (w *World) contractChainCheck(e *entity, flow *activities.ItemFlow, contract *activities.ScriptContract,
	producedEvents []int, supplied []string, step *proto.AssistChainStep) {
	var missing []string
	items, gold := flow.Step(contract)
	for _, check := range items {
		item := check.Item
		switch {
		case check.Short() > 0:
			name := strings.TrimSuffix(w.contractItemText(item), fmt.Sprintf(" ×%d", item.Need()))
			missing = append(missing, fmt.Sprintf("缺少「%s」（到这一段时有 %d，需要 %d，还差 %d）", name, check.Have, item.Need(), check.Short()))
		case check.Supplied():
			supplied = append(supplied, w.contractItemText(item))
		}
	}
	// Gold, like CombineContracts: what earlier parts spend must still
	// leave what this part needs or spends.
	if gold.Short() > 0 {
		missing = append(missing, fmt.Sprintf("石币（到这一段时有 %d，需要 %d）", gold.Have, gold.Need))
	}
	req := contract.Requires
	req.Items, req.Gold = nil, 0
	for _, s := range w.contractShortfalls(e, req) {
		if s.Kind == shortfallEvent && slices.Contains(producedEvents, s.Event) {
			supplied = append(supplied, fmt.Sprintf("任务进度 #%d", s.Event))
		} else {
			missing = append(missing, s.Detail)
		}
	}
	switch {
	case len(missing) > 0:
		step.State, step.Detail = chainMissing, "还缺："+strings.Join(missing, "；")
	case len(supplied) > 0:
		step.State, step.Detail = chainSupplied, "由前面的片段提供："+strings.Join(supplied, "、")
	default:
		step.State, step.Detail = chainReady, "条件已满足"
	}
}

func (w *World) contractNeedsText(req activities.ContractRequires) []string {
	var out []string
	if req.At != nil {
		out = append(out, "起点："+w.assistFloorName(req.At.Floor))
	}
	switch {
	case req.CharLevel > 0 && req.MaxLevel > 0:
		out = append(out, fmt.Sprintf("人物等级 %d–%d", req.CharLevel, req.MaxLevel))
	case req.CharLevel > 0:
		out = append(out, fmt.Sprintf("人物等级 ≥ %d", req.CharLevel))
	case req.MaxLevel > 0:
		out = append(out, fmt.Sprintf("人物等级 ≤ %d", req.MaxLevel))
	}
	if pet := req.Pet; pet != nil {
		text := "出战宠物"
		if pet.Name != "" {
			text += "「" + pet.Name + "」"
		}
		var parts []string
		if pet.Level > 0 {
			parts = append(parts, fmt.Sprintf("等级 ≥ %d", pet.Level))
		}
		if pet.Loyalty > 0 {
			parts = append(parts, fmt.Sprintf("忠诚 ≥ %d", pet.Loyalty))
		}
		if pet.HPPercent > 0 {
			parts = append(parts, fmt.Sprintf("体力 ≥ %d%%", pet.HPPercent))
		}
		if len(parts) > 0 {
			text += "：" + strings.Join(parts, "，")
		}
		out = append(out, text)
	}
	for _, item := range req.Items {
		out = append(out, "道具："+w.contractItemText(item))
	}
	if req.Gold > 0 {
		out = append(out, fmt.Sprintf("石币 %d", req.Gold))
	}
	for _, ev := range req.Events {
		out = append(out, fmt.Sprintf("已完成任务进度 #%d", ev))
	}
	if req.FreeBag > 0 {
		out = append(out, fmt.Sprintf("背包空位 %d", req.FreeBag))
	}
	if req.FreePetSlots > 0 {
		out = append(out, fmt.Sprintf("宠物栏空位 %d", req.FreePetSlots))
	}
	for _, gate := range req.Gates {
		name, _ := activities.GateCondition(gate)
		if name == "" {
			name = "守门 NPC"
		}
		out = append(out, "通过「"+name+"」的守门条件")
	}
	return out
}

func (w *World) contractConsumesText(c activities.ContractConsumes) []string {
	var out []string
	if c.Minutes > 0 {
		out = append(out, fmt.Sprintf("约 %d 分钟", c.Minutes))
	}
	if c.Gold > 0 {
		out = append(out, fmt.Sprintf("石币 %d", c.Gold))
	}
	for _, item := range c.Items {
		out = append(out, "道具："+w.contractItemText(item))
	}
	return out
}

func (w *World) contractProducesText(c activities.ContractProduces) []string {
	var out []string
	if c.Goal != "" {
		out = append(out, "目标："+c.Goal)
	}
	if c.At != nil {
		out = append(out, "到达："+w.assistFloorName(c.At.Floor))
	}
	for _, pet := range c.Pets {
		out = append(out, "宠物："+pet)
	}
	for _, item := range c.Items {
		out = append(out, "道具："+w.contractItemText(item))
	}
	for _, ev := range c.Events {
		out = append(out, fmt.Sprintf("任务进度 #%d", ev))
	}
	if c.XP {
		out = append(out, "经验（按实测）")
	}
	return out
}

func (w *World) contractItemText(item activities.ContractItem) string {
	if item.Name == "" && item.ID > 0 {
		if def := w.game.Items[item.ID]; def != nil {
			item.Name = def.Name
		}
	}
	return item.Label()
}
