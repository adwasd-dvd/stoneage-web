package data

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/text/encoding/traditionalchinese"
)

type questChainNPC struct {
	source      string
	floor, x, y int
	name        string
}

// Only restore the audited quest sources and handoffs (#542, #767).
var questChainNPCs = []questChainNPC{
	// 小小战士大大志向，99 和 100 的交接人不在本服 add80 的 fight.create 中。
	// The same giver serves three halls. The normal stairs lead to 810 and 850.
	{"eden2/fight.create", 810, 23, 14, "姆罗伊"},
	{"eden2/fight.create", 850, 23, 14, "姆罗伊"},
	{"eden2/fight.create", 3008, 24, 13, "欧司马"},
	{"eden2/fight.create", 2009, 18, 45, "雅修"},
	{"sa70/dance/dance.create", 1000, 63, 43, "莉儿"},
	{"sa60/mouse/mouse.create", 3000, 63, 101, "帕尔多"},
	{"sa60/mouse/mouse.create", 3000, 119, 93, "偷吃的老鼠"},
	{"sa70/wish/wish.create", 6000, 54, 76, "盖洛比"},
	{"sa70/apple/apple.create", 3100, 61, 45, "小泽"},
	{"sa70/apple/apple.create", 200, 488, 524, "爱吃苹果的女孩"},
	{"sa70/sleep/sleep.create", 1200, 50, 31, "猎宠者"},
	{"sa70/weapon/weapon.create", 3200, 45, 44, "莫非"},
	{"eden3/lumberjack/lumberjack.create", 7450, 62, 27, "弗斯温蒂"},
	// 伊甸环岛 EOT：E-5 给 1489，E-6..E-8、E-10 换下一颗通过证明石，E-9、E-11 和终点要前一颗。
	{"sa50/eot/oev2.create", 7300, 49, 111, "检查员(E-6)"},
	{"sa50/eot/oev2.create", 7301, 79, 65, "检查人员(E-7)"},
	{"sa50/eot/oev2.create", 7350, 37, 34, "检查人员(E-8)"},
	{"sa50/eot/oev2.create", 7400, 30, 124, "检查人员(E-10)"},
	// 四座庄园商店警卫收的家族商店通行证 19330..19333。
	{"family/npc/familyshop1.create", 1040, 32, 38, "通行证贩卖员"},
	{"family/npc/familyshop2.create", 2030, 63, 58, "通行证贩卖员"},
	{"family/npc/familyshop3.create", 3030, 20, 37, "通行证贩卖员"},
	{"family/npc/familyshop4.create", 4030, 49, 28, "通行证贩卖员"},
	// 焰红、岚黄等级一装备；等级二的莫非的弟子要它们。
	{"sa70/neweq/neweq.create", 3200, 55, 46, "莫非的弟子"},
	{"sa70/neweq/neweq.create", 31901, 18, 9, "莫非的弟子"},
	// 龙骨 → 龙骨粉末；药粉、药丸、药汤、药丹提炼师都要龙骨粉末。
	{"sa50/bone.create", 3000, 82, 57, "猎人"},
	{"sa50/bone.create", 3000, 107, 114, "法师"},
	// 酸坏的水果酒：哥达和他门口的警卫要它，布鲁斯把它酿回高级烧酒。
	{"sa70/beers/beers.create", 1000, 117, 101, "阿喇吉"},
	{"sa70/beers/beers.create", 3100, 55, 89, "布鲁斯"},
	// 打工少年的推荐函：霍特雷敦和他的助手要它。
	{"eden1/init/eden81.create", 5543, 37, 31, "打工名人克拉克"},
}

// questChainBig5NPCs are givers whose reference files are written in Big5
// traditional Chinese; they are read through big5Simplified.
var questChainBig5NPCs = []questChainNPC{
	{"sa70/feast/feast.create", 4000, 96, 62, "赛尔"},
	{"sa70/feast/feast.create", 200, 60, 443, "卡莉"},
	// 断掉的钥匙 1837：皮洛给，造斧专家哈恩修成 1838，皮洛再拿它换 1839。
	{"sa70/coin/coin.create", 3300, 65, 68, "皮洛"},
	// 哈尔利的委托信 1982：萨姆吉尔的医生给爱困草 1983，咍罗山的医生磨成药粉 1984，哈尔利收下两样给 1985。
	{"sa70/evening/evening.create", 3000, 112, 65, "哈尔利"},
}

