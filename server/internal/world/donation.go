package world

import (
	"context"
	"encoding/json"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/store"
)

func (w *World) installBattleDonation(room *battleRoom) {
	room.b.DonationWallet = func(player *battle.Fighter) (int, int) {
		if e := room.member(player.Slot); e != nil {
			return e.char.Gold, maxGold(e.char.Trans)
		}
		return 0, 0
	}
	room.b.OnDonation = func(owner, target *battle.Fighter, gold int) bool {
		recipient := room.member(owner.Slot)
		if recipient == nil {
			return false
		}
		var payer *entity
		if target.Player {
			payer = room.member(target.Slot)
			if payer == nil || payer.char.Gold < gold {
				return false
			}
		}
		return w.settleBattleDonation(recipient, payer, gold)
	}
}

func (w *World) settleBattleDonation(recipient, payer *entity, gold int) bool {
	record := func(e *entity, quantity int, withdrawPet bool) (store.BattleWallet, error) {
		c, pets := e.char, *e.pets
		c.Gold += quantity
		if withdrawPet {
			pets.Battle = -1
		}
		c.Pets = pets.String()
		change := store.BattleWallet{CharID: c.ID, Gold: c.Gold, Pets: c.Pets}
		if e.aiActor != nil {
			c.Floor, c.X, c.Y, c.Dir = e.floor, e.x, e.y, e.dir
			c.Items = e.inv.String()
			raw, err := json.Marshal(w.aiActorSnapshotWithPets(e, c, &pets))
			if err != nil {
				return change, err
			}
			change.Key, change.Profile = e.aiActor.key, string(raw)
		}
		return change, nil
	}

	first, err := record(recipient, gold, true)
	if err != nil {
		return false
	}
	changes := []store.BattleWallet{first}
	if payer != nil {
		change, err := record(payer, -gold, false)
		if err != nil {
			return false
		}
		changes = append(changes, change)
	}
	done := make(chan error, 1)
	w.saves <- func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		done <- w.db.CommitBattleWallets(ctx, changes)
	}
	if err := <-done; err != nil {
		w.log.Warn("保存宠物捐献失败", "error", err)
		return false
	}
	recipient.noteResidentGold("宠物捐献")
	recipient.char.Gold += gold
	w.sendStatus(recipient)
	// H5 displays Inventory.Gold. Status has no wallet balance, and the
	// end-of-battle reward check starts after this transfer.
	w.sendInventory(recipient)
	if payer != nil {
		payer.noteResidentGold("被对手宠物捐献")
		payer.char.Gold -= gold
		w.sendStatus(payer)
		w.sendInventory(payer)
	}
	return true
}
