package battle

import "testing"

func TestPhysicalDamageReactionWakesOnlyDamagedFighter(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		result                    Result
		asleepActor, asleepTarget bool
		actorHurt                 bool
	}{
		{name: "direct hit", result: Normal},
		{name: "protection blocks injury", result: Vanished, asleepTarget: true},
		{name: "absorption heals instead", result: Absorbed, asleepTarget: true},
		{name: "mirror damages the caster", result: Reflected, asleepTarget: true, actorHurt: true},
		{name: "trap damages the attacker", result: Trapped, asleepTarget: true, actorHurt: true},
		{name: "a protected hit also leaves a sleeping actor alone", result: Vanished, asleepActor: true, asleepTarget: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(rnd(7))
			a := &Fighter{Slot: 0, Player: true, Level: 50, Atk: 100, Quick: 1, HP: 400, MaxHP: 500}
			d := &Fighter{Slot: SideOffset, Level: 50, Def: 30, Quick: 1, HP: 400, MaxHP: 500}
			d.status[StSleep], a.status[StSleep] = 3, 3
			b.Add(a)
			b.Add(d)
			switch tc.result {
			case Vanished:
				d.Vanish = 1
			case Absorbed:
				d.Absorb = 1
			case Reflected:
				d.Reflect = 1
			case Trapped:
				d.professionTrapTurns, d.professionTrapDamage = 1, 50
			}
			if tc.actorHurt {
				a.status[StSars] = 3
			}
			if !tc.actorHurt && !tc.asleepActor {
				a.status[StSleep] = 0
			}
			event, _ := b.attackOnce(a, d, attackOpts{}, false)
			if event.Result != tc.result || (d.status[StSleep] > 0) != tc.asleepTarget ||
				(a.status[StSleep] > 0) != tc.asleepActor || (a.HP < 400) != tc.actorHurt ||
				event.Status != d.Status() {
				t.Fatalf("incorrect post-hit states: event=%+v hp=%d/%d status=%d/%d", event, a.HP, d.HP, a.Status(), d.Status())
			}
			if tc.actorHurt {
				if event.ActorWakeStatus == nil || *event.ActorWakeStatus != StSars || event.Status != StSleep {
					t.Fatalf("expected an attacker wake event retaining both remaining ailments: %+v", event)
				}
			} else if event.ActorWakeStatus != nil {
				t.Fatalf("an uninjured attacker must not receive a wake event: %+v", event)
			}
		})
	}
}
