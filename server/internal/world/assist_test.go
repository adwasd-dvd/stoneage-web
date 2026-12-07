package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestAssistWildReductionUsesLeaderAndSuspendsDuringHunt(t *testing.T) {
	w := &World{}
	leader := &entity{kind: "player"}
	member := &entity{kind: "player"}
	p := &party{}
	p.slots[0], p.slots[1] = leader, member
	leader.party, member.party = p, p
	if !w.assistReducesWild(leader) || !w.assistReducesWild(member) {
		t.Fatal("ordinary wild encounters should be reduced by default")
	}
	leader.assist.hunt = "stationary"
	if w.assistReducesWild(member) {
		t.Fatal("a hunt should bypass the team's reduction")
	}
	leader.assist.stopStationary()
	if !w.assistReducesWild(member) {
		t.Fatal("walking away should restore the team's reduction")
	}
	leader.assist.regularEncounters = true
	if w.assistReducesWild(member) {
		t.Fatal("only the leader controls the group's reduction")
	}
}

func TestAssistStationaryPreservesNativeProtection(t *testing.T) {
	w, db, g := setup(t)
	x, y := walkableAt(t, g, 2000)
	c := newChar(t, db, "assisthunt", 2000, x, y)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		next := time.Time{}
		w.assistStationary(e, &next)
		if next.Sub(w.now()) < 9*time.Second {
			t.Fatal("stationary hunt should wait about 10 seconds before rolling")
		}
		e.noenemy = 10
		next = w.now().Add(-time.Second)
		w.assistStationary(e, &next)
		if !next.Before(w.now()) || e.fight != nil {
			t.Fatal("native protection should block the stationary hunt")
		}
	})
}

func TestAssistRecoversThroughNativeFieldSpirit(t *testing.T) {
	w, db, g := setup(t)
	x, y := walkableAt(t, g, 2000)
	c := newChar(t, db, "assistheal", 2000, x, y)
	w.Enter(c, &fakeClient{})
	id := int(c.ID)
	var def *data.ItemDef
	for _, candidate := range g.Items {
		if m := g.Battle.Magics[candidate.MagicID]; m != nil && m.Field != 1 &&
			m.Func == "MAGIC_OtherRecovery" && candidate.MagicMP > 0 && candidate.MagicMP <= 100 &&
			argNum(" "+m.Option, " ", 0) > 2 && data.EquipSlot(candidate.Type) >= 0 {
			def = candidate
			break
		}
	}
	if def == nil {
		t.Fatal("missing field recovery spirit")
	}
	w.ConfigureAssist(id, proto.AssistConfig{HealHP: 80, Spirits: true})
	w.Do(func() {
		e := w.players[id]
		e.char.Vital = 20
		e.char.HP, e.char.MP = 1, 100
		e.inv[data.EquipSlot(def.Type)] = w.newItem(def)
		if !w.tickAssistRecovery(e) || e.char.HP <= 1 || e.char.MP != 100-def.MagicMP {
			t.Errorf("field heal %s failed: HP=%d MP=%d (cost %d)", def.Name, e.char.HP, e.char.MP, def.MagicMP)
		}
	})
}
