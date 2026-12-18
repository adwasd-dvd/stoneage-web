package world

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"sa/server/internal/battle"
	"slices"
	"strings"

	"sa/server/internal/data"
)

// Public facts only. Script targets describe possible drops, never a
// promise that the route is loaded, affordable or reachable by this actor.
type materialSource struct {
	ID      int    `json:"itemID"`
	Purpose string `json:"purpose,omitempty"`
	Name    string `json:"name"`
	Enemy   string `json:"enemy"`
	Map     string `json:"map"`
	Floor   int    `json:"floor"`
	X       int    `json:"x"`
	Y       int    `json:"y"`
	script  string
}

type materialReference struct {
	materialSource
	Stored      int    `json:"stored"`
	RecentLocal bool   `json:"recentRepeatedLocalDrop"`
	Assigned    string `json:"assignedGatheringScript,omitempty"`
}

// Check the native encounter at the exact tile, including area priority.
// Use the same selection rules as the server, including random replacements.
func materialAt(g *data.Game, id int, t arrivalTarget) (materialSource, bool) {
	if g == nil || g.Battle == nil || id <= 0 || g.Items[id] == nil || g.Items[id].Name == "" {
		return materialSource{}, false
	}
	f := g.Floors[t.floor]
	a := g.Battle.AreaAt(t.floor, t.x, t.y)
	if f == nil || !g.Tiles.Walkable(f, t.x, t.y) || a == nil || a.ProbMax <= 0 {
		return materialSource{}, false
	}
	// A recorded positive draw is evidence for the default encounter
	// state only. Do not infer a drop from an unselectable group slot.
	rng := rand.New(rand.NewPCG(763, uint64(a.Index)))
	for range 512 {
		for _, spawn := range battle.PickEnemies(g.Battle, a, rng, battle.EncounterCharacter{}) {
			for k, drop := range spawn.Enemy.Items {
				if drop == id && spawn.Enemy.ItemProbs[k] > 0 && spawn.Temp.Name != "" {
					return materialSource{ID: id, Purpose: eggIngredientUse(g.Items[id]), Name: g.Items[id].Name, Enemy: spawn.Temp.Name, Map: f.Name, Floor: f.ID, X: t.x, Y: t.y}, true
				}
			}
		}
	}
	return materialSource{}, false
}

// These are ingredients, not the finished drugs or the grinding powder.
func eggIngredientID(id int) bool { return id >= 1566 && id <= 1585 }

func eggIngredientUse(d *data.ItemDef) string {
	if d == nil || !eggIngredientID(d.ID) || d.Type != data.ItemDish || d.UseFunc != "" || d.DropAtLogout || d.VanishDrop {
		return ""
	}
	level, stat := (d.ID-1566)/4, (d.ID-1566)%4
	name := []string{"水青", "麻黄", "金线", "新月", "双星"}[level] + []string{"果", "藻", "芽", "蕨"}[stat]
	memo := "宠物蛋" + []string{"一", "二", "三", "四", "五"}[level] + "级加" + []string{"血", "防", "攻", "敏"}[stat] + "药剂材料"
	if d.Name != name || strings.TrimSpace(d.Memo) != memo {
		return ""
	}
	return memo
}

func (b *AIActorBrain) loadEggUses(items map[int]*data.ItemDef) {
	b.eggUses = make(map[string]string)
	for id := 1566; eggIngredientID(id); id++ {
		d := items[id]
		if use := eggIngredientUse(d); use != "" && d.ID == id {
			b.eggUses[d.Name] = use
		}
	}
}

func eggUseQuestion(q string) string {
	q = strings.TrimRight(strings.Join(strings.Fields(q), ""), "？?。！!")
	for _, suffix := range []string{"有什么用", "有啥用", "能做什么", "是干什么的", "要留吗", "能丢吗", "用途"} {
		if name, ok := strings.CutSuffix(q, suffix); ok {
			return name
		}
	}
	return ""
}

// LoadMaterialGuide snapshots the same public facts for the guide CLI,
// resident chat and planning before the shared brain starts serving.
func (b *AIActorBrain) LoadMaterialGuide(g *data.Game) {
	if g == nil {
		b.materialGuide = nil
		b.eggUses = nil
		return
	}
	b.loadEggUses(g.Items)
	b.materialGuide = make(map[int]materialSource)
	for script, t := range arrivalTargets {
		for _, id := range []int{t.item, t.secondItem} {
			if id <= 0 {
				continue
			}
			if old, ok := b.materialGuide[id]; ok && old.script < script {
				continue
			}
			if s, ok := materialAt(g, id, t); ok {
				s.script = script
				b.materialGuide[id] = s
			}
		}
	}
	// No reviewed transport script for these exchange materials.
	for id, t := range map[int]arrivalTarget{
		2006: {floor: 300, x: 425, y: 144}, 2007: {floor: 300, x: 425, y: 144},
		2008: {floor: 300, x: 319, y: 263}, 2010: {floor: 200, x: 486, y: 693},
		2011: {floor: 200, x: 486, y: 693}, 2012: {floor: 300, x: 159, y: 329},
	} {
		if s, ok := materialAt(g, id, t); ok {
			b.materialGuide[id] = s
		}
	}
}

