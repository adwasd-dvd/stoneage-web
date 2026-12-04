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
	aiTickGap     = 800 * time.Millisecond
)

type aiActorProfile struct {
	key, role          string
	medic              bool
	char               store.Character
	entity             *entity
	petFollower        *entity
	petCareInitialized bool
	owner              *entity
	nextStep           time.Time
	goal, tactic       string
	nextPlan, nextChat time.Time
	planning, chatting bool
	modelCalls         [3]time.Time
	resident           *aiResident
}

type aiActorRoster struct {
	profiles    []*aiActorProfile
	nextTick    time.Time
	brain       *AIActorBrain
	training    map[int][]data.EncountArea
	routeSearch aiRouteSearch
}

type aiActorSave struct {
	store.Character
	Goal               string `json:"aiGoal,omitempty"`
	Returning          bool   `json:"aiReturning,omitempty"`
	TrainingSteps      int    `json:"aiTrainingSteps,omitempty"`
	Resupplied         bool   `json:"aiResupplied,omitempty"`
	Defeats            int    `json:"aiDefeats,omitempty"`
	ClinicVisited      bool   `json:"aiClinicVisited,omitempty"`
	AlternateSpot      bool   `json:"aiAlternateSpot,omitempty"`
	PetCareInitialized bool   `json:"aiPetCareInitialized,omitempty"`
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
	{"reef", "礁芽·AI", "渔村练级者", 1, 1, false},
	{"tide", "汐禾·AI", "渔村行旅医护", 3, 2, true},
	{"shell", "拾贝·AI", "渔村拾贝人", 2, 3, false},
	{"seabreeze", "海风·AI", "渔村练级者", 4, 4, false},
	{"float", "浮子·AI", "渔村行旅医护", 3, 1, true},
	{"shoal", "浅滩·AI", "渔村练级者", 1, 2, false},
	{"sail", "纸帆·AI", "渔村见习航手", 2, 1, false},
	{"sandbar", "沙洲·AI", "渔村练级者", 5, 4, false},
	{"rope", "小索·AI", "渔村练级者", 2, 2, false},
	{"reed", "苇青·AI", "渔村行旅医护", 3, 3, true},
	{"cloud", "潮云·AI", "渔村练级者", 3, 4, false},
	{"moon", "湾月·AI", "渔村练级者", 2, 1, false},
	{"farshore", "远岸·AI", "渔村练级者", 4, 2, false},
	{"light", "岸灯·AI", "渔村行旅医护", 4, 3, true},
	{"brine", "盐花·AI", "渔村练级者", 1, 1, false},
	{"anchor", "铁锚·AI", "渔村练级者", 5, 4, false},
	{"samugir-maple", "枫梢·AI", "萨姆吉尔练级者", 2, 1, false},
	{"samugir-wood", "青木·AI", "萨姆吉尔行旅医护", 4, 2, true},
}

const (
	aiCompanionProfiles = 4 // Keep the original four profiles' IDs stable.
	DefaultAIResidents  = 8
	MaxAIResidents      = 16
)

