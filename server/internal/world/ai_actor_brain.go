package world

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

const (
	aiPlanInterval = 90 * time.Second
	aiTalkInterval = 3 * time.Second
)

// AIActorPlanPrompt is shared by live planning and model comparisons.
const AIActorPlanPrompt = "你正在石器风格的村庄与野外扮演一名冒险者。按观察选择接下来一段时间的目标。返回一个 JSON 对象，goal 只能是 explore（探路）、train（找附近的遇敌区域练级）或 rest（原地休整）。耐久低于四分之一时先休整；状态良好且附近有遇敌区时可以练级。选择暂时可执行的目标。"

// AIActorTellPrompt describes the tactics available to the current speaker.
func AIActorTellPrompt(leader bool) string {
	prompt := "用简短中文扮演眼前这位冒险者。只说观察到的情况。输出 JSON 对象，reply 是台词。"
	if !leader {
		return prompt + "说话的人没有指挥权限，tactic 留空。"
	}
	return prompt + "这是你的队长。只有收到明确的战术要求才设置 tactic，允许 focus（跟随队长当前攻击的目标）、defend（自己和宠物防御）、support（有回复道具时优先照顾受伤队长）或 balanced（自由配合）。没道具时不要答应已经治疗。"
}

type AIActorBrain struct {
	model     DialogueModel
	decisions chan struct{}
	chats     chan struct{}
}

// NewActorBrain shares the configured model while giving background planning a
// separate budget from interactive dialogue. Reuse the brain across game lines.
func (d *AIDialogue) NewActorBrain() *AIActorBrain {
	return &AIActorBrain{model: d.model, decisions: make(chan struct{}, 1), chats: make(chan struct{}, 1)}
}

func (w *World) UseAIActorBrain(brain *AIActorBrain) {
	w.aiActors.brain = brain
}

type actorDecision struct {
	Goal   string `json:"goal"`
	Tactic string `json:"tactic"`
	Reply  string `json:"reply"`
}

type actorObservation struct {
	Name        string `json:"name"`
	Role        string `json:"role"`
	Map         string `json:"map"`
	Level       int    `json:"level"`
	Health      int    `json:"healthPercent"`
	Gold        int    `json:"gold"`
	Pet         string `json:"pet,omitempty"`
	Goal        string `json:"goal,omitempty"`
	Tactic      string `json:"tactic,omitempty"`
	Training    bool   `json:"trainingAreaNearby"`
	Companion   bool   `json:"companion"`
	CanHealAlly bool   `json:"canHealAlly"`
	Message     string `json:"message,omitempty"`
}

func (w *World) actorObservation(e *entity) actorObservation {
	p := e.aiActor
	hp, _ := w.maxHPMP(e)
	health := 100
	if e.char.HP >= 0 && hp > 0 {
		health = min(100, e.char.HP*100/hp)
	}
	o := actorObservation{Name: e.name, Role: p.role, Level: e.char.Level, Health: health, Gold: e.char.Gold,
		Goal: p.goal, Tactic: p.tactic, Companion: p.owner != nil}
	if floor := w.game.Floors[e.floor]; floor != nil {
		o.Map = floor.Name
	}
	for _, area := range w.aiActors.training[e.floor] {
		if w.Rules.EncounterRate > 0 && area.ProbMax > 0 && e.x+8 >= area.X1 && e.x-8 <= area.X2 && e.y+8 >= area.Y1 && e.y-8 <= area.Y2 {
			o.Training = true
			break
		}
	}
	if i := e.pets.Battle; i >= 0 && e.pets.Pets[i] != nil {
		o.Pet = fmt.Sprintf("%s（%d 级）", e.pets.Pets[i].Name, e.pets.Pets[i].Level)
	}
	o.CanHealAlly = w.recoveryItemSlot(e.inv) >= 0
	return o
}

func (w *World) planAIActor(e *entity) {
	p, brain := e.aiActor, w.aiActors.brain
	if brain == nil || p.planning || w.now().Before(p.nextPlan) {
		return
	}
	select {
	case brain.decisions <- struct{}{}:
	default:
		return
	}
	p.planning = true
	p.nextPlan = w.now().Add(aiPlanInterval)
	floor, input := e.floor, w.actorObservation(e)
	go func() {
		defer func() { <-brain.decisions }()
		d := w.askAIActor(brain, AIActorPlanPrompt, input)
		if w.aiContext.Err() != nil {
			return
		}
		w.post(func() {
			if p.entity != e {
				return
			}
			p.planning = false
			if p.owner != nil || e.floor != floor || e.busy() {
				return
			}
			switch d.Goal {
			case "explore", "train", "rest":
				p.goal = d.Goal
				w.saveAIActor(e)
			}
		})
	}()
}

