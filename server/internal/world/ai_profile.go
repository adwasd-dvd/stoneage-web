package world

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"

	"sa/server/internal/data"
)

type AINPCProfile struct {
	ID     string        `json:"id"`
	Floor  int           `json:"floor"`
	Name   string        `json:"name"`
	At     *[2]int       `json:"at,omitempty"`
	Role   string        `json:"role"`
	Facts  []string      `json:"facts"`
	Lore   []AILoreFact  `json:"lore,omitempty"`
	Offers AIOfferPolicy `json:"offers,omitempty"`
}

type AILoreFact struct {
	Text          string `json:"text"`
	Event         int    `json:"event"`
	Phase         string `json:"phase"`
	Source        string `json:"source,omitempty"`
	RequiresItems []int  `json:"requiresItems,omitempty"`
	MissingItems  []int  `json:"missingItems,omitempty"`
}

// NewAICatalog binds the authored profiles to known NPC placements. All actors
// share the same inference limit even when several NPCs or worlds are active.
func NewAICatalog(model DialogueModel, game *data.Game, profiles []AINPCProfile) ([]*AIDialogue, error) {
	if model == nil || len(profiles) == 0 || len(profiles) > 128 {
		return nil, errors.New("AI profiles: expected a model and 1–128 profiles")
	}
	slots := make(chan struct{}, 2)
	used := map[string]bool{}
	bound := map[*data.NPC]bool{}
	result := make([]*AIDialogue, 0, len(profiles))
	for _, p := range profiles {
		p.ID, p.Name, p.Role = strings.TrimSpace(p.ID), strings.TrimSpace(p.Name), strings.TrimSpace(p.Role)
		if len(p.ID) == 0 || len(p.ID) > 80 || used[p.ID] || p.Name == "" || p.Role == "" ||
			len(p.Role) > 300 || len(p.Facts) == 0 || len(p.Lore) > 32 {
			return nil, fmt.Errorf("invalid or duplicate AI profile %q", p.ID)
		}
		used[p.ID] = true
		var npc *data.NPC
		for i := range game.NPCs[p.Floor] {
			n := &game.NPCs[p.Floor][i]
			if n.Name != p.Name || n.Function == "" || (p.At != nil && *p.At != [2]int{n.X, n.Y}) {
				continue
			}
			if npc != nil {
				return nil, fmt.Errorf("AI profile %q matches more than one NPC; specify its original placement", p.ID)
			}
			npc = n
		}
		if npc == nil || bound[npc] {
			return nil, fmt.Errorf("AI profile %q must match one previously unassigned NPC", p.ID)
		}
		bound[npc] = true
		facts := strings.TrimSpace(strings.Join(p.Facts, "\n"))
		if facts == "" || len(facts) > 5500 {
			return nil, fmt.Errorf("AI profile %q needs 1–5500 bytes of role facts", p.ID)
		}
		contextBytes := len(facts)
		for _, f := range p.Lore {
			contextBytes += len(f.Text)
			if len(strings.TrimSpace(f.Text)) == 0 || contextBytes > 12000 || f.Event < 0 ||
				f.Event >= maxEventFlag || (f.Phase != "active" && f.Phase != "completed") ||
				!validLoreItems(game, f) {
				return nil, fmt.Errorf("AI profile %q has invalid quest lore", p.ID)
			}
		}
		if p.Offers.Bulk != nil && !ordinaryAIShop(&entity{npc: npc}) {
			return nil, fmt.Errorf("AI profile %q enables bulk purchasing for a special or non-shop NPC", p.ID)
		}
		if p.Offers.Pass != nil && npc.Function != "NPCEnemy" {
			return nil, fmt.Errorf("AI profile %q enables passage for a non-guard NPC", p.ID)
		}
		d := NewAIDialogue(model, p.Floor, p.Name, facts)
		d.profileID, d.placement, d.role, d.lore, d.slots = p.ID, npc, p.Role, p.Lore, slots
		if err := d.SetOfferPolicy(p.Offers); err != nil {
			return nil, fmt.Errorf("AI profile %q: %w", p.ID, err)
		}
		result = append(result, d)
	}
	return result, nil
}

