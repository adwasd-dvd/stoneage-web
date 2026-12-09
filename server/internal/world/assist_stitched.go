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

// describeScriptContract fills a panel entry from a program's contract: its
// status, the full needs, consumes and produces, what is still missing and,
// for a composite, each part in order with whether it is ready.
func (w *World) describeScriptContract(e *entity, p *activities.Script, entry *proto.AssistScript) {
	if p.Contract == nil {
		return
	}
	entry.Contract = "契约" + p.Contract.Status
	req := p.Requirements()
	entry.Needs = w.contractNeedsText(req)
	entry.Consumes = w.contractConsumesText(p.Contract.Consumes)
	entry.Produces = w.contractProducesText(p.Contract.Produces)
	entry.Missing = nil
	for _, s := range w.contractShortfalls(e, req) {
		entry.Missing = append(entry.Missing, s.Detail)
	}
	if p.Composite() {
		entry.Chain = w.contractChain(e, p)
	}
}

// contractChain checks each part as the run reaches it: a requirement that
// an earlier part produces (an item, a quest flag, the start place) is
// supplied by the chain; anything else is checked against the character now.
func (w *World) contractChain(e *entity, p *activities.Script) []proto.AssistChainStep {
	var steps []proto.AssistChainStep
	var producedItems []activities.ContractItem
	var producedEvents []int
	for i, id := range p.Segments {
		part := w.aiActorsScript(id)
		step := proto.AssistChainStep{ID: id, Title: id}
		if part == nil || part.Contract == nil {
			step.State, step.Detail = chainMissing, "脚本库里没有这一段的契约"
			steps = append(steps, step)
			continue
		}
		step.Title = part.Title
		req := part.Requirements()
		if req.At != nil {
			step.Route = w.assistFloorName(req.At.Floor)
		}
		if end := part.Contract.Produces.At; end != nil {
			step.Route += " → " + w.assistFloorName(end.Floor)
		}
		var missing, supplied []string
		if i > 0 && req.At != nil {
			supplied = append(supplied, "起点由上一段到达")
		}
		for _, s := range w.contractShortfalls(e, req) {
			switch {
			case s.Kind == shortfallItem && slices.ContainsFunc(producedItems, func(it activities.ContractItem) bool { return sameContractItem(it, s.Item) }):
				supplied = append(supplied, s.Item.Label())
			case s.Kind == shortfallEvent && slices.Contains(producedEvents, s.Event):
				supplied = append(supplied, fmt.Sprintf("任务进度 #%d", s.Event))
			default:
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
		steps = append(steps, step)
		producedItems = append(producedItems, part.Contract.Produces.Items...)
		producedEvents = append(producedEvents, part.Contract.Produces.Events...)
	}
	return steps
}

func sameContractItem(a, b activities.ContractItem) bool {
	return a.ID > 0 && a.ID == b.ID || a.Name != "" && a.Name == b.Name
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
