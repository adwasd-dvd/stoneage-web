package world

import (
	"encoding/json"
	"math/rand/v2"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestProfessionBattleCommandSpendsMPAndGrows(t *testing.T) {
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "chain student", 80, 60)
	id := int(c.ID)
	target := &battle.Fighter{Slot: 10, HP: 5000, MaxHP: 5000, Tactics: "gu:1"}
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = map[int]data.ProfessionSkill{23: {
			ID: 23, Class: professionFighter, Use: 1, MP: 7, Name: "连环攻击",
		}}
		w.game = &game
		p := w.players[id]
		p.char.Profession = professionFighter
		p.char.ProfessionLevel = 1
		p.char.ProfessionSkills = `[{"ID":23,"Proficiency":6999}]`
		p.char.MP = 50
		w.startBattleWith(p, []*battle.Fighter{target}, nil, nil)
		for seed := uint64(1); ; seed++ {
			rng := rand.New(rand.NewPCG(seed, 9))
			if rng.IntN(10001) > 6999 {
				w.rnd = rand.New(rand.NewPCG(seed, 9))
				break
			}
		}
	})
	start, ok := find[*proto.BattleStart](cl.take())
	if !ok || len(start.ProfessionSkills) != 1 || start.ProfessionSkills[0] != (proto.ProfessionBattleSkill{Slot: 0, Name: "连环攻击", Mp: 7}) {
		t.Fatalf("expected the player's learned skill as a battle option: %+v", start)
	}
	w.BattleCommand(id, string(battle.Profession), target.Slot, 0)
	turn, ok := find[*proto.BattleTurn](cl.take())
	if !ok || turn.Self == nil || turn.Self.Mp != 43 {
		t.Fatal("accepted command did not resolve a turn")
	}
	found := false
	for _, e := range turn.Events {
		found = found || e.Skill == "连环攻击" && e.Target == target.Slot && e.ActorMp == 43
	}
	if !found {
		t.Fatalf("expected a named attack and 43 MP after the cast: %+v", turn.Events)
	}
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	var learned []learnedProfessionSkill
	if err != nil || json.Unmarshal([]byte(saved.ProfessionSkills), &learned) != nil ||
		len(learned) != 1 || learned[0].Proficiency != 7000 || saved.ProfessionLevel != 2 || saved.ProfessionPoints != 1 || saved.MP != 43 {
		t.Fatalf("unexpected progress on disk: classLv=%d points=%d MP=%d entries=%q err=%v",
			saved.ProfessionLevel, saved.ProfessionPoints, saved.MP, saved.ProfessionSkills, err)
	}
	w.Do(func() {
		p := w.players[id]
		f := p.fight.b.F[p.fight.slot]
		for _, attempt := range [][2]int{{1, target.Slot}, {0, f.Slot}} {
			if w.prepareProfessionCommand(p, attempt[0], attempt[1]).Kind != battle.None || f.MP != 43 {
				t.Error("invalid slot or friendly target spent MP")
			}
		}
		f.MP = 6
		if w.prepareProfessionCommand(p, 0, target.Slot).Kind != battle.None || f.MP != 6 {
			t.Error("unaffordable command spent MP")
		}
		f.MP = 7
	})
	cl.take()
	w.BattleCommand(id, string(battle.Profession), target.Slot, 0)
	turn, ok = find[*proto.BattleTurn](cl.take())
	if !ok || turn.Self == nil || turn.Self.Mp != 0 {
		t.Fatalf("spent-to-zero MP must be sent to the casting character: %+v", turn)
	}
}