func validLoreItems(game *data.Game, fact AILoreFact) bool {
	if len(fact.RequiresItems)+len(fact.MissingItems) > 8 {
		return false
	}
	for _, id := range fact.RequiresItems {
		if game.Items[id] == nil || slices.Contains(fact.MissingItems, id) {
			return false
		}
	}
	for _, id := range fact.MissingItems {
		if game.Items[id] == nil {
			return false
		}
	}
	return true
}

func (w *World) aiProfile(n *entity) *AIDialogue {
	if n == nil || n.npc == nil {
		return nil
	}
	for _, d := range w.aiDialogues {
		if d != nil && n.name == d.name && n.floor == d.floor &&
			(d.placement == nil || n.npc == d.placement) {
			return d
		}
	}
	return nil
}

func (d *AIDialogue) visibleFacts(w *World, p, n *entity) (string, []string) {
	var b strings.Builder
	var visible []string
	if d.role != "" {
		fmt.Fprintf(&b, "身份：%s。\n", d.role)
	}
	if floor := w.game.Floors[n.floor]; floor != nil {
		fmt.Fprintf(&b, "交谈地点：%s。\n", floor.Name)
	}
	period := [...]string{"夜间", "早晨", "白昼", "傍晚"}[lsSection(w.saHour())]
	fmt.Fprintf(&b, "收到提问时是游戏里的%s，旅人等级 %d。\n", period, p.char.Level)
	if size := w.partySize(p); size > 0 {
		fmt.Fprintf(&b, "旅人和队友共 %d 人。\n", size)
	} else {
		b.WriteString("旅人当前独行。\n")
	}
	if p.pets != nil {
		if slot := p.pets.Battle; slot >= 0 && slot < len(p.pets.Pets) && p.pets.Pets[slot] != nil {
			b.WriteString("旅人已经设置了出战宠物。\n")
		} else {
			b.WriteString("旅人当前没有设置出战宠物。\n")
		}
	}
	b.WriteString(d.facts)
	for _, fact := range d.lore {
		completed := p.eventDone(fact.Event)
		if fact.Phase == "completed" && !completed || fact.Phase == "active" && (completed || !p.eventNow(fact.Event)) {
			continue
		}
		if slices.ContainsFunc(fact.RequiresItems, func(id int) bool { return w.countItem(p, id) == 0 }) ||
			slices.ContainsFunc(fact.MissingItems, func(id int) bool { return w.countItem(p, id) > 0 }) {
			continue
		}
		b.WriteString("\n")
		b.WriteString(fact.Text)
		key := sha256.Sum256([]byte(fmt.Sprintf("%d:%s:%s", fact.Event, fact.Phase, fact.Text)))
		visible = append(visible, fmt.Sprintf("%x", key))
	}
	return b.String(), visible
}

// aiGuardStatus describes this guard's own native challenge without revealing hidden requirements.
func (w *World) aiGuardStatus(p, n *entity) string {
	if n.npc.Function != "NPCEnemy" {
		return ""
	}
	arg := n.npc.Arg
	switch {
	case !w.npcEnemyValid(n):
		return "这名守卫的挑战当前不可用。"
	case !w.npcEnemyCheck(p, arg):
		return "这名旅人当前没有满足本关的挑战条件。你不知道未列出的具体条件。"
	case npcArgNum(arg, "onebattle") == 1 && w.npcEnemyBusy(n):
		return "你正在应战，请这名旅人稍等。"
	case npcEnemyType(arg) == 0:
		return "旅人满足本关条件，走到你面前的阻拦处可触发原生挑战。"
	default:
		return "旅人满足本关条件，站在相邻一格，面向你并选择原有选项可开启挑战。"
	}
}

func (d *AIDialogue) memoryKey(line string, charID int64) string {
	if d.profileID == "" {
		return fmt.Sprintf("ai-dialogue:%q:%d:%q:%d", line, d.floor, d.name, charID)
	}
	return aiProfileMemoryKey(line, d.profileID, charID)
}

func aiProfileMemoryKey(line, profileID string, charID int64) string {
	return fmt.Sprintf("ai-dialogue:v2:%q:%q:%d", line, profileID, charID)
}