// big5Simplify covers the characters of the Big5 files above. 錀 is the
// files' misspelling of 鑰 and becomes 钥.
var big5Simplify = func() *strings.Replacer {
	pairs := []rune("來来個个們们別别動动務务啟启嗎吗囉啰實实將将專专對对師师帶带幫帮應应擔担斷断時时書书會会東东樣样沒没減减滿满為为" +
		"煩烦爾尔獸兽產产發发給给經经聽听薩萨藥药虛虚術术裡里製制覺觉託托試试話话該该說说請请謝谢買买趕赶這这過过還还醫医錀钥錢钱鍛锻" +
		"鎖锁鑰钥長长門门開开順顺頓顿飯饭餓饿麼么點点" +
		"剛刚問问嚇吓報报壞坏張张後后從从擊击擾扰殼壳氣气無无牠它現现紀纪膽胆萬万補补裝装證证護护變变貝贝賣卖質质賽赛較较辦办進进錯错間间陣阵隻只願愿類类齒齿")
	args := []string{
		"睡不著", "睡不着",
		"ㄚ", "啊",
		"沒辨法", "没办法",
		"不會在受到", "不会再受到",
	}
	for i := 0; i+1 < len(pairs); i += 2 {
		args = append(args, string(pairs[i]), string(pairs[i+1]))
	}
	return strings.NewReplacer(args...)
}()

func big5Simplified(b []byte) string {
	s, err := traditionalchinese.Big5.NewDecoder().Bytes(b)
	if err != nil {
		s = bytes.ToValidUTF8(b, []byte("?"))
	}
	return big5Simplify.Replace(string(s))
}

// loadBig5NPCs reads one Big5 placement file and its argument files the way
// LoadNPCs reads GBK ones.
func loadBig5NPCs(npcDir, source string, templates map[string]string) ([]NPC, error) {
	b, err := os.ReadFile(filepath.Join(npcDir, filepath.FromSlash(source)))
	if err != nil {
		return nil, err
	}
	var out []NPC
	for _, n := range parseCreate(big5Simplified(b), source) {
		fn, ok := npcFunctions[n.Type]
		if !ok && Implemented[templates[n.Type]] {
			fn, ok = templates[n.Type], true
		}
		if ok {
			n.Function = fn
			n.Text, n.Arg = resolveArgAs(npcDir, n.Args, big5Simplified), argStringAs(npcDir, n.Args, big5Simplified)
		}
		out = append(out, n)
	}
	return out, nil
}

// questChainGroups are reference groups that appear only while the player
// carries 绿珀石 3900. Their crystal-ore enemies drop the crystals that 火的使者
// asks for; the running pack keeps the enemies and the areas but not the groups.
var questChainGroups = []int{1339, 1340, 1341, 1342}

// questChainDrops are single reference drops for a live NPC's ingredient.
var questChainDrops = []struct{ enemy, item int }{
	{540, 1571}, // 麻黄藻：药丸提炼师的等级二药丸
}

