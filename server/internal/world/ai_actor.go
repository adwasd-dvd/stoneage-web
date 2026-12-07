package world

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

const (
	aiActorIDBase = 500000000
	aiRoamLimit   = 2
	aiTickGap     = 800 * time.Millisecond
)

type aiActorProfile struct {
	key, role          string
	medic              bool
	char               store.Character
	entity             *entity
	owner              *entity
	nextStep           time.Time
	goal, tactic       string
	nextPlan, nextChat time.Time
	planning, chatting bool
}

type aiActorRoster struct {
	profiles []*aiActorProfile
	nextTick time.Time
	brain    *AIActorBrain
	training map[int][]data.EncountArea
}

type aiActorSave struct {
	store.Character
	Goal string `json:"aiGoal,omitempty"`
}

var aiActorTemplates = []struct {
	key, name, role string
	level, pet      int
	medic           bool
}{
	{"sprout", "石芽·AI", "新手向导", 1, 1, false},
	{"fern", "青蕨·AI", "护卫", 5, 2, false},
	{"shore", "听潮·AI", "随队医护", 12, 3, true},
	{"flint", "火石·AI", "前锋", 24, 4, false},
}

// LoadAIActors prepares a durable, line-specific roster before World.Run.
func (w *World) LoadAIActors(ctx context.Context, line int) error {
	if line < 1 || line > 100000 {
		return fmt.Errorf("invalid AI roster line %d", line)
	}
	roster := &aiActorRoster{training: make(map[int][]data.EncountArea)}
	if bd := w.game.Battle; bd != nil {
		for _, area := range bd.Areas {
			if area.ZOrder > 0 {
				roster.training[area.Floor] = append(roster.training[area.Floor], area)
			}
		}
	}
	for i, template := range aiActorTemplates {
		id := aiActorIDBase + line*len(aiActorTemplates) + i
		key := fmt.Sprintf("ai-player:v1:%d:%s", line, template.key)
		p := &aiActorProfile{key: key, role: template.role, medic: template.medic}
		saved, err := w.db.GetKV(ctx, key)
		if err != nil {
			return err
		}
		if saved != "" {
			var state aiActorSave
			if err := json.Unmarshal([]byte(saved), &state); err != nil {
				return fmt.Errorf("read AI profile %s: %w", template.key, err)
			}
			p.char, p.goal = state.Character, state.Goal
		} else {
			p.char = store.Character{Level: template.level, Sprite: data.PlayerSprites[i*4], HP: -1, MP: -1,
				Vital: 5 + template.level, Str: 5 + template.level, Tgh: 5 + template.level/2,
				Dex: 5 + template.level/2, Earth: 5, Water: 5, Elder: -1, Gold: 100}
			if bd := w.game.Battle; bd != nil {
				if enemy := bd.Enemies[template.pet]; enemy != nil && bd.Temps[enemy.TempNo] != nil {
					bag := parsePets(w.StarterPetBag(template.pet, int64(id)))
					bag.Battle = 0
					p.char.Pets = bag.String()
				}
			}
			// Use an ordinary starter weapon where it exists in this data set.
			inv := &inventory{}
			if def := w.game.Items[0]; def != nil && def.Type <= data.ItemBow {
				inv[data.SlotArm] = w.newItem(def)
			}
			if template.medic {
				var supply *data.ItemDef
				for _, def := range w.game.Items {
					if def.Cost > 0 && !def.DropAtLogout && !strings.HasPrefix(def.Name, "*") &&
						isBattleRecovery(def) && (supply == nil || def.Cost < supply.Cost ||
						def.Cost == supply.Cost && def.ID < supply.ID) {
						supply = def
					}
				}
				if supply != nil {
					for range 3 {
						w.addItem(inv, w.newItem(supply))
					}
				}
			}
			p.char.Items = inv.String()
		}
		p.char.ID, p.char.Name = int64(id), template.name
		roster.profiles = append(roster.profiles, p)
	}
	w.aiActors = roster
	return nil
}

