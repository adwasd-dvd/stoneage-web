package battle

import (
	"testing"

	"sa/server/internal/data"
)

func TestEventToxicationBattleRecovery(t *testing.T) {
	b := New(rnd(19))
	caster, target := player(0), player(1)
	target.HP, target.MP, target.Toxicated = 5, 20, true
	target.Ride = &Mount{HP: 5, MaxHP: 60}
	target.Suit = EquipmentSuit{RoundHP: 15, RoundMP: 10}
	b.Add(caster)
	b.Add(target)
	var notices []int
	b.Notice = func(slot int, msg string) {
		if msg == ToxicationRecoveryMessage {
			notices = append(notices, slot)
		}
	}
	var events []Event
	b.magicRecovery(caster, Command{Target: 1, Magic: &data.Magic{Option: "30", Target: data.MagicTargetOther, Func: "MAGIC_OtherRecovery"}}, &events)
	b.useItem(caster, Command{Target: 1, ItemFunc: "ITEM_useRecovery", ItemArg: "体20"}, &events)
	if len(events) != 1 || !events[0].Consume {
		t.Fatalf("battle HP item must be consumed even while its target cannot heal: %+v", events)
	}
	b.imprecate(caster, Command{Target: 1, ItemArg: "恩:20x4"}, &events)
	b.tickImprecate(target, &events)
	if target.HP != 5 || target.Ride.HP != 5 || target.MP != 30 || target.imprecate[1][1] != 0 {
		t.Errorf("HP, mount HP, MP and stored blessing: %d, %d, %d, %v", target.HP, target.Ride.HP, target.MP, target.imprecate)
	}
	if len(notices) != 3 {
		t.Errorf("expected three explicit declines and silent round recovery, got %v", notices)
	}
	for _, slot := range notices {
		if slot != target.Slot {
			t.Errorf("heal decline belongs to the target, got %v", notices)
		}
	}
	target.Toxicated = false
	b.tickImprecate(target, &events)
	if target.HP != 20 || target.Ride.HP != 20 || target.MP != 40 {
		t.Errorf("detoxified suit is still blocked: %d, %d, %d", target.HP, target.Ride.HP, target.MP)
	}
}