func (w *World) askAIActor(brain *AIActorBrain, instructions string, input actorObservation) actorDecision {
	ctx, cancel := context.WithTimeout(w.aiContext, 12*time.Second)
	defer cancel()
	raw, _ := json.Marshal(input)
	result, err := brain.model.Reply(ctx, instructions, string(raw))
	var d actorDecision
	if err != nil || DecodeAIObject(result, &d) != nil {
		return actorDecision{}
	}
	return d
}

func (w *World) modelAIActorTell(player, actor *entity, message string, color int) bool {
	p := actor.aiActor
	brain := w.aiActors.brain
	if brain == nil || p.chatting || w.now().Before(p.nextChat) {
		return false
	}
	select {
	case brain.chats <- struct{}{}:
	default:
		return false
	}
	p.chatting = true
	p.nextChat = w.now().Add(aiTalkInterval)
	owner := p.owner
	input := w.actorObservation(actor)
	input.Message = message
	prompt := AIActorTellPrompt(owner == player)
	go func() {
		defer func() { <-brain.chats }()
		d := w.askAIActor(brain, prompt, input)
		if w.aiContext.Err() != nil {
			return
		}
		w.post(func() {
			if p.entity != actor {
				return
			}
			p.chatting = false
			if w.players[player.id] != player || p.owner != owner || chebyshev(player, actor) > ViewRadius {
				return
			}
			if owner == player {
				switch d.Tactic {
				case "focus", "defend", "support", "balanced":
					p.tactic = d.Tactic
				}
			}
			reply := []rune(strings.TrimSpace(d.Reply))
			if len(reply) == 0 {
				w.ruleAIActorReply(player, actor, message, color)
				return
			}
			w.sysMsg(player, fmt.Sprintf("%s告诉你：%s", actor.name, string(reply[:min(len(reply), MaxChatRunes)])), color)
		})
	}()
	return true
}

func isBattleRecovery(d *data.ItemDef) bool {
	return d != nil && d.UseFunc == "ITEM_useRecovery" && d.Field != 2 && strings.ContainsAny(d.Argument, "体全")
}

func (w *World) recoveryItemSlot(inv *inventory) int {
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if isBattleRecovery(w.itemDef(inv[i])) {
			return i
		}
	}
	return -1
}

func (w *World) companionHealingCommand(e *entity) *battle.Command {
	p := e.aiActor
	slot := w.recoveryItemSlot(e.inv)
	if slot < 0 || (p.tactic != "balanced" && p.tactic != "support") || e.party == nil {
		return nil
	}
	var target *battle.Fighter
	for _, member := range e.party.slots {
		if member == nil || member.fight == nil || member.fight.room != e.fight.room ||
			(p.tactic == "support" && member != p.owner) {
			continue
		}
		f := e.fight.b.F[member.fight.slot]
		if f.Alive() && f.HP*2 < f.MaxHP && (target == nil || f.HP*target.MaxHP < target.HP*f.MaxHP) {
			target = f
		}
	}
	def := w.itemDef(e.inv[slot])
	if target == nil || !itemTargetValid(def, target.Slot, e.fight.slot) {
		return nil
	}
	return &battle.Command{Kind: battle.UseItem, Target: target.Slot, ItemSlot: slot,
		ItemFunc: def.UseFunc, ItemArg: def.Argument, ItemName: def.Name}
}

func (w *World) actorTrainingStep(e, observer *entity) (int, bool) {
	areas := w.aiActors.training[e.floor]
	if len(areas) == 0 {
		return 0, false
	}
	type node struct{ x, y, first, depth int }
	queue := []node{{x: e.x, y: e.y, first: -1}}
	visited := map[[2]int]bool{{e.x, e.y}: true}
	for i := 0; i < len(queue); i++ {
		c := queue[i]
		if c.first >= 0 {
			for _, a := range areas {
				if a.ProbMax > 0 && c.x >= a.X1 && c.x <= a.X2 && c.y >= a.Y1 && c.y <= a.Y2 {
					return c.first, true
				}
			}
		}
		if c.depth >= 6 {
			continue
		}
		for d, offset := range MOVE {
			x, y := c.x+offset[0], c.y+offset[1]
			point := [2]int{x, y}
			if visited[point] || max(abs(x-observer.x), abs(y-observer.y)) > 8 || !w.aiWalkable(e.floor, x, y) {
				continue
			}
			visited[point] = true
			first := d
			if c.first >= 0 {
				first = c.first
			}
			queue = append(queue, node{x, y, first, c.depth + 1})
		}
	}
	return 0, false
}
