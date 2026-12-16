package world

import (
	"fmt"
	"slices"

	"sa/server/internal/activities"
)

const (
	airlineFishPrepared = "airline-fish-prepared"
	airlineFishSam      = "s2-a8e86cb82e2b-walk828"
	airlineFishKuo      = "airline-fish-kuo"
	airlineFishQika     = "s2-9e9e6aa16234"
)

// Pin the reviewed walk before attaching a purchase prerequisite.
// Changed imports retain their own instructions without the new offer.
func (w *World) withAirlineFish(programs []*activities.Script) []*activities.Script {
	w.katanWalks = make(map[*activities.Script]bool)
	if w.game == nil {
		return programs
	}
	// Keep the existing walk free. The original checks 行至奇 before
	// buying one feather and carries it all the way to the hunting spot.
	if !slices.ContainsFunc(programs, func(p *activities.Script) bool {
		return p.ID == airlineFishPrepared || slices.Contains(p.Aliases, airlineFishPrepared)
	}) {
		for _, p := range programs {
			if p.ID != airlineFishQika || p.Unavailable != "" || p.Floor != 3400 || p.Anchor != (activities.Point{60, 43}) ||
				fmt.Sprintf("%x", experienceSourceVersion(p)) != "7d29d22e07d93e412023ca2a34a530fe44d005007e5b21cd338fd1abd5d7ffd4" ||
				p.Contract == nil || p.Contract.Produces.At == nil || *p.Contract.Produces.At != (activities.ContractPlace{Floor: 200, Anchor: activities.Point{174, 781}}) {
				continue
			}
			q, c := *p, *p.Contract
			q.ID, q.Aliases, q.Contract = airlineFishPrepared, nil, &c
			q.Title = "金飞捉鱼 · 奇喀喀备羽毛去捉鱼点"
			q.Purpose = "单人或集体奇喀喀羽毛已有一根就跳过。缺少时到村内柜台补齐，单人羽毛 2000 石币。保留羽毛，到地图 200（174,781）手动捕捉 15–17 级克邦凯斯、邦恩吉，练至 25 级再找卡坦。先交加格和邦恩吉，再交克邦凯斯和加克拉。"
			c.Requires.Items = append(slices.Clone(c.Requires.Items), activities.ContractItem{Name: "feather:3400"})
			c.Evidence = "脚本2 金飞任务之捉鱼（奇喀喀）行至奇，缺一买一，终点停止"
			programs = append(programs, &q)
			w.katanWalks[p], w.katanWalks[&q] = true, true
			break
		}
	}
	i := slices.IndexFunc(programs, func(p *activities.Script) bool {
		return p.ID == airlineFishSam && p.Floor == 1000 && p.Unavailable == "" && p.Contract != nil && p.Contract.Produces.At != nil && *p.Contract.Produces.At == (activities.ContractPlace{Floor: 10201, Anchor: activities.Point{7, 7}})
	})
	if i < 0 {
		return programs
	}
	if fmt.Sprintf("%x", experienceSourceVersion(programs[i])) == "721846b80ae26bd98b0fd0223d5d86d987bdf3422cb6be5c84cdf1f24c04f257" {
		sam := *programs[i]
		sam.Purpose = "萨村出发，预留宠位。到 10201（7,7）手动捕捉 18–22 级加克拉、加格，练至 25 级再找卡坦。"
		programs[i] = &sam
		w.katanWalks[&sam] = true
	}
	before := len(programs)
	add := w.classicWalkBuilder(&programs, "金飞捉鱼 · ", "脚本2 金飞任务之捉鱼2（萨村或柯奥），柯奥起步")
	add(airlineFishKuo, "柯奥到捉鱼点，手动捕捉 18–22 级加克拉、加格，练至 25 级再找卡坦", 1100, []classicWalkPoint{
		{48, 95, 0}, {51, 97, 0}, {56, 97, 0}, {59, 95, 0}, {61, 92, 0}, {64, 90, 0}, {67, 87, 0}, {69, 83, 0}, {73, 77, 0}, {77, 75, 0}, {81, 72, 0}, {85, 68, 0}, {87, 64, 0}, {92, 63, 0}, {95, 62, 0}, {96, 62, 10201},
		{7, 6, 0}, {7, 7, 0},
	})
	if len(programs) > before && w.katanWalks[programs[i]] {
		w.katanWalks[programs[before]] = true
	}
	return programs
}