func materialQuestion(question string) string {
	q := strings.TrimRight(strings.Join(strings.Fields(question), ""), "？?。！!")
	for _, prefix := range []string{"在哪里打", "哪里打", "在哪打", "在哪里刷", "哪里刷", "哪里可以打", "怎么获得", "素材"} {
		if name, ok := strings.CutPrefix(q, prefix); ok {
			return name
		}
	}
	for _, suffix := range []string{"在哪里打", "哪里打", "在哪打", "在哪里刷", "哪里刷", "在哪刷", "怎么获得", "怎么获取", "哪里掉落", "在哪掉落"} {
		if name, ok := strings.CutSuffix(q, suffix); ok {
			return name
		}
	}
	return q
}

func (b *AIActorBrain) materialAnswer(question string) []residentGuideExcerpt {
	if name := eggUseQuestion(question); name != "" && b.eggUses[name] != "" {
		return []residentGuideExcerpt{{Title: name + " · 药材用途", Text: name + "是" + b.eggUses[name] + "。近期准备制药或任务需要就留足，暂时不用可先合堆或寄存。腾格前先确认能否补打，别只凭攻略丢掉最后一份。"}}
	}
	name := materialQuestion(question)
	if name == "" {
		return nil
	}
	var ids []int
	for id, s := range b.materialGuide {
		if s.Name == name {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	var notes []residentGuideExcerpt
	for _, id := range ids {
		s := b.materialGuide[id]
		notes = append(notes, residentGuideExcerpt{Title: s.Name + " · 素材来源", Text: fmt.Sprintf("%s（地图 %d，坐标 %d，%d）通常可遇到%s，有机会掉落%s（道具 %d）。任务状态可能改变遇敌，出发前先查寄存和背包空位。", s.Map, s.Floor, s.X, s.Y, s.Enemy, s.Name, id)})
	}
	return notes
}

func (w *World) materialForGap(e *entity, b *residentWorkBlock) *materialReference {
	brain := w.aiActors.brain
	if brain == nil || b.NeedItem.ID <= 0 || w.Rules.DropRate <= 0 || w.Rules.EncounterRate <= 0 || w.residentWorkGapClosed(e, b) {
		return nil
	}
	s, ok := brain.materialGuide[b.NeedItem.ID]
	if !ok {
		return nil
	}
	ref := &materialReference{materialSource: s, Stored: w.poolItemCount(e, b.NeedItem), RecentLocal: w.localMaterialReceipt(e, s.ID)}
	if s.script != "" && b.filling(w.now()) && b.Filler.Bid.Goal == "script" && b.Filler.Bid.Script == s.script {
		if p := w.aiActors.scripts[s.script]; p != nil && p.Category == "素材" && p.Unavailable == "" {
			ref.Assigned = s.script
		}
	}
	return ref
}

// The offline guide also accepts partial data packs. Only load battle
// and map data when the question names a material with a known source.
func (b *AIActorBrain) LoadMaterialQuestion(root, pack, question string) {
	b.materialGuide = nil
	b.eggUses = nil
	name := materialQuestion(question)
	if name == "" {
		return
	}
	items, err := data.LoadItems(root)
	if err != nil {
		return
	}
	b.loadEggUses(items)
	if b.eggUses[eggUseQuestion(question)] != "" {
		return
	}
	for id, d := range items {
		if d == nil || d.Name != name {
			continue
		}
		if !residentExchangeDrop(id) {
			found := false
			for _, t := range arrivalTargets {
				if t.item == id || t.secondItem == id {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		if pack != "" {
			g, err := data.Load(root)
			if err != nil || g.ApplyFishingArea(pack) != nil {
				return
			}
			if _, err = g.RestoreHighLevelLoot(pack); err != nil {
				return
			}
			if _, err = g.RestoreVerifiedCaptureAreas(pack); err != nil {
				return
			}
			if _, err = g.RestoreQuestChainSources(pack); err != nil {
				return
			}
			g.ApplyTrainingEconomy()
			b.LoadMaterialGuide(g)
			return
		}
		battle, err := data.LoadBattle(root)
		if err != nil {
			return
		}
		floors, _, err := data.LoadFloors(filepath.Join(root, "map"))
		if err != nil {
			return
		}
		tiles, err := data.LoadMapSet(filepath.Join(root, "map", "mapset.txt"))
		if err != nil {
			return
		}
		g := &data.Game{Items: items, Battle: battle, Floors: floors, Tiles: tiles}
		g.ApplyTrainingEconomy()
		b.LoadMaterialGuide(g)
		return
	}
	return
}

// MaterialDrop contains no player, assignment or storage state.
type MaterialDrop struct {
	materialSource
	Route string `json:"route,omitempty"`
}

func MaterialDrops(g *data.Game) []MaterialDrop {
	var b AIActorBrain
	b.LoadMaterialGuide(g)
	var rows []MaterialDrop
	for _, s := range b.materialGuide {
		rows = append(rows, MaterialDrop{materialSource: s, Route: s.script})
	}
	slices.SortFunc(rows, func(a, b MaterialDrop) int { return a.ID - b.ID })
	return rows
}