func (w *World) saveAIActor(e *entity) {
	p := e.aiActor
	c := e.char
	c.Floor, c.X, c.Y, c.Dir = e.floor, e.x, e.y, e.dir
	c.Items, c.Pets = e.inv.String(), e.pets.String()
	p.char = c
	state := aiActorSave{Character: c, Goal: p.goal}
	w.enqueue(p.key, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		raw, err := json.Marshal(state)
		if err == nil {
			err = w.db.PutKV(ctx, p.key, string(raw))
		}
		if err != nil {
			w.log.Warn("保存 AI 玩家失败", "profile", p.key, "error", err)
		}
	})
}

func (w *World) spawnAIActor(p *aiActorProfile, near *entity, maxRadius int) *entity {
	id := int(p.char.ID)
	if p.entity != nil || w.players[id] != nil {
		return nil
	}
	var x, y int
	found := false
	for radius := maxRadius; radius >= 1 && !found; radius-- {
		for dy := -radius; dy <= radius && !found; dy++ {
			for dx := -radius; dx <= radius; dx++ {
				if max(abs(dx), abs(dy)) != radius || !w.aiWalkable(near.floor, near.x+dx, near.y+dy) {
					continue
				}
				x, y, found = near.x+dx, near.y+dy, true
				break
			}
		}
	}
	if !found {
		return nil
	}
	c := p.char
	e := &entity{aiActor: p, id: id, kind: "player", name: c.Name, sprite: c.Sprite,
		floor: near.floor, x: x, y: y, client: nopClient{}, char: c, visible: map[int]bool{},
		inv: parseInventory(c.Items), pets: parsePets(c.Pets), magic: parseMagic(c.Magic),
		addExp: parseAddExp(c.AddExp), book: parseAddressBook(""), fs: fsTell | fsTrade,
		stepTokens: StepBurst}
	e.sprite = w.equipSprite(e)
	if e.char.MP < 0 {
		_, e.char.MP = w.maxHPMP(e)
	}
	p.entity, w.players[id] = e, e
	w.setLuck(e)
	w.loginAttach(e)
	w.placeOnFloor(e, near.floor, x, y, e.dir)
	w.saveAIActor(e)
	return e
}

func (w *World) aiWalkable(floor, x, y int) bool {
	f := w.game.Floors[floor]
	if f == nil || !w.game.Tiles.Walkable(f, x, y) {
		return false
	}
	if _, warp := w.game.WarpAt(floor, x, y); warp {
		return false
	}
	for _, o := range w.floors[floor] {
		if o.x == x && o.y == y && !o.hidden() {
			return false
		}
	}
	return true
}

func (w *World) removeAIActor(p *aiActorProfile) {
	if e := p.entity; e != nil {
		w.leave(e)
	}
	p.entity, p.owner = nil, nil
	p.tactic, p.planning, p.chatting = "", false, false
}

func (w *World) companionCommand(player *entity, dismiss bool) {
	if w.aiActors == nil || player.aiActor != nil {
		w.sysMsg(player, "陪玩功能尚未开启。", colorRed)
		return
	}
	for _, p := range w.aiActors.profiles {
		if p.owner == player {
			if dismiss && !player.busy() && !p.entity.busy() {
				w.removeAIActor(p)
				w.sysMsg(player, "已解散陪玩。", colorYellow)
			} else {
				w.sysMsg(player, p.entity.name+" 正在陪你冒险。", colorYellow)
			}
			return
		}
	}
	if dismiss {
		w.sysMsg(player, "当前没有陪玩。", colorYellow)
		return
	}
	if player.busy() || player.isFollower() || noPartyFloor(player.floor) ||
		(player.party != nil && player.party.free() < 0) {
		w.sysMsg(player, "目前无法加入陪玩，请在可组队的区域留出一个空位。", colorRed)
		return
	}
	needsMedic := w.recoveryItemSlot(player.inv) < 0
	if player.party != nil {
		for _, member := range player.party.slots {
			if member != nil && w.recoveryItemSlot(member.inv) >= 0 {
				needsMedic = false
				break
			}
		}
	}
	var best *aiActorProfile
	bestScore := 0
	for _, p := range w.aiActors.profiles {
		if p.owner != nil || (p.entity != nil && (p.entity.busy() || p.entity.party != nil || chebyshev(p.entity, player) > 1)) {
			continue
		}
		level, items := p.char.Level, parseInventory(p.char.Items)
		if p.entity != nil {
			level, items = p.entity.char.Level, p.entity.inv
		}
		score := abs(level - player.char.Level)
		// Prefer medical supplies when the party is missing them and levels are close.
		if needsMedic && w.recoveryItemSlot(items) < 0 {
			score += 2
		}
		if best == nil || score < bestScore {
			best, bestScore = p, score
		}
	}
	if best == nil {
		w.sysMsg(player, "目前没有空闲的陪玩。", colorYellow)
		return
	}
	if best.entity == nil && w.spawnAIActor(best, player, 1) == nil {
		w.sysMsg(player, "附近没有可以集合的空位。", colorYellow)
		return
	}
	w.attachCompanion(player, best)
}

