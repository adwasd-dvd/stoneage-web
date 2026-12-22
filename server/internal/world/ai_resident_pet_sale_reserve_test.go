package world

import "testing"

// The ordinary duplicate was eligible when the resident left for the shop.
// A reservation acquired on the way must still prevent the actual sale.
func TestResidentNPCPetSaleReservation(t *testing.T) {
	for _, mode := range []string{"quest", "auto-swap", "practice", "escort", "standby", "event", "fused", "katan", "name-lock", "ordinary"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, _, _ := ledgerResident(t, w, "on")
				e.char.Gold = 10000
				e.clearEventNow(15)
				keep := &Pet{Name: "备用宠", TempNo: 74, Owner: e.char.ID, Level: 10, GetLevel: 2, HP: 25}
				spare := *keep
				spare.Level = 2
				e.pets = &petBag{Pets: [PetSlots]*Pet{keep, &spare}, Battle: 0, Ride: -1}
				if w.residentSalePetSlot(e) != 1 || w.residentRewardStorageSlot(e) != 1 {
					t.Fatal("missing ordinary duplicate before departure")
				}
				buyer := w.residentPetBuyer(e, fishingCircuit.petShopFloor, 1, false)
				if buyer == nil {
					t.Fatal("missing pet buyer")
				}
				switch mode {
				case "quest":
					e.setEventNow(15)
				case "auto-swap":
					spare.AutoSwap = true
				case "practice":
					e.aiActor.resident.practicePet = &spare
				case "escort":
					e.aiActor.resident.previousBattlePet = &spare
				case "standby":
					e.pets.Standby = 1 << 1
				case "event":
					spare.EventPet = true
				case "fused":
					spare.Fused = 1
				case "katan":
					spare.KatanCatch = true
				case "name-lock":
					key := int64(1)
					spare.NameKey = &key
				}
				c := residentCounter(buyer)
				w.placeOnFloor(e, buyer.floor, c.x, c.y, 0)
				gold := e.char.Gold
				if mode != "ordinary" {
					if w.residentSalePetSlot(e) >= 0 || w.residentRewardStorageSlot(e) >= 0 {
						t.Error("reserved pet offered for sale or deposit")
					}
					if w.sellResidentPet(e) || e.char.Gold != gold || e.pets.Pets[1] != &spare || e.pets.Pets[0] != keep || len(e.pets.Pool) != 0 {
						t.Fatal("reservation lost at counter")
					}
					switch mode {
					case "quest":
						e.clearEventNow(15)
					case "auto-swap":
						spare.AutoSwap = false
					default:
						return
					}
				}
				quote := w.petSellCost(e, buyer, &spare)
				if quote <= 0 || w.residentRewardStorageSlot(e) != 1 || !w.sellResidentPet(e) || e.char.Gold != gold+quote || e.pets.Pets[1] != nil || e.pets.Pets[0] != keep || w.sellResidentPet(e) {
					t.Error("expected one ordinary sale at the NPC price")
				}
			})
		})
	}
}