// RestoreQuestChainSources installs the listed givers from the reference pack.
// Every entry must match the reference and fit the running world; entries that
// are already present are left alone, so repeated calls add nothing.
func (g *Game) RestoreQuestChainSources(dir string) (int, error) {
	npcDir := filepath.Join(dir, "npc")
	npcs, err := LoadNPCs(npcDir)
	if err != nil {
		return 0, err
	}
	templates := LoadNPCTemplates(npcDir)
	loaded := make(map[string]bool)
	for _, want := range questChainBig5NPCs {
		if loaded[want.source] {
			continue
		}
		loaded[want.source] = true
		more, err := loadBig5NPCs(npcDir, want.source, templates)
		if err != nil {
			return 0, err
		}
		npcs = append(npcs, more...)
	}
	var added []NPC
	for _, want := range slices.Concat(questChainNPCs, questChainBig5NPCs) {
		i := slices.IndexFunc(npcs, func(n NPC) bool {
			return n.Source == want.source && n.Floor == want.floor && n.X == want.x && n.Y == want.y && n.Name == want.name
		})
		if i < 0 {
			return 0, fmt.Errorf("参考包缺少 %s %d (%d,%d)", want.name, want.floor, want.x, want.y)
		}
		n := npcs[i]
		if slices.ContainsFunc(g.NPCs[n.Floor], func(o NPC) bool { return o.Name == n.Name && o.X == n.X && o.Y == n.Y }) {
			continue
		}
		f := g.Floors[n.Floor]
		if f == nil || !f.In(n.X, n.Y) || n.Sprite <= 0 || !Implemented[n.Function] || n.Arg == "" {
			return 0, fmt.Errorf("%s %d (%d,%d) 无法放进本服", n.Name, n.Floor, n.X, n.Y)
		}
		if slices.ContainsFunc(g.NPCs[n.Floor], func(o NPC) bool { return o.X == n.X && o.Y == n.Y && showMapNPC(o) }) {
			return 0, fmt.Errorf("%s %d (%d,%d) 的位置已有别的 NPC", n.Name, n.Floor, n.X, n.Y)
		}
		added = append(added, n)
	}

	enemies, err := loadReferenceEnemies(dir)
	if err != nil {
		return 0, err
	}
	groups, err := g.questChainGroups(dir, enemies)
	if err != nil {
		return 0, err
	}
	drops, err := g.questChainDrops(dir, enemies)
	if err != nil {
		return 0, err
	}
	g.restoreKrakenKeeper(npcs)
	for _, n := range added {
		g.NPCs[n.Floor] = append(g.NPCs[n.Floor], n)
	}
	for _, gr := range groups {
		g.Battle.Groups[gr.ID] = gr
	}
	for _, d := range drops {
		e := g.Battle.Enemies[d.enemy]
		slot := slices.IndexFunc(e.Items[:], func(item int) bool { return item <= 0 })
		e.Items[slot], e.ItemProbs[slot] = d.item, d.prob
	}
	return len(added) + len(groups) + len(drops), nil
}

type referenceEnemy struct {
	name  string
	temp  int
	lv    [2]int
	items [10]int
	probs [10]int
}

func loadReferenceEnemies(dir string) (map[int]referenceEnemy, error) {
	lines, err := readLines(filepath.Join(dir, "enemy1.txt"))
	if err != nil {
		return nil, err
	}
	out := make(map[int]referenceEnemy)
	for _, line := range lines {
		c := cols(line)
		if len(c) < 3+11 {
			continue
		}
		e := referenceEnemy{name: c[0], temp: num(c[4], 0), lv: [2]int{num(c[5], 0), num(c[6], 0)}}
		e.items, e.probs = enemyDrops(c)
		out[num(c[3], 0)] = e
	}
	return out, nil
}

func (g *Game) sameReferenceEnemy(id int, ref referenceEnemy) bool {
	e := g.Battle.Enemies[id]
	return e != nil && e.Name == ref.name && e.TempNo == ref.temp && e.LvMin == min(ref.lv[0], ref.lv[1]) && e.LvMax == max(ref.lv[0], ref.lv[1])
}

func (g *Game) questChainGroups(dir string, enemies map[int]referenceEnemy) ([]*Group, error) {
	lines, err := readLines(filepath.Join(dir, "group1.txt"))
	if err != nil {
		return nil, err
	}
	var out []*Group
	for _, id := range questChainGroups {
		if g.Battle.Groups[id] != nil {
			continue
		}
		var group *Group
		for _, line := range lines {
			if c := cols(line); len(c) > 1 && num(c[1], 0) == id {
				group, _ = parseGroup(c, g.Battle.Enemies)
				break
			}
		}
		if group == nil || group.AppearItem <= 0 || g.Items[group.AppearItem] == nil {
			return nil, fmt.Errorf("参考包缺少遇敌组 %d", id)
		}
		for i, enemy := range group.Enemies {
			if enemy < 0 && group.Probs[i] > 0 {
				return nil, fmt.Errorf("遇敌组 %d 的敌人本服没有", id)
			}
			if enemy >= 0 && !g.sameReferenceEnemy(enemy, enemies[enemy]) {
				return nil, fmt.Errorf("遇敌组 %d 的敌人 %d 与参考包不同", id, enemy)
			}
		}
		if !slices.ContainsFunc(g.Battle.Areas, func(a EncountArea) bool {
			i := slices.Index(a.Groups, id)
			return i >= 0 && a.GroupProbs[i] > 0 && g.Floors[a.Floor] != nil
		}) {
			return nil, fmt.Errorf("遇敌组 %d 没有生效的遇敌区", id)
		}
		out = append(out, group)
	}
	return out, nil
}

