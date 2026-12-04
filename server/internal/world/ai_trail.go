package world

import (
	"errors"
	"fmt"
	"strings"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

const (
	trailMenuSeq      = 91101
	trailAcceptSeq    = 91102
	trailChallengeSeq = 91103
	trailBarterSeq    = 91104
	trailActive       = 1
	trailComplete     = 2
)

type aiTrail struct {
	guard  *entity
	policy AIPassPolicy
}

const (
	trailName          = "巡路员阿砾"
	trailHealingSupply = 1500 // 萨姆吉尔商店的耐久力回复药
	trailEnergySupply  = 1510 // 萨姆吉尔商店的气力回复药
)

// InstallAITrail adds the development scenario before World.Run.
func (w *World) InstallAITrail() error {
	h := data.Hometowns[0]
	var dest [3]int
	bestDistance := 1 << 30
	for _, warp := range w.game.Warps[h.Floor] {
		floor := w.game.Floors[warp.ToFloor]
		if warp.Free != "" || warp.ToFloor == h.Floor || floor == nil ||
			!w.game.Tiles.Walkable(floor, warp.ToX, warp.ToY) {
			continue
		}
		point := [3]int{warp.ToFloor, warp.ToX, warp.ToY}
		distance := max(abs(warp.X-h.X), abs(warp.Y-h.Y))
		if distance < bestDistance || (distance == bestDistance && pointLess(point, dest)) {
			dest, bestDistance = point, distance
		}
	}
	if dest[0] == 0 || w.game.Battle == nil || w.game.Battle.Enemies[1] == nil ||
		w.game.Battle.Temps[w.game.Battle.Enemies[1].TempNo] == nil {
		return errors.New("trail trial has no safe destination or training opponent")
	}
	var supply *data.ItemDef
	for _, item := range w.game.Items {
		if item.ID > 0 && item.UseFunc == "ITEM_useRecovery" && strings.Contains(item.Argument, "体") &&
			item.Cost > 0 && !item.DropAtLogout && !strings.HasPrefix(item.Name, "*") &&
			(supply == nil || item.Cost < supply.Cost || item.Cost == supply.Cost && item.ID < supply.ID) {
			supply = item
		}
	}
	if supply == nil {
		return errors.New("trail trial has no recovery supply to barter")
	}
	var guard *entity
	for _, step := range MOVE {
		x, y := h.X+step[0], h.Y+step[1]
		if w.aiWalkable(h.Floor, x, y) {
			def := &data.NPC{Name: trailName, Floor: h.Floor, X: x, Y: y, Function: "TownPeople", Sprite: data.PlayerSprites[8]}
			guard = &entity{id: 8900100, kind: "npc", name: def.Name, sprite: def.Sprite, floor: h.Floor, x: x, y: y, npc: def}
			break
		}
	}
	if guard == nil {
		return errors.New("trail trial has no available guard placement")
	}
	policy := AIPassPolicy{Gold: 10, ItemID: supply.ID, ItemCount: 1, To: dest}
	if medicine := w.game.Items[trailHealingSupply]; medicine != nil && medicine.ID != supply.ID {
		policy.ItemID = medicine.ID
		// Characters who accepted before the supply change still have a usable payment.
		policy.Items = append(policy.Items, AIPassItem{ItemID: supply.ID, Count: 1})
	}
	if medicine := w.game.Items[trailEnergySupply]; medicine != nil && medicine.ID != policy.ItemID && medicine.ID != supply.ID {
		policy.Items = append([]AIPassItem{{ItemID: medicine.ID, Count: 1}}, policy.Items...)
	}
	w.aiTrail = &aiTrail{guard: guard, policy: policy}
	w.addToFloor(guard)
	if len(w.aiDialogues) > 0 {
		base := w.aiDialogues[0]
		d := NewAIDialogue(base.model, guard.floor, guard.name,
			"你是巡路员阿砾，在萨姆吉尔帮初来者试走从村长家到村里的路。你的短委托叫巡路试行。旅人可以从原生菜单接受任务，接受时发一件应急补给。登记后可以挑战练习对手，也可以商量用石币或补给换取免战通行。你只负责这条练习路线；其他洞窟和主线任务不由你通行。")
		d.profileID, d.placement, d.role, d.slots = "trail-guard", guard.npc, "实在的巡路员", base.slots
		w.aiDialogues = append(append([]*AIDialogue(nil), w.aiDialogues...), d)
	}
	return nil
}

func pointLess(a, b [3]int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

func (w *World) isAITrailGuard(n *entity) bool {
	return n != nil && w.aiTrail != nil && w.aiTrail.guard == n
}

func (w *World) trailMenu(p, guard *entity) {
	w.face(p, guard)
	lines := "2\n巡路试行\n\n"
	switch p.char.TrailPermit {
	case trailActive:
		lines += fmt.Sprintf("挑战练习对手\n支付 %d 石币免战\n用物品换通行", w.aiTrail.policy.Gold)
	case trailComplete:
		lines += "再次前往村里"
	default:
		lines += "接下巡路委托"
	}
	if w.aiProfile(guard) != nil {
		lines += "\n自由交谈"
	}
	w.sendWindow(p, guard, "select", BtnCancel, trailMenuSeq, lines)
}

func (w *World) trailWindowReply(p, guard *entity, win *npcWindow, button int, choice string) bool {
	switch win.seq {
	case trailMenuSeq, trailAcceptSeq, trailChallengeSeq, trailBarterSeq:
	default:
		return false
	}
	if !w.isAITrailGuard(guard) || !nearDialogueNPC(p, guard) || p.busy() {
		return true
	}
	switch win.seq {
	case trailMenuSeq:
		if button != 0 {
			return true
		}
		w.chooseTrailOption(p, guard, choice)
	case trailAcceptSeq:
		if button == BtnYes && p.char.TrailPermit == 0 {
			supply := w.game.Items[w.aiTrail.policy.ItemID]
			if w.addItem(p.inv, w.newItem(supply)) < 0 {
				w.sysMsg(p, "请先给应急补给留出一个道具格。", colorYellow)
				return true
			}
			p.char.TrailPermit = trailActive
			w.itemsChanged(p)
			w.sysMsg(p, "已接下巡路试行。领取："+supply.Name+"。", colorYellow)
			w.trailMenu(p, guard)
		}
	case trailChallengeSeq:
		if button == BtnYes && p.char.TrailPermit == trailActive && trailCanFight(p) {
			w.startTrailChallenge(p, guard)
		}
	case trailBarterSeq:
		if button == BtnCancel {
			w.trailMenu(p, guard)
			return true
		}
		index := data.Atoi(choice) - 1
		if button == 0 && p.party == nil && index >= 0 && index < len(win.ids) {
			if offer, text := w.quoteAIOffer(p, guard, aiDecision{Action: "passItem", ItemID: win.ids[index]}); offer != nil {
				w.presentAIOffer(p, guard, offer, text)
			}
		}
	}
	return true
}

func (w *World) chooseTrailOption(p, guard *entity, choice string) {
	chatChoice := "2"
	if p.char.TrailPermit == trailActive {
		chatChoice = "4"
	}
	if choice == chatChoice && w.aiProfile(guard) != nil && !w.now().Before(p.muteUntil) {
		w.sendWindow(p, guard, "wideinput", BtnOK|BtnCancel, aiPromptSeq, trailName+"\n有什么我能帮上忙的？")
		return
	}
	if p.party != nil && !(choice == "1" && p.char.TrailPermit == trailActive && trailCanFight(p)) {
		w.sysMsg(p, "登记、付费和再次通行请独行。挑战可以带你召唤的陪玩。", colorYellow)
		return
	}
	switch {
	case choice == "1" && p.char.TrailPermit == 0:
		w.sendWindow(p, guard, "message", BtnYesNo, trailAcceptSeq, "接下巡路试行？\n我会给你一件应急补给。")
	case choice == "1" && p.char.TrailPermit == trailComplete:
		w.warpTrail(p)
	case choice == "1" && p.char.TrailPermit == trailActive:
		w.sendWindow(p, guard, "message", BtnYesNo, trailChallengeSeq, "接受练习对手的挑战？")
	case choice == "2" && p.char.TrailPermit == trailActive:
		if offer, text := w.quoteAIOffer(p, guard, aiDecision{Action: "passGold"}); offer != nil {
			w.presentAIOffer(p, guard, offer, text)
		}
	case choice == "3" && p.char.TrailPermit == trailActive:
		w.trailBarterMenu(p, guard)
	}
}

func (w *World) trailBarterMenu(p, guard *entity) {
	var lines strings.Builder
	lines.WriteString("2\n你想用什么换取通行？\n\n")
	var ids []int
	for _, payment := range w.aiTrail.policy.itemPayments() {
		if item := w.game.Items[payment.ItemID]; item != nil {
			fmt.Fprintf(&lines, "交出 %d 个%s\n", payment.Count, item.Name)
			ids = append(ids, payment.ItemID)
		}
	}
	w.sendWindow(p, guard, "select", BtnCancel, trailBarterSeq, strings.TrimSuffix(lines.String(), "\n"))
	p.window.ids = ids
}

func trailCanFight(p *entity) bool {
	if p.party == nil {
		return true
	}
	if !p.isLeader() {
		return false
	}
	for _, member := range p.party.slots[1:] {
		if member != nil && (member.aiActor == nil || member.aiActor.owner != p) {
			return false
		}
	}
	return true
}

func (w *World) startTrailChallenge(p, guard *entity) {
	bd := w.game.Battle
	enemy := bd.Enemies[1]
	spec := battle.EnemySpec{Enemy: enemy, Temp: bd.Temps[enemy.TempNo], Level: 1}
	foe := battle.NewEnemy(spec, battle.EnemySlot(0), bd.Skills, w.rnd)
	foe.Name, foe.Exp, foe.Drops = "巡路练习对手", 0, nil
	w.startBattleWith(p, []*battle.Fighter{foe}, guard, func(result string, _ []*entity) {
		if result == "win" && p.char.TrailPermit == trailActive {
			p.char.TrailPermit = trailComplete
			w.saveProgress(p)
			w.warpTrail(p)
			w.sysMsg(p, "巡路试行已经完成。", colorYellow)
		}
	})
	if p.fight != nil {
		p.fight.b.CanCapture = func(_, _ *battle.Fighter) bool { return false }
	}
}

func (w *World) warpTrail(p *entity) {
	d := w.aiTrail.policy.To
	w.warpTo(p, d[0], d[1], d[2])
}

func (w *World) trailFacts(p *entity) string {
	switch p.char.TrailPermit {
	case trailActive:
		return "玩家已接下巡路试行，尚未通过。"
	case trailComplete:
		return "玩家已经完成巡路试行，可以通过原有选项再次进入村里，无需付款。"
	default:
		return fmt.Sprintf("玩家还未登记巡路试行。要参加巡路或商量通行时，才提醒从原生菜单登记；登记会另发一件%s。申请免费新人补给和巡路委托独立。", w.game.Items[w.aiTrail.policy.ItemID].Name)
	}
}

func (w *World) trailAidItem(p, n *entity, id int) *data.ItemDef {
	if !w.isAITrailGuard(n) || p.char.AITrailAidClaimed || p.char.Level > 5 || p.char.Trans != 0 {
		return nil
	}
	switch id {
	case trailHealingSupply, trailEnergySupply:
		return w.game.Items[id]
	default:
		return nil
	}
}

func trailAidUnavailable(p *entity) string {
	switch {
	case p.char.AITrailAidClaimed:
		return "我已经给过你一份免费新人补给。这份补给每个角色只能领一次。"
	case p.char.Level > 5 || p.char.Trans != 0:
		return "这份免费补给留给 5 级以内、还没转生的新人。我可以继续帮你指路。"
	default:
		return "我手头能送的是耐久力回复药或气力回复药。你需要哪一种？"
	}
}

func (w *World) trailAidContext(p, n *entity) string {
	c := p.char
	maxHP, maxMP := w.maxHPMP(p)
	hp := c.HP
	if hp < 0 || hp > maxHP {
		hp = maxHP
	}
	var facts strings.Builder
	fmt.Fprintf(&facts, "\n玩家游戏状态：等级 %d，体力 %d，腕力 %d，耐力 %d，速度 %d，运气 %d（1 到 5，0 为未知），耐久 %d/%d，气力 %d/%d，石币 %d，地水火风属性 %d/%d/%d/%d。\n",
		c.Level, c.Vital, c.Str, c.Tgh, c.Dex, c.Luck, hp, maxHP, min(c.MP, maxMP), maxMP, c.Gold, c.Earth, c.Water, c.Fire, c.Wind)
	if c.AITrailAidClaimed || c.Level > 5 || c.Trans != 0 {
		facts.WriteString(trailAidUnavailable(p) + " 告诉玩家原因，并继续提供建议。\n")
		return facts.String()
	}
	for _, id := range []int{trailHealingSupply, trailEnergySupply} {
		if item := w.trailAidItem(p, n, id); item != nil {
			fmt.Fprintf(&facts, "可免费送一件%s（giftAid 的 itemId=%d，玩家现有 %d 件）。\n", item.Name, id, w.countItem(p, id))
		}
	}
	return facts.String()
}
