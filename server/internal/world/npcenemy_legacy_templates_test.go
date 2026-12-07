package world

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestShippedLegacyEnemyTemplates(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if _, err := os.Stat(filepath.Join(dir, "npc", "add80", "eden2", "kraken", "kraken88.create")); dir == "" || os.IsNotExist(err) {
		t.Skip("set the shipped add80 data directory")
	} else if err != nil {
		t.Fatal(err)
	}
	w, db, _ := setup(t)
	want := map[string]int{
		"angelfire": 4, "ev88_02": 1, "ev88_05": 1, "ev88_07": 1,
		"event81_3f": 15, "event83_18": 1, "saveking2pk": 1, "sin": 1,
	}
	counts := make(map[string]int)
	var kraken *entity
	w.Do(func() {
		for _, floor := range w.floors {
			for _, actor := range floor {
				if actor.npc == nil || want[actor.npc.Type] == 0 {
					continue
				}
				counts[actor.npc.Type]++
				if actor.npc.Function != "NPCEnemy" || !w.npcEnemyValid(actor) {
					var missing []string
					ids := enemyNo(actor.npc.Arg, 64)
					for i, id := range ids {
						if i < npcEnemyMaxEnemy && w.game.Battle.Enemies[data.Atoi(id)] == nil {
							missing = append(missing, id)
						}
					}
					t.Errorf("unusable %s on floor %d, function=%q, missing enemy IDs: %s", actor.npc.Type, actor.floor, actor.npc.Function, strings.Join(missing, ","))
				}
				if actor.npc.Type == "ev88_02" {
					kraken = actor
				}
			}
		}
	})
	for kind, n := range want {
		if counts[kind] != n {
			t.Errorf("%s count %d, want %d", kind, counts[kind], n)
		}
	}
	if kraken == nil || t.Failed() {
		return
	}
	c, cl := besideNPC(t, w, db, "kraken rehearsal", kraken)
	id := int(c.ID)
	w.Do(func() {
		w.face(w.players[id], kraken)
	})
	cl.take()
	w.Talk(id, kraken.id)
	if rejected, _ := find[*proto.NpcTalk](cl.take()); rejected == nil {
		t.Fatal("Kraken must refuse entry without the configured quest item")
	}
	w.Do(func() {
		p := w.players[id]
		p.inv[data.EquipSlots] = &Item{ID: 2414}
		p.char.Level = 100
		p.setEventDone(81)
		p.setEventNow(88)
		if got := p.fight; got != nil {
			t.Error("unqualified player was allowed to start the encounter")
		}
	})
	w.Talk(id, kraken.id)
	msgs := cl.take()
	if prompt, _ := find[*proto.NpcWindow](msgs); prompt != nil {
		w.NpcWindowReply(id, kraken.id, prompt.Seq, BtnYes, "")
		msgs = cl.take()
	}
	fight, _ := find[*proto.BattleStart](msgs)
	if fight == nil {
		t.Fatal("Kraken with the required item did not enter combat")
	}
	w.Do(func() {
		e := w.players[id]
		if e.fight == nil || e.fight.room.npc != kraken {
			t.Error("fight did not originate in the restored native NPC")
		}
	})
	result := npcEnemyWin(t, w, id, cl)
	floor, _ := find[*proto.EnterFloor](result)
	if floor == nil || floor.Floor != 60213 || floor.X != 18 || floor.Y != 12 {
		t.Fatalf("winning with the original quest flags did not reach the original destination: %+v", floor)
	}
}
