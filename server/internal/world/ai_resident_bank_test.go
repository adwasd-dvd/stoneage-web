package world

import (
	"testing"
	"time"
)

func checkPersonalBank(t *testing.T, phase string, e *entity, want fmChar, fame, cash int) {
	t.Helper()
	saved := parseFmChar(e.char.Family)
	if e.fmc != want || saved != want || e.char.Fame != fame || e.char.Gold != cash {
		t.Errorf("%s: active=%+v saved=%+v fame=%d cash=%d, want %+v fame=%d cash=%d",
			phase, e.fmc, saved, e.char.Fame, e.char.Gold, want, fame, cash)
	}
}

func TestResidentBankSurvivesFame(t *testing.T) {
	for _, tc := range []struct {
		name    string
		account fmChar
	}{
		{"empty", fmChar{}},
		{"momentum_only", fmChar{Momentum: 67}},
		{"small", fmChar{Bank: 121, Momentum: 9}},
		{"large", fmChar{Bank: 500_000, Momentum: 173}},
		{"limit", fmChar{Bank: fmMaxBank, Momentum: maxMomentum - 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				want := tc.account
				const cash = 812
				fame := 23
				for login := 0; login < 2; login++ {
					// Load a fresh roster from SQLite, not the suspended profile.
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					p := w.aiActors.profiles[aiCompanionProfiles]
					if login == 0 {
						p.char.Gold, p.char.Fame = cash, fame
						p.char.Family = want.String()
					}
					w.startAIResident(p)
					if p.entity == nil {
						t.Error("resident did not enter")
						return
					}
					checkPersonalBank(t, "login", p.entity, want, fame, cash)
					if login == 0 {
						w.earnFame(p.entity, 7)
						want.Momentum = min(maxMomentum, want.Momentum+7)
						fame += 7
						checkPersonalBank(t, "earned fame", p.entity, want, fame, cash)
					}
					w.removeAIActor(p)
					if !w.Flush(8 * time.Second) {
						t.Error("resident save timeout")
						return
					}
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}

func TestPlayerBankSurvivesFame(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "bank-login", fishingVillage, 91, 90)
	want := fmChar{Bank: 678_901, Momentum: 49}
	c.Family, c.Gold, c.Fame = want.String(), 812, 23
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	exChar(w, id, func(e *entity) {
		checkPersonalBank(t, "login", e, want, 23, 812)
		w.earnFame(e, 7)
		want.Momentum += 7
		checkPersonalBank(t, "earned fame", e, want, 30, 812)
	})
	<-w.Leave(id, cl)
	if !w.Flush(8 * time.Second) {
		t.Fatal("player save timeout")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, &fakeClient{})
	exChar(w, id, func(e *entity) {
		checkPersonalBank(t, "relogin", e, want, 30, 812)
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
