package world

import (
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// The item marker survives a reload even when there is no active fare plan.
func TestResidentRewardRecoveryAfterReload(t *testing.T) {
	w, _, game := setup(t)
	const first = data.EquipSlots
	w.Do(func() {
		e, _, _ := waitCapResident(t, w, false)
		e.inv = &inventory{}
		e.inv[first] = w.newItem(game.Items[1612])
		e.inv[first].QuestReward = true
		e.inv[first+1] = w.newItem(game.Items[1612])
		w.removeAIActor(e.aiActor)
	})
	if !w.Flush(10 * time.Second) {
		t.Fatal("resident save did not finish")
	}
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		w.startAIResident(p)
		e := p.entity
		if e == nil || w.savingResidentQuestFare(e) || w.countItem(e, 1612) != 2 {
			t.Error("expected two rations without an active fare plan")
			return
		}
		reward, pet := e.inv[first], w.petAt(e, e.pets.Battle)
		if reward == nil || !reward.QuestReward || pet == nil {
			t.Error("missing saved reward or battle pet")
			return
		}
		key := fieldMedicineKey(reward, game.Items[1612], true)
		if key == "" || w.recoverySlotForChoice(e, true, false, 11, key, false) != first+1 ||
			w.residentRecoverySlotFor(e, true, true, 11) != first+1 {
			t.Error("matching medicine or battle choice did not skip the reward")
		}
		pet.HP = 1
		if !w.recoverResidentFieldPet(e) || pet.HP <= 1 || e.inv[first+1] != nil {
			t.Error("expected field treatment with the ordinary ration")
		}
		pet.HP = 1
		if w.recoverResidentFieldPet(e) || pet.HP != 1 || e.inv[first] != reward ||
			!reward.QuestReward || w.petAt(e, e.pets.Battle) != pet {
			t.Error("reward-only inventory must not feed or replace the battle pet")
		}
	})
}

func TestResidentRewardPartyHealing(t *testing.T) {
	const first = data.EquipSlots
	for _, tc := range []struct {
		name     string
		resident bool
		ordinary bool
		wantSlot int
	}{
		{"reward alone", true, false, -1},
		{"ordinary behind reward", true, true, first + 1},
		{"nonresident companion", false, true, first},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, id, _ := newSummonFixture(t, 30, 31)
			w.Do(func() {
				leader := w.players[id]
				peer := w.aiActors.profiles[aiCompanionProfiles].entity
				if !tc.resident {
					peer = w.spawnAIActor(w.aiActors.profiles[2], leader, 3)
				}
				if peer == nil || isResident(peer) != tc.resident {
					t.Error("missing companion of the expected type")
					return
				}
				peer.inv = &inventory{}
				reward := w.newItem(w.game.Items[1612])
				reward.QuestReward = true
				peer.inv[first] = reward
				if tc.ordinary {
					peer.inv[first+1] = w.newItem(w.game.Items[1612])
				}
				w.attachCompanion(leader, peer.aiActor)
				if peer.party == nil || peer.party != leader.party || peer.aiActor.owner != leader {
					t.Error("companion did not join")
					return
				}
				arena := battle.New(rand.New(rand.NewPCG(2178, 2520)))
				arena.Add(&battle.Fighter{Slot: 0, HP: 30, MaxHP: 100, Player: true})
				arena.Add(&battle.Fighter{Slot: 1, HP: 100, MaxHP: 100, Player: true})
				arena.Add(&battle.Fighter{Slot: 10, HP: 100, MaxHP: 100})
				room := &battleRoom{b: arena}
				leader.fight = &fight{room: room, b: arena, slot: 0, pet: -1}
				peer.fight = &fight{room: room, b: arena, slot: 1, pet: -1}
				defer func() { leader.fight, peer.fight = nil, nil }()
				w.aiBattleCommands(peer)
				cmd := peer.fight.cmd
				if cmd == nil || (cmd.Kind == battle.UseItem) != (tc.wantSlot >= 0) ||
					cmd.Kind == battle.UseItem && (cmd.ItemSlot != tc.wantSlot || cmd.Target != 0) {
					t.Errorf("expected healing slot %d, got %+v", tc.wantSlot, cmd)
					return
				}
				turn := arena.Resolve(map[int]battle.Command{
					0: {Kind: battle.Guard}, 1: *cmd, 10: {Kind: battle.Guard},
				})
				w.afterMemberTurn(peer, turn)
				if (arena.F[0].HP > 30) != (tc.wantSlot >= 0) || w.countItem(peer, 1612) != 1 ||
					tc.wantSlot >= 0 && peer.inv[tc.wantSlot] != nil ||
					tc.resident && (peer.inv[first] != reward || !reward.QuestReward) {
					t.Error("unexpected healing or ration consumption after settlement")
				}
			})
		})
	}
}

func TestResidentRewardRecruitmentStock(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		e, _, _ := waitCapResident(t, w, false)
		e.aiActor.medic = true
		e.inv = &inventory{}
		price := w.recruitmentMedicinePrice(e)
		if price <= 1 {
			t.Error("expected a priced medicine in the fishing village")
			return
		}
		e.char.Gold = w.residentProtectedGold(e) + price - 1
		const first = data.EquipSlots
		e.inv[first] = w.newItem(game.Items[1612])
		e.inv[first].QuestReward = true
		if w.recoveryItemSlot(e) >= 0 || w.recruitmentMedicineGap(e) != 1 {
			t.Error("reward incorrectly counted as usable medicine")
		}
		e.inv[first+1] = w.newItem(game.Items[1612])
		if w.recoveryItemSlot(e) != first+1 || w.recruitmentMedicinePrice(e) != 0 {
			t.Error("ordinary ration should prevent a redundant medicine purchase")
		}
	})
}
