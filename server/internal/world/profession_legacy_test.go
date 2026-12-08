package world

import (
	"encoding/json"
	"testing"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestProfessionLegacyMigrationOnLogin(t *testing.T) {
	w, db, _ := setup(t)
	for _, tc := range []struct {
		name, flags                   string
		class, tough, startMP, points int
		wantTough, wantMP, wantPoints int
		skills                        string
		migrates                      bool
	}{
		{"fighter", "12", professionFighter, 10, 85, 0, 975, 85, 3, `[{"ID":63,"Proficiency":5000},{"ID":65,"Proficiency":5000},{"ID":22,"Proficiency":1700}]`, true},
		{"wizard", "12", professionWizard, 10, 145, 9, 990, 100, 3, `[{"ID":64,"Proficiency":5000},{"ID":63,"Proficiency":5000},{"ID":1,"Proficiency":7400}]`, true},
		{"hunter", "12", professionHunter, 10, 90, 8, 985, 90, 3, `[{"ID":65,"Proficiency":5000},{"ID":44,"Proficiency":1142},{"ID":63,"Proficiency":5000}]`, true},
		{"zero", "12", professionHunter, 0, 90, 2, 0, 90, 4, `[{"ID":63,"Proficiency":5000}]`, true},
		{"already", "12,155", professionWizard, 10, 145, 7, 1000, 145, 7, `[{"ID":63,"Proficiency":5000}]`, false},
		{"no_class", "12", professionNone, 10, 85, 0, 1000, 85, 0, "", false},
		{"bad_json", "12", professionHunter, 10, 65, 3, 1000, 65, 3, "invalid", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			acc, err := db.CreateAccount(t.Context(), tc.name, "pw", "")
			if err != nil {
				t.Fatal(err)
			}
			c, err := db.CreateCharacter(t.Context(), store.Character{
				AccountID: acc.ID, Name: tc.name, Floor: 1000, X: 47, Y: 82, Level: 80,
				Vital: 30, Tgh: tc.tough, MP: tc.startMP, Profession: tc.class,
				ProfessionLevel: 4, ProfessionPoints: tc.points, ProfessionSkills: tc.skills,
				EndEvents: tc.flags, NowEvents: "22",
			})
			if err != nil {
				t.Fatal(err)
			}
			id := int(c.ID)
			for n := 0; n < 2; n++ {
				cl := &fakeClient{}
				w.Enter(c, cl)
				status, ok := find[*proto.Status](cl.take())
				if !ok || status.Tgh != tc.wantTough/100 || status.Mp != tc.wantMP {
					t.Fatalf("login %d sent unexpected stats: %+v", n, status)
				}
				w.Do(func() {
					if fighter := w.playerFighter(w.players[id], 0); fighter.Base[2] != float64(tc.wantTough) {
						t.Errorf("fighter toughness = %f, want %d", fighter.Base[2], tc.wantTough)
					}
				})
				flushSaves(w) // Verify the migration was persisted before logout.
				c, err = db.GetCharacter(t.Context(), acc.ID, c.ID)
				if err != nil || rawToughness(&c) != tc.wantTough || c.ProfessionPoints != tc.wantPoints || c.MP != tc.wantMP ||
					!hasFlag(c.EndEvents, 12) || !hasFlag(c.NowEvents, 22) || hasFlag(c.EndEvents, 155) != (tc.migrates || tc.name == "already") {
					t.Fatalf("login %d stored unexpected migration: %+v error=%v", n, c, err)
				}
				if tc.migrates {
					var learned []learnedProfessionSkill
					if c.ProfessionSkills != "" && json.Unmarshal([]byte(c.ProfessionSkills), &learned) != nil {
						t.Fatalf("bad migrated skills: %q", c.ProfessionSkills)
					}
					if len(learned) != 4-tc.wantPoints || len(learned) == 1 && learned[0].Proficiency == 5000 {
						t.Fatalf("wrong skills retained: %+v", learned)
					}
					if tc.class == professionWizard && c.ProfessionBaseMP != 100 {
						t.Fatal("wizard's legacy maximum MP reset was not persisted")
					}
				} else if c.ProfessionSkills != tc.skills {
					t.Fatalf("untouched case changed skill record: %q", c.ProfessionSkills)
				}
				w.Leave(id, cl)
				flushSaves(w)
			}
		})
	}
}

func TestProfessionLegacySkillPointsCannotBecomeNegative(t *testing.T) {
	p := &entity{char: store.Character{Profession: professionHunter, ProfessionLevel: 1, ProfessionPoints: 9,
		ProfessionSkills: `[{"ID":44,"Proficiency":2000},{"ID":45,"Proficiency":4200}]`}}
	if !migrateProfessionSkills(p) || p.char.ProfessionPoints != 0 || !p.eventDone(155) {
		t.Fatalf("expected zero points, got %+v", p.char)
	}
}