func (w *World) attachCompanion(player *entity, p *aiActorProfile) {
	w.joinPartyMain(p.entity, player)
	p.owner, p.tactic = player, "balanced"
	w.sysMsg(player, fmt.Sprintf("%s（%s，等级 %d）加入了你的队伍。", p.entity.name, p.role, p.entity.char.Level), colorYellow)
}

func (w *World) aiActorTell(player, actor *entity, text string, color int) {
	w.sysMsg(player, fmt.Sprintf("你告诉%s：%s", actor.name, text), color)
	if !w.modelAIActorTell(player, actor, text, color) {
		w.ruleAIActorReply(player, actor, text, color)
	}
}

func (w *World) ruleAIActorReply(player, actor *entity, text string, color int) {
	p := actor.aiActor
	var response string
	switch {
	case strings.Contains(text, "宠物"):
		if slot := actor.pets.Battle; slot >= 0 {
			pet := actor.pets.Pets[slot]
			response = fmt.Sprintf("我带着 %s，它现在 %d 级。", pet.Name, pet.Level)
		} else {
			response = "我现在没有带出战宠物。"
		}
	case p.owner == player:
		response = "我在队伍里。你往前走，我跟上。"
	default:
		response = fmt.Sprintf("我是%s，%d 级。想找人同行，可以用 /companion。", p.role, actor.char.Level)
	}
	w.sysMsg(player, fmt.Sprintf("%s告诉你：%s", actor.name, response), color)
}

func (w *World) tickAIActors() {
	roster := w.aiActors
	if roster == nil || w.now().Before(roster.nextTick) {
		return
	}
	now := w.now()
	roster.nextTick = now.Add(aiTickGap)
	var humans []int
	for id, e := range w.players {
		if e.aiActor == nil {
			humans = append(humans, id)
		}
	}
	slices.Sort(humans)
	rooms := map[*battleRoom]bool{}
	roamers := 0
	for _, p := range roster.profiles {
		e := p.entity
		if e == nil {
			continue
		}
		if e.trade != nil && !now.Before(e.trade.aiDeadline) {
			w.expireAITrade(e)
		}
		if p.owner != nil && (w.players[p.owner.id] != p.owner || e.party == nil || e.party != p.owner.party) {
			if !e.busy() {
				w.removeAIActor(p)
				continue
			}
		}
		if e.fight != nil {
			w.aiBattleCommands(e)
			rooms[e.fight.room] = true
		}
		if p.owner != nil {
			continue
		}
		var observer *entity
		for _, id := range humans {
			h := w.players[id]
			if chebyshev(e, h) <= ViewRadius && (observer == nil || chebyshev(e, h) < chebyshev(e, observer)) {
				observer = h
			}
		}
		if observer == nil && !e.busy() && e.party == nil {
			w.removeAIActor(p)
			continue
		}
		roamers++
		if observer != nil && !e.busy() && e.party == nil && !now.Before(p.nextStep) {
			w.planAIActor(e)
			w.roamAIActor(e, observer)
			p.nextStep = now.Add(2 * time.Second)
		}
	}
	for room := range rooms {
		if len(room.members) > 0 {
			w.tryResolve(room)
		}
	}
	if roamers >= aiRoamLimit {
		return
	}
	for _, id := range humans {
		h := w.players[id]
		if h.busy() || w.hasNearbyAI(h) {
			continue
		}
		for _, p := range roster.profiles {
			if p.entity == nil && w.spawnAIActor(p, h, 4) != nil {
				return
			}
		}
	}
}

