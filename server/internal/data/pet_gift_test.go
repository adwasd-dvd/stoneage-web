package data

import "testing"

func TestRepairPetGifts(t *testing.T) {
	old := ItemDef{ID: 20810, Image: 24309, Name: "神秘礼物", Memo: "随机获取1D", Type: ItemOther, Field: 2, UseFunc: "ITEM_MysteriousGift", Argument: "2|1479|"}
	for _, change := range []func(*ItemDef){
		func(d *ItemDef) { d.Name = "other" },
		func(d *ItemDef) { d.Image++ },
		func(d *ItemDef) { d.Argument = "2|1479|2547" },
		func(d *ItemDef) { d.UseFunc = "ITEM_Gold" },
		func(d *ItemDef) { d.Field = 1 },
		func(d *ItemDef) { d.Target = 1 },
		func(d *ItemDef) { d.Type = ItemDish },
	} {
		d := old
		change(&d)
		before := d
		repairPetGifts(map[int]*ItemDef{d.ID: &d})
		if d.Argument != before.Argument || d.Memo != before.Memo {
			t.Fatal("rewrote a different gift")
		}
	}
}
