package data

import "testing"

// Synthetic selector checks only. TestMarinaShopRoofRumorBoard exercises the
// complete loaders with separately identified base and overlay inputs.
func TestMarinaShopRoofRumorBoardSignature(t *testing.T) {
	target := NPC{Floor: 2000, X: 73, Y: 69, X1: 73, Y1: 69, X2: 73, Y2: 69,
		Source: "genout/2000npc_m.create", Type: "npcgen_dengon", Function: "Dengon",
		Sprite: 10062, Name: "玛丽娜丝的传言板"}
	if !showMapNPC(target) || !isMarinaShopRoofRumorBoard(target) {
		t.Fatal("target must be visible to the generic loader and match only the overlay selector")
	}
	for _, tc := range []struct {
		name   string
		change func(*NPC)
	}{
		{"base_board", func(n *NPC) { n.X, n.Y, n.X1, n.Y1, n.X2, n.Y2 = 70, 60, 70, 60, 70, 60 }},
		{"neighbor_board", func(n *NPC) { n.X, n.Y, n.X1, n.Y1, n.X2, n.Y2 = 87, 92, 87, 92, 87, 92 }},
		{"non_single_cell_same_center", func(n *NPC) { n.X1, n.X2 = 72, 74 }},
		{"wrong_floor", func(n *NPC) { n.Floor = 2002 }},
		{"wrong_source", func(n *NPC) { n.Source = "genout/other.create" }},
		{"wrong_name", func(n *NPC) { n.Name = "另一块传言板" }},
		{"wrong_sprite", func(n *NPC) { n.Sprite = 10063 }},
		{"wrong_type", func(n *NPC) { n.Type = "npcgen_man" }},
		{"wrong_function", func(n *NPC) { n.Function = "TownPeople" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := target
			tc.change(&n)
			if !showMapNPC(n) || isMarinaShopRoofRumorBoard(n) {
				t.Fatal("control must not be hidden")
			}
		})
	}
}