// LoadAIActors prepares a durable, line-specific roster before World.Run.
func (w *World) LoadAIActors(ctx context.Context, line, residents int) error {
	if line < 1 || line > 100000 {
		return fmt.Errorf("invalid AI roster line %d", line)
	}
	if residents < 0 || residents > MaxAIResidents {
		return fmt.Errorf("AI residents must be between 0 and %d", MaxAIResidents)
	}
	roster := &aiActorRoster{training: make(map[int][]data.EncountArea)}
	if bd := w.game.Battle; bd != nil {
		for _, area := range bd.Areas {
			if area.ZOrder > 0 {
				roster.training[area.Floor] = append(roster.training[area.Floor], area)
			}
		}
	}
	var medicine *data.ItemDef
	for _, def := range w.game.Items {
		if def.Cost > 0 && !def.DropAtLogout && !strings.HasPrefix(def.Name, "*") && isBattleRecovery(def) &&
			(medicine == nil || def.Cost < medicine.Cost || (def.Cost == medicine.Cost && def.ID < medicine.ID)) {
			medicine = def
		}
	}
	for slot := range aiCompanionProfiles + residents {
		i := slot
		// Place two new Samugir residents early in the selectable roster while
		// keeping the previous template indices and saved character IDs stable.
		switch {
		case slot == aiCompanionProfiles+6 || slot == aiCompanionProfiles+7:
			i += 10
		case slot >= aiCompanionProfiles+8:
			i -= 2
		}
		template := aiActorTemplates[i]
		id := aiActorIDBase + line*aiCompanionProfiles + i
		key := fmt.Sprintf("ai-player:v1:%d:%s", line, template.key)
		p := &aiActorProfile{key: key, role: template.role, medic: template.medic}
		if i >= aiCompanionProfiles {
			index := i - aiCompanionProfiles
			id = aiActorIDBase + 500000 + line*8 + index
			if index >= 16 {
				id = aiActorIDBase + 2400000 + (line-1)*2 + (index - 16)
			} else if index >= 8 {
				id = aiActorIDBase + 1500000 + (line-1)*8 + (index - 8)
			}
			order := slot - aiCompanionProfiles
			p.resident = newAIResident(order)
			if order >= 2 {
				p.nextStep = w.now().Add(time.Duration(order) * 2400 * time.Millisecond)
			}
		}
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
			p.petCareInitialized = state.PetCareInitialized
			if p.resident != nil {
				p.resident.returning, p.resident.trainingSteps = state.Returning, state.TrainingSteps
				p.resident.resupplied = state.Resupplied
				p.resident.defeats = state.Defeats
				p.resident.clinicVisited, p.resident.alternateSpot = state.ClinicVisited, state.AlternateSpot
			}
		} else {
			p.char = store.Character{Level: template.level, Sprite: data.PlayerSprites[(i*4)%len(data.PlayerSprites)], HP: -1, MP: -1,
				Vital: 5 + template.level, Str: 5 + template.level, Tgh: 5 + template.level/2,
				Dex: 5 + template.level/2, Earth: 5, Water: 5, Elder: -1, Gold: 100}
			// Use an ordinary starter weapon where it exists in this data set.
			inv := &inventory{}
			if def := w.game.Items[0]; def != nil && def.Type <= data.ItemBow {
				inv[data.SlotArm] = w.newItem(def)
			}
			if template.medic && medicine != nil {
				for range 3 {
					w.addItem(inv, w.newItem(medicine))
				}
			}
			p.char.Items = inv.String()
			if p.resident != nil {
				p.char.Hometown = 1
				if i >= aiCompanionProfiles+16 {
					p.char.Hometown = 0
				}
				p.char.Earth, p.char.Water = 10, 0
				p.char.Tgh, p.char.Dex = 10+template.level, 10+template.level
			}
		}
		if p.resident != nil && p.char.Hometown == 0 {
			p.resident.circuit = &samugirCircuit
		}
		p.char.ID, p.char.Name = int64(id), template.name
		bag := parsePets(p.char.Pets)
		if bd := w.game.Battle; bag.freeCount() == PetSlots && bd != nil {
			if enemy := bd.Enemies[template.pet]; enemy != nil && bd.Temps[enemy.TempNo] != nil {
				bag = parsePets(w.StarterPetBag(template.pet, p.char.ID))
			}
		}
		if !p.petCareInitialized {
			withMount := template.key == "reef" || template.key == "samugir-maple" || template.key == "flint"
			w.initializeAIActorPetCare(p, bag, withMount)
		}
		chooseAIActorBattlePet(bag)
		p.char.Pets = bag.String()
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
	state := aiActorSave{Character: c, Goal: p.goal, PetCareInitialized: p.petCareInitialized}
	if p.resident != nil {
		state.Returning, state.TrainingSteps = p.resident.returning, p.resident.trainingSteps
		state.Resupplied = p.resident.resupplied
		state.Defeats = p.resident.defeats
		state.ClinicVisited, state.AlternateSpot = p.resident.clinicVisited, p.resident.alternateSpot
	}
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
	return w.placeAIActor(p, near.floor, x, y)
}