type questChainDrop struct{ enemy, item, prob int }

func (g *Game) questChainDrops(dir string, enemies map[int]referenceEnemy) ([]questChainDrop, error) {
	refItems, err := loadItemTable(filepath.Join(dir, "itemset6.txt"))
	if err != nil {
		return nil, err
	}
	var out []questChainDrop
	for _, want := range questChainDrops {
		ref, ok := enemies[want.enemy]
		e := g.Battle.Enemies[want.enemy]
		if !ok || !g.sameReferenceEnemy(want.enemy, ref) || !sameCatalogItem(refItems[want.item], g.Items[want.item]) {
			return nil, fmt.Errorf("敌人 %d 的掉落 %d 与参考包对不上", want.enemy, want.item)
		}
		if slices.Contains(e.Items[:], want.item) {
			continue
		}
		i := slices.Index(ref.items[:], want.item)
		if i < 0 || ref.probs[i] <= 0 || ref.probs[i] > 1000 {
			return nil, fmt.Errorf("参考包敌人 %d 不掉 %d", want.enemy, want.item)
		}
		if !slices.ContainsFunc(e.Items[:], func(item int) bool { return item <= 0 }) {
			return nil, fmt.Errorf("敌人 %d 没有空的掉落栏", want.enemy)
		}
		out = append(out, questChainDrop{want.enemy, want.item, ref.probs[i]})
	}
	return out, nil
}

// keepMarinaCookingRequests: in the reference pack the Marina request seller
// lists only the item requests, but the request manager on the same floor
// still accepts cooking requests 20051..20056. The running pack's own seller
// lists both, so its item list is kept.
func keepMarinaCookingRequests(n *NPC, current []NPC) {
	if n.Floor != 2009 || n.X != 20 || n.Y != 12 || n.Name != "委托书贩售员" || n.Function != "ItemShop" {
		return
	}
	for _, old := range current {
		if old.X != n.X || old.Y != n.Y || old.Name != n.Name || old.Function != n.Function {
			continue
		}
		refList, _ := ArgField(n.Arg, "ItemList")
		oldList, _ := ArgField(old.Arg, "ItemList")
		if strings.HasPrefix(oldList, refList+",") {
			n.Arg = strings.Replace(n.Arg, "ItemList:"+refList, "ItemList:"+oldList, 1)
		}
	}
}

// The two packs put different handlers on the same tile. Prefer the
// reference exchange for the second route only. Leave custom sources alone.
func (g *Game) restoreKrakenKeeper(npcs []NPC) {
	for i, old := range g.NPCs[60212] {
		if old.X != 7 || old.Y != 11 || old.Function != "WarpMan" || !slices.Contains(old.Args, "file:add80/eden2/kraken/kraken88_08") {
			continue
		}
		for _, n := range npcs {
			if n.Source != "eden2/kraken/kraken88.create" || n.Floor != 60212 || n.X != 7 || n.Y != 11 || n.Name != old.Name || n.Function != "ExChangeMan" || !slices.Contains(n.Args, "file:scipt_plus/new_shuiguai/yuanzhang") {
				continue
			}
			// The original uses OVER instead of EventEnd before its fallback.
			n.Arg = strings.Replace(n.Arg, "|OVER|", "|EventEnd|", 1)
			for _, block := range strings.Split(n.Arg, "EventEnd") {
				event, _ := ArgField(block, "EventNo")
				kind, _ := ArgField(block, "TYPE")
				now, _ := ArgField(block, "Event_Now")
				cond, _ := ArgField(block, "EVENT")
				pet, _ := ArgField(block, "GetPet")
				warp, _ := ArgField(block, "NpcWarp")
				if kind == "MESSAGE" && now == "89" && event == "89" && cond == "LV>90&ENDEV=81&NOWEV=88&NOWEV!=89" && pet == "1802" && warp == "60212.7.11,60212.7.11,60212.7.11,100.0.0" {
					g.NPCs[60212][i] = n
					return
				}
			}
		}
	}
}
