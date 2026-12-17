package world

import "fmt"

// DarkCaveFact describes a fixed NPC encounter, not a random encounter
// area or a character's eligibility. Enemy IDs are in the NPC's file order.
type DarkCaveFact struct {
	Layer        int             `json:"layer"`
	Floor        int             `json:"floor"`
	X            int             `json:"x"`
	Y            int             `json:"y"`
	NPC          string          `json:"npc"`
	Enemies      []DarkCaveEnemy `json:"enemies"`
	LandingFloor int             `json:"landingFloor"`
	LandingX     int             `json:"landingX"`
	LandingY     int             `json:"landingY"`
	Preparation  string          `json:"preparation"`
}
type DarkCaveEnemy struct {
	ID    int `json:"id"`
	Level int `json:"level"`
}

const cavePreparation = "先补满人宠体力，检查装备和补给。"

// 300/sb_sikkoku.create, sb_skr.arg, sb_skt.arg and battle/enemy1.txt.
// Keep the public export independent of the save store and world RNG.
func DarkCaveReferences() []DarkCaveFact {
	return []DarkCaveFact{
		{10, 32010, 54, 30, "漆黑的守护兽", []DarkCaveEnemy{{1399, 110}, {1401, 100}, {1402, 100}, {1400, 100}, {1403, 100}}, 32011, 56, 36, cavePreparation},
		{20, 32020, 20, 9, "帖拉所伊朵", []DarkCaveEnemy{{1404, 120}, {1406, 105}, {1407, 105}, {1405, 105}, {1408, 105}, {1410, 100}, {1409, 100}, {1411, 100}, {1412, 100}, {1413, 100}}, 32021, 29, 57, cavePreparation},
	}
}

func (f DarkCaveFact) strength() string {
	highest := 0
	for _, enemy := range f.Enemies {
		highest = max(highest, enemy.Level)
	}
	return fmt.Sprintf("%d 名敌人，最高 %d 级。", len(f.Enemies), highest)
}

func darkCaveGuide(q string) (residentGuideExcerpt, bool) {
	var index int
	switch q {
	case "漆黑洞窟十层", "漆黑洞窟10层", "漆黑的守护兽在哪", "漆黑的守护兽多少级", "漆黑洞窟十层怎么打":
	case "漆黑洞窟二十层", "漆黑洞窟20层", "帖拉所伊朵在哪", "帖拉所伊朵多少级", "漆黑洞窟二十层怎么打":
		index = 1
	default:
		return residentGuideExcerpt{}, false
	}
	f := DarkCaveReferences()[index]
	return residentGuideExcerpt{Title: "漆黑洞窟 · " + f.NPC, Text: fmt.Sprintf("漆黑洞窟第%d层，地图%d（%d,%d）附近找%s。%s%s胜利后到地图%d（%d,%d）。", f.Layer, f.Floor, f.X, f.Y, f.NPC, f.strength(), f.Preparation, f.LandingFloor, f.LandingX, f.LandingY)}, true
}