func (w *World) placeAIActor(p *aiActorProfile, floor, x, y int) *entity {
	id := int(p.char.ID)
	if p.entity != nil || w.players[id] != nil {
		return nil
	}
	c := p.char
	e := &entity{aiActor: p, id: id, kind: "player", name: c.Name, sprite: c.Sprite,
		floor: floor, x: x, y: y, dir: c.Dir, client: nopClient{}, char: c, visible: map[int]bool{},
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
	w.placeOnFloor(e, floor, x, y, e.dir)
	w.maintainAIActorMount(e)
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
		if o.x == x && o.y == y && !o.hidden() && !o.isAIActorPet() {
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

func (w *World) releaseCompanion(p *aiActorProfile) {
	if p.resident == nil {
		w.removeAIActor(p)
		return
	}
	if p.entity.party != nil {
		w.leaveParty(p.entity, true)
	}
	p.owner, p.tactic = nil, ""
	p.resident.path = nil
	w.saveAIActor(p.entity)
}

func (w *World) companionCommand(player *entity, dismiss bool) {
	if w.aiActors == nil || player.aiActor != nil {
		w.sysMsg(player, "陪玩功能尚未开启。", colorRed)
		return
	}
	for _, p := range w.aiActors.profiles {
		if p.owner == player {
			if dismiss && !player.busy() && !p.entity.busy() {
				w.releaseCompanion(p)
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
		if p.owner != nil || (p.resident != nil && p.entity == nil) ||
			(p.entity != nil && (p.entity.busy() || p.entity.party != nil || chebyshev(p.entity, player) > 1)) {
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
	rooms := map[*battleRoom]bool{}
	for _, p := range roster.profiles {
		e := p.entity
		if e == nil {
			if p.resident != nil && !now.Before(p.nextStep) {
				w.startAIResident(p)
			}
			continue
		}
		if e.trade != nil && !now.Before(e.trade.aiDeadline) {
			w.expireAITrade(e)
		}
		if p.owner != nil && (w.players[p.owner.id] != p.owner || e.party == nil || e.party != p.owner.party) && !e.busy() {
			w.releaseCompanion(p)
			continue
		}
		if e.fight != nil {
			w.aiBattleCommands(e)
			rooms[e.fight.room] = true
			continue
		}
		if p.resident != nil && p.owner == nil && !e.busy() && e.party == nil && !now.Before(p.nextStep) {
			p.nextStep = now.Add(1600 * time.Millisecond)
			w.maintainAIActorMount(e)
			w.stepAIResident(e)
		}
	}
	for room := range rooms {
		if len(room.members) > 0 {
			w.tryResolve(room)
		}
	}
}

func (w *World) tendAIActor(e *entity) bool {
	maxHP, maxMP := w.maxHPMP(e)
	if e.char.HP >= 0 && (e.char.HP*4 < maxHP || (e.aiActor.goal == "rest" && e.char.HP < maxHP)) {
		// Spend this action resting after injuries instead of entering another encounter.
		e.char.HP, e.char.MP = min(maxHP, e.char.HP+max(1, maxHP/4)), maxMP
		if slot := e.pets.Battle; slot >= 0 {
			pet := e.pets.Pets[slot]
			pet.HP = max(1, pet.HP)
		}
		w.saveAIActor(e)
		return true
	}
	if e.aiActor.goal == "rest" {
		e.aiActor.goal = "explore"
	}
	return w.shopAIActor(e)
}

func (w *World) roamAIActor(e *entity) {
	if w.tendAIActor(e) {
		return
	}
	if w.Rules.EncounterRate > 0 && (e.aiActor.goal == "train" || e.aiActor.goal == "" || w.aiActors.brain == nil) {
		if dir, ok := w.actorTrainingStep(e); ok {
			w.movePlayer(e, e.x, e.y, dir)
			return
		}
	}
	start := w.rnd.IntN(len(MOVE))
	for i := range MOVE {
		dir := (start + i) % len(MOVE)
		x, y := e.x+MOVE[dir][0], e.y+MOVE[dir][1]
		if w.aiWalkable(e.floor, x, y) {
			w.movePlayer(e, e.x, e.y, dir)
			return
		}
	}
}

func (w *World) aiBattleCommands(e *entity) {
	ft := e.fight
	player := ft.b.F[ft.slot]
	target := -1
	enemies := 0
	for _, f := range ft.b.F {
		if f.Alive() && f.Slot/battle.SideOffset != ft.slot/battle.SideOffset {
			enemies++
			if target < 0 || f.HP < ft.b.F[target].HP {
				target = f.Slot
			}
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
		} else if p.resident != nil {
			if recovery := w.residentBattleRecovery(e, player); recovery != nil {
				command = *recovery
			} else if p.resident.returning && player.HP*10 < player.MaxHP*3 && !e.fight.room.pvp &&
				!slices.Contains(w.Rules.NoEscapeFloors, e.floor) {
				command = battle.Command{Kind: battle.Escape, Target: -1}
			} else if target >= 0 && !p.resident.returning {
				if magic := w.residentBattleMagic(e, player, target, enemies); magic != nil {
					command = *magic
				}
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
