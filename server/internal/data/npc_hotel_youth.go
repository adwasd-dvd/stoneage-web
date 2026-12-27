package data

// moveHotelYouth separates two NPCs of 霍特尔村 (#2769). The original data puts
// a small-talk villager on the cell of the quest NPC 马祖, (70,51), with the
// same sprite and facing. The web client talks to one NPC by ID, so a click
// could reach only the villager. The owner chose to move the villager and keep
// 马祖 in place; the original .create file stays as it was.
func moveHotelYouth(n *NPC) {
	if n.Source == "genout/1300npc_m.create" && n.Floor == 1300 && n.X == 70 && n.Y == 51 &&
		n.Name == "村庄青年" && n.Function == "TownPeople" {
		n.X, n.Y, n.X1, n.Y1, n.X2, n.Y2 = 68, 54, 68, 54, 68, 54
	}
}