func (w *World) hasNearbyAI(h *entity) bool {
	for _, p := range w.aiActors.profiles {
		if p.entity != nil && chebyshev(h, p.entity) <= ViewRadius {
			return true
		}
	}
	return false
}

func (w *World) roamAIActor(e, observer *entity) {
	maxHP, maxMP := w.maxHPMP(e)
	if e.char.HP >= 0 && (e.char.HP*4 < maxHP || (e.aiActor.goal == "rest" && e.char.HP < maxHP)) {
		// Spend this action resting after injuries instead of entering another encounter.
		e.char.HP, e.char.MP = min(maxHP, e.char.HP+max(1, maxHP/4)), maxMP
		if slot := e.pets.Battle; slot >= 0 {
			pet := e.pets.Pets[slot]
			pet.HP = max(1, pet.HP)
		}
		w.saveAIActor(e)
		return
	}
	if e.aiActor.goal == "rest" {
		e.aiActor.goal = "explore"
	}
	if w.shopAIActor(e) {
		return
	}
	if w.Rules.EncounterRate > 0 && (e.aiActor.goal == "train" || e.aiActor.goal == "" || w.aiActors.brain == nil) {
		if dir, ok := w.actorTrainingStep(e, observer); ok {
			w.movePlayer(e, e.x, e.y, dir)
			return
		}
	}
	start := w.rnd.IntN(len(MOVE))
	for i := range MOVE {
		dir := (start + i) % len(MOVE)
		x, y := e.x+MOVE[dir][0], e.y+MOVE[dir][1]
		if max(abs(x-observer.x), abs(y-observer.y)) <= 8 && w.aiWalkable(e.floor, x, y) {
			w.movePlayer(e, e.x, e.y, dir)
			return
		}
	}
}

func (w *World) aiBattleCommands(e *entity) {
	ft := e.fight
	if ft.rescuePending {
		return
	}
	player := ft.b.F[ft.slot]
	target := -1
	for _, f := range ft.b.F {
		if f.Alive() && f.Slot/battle.SideOffset != ft.slot/battle.SideOffset && (target < 0 || f.HP < ft.b.F[target].HP) {
			target = f.Slot
		}
	}
	p := e.aiActor
	if p.owner != nil && p.tactic == "focus" && p.owner.fight != nil && p.owner.fight.room == ft.room {
		if cmd := p.owner.fight.cmd; cmd != nil && cmd.Kind == battle.Attack &&
			cmd.Target >= 0 && cmd.Target < len(ft.b.F) && ft.b.F[cmd.Target].Alive() &&
			cmd.Target/battle.SideOffset != ft.slot/battle.SideOffset {
			target = cmd.Target
			for _, current := range []*battle.Command{ft.cmd, ft.petCmd} {
				if current != nil && current.Kind == battle.Attack {
					current.Target = target
				}
			}
		}
	}
	defend := p.owner != nil && p.tactic == "defend"
	if player.Alive() && ft.cmd == nil {
		command := battle.Command{Kind: battle.Attack, Target: target}
		if defend || target < 0 || (player.HP*4 < player.MaxHP && p.role == "护卫") {
			command = battle.Command{Kind: battle.Guard, Target: -1}
		}
		if p.owner != nil {
			if recovery := w.companionHealingCommand(e); recovery != nil {
				command = *recovery
			}
		}
		ft.cmd = &command
	}
	if pet := ft.b.F[ft.slot+5]; ft.pet >= 0 && pet.Alive() && ft.petCmd == nil {
		command := battle.Command{Kind: battle.Attack, Target: target}
		if target < 0 || defend {
			command = battle.Command{Kind: battle.Guard, Target: -1}
		}
		ft.petCmd = &command
	}
}
