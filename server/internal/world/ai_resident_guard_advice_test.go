package world

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

const (
	adviceGuardFile = "100/sb_dpd.arg"
	earlyGuardFile  = "100/sb_kbu.arg" // passed once event 41 is taken
	topGuardFile    = "100/sb_kgi.arg" // the original gives it the same name
)

// guardAdviceGame is a hand-made world: the fishing village with one feather
// counter, and the Katan outskirts with the cave gate and its first guardian.
// It needs no original data, so these cases never skip.
func guardAdviceGame() *data.Game {
	floor := func(id, size int) *data.Floor {
		return &data.Floor{ID: id, W: size, H: size, Tiles: slices.Repeat([]uint16{1}, size*size), Objs: make([]uint16, size*size)}
	}
	npc := func(floor, x, y int, name, function, arg string, args ...string) data.NPC {
		return data.NPC{Floor: floor, X: x, Y: y, X1: x, Y1: y, X2: x, Y2: y, Name: name, Sprite: 1, Function: function, Arg: arg, Args: args}
	}
	g := &data.Game{
		Floors: map[int]*data.Floor{},
		Tiles:  data.TileSet{0: {Walkable: 1}, 1: {Walkable: 1}},
		Items: map[int]*data.ItemDef{
			900001: {ID: 900001, Name: "卡坦羽毛", UseFunc: "ITEM_useWarp", Argument: "0 1400 40 40", Cost: 7500},
			2414:   {ID: 2414, Name: "不可思议的贝壳"},
		},
		Battle: &data.BattleData{LevelExp: slices.Repeat([]int{1 << 20}, 200),
			Enemies: map[int]*data.Enemy{77: {ID: 77, TempNo: 7, LvMin: 90, LvMax: 90}, 78: {ID: 78, TempNo: 7, LvMin: 80, LvMax: 80}},
			Temps:   map[int]*data.EnemyTemp{7: {TempNo: 7, Name: "守护兽"}}},
		Quests: []data.JobDaily{{ID: 42, State: "已完成"}},
		Ride:   &data.Ride{}, Elders: map[int]data.Hometown{1: data.Hometowns[1], 5: {Floor: 2000, X: 65, Y: 58}},
		NPCs: map[int][]data.NPC{
			fishingVillage: {npc(fishingVillage, 91, 88, "羽毛店", "ItemShop", "buy_rate:1.0|ItemList:900001")},
			100: {npc(100, 278, 325, "守门人", "WarpMan", "FREE:LV>69&ENDEV=4|WARP:11201,10,10"),
				npc(100, 343, 350, "守护兽", "NPCEnemy", "enemyno:77", "file:"+adviceGuardFile)},
			11208: {npc(11208, 42, 38, "风的守护兽", "NPCEnemy", "enemyno:78", "file:"+earlyGuardFile)},
			11214: {npc(11214, 41, 36, "风的守护兽", "NPCEnemy", "enemyno:78", "file:"+topGuardFile)},
		},
	}
	for _, id := range []int{1000, 1006, 2006, 1400, 11201, 11208, 11214} {
		g.Floors[id] = floor(id, 100)
	}
	g.Floors[fishingVillage] = floor(fishingVillage, 200)
	g.Floors[100], g.Floors[fishingOutskirts] = floor(100, 700), floor(fishingOutskirts, 700)
	return g
}

type guardAdviceCase struct {
	t     *testing.T
	w     *World
	now   *time.Time
	es    []*entity
	plan  activities.Plan
	prog  *activities.Script
	guard *entity
	key   string
	// during runs once, inside the next fight, before its result is settled.
	during func()
}

func newGuardAdviceCase(t *testing.T, w *World, residents int, forum bool) *guardAdviceCase {
	t.Helper()
	es, now := bbsResidents(t, w, residents, forum)
	w.RecordAIHistory, w.Rules.EncounterRate = true, 0
	w.aiActors.adaptiveTraining = true
	w.rnd = rand.New(rand.NewPCG(7, 13))
	c := &guardAdviceCase{t: t, w: w, now: now, es: es, plan: activityPlanByID(t, "genou-cave")}
	c.prog = &activities.Script{ID: "test-genou", Title: c.plan.Title, Code: [][]string{{"activity", c.plan.ID}}}
	w.aiActors.activityScripts = map[string]*activities.Script{c.plan.ID: c.prog}
	w.aiActors.scripts = map[string]*activities.Script{c.prog.ID: c.prog}
	for _, n := range w.floors[100] {
		if n.npc != nil && slices.Contains(n.npc.Args, "file:"+adviceGuardFile) {
			c.guard = n
		}
	}
	if c.key = w.residentGuardKey(c.guard); c.key == "" {
		t.Fatal("missing guardian")
	}
	for _, e := range es {
		c.levels(e, 80, 80)
		e.inv = &inventory{}
		e.setEventDone(4)
	}
	return c
}

func (c *guardAdviceCase) levels(e *entity, level, pet int) {
	e.char.Level = level
	e.pets.Pets, e.pets.Battle = [5]*Pet{{Name: "战宠", TempNo: 7, Level: pet, VariableAI: 10000, Str: 4000, Tgh: 4000, Vital: 4000, Dex: 4000}}, 0
	e.pets.Pets[0].HP = c.w.petMaxHP(e.pets.Pets[0])
	e.char.HP, e.char.MP = c.w.maxHPMP(e)
}

// fight settles a real solo battle at the guardian through endMember.
func (c *guardAdviceCase) fight(e *entity, result string) {
	c.t.Helper()
	w, r := c.w, e.aiActor.resident
	w.placeOnFloor(e, 100, 343, 356, 0)
	if r.script == nil {
		w.startResidentScript(e, c.prog)
	}
	enemy := &battle.Fighter{Name: "守护兽", Level: 90, HP: 1000, MaxHP: 1000, Atk: 1, Def: 1, Quick: 1, Slot: 10}
	w.startBattleWith(e, []*battle.Fighter{enemy}, c.guard, func(string, []*entity) {})
	ft := e.fight
	if ft == nil {
		c.t.Fatal("no battle")
	}
	if ft.room.timer != nil {
		ft.room.timer.Stop()
	}
	if during := c.during; during != nil {
		c.during = nil
		during()
	}
	win := 0
	switch result {
	case "lose":
		ft.b.F[ft.slot].HP, win = 0, 1
	case "escape":
		ft.b.F[ft.slot].Escaped = true
	}
	if got := w.endMember(e, win); got != result {
		c.t.Fatalf("battle result %q, want %q", got, result)
	}
	if r.script != nil {
		w.finishResidentScript(e, "测试结束", false)
	}
	r.returning = false
}

// at runs fn against another guardian.
func (c *guardAdviceCase) at(floor int, file string, fn func()) {
	c.t.Helper()
	old := c.guard
	defer func() { c.guard = old }()
	for _, n := range c.w.floors[floor] {
		if n.npc != nil && slices.Contains(n.npc.Args, "file:"+file) {
			c.guard = n
			fn()
			return
		}
	}
	c.t.Fatalf("missing guardian %s", file)
}

// reload saves everyone and starts a new world from the database.
func (c *guardAdviceCase) reload(g *data.Game, at time.Time) (*guardAdviceCase, func()) {
	c.t.Helper()
	for _, e := range c.es {
		c.w.saveAIActor(e)
	}
	if !c.w.Flush(8 * time.Second) {
		c.t.Fatal("flush timeout")
	}
	w := New(g, c.w.db, c.w.log, 1)
	re := newGuardAdviceCase(c.t, w, len(c.es), true)
	*re.now = at
	for i, e := range re.es {
		if e.aiActor.key != c.es[i].aiActor.key {
			c.t.Fatal("residents changed places")
		}
	}
	return re, func() {
		w.Flush(8 * time.Second)
		close(w.saves)
	}
}

func (c *guardAdviceCase) help() []*ResidentBBSPost {
	var out []*ResidentBBSPost
	for _, p := range c.w.aiActors.bbs.posts {
		if p.Event != nil && p.Event.QuestHelp != nil && p.Event.QuestHelp.Reason == questHelpDefeat {
			out = append(out, p)
		}
	}
	return out
}

func (c *guardAdviceCase) hold(e *entity) time.Time {
	return e.aiActor.resident.nativeRouteFees[genouDeathHoldKey]
}

func (c *guardAdviceCase) tick(d time.Duration, es ...*entity) {
	for end := c.now.Add(d); c.now.Before(end); {
		*c.now = c.now.Add(time.Minute)
		for _, e := range es {
			c.w.stepResidentGuardAdvice(e)
		}
	}
}

// ready puts the resident at the counter, rested and with money for the trip.
func (c *guardAdviceCase) ready(e *entity) {
	c.t.Helper()
	w, r := c.w, e.aiActor.resident
	r.returning, r.nextPetQuest, r.circuit = false, time.Time{}, w.fishingResidentCircuit()
	e.inv = &inventory{}
	e.char.Gold = 200000
	e.char.HP, e.char.MP = w.maxHPMP(e)
	for _, pet := range e.pets.Pets {
		if pet != nil {
			pet.HP = w.petMaxHP(pet)
		}
	}
	w.placeOnFloor(e, fishingVillage, 91, 90, 0)
	offer := w.residentFeatherOffer(e, e.floor, "feather:1400", e.char.Gold)
	if offer.shop == nil {
		c.t.Fatal("missing feather counter")
	}
	at := residentCounter(offer.shop)
	w.placeOnFloor(e, fishingVillage, at.x, at.y, 0)
}

// buys offers the paid departure through the scored action, as a resident
// choosing this quest would, and reports whether money left the purse.
func (c *guardAdviceCase) buys(e *entity) bool {
	c.t.Helper()
	c.ready(e)
	w := c.w
	e.stepTokens = StepBurst
	gold := e.char.Gold
	w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: c.plan.ID, Script: c.prog.ID})
	return e.char.Gold < gold
}

func runGuardAdvice(t *testing.T, residents int, forum bool, check func(*guardAdviceCase)) {
	t.Helper()
	w, _, _ := setupWithGame(t, guardAdviceGame())
	done := false
	w.Do(func() { check(newGuardAdviceCase(t, w, residents, forum)); done = true })
	if !done || w.Panics() != 0 {
		t.Fatalf("case ran to its end: %v, world panics: %d", done, w.Panics())
	}
}

// Same resident, money, levels and clock; only the peer's evidence differs.
func TestResidentGuardAdviceChangesTheNextPurchase(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*guardAdviceCase)
		buys  bool
	}{
		{"no answer", func(*guardAdviceCase) {}, true},
		{"peer win", func(c *guardAdviceCase) { c.levels(c.es[1], 95, 92); c.fight(c.es[1], "win") }, false},
		{"peer lost too", func(c *guardAdviceCase) { c.levels(c.es[1], 95, 92); c.fight(c.es[1], "lose") }, true},
		{"peer escaped", func(c *guardAdviceCase) { c.levels(c.es[1], 95, 92); c.fight(c.es[1], "escape") }, true},
		{"already at those levels", func(c *guardAdviceCase) { c.levels(c.es[1], 80, 80); c.fight(c.es[1], "win") }, true},
		{"another life's levels", func(c *guardAdviceCase) {
			c.es[1].char.Trans = 1
			c.levels(c.es[1], 95, 92)
			c.fight(c.es[1], "win")
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runGuardAdvice(t, 2, true, func(c *guardAdviceCase) {
				author := c.es[0]
				c.fight(author, "lose")
				lost := *c.now
				if !c.hold(author).Equal(lost.Add(residentScriptDeathHold)) {
					t.Fatalf("native hold changed: %v", c.hold(author).Sub(lost))
				}
				*c.now = c.now.Add(time.Minute)
				tc.setup(c)
				c.tick(residentScriptDeathHold+5*time.Minute, author)
				if got := c.buys(author); got != tc.buys {
					t.Fatalf("bought=%v want %v (hold %v after the loss)", got, tc.buys, c.hold(author).Sub(lost))
				}
				if _, held := c.w.residentGuardAdvice(author, c.plan.ID); held == tc.buys {
					t.Fatalf("advice view %v disagrees with the purchase", held)
				}
			})
		})
	}
}

func TestResidentGuardAdviceLoop(t *testing.T) {
	runGuardAdvice(t, 3, true, func(c *guardAdviceCase) {
		author, peer, other := c.es[0], c.es[1], c.es[2]
		// The peer won before anyone asked and answers from that record.
		c.levels(peer, 95, 92)
		c.fight(peer, "win")
		if len(c.help()) != 0 {
			t.Fatal("a win alone must not post")
		}
		c.fight(author, "lose")
		posts := c.help()
		if len(posts) != 1 {
			t.Fatalf("want one question, got %d", len(posts))
		}
		h := posts[0].Event.QuestHelp
		raw, _ := json.Marshal(posts[0].Event)
		if posts[0].AuthorName != "匿名居民" || strings.Contains(string(raw), author.name) || strings.Contains(string(raw), author.aiActor.key) || posts[0].Event.Level != 0 {
			t.Fatalf("question exposes its author: %s", raw)
		}
		c.tick(time.Minute, peer, author)
		if h.Proof != questProofWin || h.WitnessLevel != 95 || h.WitnessPet != 92 || h.Resolved {
			t.Fatalf("bad answer %+v", h)
		}
		if a, ok := c.w.residentGuardAdvice(author, c.plan.ID); !ok || a.Level != 95 || a.PetLevel != 92 || a.Post != posts[0].ID {
			t.Fatalf("advice not adopted: %+v %v", a, ok)
		}
		// A third resident losing to the same guardian reads the same thread.
		c.fight(other, "lose")
		c.tick(time.Minute, other)
		if len(c.help()) != 1 {
			t.Fatal("same guardian asked twice")
		}
		if _, ok := c.w.residentGuardAdvice(other, c.plan.ID); !ok {
			t.Fatal("second reader ignored the answer")
		}
		c.tick(time.Hour, author)
		if c.buys(author) {
			t.Fatal("bought while short of the advised levels")
		}
		// Only the character has caught up: still short.
		c.levels(author, 95, 91)
		c.tick(time.Minute, author)
		if _, ok := c.w.residentGuardAdvice(author, c.plan.ID); !ok {
			t.Fatal("pet gap ignored")
		}
		c.levels(author, 95, 92)
		c.tick(residentGuardHoldStep+time.Minute, author)
		if !c.buys(author) {
			t.Fatal("still held at the advised levels")
		}
		c.fight(author, "win")
		if h.Worked != 1 || h.Failed != 0 || !h.Resolved || h.WitnessLevel != 95 {
			t.Fatalf("result not returned %+v", h)
		}
		if n := author.aiActor.resident.guardNotes[c.key]; n.Advice != nil || !n.LostAt.IsZero() || n.WonLevel != 95 {
			t.Fatalf("private record %+v", n)
		}
		// The solved thread keeps helping the other reader.
		c.tick(time.Minute, other)
		if _, ok := c.w.residentGuardAdvice(other, c.plan.ID); !ok {
			t.Fatal("solved answer lost")
		}
	})
}

func TestResidentGuardAdviceThatFailsStopsHolding(t *testing.T) {
	runGuardAdvice(t, 3, true, func(c *guardAdviceCase) {
		author, peer, strong := c.es[0], c.es[1], c.es[2]
		c.fight(author, "lose")
		c.levels(peer, 90, 88)
		c.fight(peer, "win")
		c.tick(time.Minute, author)
		h := c.help()[0].Event.QuestHelp
		c.levels(author, 90, 88)
		c.tick(time.Minute, author)
		c.fight(author, "lose")
		if h.Failed != 1 || h.usableWin(*c.now) {
			t.Fatalf("failed advice still offered %+v", h)
		}
		lost := *c.now
		c.levels(author, 85, 85)
		c.tick(2*time.Minute, author, peer)
		if _, ok := c.w.residentGuardAdvice(author, c.plan.ID); ok || !c.hold(author).Equal(lost.Add(residentScriptDeathHold)) {
			t.Fatal("disputed advice still holds a reader")
		}
		// The same evidence cannot revive it; a win that asks for more can.
		if h.WitnessLevel != 90 || h.Failed != 1 {
			t.Fatalf("repeated answer cleared the dispute %+v", h)
		}
		c.levels(strong, 100, 98)
		c.fight(strong, "win")
		if !h.usableWin(*c.now) || h.WitnessLevel != 100 || h.Failed != 0 {
			t.Fatalf("new evidence ignored %+v", h)
		}
	})
}

// Two residents remember wins at different levels. Once the easier one has
// failed a reader, only a new fight may put those levels forward again.
func TestResidentGuardAdviceMemoryCannotReviveAFailure(t *testing.T) {
	for _, swap := range []bool{false, true} {
		runGuardAdvice(t, 3, true, func(c *guardAdviceCase) {
			author, easy, hard := c.es[0], c.es[1], c.es[2]
			c.levels(easy, 90, 88)
			c.fight(easy, "win")
			c.levels(hard, 95, 92)
			c.fight(hard, "win")
			peers := []*entity{easy, hard}
			if swap {
				slices.Reverse(peers)
			}
			c.tick(time.Minute)
			c.fight(author, "lose")
			c.tick(2*time.Minute, peers...)
			h := c.help()[0].Event.QuestHelp
			if h.WitnessLevel != 90 {
				t.Fatalf("fixture must start from the easier win %+v", h)
			}
			c.tick(time.Minute, author)
			c.levels(author, 90, 88)
			c.fight(author, "lose")
			if !h.disputed() {
				t.Fatalf("failure not counted %+v", h)
			}
			stays := func(c *guardAdviceCase, h *residentQuestHelp, when string) {
				t.Helper()
				peers := []*entity{c.es[1], c.es[2]}
				if swap {
					slices.Reverse(peers)
				}
				for range 5 {
					c.tick(time.Minute, peers...)
					if h.WitnessLevel == 90 && h.usableWin(*c.now) {
						t.Fatalf("%s: a remembered win revived the failed advice %+v", when, h)
					}
				}
				if h.WitnessLevel != 95 || h.WitnessPet != 92 || !h.usableWin(*c.now) ||
					len(h.Refutals) != 1 || h.Refutals[0].Level != 90 || h.Refutals[0].Pet != 88 {
					t.Fatalf("%s: %+v", when, h)
				}
			}
			stays(c, h, "live")
			re, done := c.reload(c.w.game, *c.now)
			defer done()
			stays(re, re.help()[0].Event.QuestHelp, "reloaded")

			// A later question about the same guardian starts from the
			// failure too, not from an empty record.
			re.tick(residentGuardAdviceLife + residentBBSDedupe)
			re.fight(re.es[0], "lose")
			posts := re.help()
			if len(posts) != 2 || posts[1].Event.QuestHelp.Proof != "" {
				t.Fatalf("want a new unanswered question, have %d", len(posts))
			}
			next := posts[1].Event.QuestHelp
			stays(re, next, "next thread")

			// Winning again at those levels is new evidence.
			re.levels(re.es[1], 90, 88)
			re.fight(re.es[1], "win")
			if next.WitnessLevel != 90 || !next.usableWin(*re.now) || next.WitnessAt != re.now.Unix() {
				t.Fatalf("a new win was refused %+v", next)
			}
		})
	}
}

func TestResidentGuardRefutationsMergeUpwards(t *testing.T) {
	at := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	h := &residentQuestHelp{Proof: questProofWin, WitnessLevel: 95, WitnessPet: 92, WitnessAt: at.Unix()}
	h.refute(at.Add(time.Hour))
	h.WitnessLevel, h.WitnessPet, h.WitnessAt = 85, 85, at.Add(2*time.Hour).Unix()
	h.refute(at.Add(3 * time.Hour))
	for _, tc := range []struct {
		level, pet, trans int
		won               time.Duration
		want              bool
	}{
		{85, 85, 0, 0, true},
		{90, 88, 0, 0, true},
		{95, 92, 0, 0, true},
		{100, 90, 0, 0, true}, // asks for less of the pet
		{96, 92, 0, 0, false},
		{95, 93, 0, 0, false},
		{85, 85, 0, 4 * time.Hour, false}, // fought after the failure
		{85, 85, 1, 0, false},             // another life
		// Won after the harder failure, and harder than the later one.
		{95, 92, 0, 2 * time.Hour, false},
		{90, 88, 0, 2 * time.Hour, false},
		{85, 85, 0, 2 * time.Hour, true},
	} {
		note := residentGuardNote{WonAt: at.Add(tc.won), WonLevel: tc.level, WonPet: tc.pet, WonTrans: tc.trans}
		if got := guardWinRefuted(h.Refutals, note); got != tc.want {
			t.Errorf("%+v: refuted=%v", tc, got)
		}
	}
}

// Readers of two lives take turns, each with one old win to go on. What failed
// in one life must still be known after the other life's thread. The old
// formats kept one life's record, or only the count, on each post.
func TestResidentGuardRefutalsKeepLivesApart(t *testing.T) {
	flat := func(h *residentQuestHelp) {
		if n := len(h.Refutals); n > 0 {
			last := h.Refutals[n-1]
			h.RefutedAt, h.RefutedLevel, h.RefutedPet, h.RefutedTrans = last.At, last.Level, last.Pet, last.Trans
		}
		h.Refutals = nil
	}
	for _, tc := range []struct {
		name  string
		first int // the life that asks first
		old   func(*residentQuestHelp)
	}{
		{"forward", 0, nil},
		{"reverse", 1, nil},
		{"single record", 0, flat},
		{"single record reverse", 1, flat},
		{"count only", 0, func(h *residentQuestHelp) { h.Refutals = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runGuardAdvice(t, 4, true, func(c *guardAdviceCase) {
				// Peers 1 and 2 won in life 0 and 1. Peer 3 won in life 0 at
				// higher levels and stays silent until the end.
				wins := []struct{ trans, level, pet int }{{}, {0, 90, 88}, {1, 95, 92}, {0, 96, 92}}
				for i, win := range wins[1:] {
					peer := c.es[i+1]
					peer.char.Trans = win.trans
					c.levels(peer, win.level, win.pet)
					c.fight(peer, "win")
				}
				c.tick(time.Minute)

				// ask opens a new thread as a reader living life trans.
				threads := 0
				ask := func(trans int) *residentQuestHelp {
					t.Helper()
					c.tick(residentGuardAdviceLife + residentBBSDedupe)
					author := c.es[0]
					author.char.Trans = trans
					c.levels(author, 80, 80)
					c.fight(author, "lose")
					threads++
					posts := c.help()
					if len(posts) != threads || posts[threads-1].Event.QuestHelp.Proof != "" {
						t.Fatalf("want a new unanswered question, have %d", len(posts))
					}
					return posts[threads-1].Event.QuestHelp
				}
				for _, trans := range []int{tc.first, 1 - tc.first} {
					h, win := ask(trans), wins[trans+1]
					// The other life's peer answers second: its win, refuted
					// or not, must not decide which life this thread serves.
					c.tick(time.Minute, c.es[trans+1], c.es[2-trans])
					if !h.usableWin(*c.now) || h.WitnessTrans != trans || h.WitnessLevel != win.level {
						t.Fatalf("life %d: its first answer was refused %+v", trans, h)
					}
					c.tick(time.Minute, c.es[0])
					c.levels(c.es[0], win.level, win.pet)
					c.fight(c.es[0], "lose")
					if !h.disputed() {
						t.Fatalf("life %d: failure not counted %+v", trans, h)
					}
					if tc.old != nil {
						tc.old(h)
						c.w.saveResidentBBSPost(c.help()[threads-1])
					}
				}

				// Both answers have failed. No order of asking or answering
				// brings either back, before or after a reload.
				refused := func(trans int, peers ...int) *residentQuestHelp {
					t.Helper()
					h := ask(trans)
					for range 3 {
						for _, i := range peers {
							c.tick(time.Minute, c.es[i])
						}
					}
					if h.Proof != "" {
						t.Fatalf("thread %d, life %d: an old win revived failed advice %+v", threads, trans, h)
					}
					c.tick(residentScriptDeathHold, c.es[0])
					if _, ok := c.w.residentGuardAdvice(c.es[0], c.plan.ID); ok || c.now.Before(c.hold(c.es[0])) {
						t.Fatalf("thread %d, life %d: failed advice still holds the reader", threads, trans)
					}
					return h
				}
				refused(tc.first, 1, 2)
				refused(1-tc.first, 2, 1)
				re, done := c.reload(c.w.game, *c.now)
				defer done()
				c = re
				if len(c.help()) != threads {
					t.Fatalf("loaded %d threads, want %d", len(c.help()), threads)
				}
				refused(tc.first, 2, 1)
				h := refused(1-tc.first, 1, 2)
				if len(h.Refutals) != 2 {
					t.Fatalf("want one record per life %+v", h.Refutals)
				}

				// A win that asks for more than what failed is still evidence,
				h = ask(0)
				c.tick(time.Minute, c.es[3])
				if !h.usableWin(*c.now) || h.WitnessLevel != 96 || h.WitnessTrans != 0 {
					t.Fatalf("a more demanding win was refused %+v", h)
				}
				// and so is winning again at the levels that failed.
				h = ask(1)
				c.es[2].char.Trans = 1
				c.levels(c.es[2], 95, 92)
				c.fight(c.es[2], "win")
				if !h.usableWin(*c.now) || h.WitnessLevel != 95 || h.WitnessTrans != 1 || h.WitnessAt != c.now.Unix() {
					t.Fatalf("a new win was refused %+v", h)
				}
			})
		})
	}
}

// One guardian's failures say nothing about another, and a record that cannot
// be true is ignored.
func TestResidentGuardRefutalsStayWithTheirGuardian(t *testing.T) {
	runGuardAdvice(t, 1, true, func(c *guardAdviceCase) {
		c.fight(c.es[0], "lose")
		h, now := c.help()[0].Event.QuestHelp, c.now.Unix()
		h.Refutals = []residentGuardRefutal{{Trans: 0, At: now, Level: 90, Pet: 88}, {Trans: 1, At: now + 60, Level: 95, Pet: 92}, {Trans: 2, Level: 95}}
		if got := c.w.guardRefutals(c.key); !slices.Equal(got, h.Refutals[:1]) {
			t.Fatalf("got %+v", got)
		}
		if got := c.w.guardRefutals("another"); len(got) != 0 {
			t.Fatalf("another guardian inherited %+v", got)
		}
		// Reading never changes the post it came from.
		h.RefutedAt, h.RefutedLevel, h.RefutedPet = now, 99, 99
		if got := c.w.guardRefutals(c.key); len(got) != 1 || got[0].Level != 99 || h.Refutals[0].Level != 90 {
			t.Fatalf("got %+v from %+v", got, h.Refutals)
		}
	})
}

// A result belongs to the win that was adopted, not to whatever the thread
// carries when the fight ends.
func TestResidentGuardAdviceSettlesTheAdoptedWin(t *testing.T) {
	easier := func(c *guardAdviceCase) { c.levels(c.es[2], 90, 88); c.fight(c.es[2], "win") }
	for _, tc := range []struct {
		name    string
		before  func(*guardAdviceCase)
		during  func(*guardAdviceCase)
		counted bool
		level   int
	}{
		{"same win", nil, nil, true, 95},
		{"replaced before the fight", easier, nil, false, 90},
		{"replaced during the fight", nil, easier, false, 90},
		{"same levels, next round", func(c *guardAdviceCase) {
			// Another reader fails at 95/92, then the witness wins there again.
			c.levels(c.es[2], 95, 92)
			c.fight(c.es[2], "lose")
			c.tick(time.Minute)
			c.fight(c.es[1], "win")
		}, nil, false, 95},
	} {
		for _, result := range []string{"win", "lose"} {
			t.Run(tc.name+"/"+result, func(t *testing.T) {
				runGuardAdvice(t, 3, true, func(c *guardAdviceCase) {
					author, peer, other := c.es[0], c.es[1], c.es[2]
					c.fight(author, "lose")
					c.fight(other, "lose")
					c.levels(peer, 95, 92)
					c.fight(peer, "win")
					c.tick(time.Minute, author, other)
					adopted, ok := c.w.residentGuardAdvice(author, c.plan.ID)
					if !ok || adopted.Won != c.help()[0].Event.QuestHelp.WitnessAt {
						t.Fatal("advice not adopted")
					}
					c.levels(author, 95, 92)
					c.tick(time.Minute, author)
					if tc.before != nil {
						tc.before(c)
					}
					if tc.during != nil {
						c.during = func() { tc.during(c) }
					}
					c.fight(author, result)
					worked, failed := 0, 0
					if tc.counted && result == "win" {
						worked = 1
					} else if tc.counted {
						failed = 1
					}
					h := c.help()[0].Event.QuestHelp
					if h.Worked != worked || h.Failed != failed || h.WitnessLevel != tc.level {
						t.Fatalf("want %d/%d at %d, got %+v", worked, failed, tc.level, h)
					}
					if author.aiActor.resident.guardNotes[c.key].Advice != nil {
						t.Fatal("adoption survives its fight")
					}
				})
			})
		}
	}
}

func TestResidentGuardAdviceSettlesOnce(t *testing.T) {
	runGuardAdvice(t, 2, true, func(c *guardAdviceCase) {
		author, peer := c.es[0], c.es[1]
		c.fight(author, "lose")
		c.levels(peer, 95, 92)
		c.fight(peer, "win")
		c.tick(time.Minute, author)
		c.levels(author, 95, 92)
		// The quest finished meanwhile: the fight still ends the adoption.
		author.setEventDone(c.plan.Event)
		c.fight(author, "lose")
		c.fight(author, "lose")
		if h := c.help()[0].Event.QuestHelp; h.Failed != 1 || h.Worked != 0 {
			t.Fatalf("one adoption settled more than once %+v", h)
		}
	})
}

// The view other code reads before paying must not lag behind the thread.
func TestResidentGuardAdviceViewFollowsTheThread(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*guardAdviceCase)
		held bool
	}{
		{"unchanged", func(*guardAdviceCase) {}, true},
		{"refuted by another reader", func(c *guardAdviceCase) {
			c.levels(c.es[2], 95, 92)
			c.fight(c.es[2], "lose")
		}, false},
		{"replaced by an easier win", func(c *guardAdviceCase) {
			c.levels(c.es[2], 90, 88)
			c.fight(c.es[2], "win")
		}, false},
		{"thread expired", func(c *guardAdviceCase) { c.help()[0].Event.Until = c.now.Unix() }, false},
		{"guardian passed", func(c *guardAdviceCase) { c.es[0].setEventNow(c.plan.Event) }, false},
		{"in a party", func(c *guardAdviceCase) { c.es[0].party = &party{} }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runGuardAdvice(t, 3, true, func(c *guardAdviceCase) {
				author, peer, other := c.es[0], c.es[1], c.es[2]
				c.fight(author, "lose")
				c.fight(other, "lose")
				c.levels(peer, 95, 92)
				c.fight(peer, "win")
				c.tick(time.Minute, author, other)
				hold := c.hold(author)
				tc.edit(c)
				if _, ok := c.w.residentGuardAdvice(author, c.plan.ID); ok != tc.held {
					t.Fatalf("view=%v want %v", ok, tc.held)
				}
				if !c.hold(author).Equal(hold) {
					t.Fatal("reading moved the native hold")
				}
			})
		})
	}
}

// Losses to two guardians: the latest one speaks, until it is behind.
func TestResidentGuardAdvicePicksOneGuardian(t *testing.T) {
	runGuardAdvice(t, 2, true, func(c *guardAdviceCase) {
		author, peer := c.es[0], c.es[1]
		c.fight(author, "lose")
		c.levels(peer, 95, 92)
		c.fight(peer, "win")
		c.tick(time.Minute)
		c.at(11208, earlyGuardFile, func() {
			c.fight(author, "lose")
			c.levels(peer, 85, 84)
			c.fight(peer, "win")
		})
		c.tick(time.Minute, author)
		if len(c.help()) != 2 {
			t.Fatalf("want one question per guardian, got %d", len(c.help()))
		}
		for range 20 {
			if a, ok := c.w.residentGuardAdvice(author, c.plan.ID); !ok || a.Level != 85 {
				t.Fatalf("latest loss must speak, got %+v %v", a, ok)
			}
		}
		author.setEventNow(41)
		if a, ok := c.w.residentGuardAdvice(author, c.plan.ID); !ok || a.Level != 95 {
			t.Fatalf("a passed guardian still speaks: %+v %v", a, ok)
		}
	})
}

// The record and the thread both survive, but the guardian they name does not.
func TestResidentGuardAdviceDropsAChangedGuardian(t *testing.T) {
	for _, changed := range []bool{false, true} {
		runGuardAdvice(t, 2, true, func(c *guardAdviceCase) {
			author, peer := c.es[0], c.es[1]
			c.fight(author, "lose")
			lost := *c.now
			c.levels(peer, 95, 92)
			c.fight(peer, "win")
			c.tick(time.Minute, author)
			g := guardAdviceGame()
			if changed {
				g.Battle.Enemies[77].LvMin, g.Battle.Enemies[77].LvMax = 95, 95
			}
			re, done := c.reload(g, lost.Add(time.Hour))
			defer done()
			again := re.es[0]
			if len(again.aiActor.resident.guardNotes) != 1 || len(re.help()) != 1 || (re.key == c.key) == changed {
				t.Fatal("fixture lost the old record, the thread or the change")
			}
			hold := re.hold(again)
			if _, ok := re.w.residentGuardAdvice(again, re.plan.ID); ok == changed {
				t.Fatalf("changed=%v, view=%v before the first step", changed, ok)
			}
			re.tick(20*time.Minute, again)
			if moved := !re.hold(again).Equal(hold); moved == changed {
				t.Fatalf("changed=%v, hold prolonged=%v", changed, moved)
			}
			if bought := re.buys(again); bought != changed {
				t.Fatalf("changed=%v, bought=%v", changed, bought)
			}
		})
	}
}

// Other guardian quests share one deadline with trials and failure streaks.
// They get no question, no record and no longer wait, whichever guardian the
// resident lost to while running one.
func TestResidentGuardAdviceLeavesOtherQuestsAlone(t *testing.T) {
	for _, own := range []bool{true, false} {
		runGuardAdvice(t, 1, true, func(c *guardAdviceCase) {
			author, quest := c.es[0], "hekisei-cave"
			plan := activityPlanByID(t, quest)
			if !slices.ContainsFunc(plan.Stage, func(s activities.Stage) bool { return stageGuard(s) == "200/sb_mzl.arg" }) {
				t.Fatal("fixture guardian is not part of the quest")
			}
			c.prog = &activities.Script{ID: "test-hekisei", Title: plan.Title, Code: [][]string{{"activity", quest}}}
			c.w.aiActors.activityScripts[quest], c.w.aiActors.scripts[c.prog.ID] = c.prog, c.prog
			if own {
				other := *c.guard
				other.npc = &data.NPC{Floor: 200, Name: "守护兽", Function: "NPCEnemy", Arg: "enemyno:77", Args: []string{"file:200/sb_mzl.arg"}}
				c.guard = &other
			}
			c.fight(author, "lose")
			r := author.aiActor.resident
			until := c.now.Add(residentScriptDeathHold)
			r.scriptExperience = map[string]residentScriptExperience{c.prog.ID: {Deaths: 1, Until: until}}
			c.tick(time.Hour, author)
			if len(c.help()) != 0 || len(r.guardNotes) != 0 || !r.scriptExperience[c.prog.ID].Until.Equal(until) {
				t.Fatalf("own guardian=%v: posts %d notes %d hold %v", own, len(c.help()), len(r.guardNotes), r.scriptExperience[c.prog.ID].Until.Sub(until))
			}
		})
	}
}

func TestResidentGuardAdviceRejectsBadPosts(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*guardAdviceCase, *ResidentBBSPost)
		held bool
	}{
		{"valid", func(*guardAdviceCase, *ResidentBBSPost) {}, true},
		{"expired", func(c *guardAdviceCase, p *ResidentBBSPost) { p.Event.Until = c.now.Unix() }, false},
		{"endless", func(c *guardAdviceCase, p *ResidentBBSPost) { p.Event.Until = c.now.Add(48 * time.Hour).Unix() }, false},
		{"future", func(c *guardAdviceCase, p *ResidentBBSPost) { p.Created = c.now.Add(time.Hour).Unix() }, false},
		{"changed guardian", func(_ *guardAdviceCase, p *ResidentBBSPost) { p.Event.QuestHelp.Guard = "0000000000000000" }, false},
		{"no proof", func(_ *guardAdviceCase, p *ResidentBBSPost) { p.Event.QuestHelp.Proof = "" }, false},
		{"other proof", func(_ *guardAdviceCase, p *ResidentBBSPost) { p.Event.QuestHelp.Proof = "pass" }, false},
		{"no level", func(_ *guardAdviceCase, p *ResidentBBSPost) { p.Event.QuestHelp.WitnessLevel = 0 }, false},
		{"impossible level", func(_ *guardAdviceCase, p *ResidentBBSPost) { p.Event.QuestHelp.WitnessLevel = MaxLevel + 1 }, false},
		{"no win time", func(_ *guardAdviceCase, p *ResidentBBSPost) { p.Event.QuestHelp.WitnessAt = 0 }, false},
		{"win from the future", func(c *guardAdviceCase, p *ResidentBBSPost) {
			p.Event.QuestHelp.WitnessAt = c.now.Add(24 * time.Hour).Unix()
		}, false},
		{"no witness mark", func(_ *guardAdviceCase, p *ResidentBBSPost) { p.Event.QuestHelp.Witness = "" }, false},
		{"short witness mark", func(_ *guardAdviceCase, p *ResidentBBSPost) { p.Event.QuestHelp.Witness = "0123456789abcdef" }, false},
		{"broken witness mark", func(_ *guardAdviceCase, p *ResidentBBSPost) {
			p.Event.QuestHelp.Witness = strings.Repeat("?", 32)
		}, false},
		{"other board", func(_ *guardAdviceCase, p *ResidentBBSPost) { p.Board = "chat" }, false},
		{"conflicting copy", func(c *guardAdviceCase, p *ResidentBBSPost) {
			c.w.aiActors.bbs.conflictedIDs = map[int]bool{p.ID: true}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runGuardAdvice(t, 2, true, func(c *guardAdviceCase) {
				author, peer := c.es[0], c.es[1]
				c.fight(author, "lose")
				c.levels(peer, 95, 92)
				c.fight(peer, "win")
				tc.edit(c, c.help()[0])
				lost := *c.now
				c.tick(residentScriptDeathHold+time.Minute, author)
				if held := c.now.Before(c.hold(author)); held != tc.held {
					t.Fatalf("held=%v want %v, %v after the loss", held, tc.held, c.hold(author).Sub(lost))
				}
			})
		})
	}
}

func TestResidentGuardAdviceKeepsLegitimateRetries(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*guardAdviceCase, *entity)
		held bool
	}{
		{"unchanged", func(*guardAdviceCase, *entity) {}, true},
		// Reviving with an empty battle slot is not a new gap or a new build.
		{"empty battle slot", func(_ *guardAdviceCase, e *entity) { e.pets.Battle = -1 }, true},
		{"advised levels, empty battle slot", func(c *guardAdviceCase, e *entity) {
			c.levels(e, 95, 92)
			e.pets.Battle = -1
		}, false},
		{"clearly stronger build", func(_ *guardAdviceCase, e *entity) {
			e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 900, 900, 900, 900
		}, false},
		{"next life", func(_ *guardAdviceCase, e *entity) { e.char.Trans++ }, false},
		{"next life, answer from that life", func(c *guardAdviceCase, e *entity) {
			e.char.Trans++
			c.help()[0].Event.QuestHelp.WitnessTrans = e.char.Trans
		}, false},
		{"quest done", func(c *guardAdviceCase, e *entity) { e.setEventDone(c.plan.Event) }, false},
		{"in a party", func(_ *guardAdviceCase, e *entity) { e.party = &party{} }, false},
		{"owned companion", func(_ *guardAdviceCase, e *entity) { e.aiActor.owner = &entity{} }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runGuardAdvice(t, 2, true, func(c *guardAdviceCase) {
				author, peer := c.es[0], c.es[1]
				c.fight(author, "lose")
				c.levels(peer, 95, 92)
				c.fight(peer, "win")
				tc.edit(c, author)
				c.tick(residentScriptDeathHold+time.Minute, author)
				if held := c.now.Before(c.hold(author)); held != tc.held {
					t.Fatalf("held=%v want %v", held, tc.held)
				}
			})
		})
	}
}

// Read the post and the resident back from the database into a new world.
func TestResidentGuardAdviceReloadAndExpiry(t *testing.T) {
	runGuardAdvice(t, 2, true, func(c *guardAdviceCase) {
		author, peer := c.es[0], c.es[1]
		c.fight(author, "lose")
		lost := *c.now
		c.levels(peer, 95, 92)
		c.fight(peer, "win")
		c.tick(time.Minute, author)
		// Offline past the native hold: the first step restores it before
		// anything can be chosen, and never beyond the evidence.
		re, done := c.reload(c.w.game, lost.Add(time.Hour))
		defer done()
		w, again := re.w, re.es[0]
		if len(again.aiActor.resident.guardNotes) != 1 || len(re.help()) != 1 {
			t.Fatal("record or thread not loaded")
		}
		if re.now.Before(re.hold(again)) {
			t.Fatal("fixture must start after the native hold")
		}
		w.stepResidentGuardAdvice(again)
		if a, ok := w.residentGuardAdvice(again, re.plan.ID); !ok || a.Level != 95 || re.buys(again) {
			t.Fatal("reload lost the advice")
		}
		re.tick(lost.Add(residentGuardAdviceLife).Sub(*re.now), again)
		if re.now.Before(re.hold(again)) {
			t.Fatalf("hold outlives the evidence by %v", re.hold(again).Sub(*re.now))
		}
		if !re.buys(again) {
			t.Fatal("an expired answer must allow a fresh try")
		}
	})
}

// The ordinary ranking, not only the ticket counter, moves to other work.
func TestResidentGuardAdviceChangesTheRanking(t *testing.T) {
	for _, answered := range []bool{false, true} {
		runGuardAdvice(t, 2, true, func(c *guardAdviceCase) {
			author, peer := c.es[0], c.es[1]
			c.fight(author, "lose")
			if answered {
				c.levels(peer, 95, 92)
				c.fight(peer, "win")
			}
			c.tick(residentScriptDeathHold+time.Minute, author)
			c.ready(author)
			// The Hero Island shell is already in the bag, so that errand
			// does not stand in for the cave in this small world.
			author.setEventNow(2)
			c.w.addItem(author.inv, c.w.newItem(c.w.game.Items[2414]))
			offered, seen := false, []string{}
			for _, bid := range c.w.rankResidentActions(author, c.w.residentDecisionState(author)) {
				offered = offered || bid.Quest == c.plan.ID
				seen = append(seen, bid.Goal+":"+bid.Quest)
			}
			if offered == answered {
				t.Fatalf("answered=%v, quest offered=%v in %q", answered, offered, seen)
			}
		})
	}
}

func TestResidentGuardAdviceNeedsTheForum(t *testing.T) {
	runGuardAdvice(t, 1, false, func(c *guardAdviceCase) {
		c.fight(c.es[0], "lose")
		c.tick(residentScriptDeathHold, c.es[0])
		if len(c.es[0].aiActor.resident.guardNotes) != 0 || !c.buys(c.es[0]) {
			t.Fatal("behaviour changed with the forum off")
		}
	})
}

// Every reviewed native guardian of the real data must resolve to a key.
func TestResidentGuardKeysMatchOriginalData(t *testing.T) {
	w, _, _ := setup(t)
	done, guards, enemies, keys, ahead := false, 0, 0, map[string]bool{}, 0
	w.Do(func() {
		seen := make(map[string]string)
		at := make(map[string]*entity)
		for _, npcs := range w.floors {
			for _, n := range npcs {
				key := w.residentGuardKey(n)
				if key == "" {
					continue
				}
				if again := w.residentGuardKey(n); again != key {
					t.Fatal("unstable key")
				}
				for _, arg := range n.npc.Args {
					if strings.HasPrefix(arg, "file:") {
						seen[strings.TrimPrefix(arg, "file:")] = key
						at[strings.TrimPrefix(arg, "file:")] = n
					}
				}
			}
		}
		// Each must also be found through its own quest stage, or a loss to
		// it would be dropped at once.
		plan, e := activityPlanByID(t, residentGuardAdviceQuest), &entity{}
		for _, file := range []string{adviceGuardFile, earlyGuardFile, topGuardFile, "100/sb_go.arg"} {
			// A key alone does not mean its enemies were recognized.
			if n := at[file]; n != nil {
				guards++
				ids, known := enemyNo(n.npc.Arg, 64), 0
				for _, id := range ids {
					if w.game.Battle.Enemies[data.Atoi(id)] != nil {
						known++
					} else {
						t.Errorf("guardian %s: unknown enemy %q", file, id)
					}
				}
				if known > 0 && known == len(ids) {
					enemies++
				}
				keys[seen[file]] = true
				if w.guardAhead(e, plan, seen[file]) {
					ahead++
				}
			}
			if seen[file] == "" || !w.guardAhead(e, plan, seen[file]) {
				t.Errorf("guardian %s: key %q not found on its stage", file, seen[file])
			}
		}
		done = true
	})
	if !done || guards != 4 || enemies != 4 || len(keys) != 4 || ahead != 4 || w.Panics() != 0 {
		t.Fatalf("done=%v, want 4 each: found %d, enemies known %d, keys %d, on stage %d; panics %d", done, guards, enemies, len(keys), ahead, w.Panics())
	}
}

// open returns the live thread that serves a life, or nil.
func (c *guardAdviceCase) open(trans int) *residentQuestHelp {
	if p := c.w.guardHelpPost(c.key, servesLife(trans)); p != nil {
		return p.Event.QuestHelp
	}
	return nil
}

// Whoever answers first, and whether that answer has failed, a reader hears
// from its own life.
func TestResidentGuardAdviceLivesDoNotBlockEachOther(t *testing.T) {
	for _, swap := range []bool{false, true} {
		for _, failed := range []bool{false, true} {
			runGuardAdvice(t, 4, true, func(c *guardAdviceCase) {
				author, same, other, reader := c.es[0], c.es[1], c.es[2], c.es[3]
				other.char.Trans, reader.char.Trans = 1, 1
				c.levels(same, 90, 88)
				c.levels(other, 95, 92)
				answer := []*entity{other, same}
				if swap {
					slices.Reverse(answer)
				}
				c.fight(reader, "lose")
				c.fight(author, "lose")
				if len(c.help()) != 2 {
					t.Fatalf("want one question per life, got %d", len(c.help()))
				}
				c.fight(answer[0], "win")
				if failed {
					c.fight(other, "win")
					c.tick(time.Minute, reader)
					c.levels(reader, 95, 92)
					c.fight(reader, "lose")
					if !c.open(1).disputed() {
						t.Fatal("fixture must refute the other life's answer")
					}
				}
				c.fight(answer[1], "win")
				c.tick(time.Minute, author)
				if a, ok := c.w.residentGuardAdvice(author, c.plan.ID); !ok || a.Level != 90 || a.PetLevel != 88 {
					t.Fatalf("swap=%v failed=%v: own life's answer missed %+v %v", swap, failed, a, ok)
				}
				if h := c.open(0); h.WitnessTrans != 0 || h.Worked != 0 || h.Failed != 0 || h.Resolved {
					t.Fatalf("another life's result reached this thread %+v", h)
				}
				c.tick(residentScriptDeathHold+time.Minute, author)
				if c.buys(author) {
					t.Fatal("bought against a usable answer")
				}
			})
		}
	}
}

// A post from before Life serves the life that answered it. A reader of
// another life asks again instead of waiting for it to expire.
func TestResidentGuardAdviceReadsPostsWithoutALife(t *testing.T) {
	for _, tc := range []struct {
		name           string
		answered, life int // the life that answered, -1 for nobody
		threads        int
	}{
		{"own life", 0, 0, 1}, {"another life", 1, 0, 2}, {"unanswered", -1, 0, 2}, {"own later life", 1, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runGuardAdvice(t, 2, true, func(c *guardAdviceCase) {
				author, peer := c.es[0], c.es[1]
				author.char.Trans, peer.char.Trans = tc.life, tc.life
				c.levels(peer, 90, 88)
				c.fight(peer, "win")
				c.tick(time.Minute)
				c.fight(author, "lose")
				h := c.help()[0].Event.QuestHelp
				h.Life = 0
				if tc.answered >= 0 {
					h.Proof, h.WitnessLevel, h.WitnessPet, h.WitnessTrans, h.WitnessAt = questProofWin, 95, 92, tc.answered, c.now.Unix()
				}
				c.w.saveResidentBBSPost(c.help()[0])
				re, done := c.reload(c.w.game, c.now.Add(time.Minute))
				defer done()
				re.es[0].char.Trans, re.es[1].char.Trans = tc.life, tc.life
				re.tick(2*time.Minute, re.es...)
				if len(re.help()) != tc.threads {
					t.Fatalf("threads %d want %d", len(re.help()), tc.threads)
				}
				if a, ok := re.w.residentGuardAdvice(re.es[0], re.plan.ID); !ok || a.Level != 90 {
					t.Fatalf("no answer from the reader's own life %+v %v", a, ok)
				}
			})
		})
	}
}

// Two guardians of the quest share a name. Each gets its own question within
// the two hours; the same one does not get a second.
func TestResidentGuardAdviceSameNameIsNotSameGuardian(t *testing.T) {
	runGuardAdvice(t, 2, true, func(c *guardAdviceCase) {
		author, peer := c.es[0], c.es[1]
		for i, floor := range []int{11208, 11214} {
			file := []string{earlyGuardFile, topGuardFile}[i]
			c.at(floor, file, func() {
				c.fight(author, "lose")
				if len(c.help()) != i+1 {
					t.Fatalf("%s: %d questions", file, len(c.help()))
				}
				// Repeating it is still refused, even with its thread gone.
				c.tick(time.Minute)
				c.help()[i].Event.Until = c.now.Unix()
				c.fight(author, "lose")
				c.tick(2*time.Minute, author)
				if len(c.help()) != i+1 {
					t.Fatalf("%s: asked twice", file)
				}
				c.help()[i].Event.Until = c.now.Add(time.Hour).Unix()
			})
		}
		a, b := c.help()[0].Event.QuestHelp, c.help()[1].Event.QuestHelp
		if a.Item != b.Item || a.Guard == b.Guard {
			t.Fatalf("fixture must share the name only: %+v %+v", a, b)
		}
		c.at(11214, topGuardFile, func() {
			c.levels(peer, 95, 92)
			c.fight(peer, "win")
		})
		if a.Proof != "" || b.WitnessLevel != 95 {
			t.Fatalf("answer on the wrong thread: %+v %+v", a, b)
		}
	})
}

// 100/80 fails, is then won in earnest, and 60/60 fails after that. The two
// failures do not add up to one that refutes the win between them.
func TestResidentGuardRefutalsAreNotCombined(t *testing.T) {
	runGuardAdvice(t, 4, true, func(c *guardAdviceCase) {
		reader, first, real, weak := c.es[0], c.es[1], c.es[2], c.es[3]
		c.levels(reader, 50, 50)
		fails := func(peer *entity, level, pet int) *residentQuestHelp {
			t.Helper()
			c.levels(peer, level, pet)
			c.fight(peer, "win")
			c.levels(reader, 50, 50)
			c.fight(reader, "lose")
			c.tick(time.Minute, peer, reader)
			c.levels(reader, level, pet)
			c.fight(reader, "lose")
			h := c.open(0)
			if h == nil || !h.disputed() || h.WitnessLevel != level {
				t.Fatalf("%d/%d was not adopted and refuted %+v", level, pet, h)
			}
			return h
		}
		h := fails(first, 100, 80)
		c.tick(10 * time.Minute)
		// The real win is remembered, not posted: no thread is live then.
		posted := c.help()[0]
		until := posted.Event.Until
		posted.Event.Until = c.now.Unix()
		c.levels(real, 100, 80)
		c.fight(real, "win")
		posted.Event.Until = until
		c.tick(10 * time.Minute)
		h = fails(weak, 60, 60)
		if len(h.Refutals) != 2 {
			t.Fatalf("failures were merged %+v", h.Refutals)
		}
		c.tick(time.Minute, weak, first)
		if !h.disputed() || h.WitnessLevel != 60 {
			t.Fatalf("an old win revived a failure %+v", h)
		}
		c.tick(time.Minute, real)
		if !h.usableWin(*c.now) || h.WitnessLevel != 100 || h.WitnessPet != 80 {
			t.Fatalf("a win nobody refuted was turned away %+v", h)
		}
	})
}

// A late loser finds a thread with ten minutes left. It asks again for itself;
// what comes back decides, and the old thread is not prolonged.
func TestResidentGuardAdviceLateLoserAsksAgain(t *testing.T) {
	for _, tc := range []struct {
		name             string
		answered, failed bool
		buys             bool
	}{
		{"answered again", true, false, false}, {"no answer", false, false, true}, {"answer refuted", true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runGuardAdvice(t, 4, true, func(c *guardAdviceCase) {
				first, late, peer, reader := c.es[0], c.es[1], c.es[2], c.es[3]
				c.fight(first, "lose")
				c.levels(peer, 95, 92)
				c.fight(peer, "win")
				old, won := c.help()[0], c.now.Unix()
				until := old.Event.Until
				c.tick(residentGuardAdviceLife - 10*time.Minute)
				if tc.failed {
					c.fight(reader, "lose")
					c.tick(time.Minute, reader)
					c.levels(reader, 95, 92)
					c.fight(reader, "lose")
				}
				c.fight(late, "lose")
				lost := *c.now
				c.tick(5*time.Minute, late)
				if len(c.help()) != 1 {
					t.Fatal("asked while a thread is live")
				}
				es := []*entity{late}
				if tc.answered {
					es = append(es, peer)
				}
				c.tick(10*time.Minute, es...)
				posts := c.help()
				if len(posts) != 2 || posts[1].Author != late.aiActor.key || old.Event.Until != until {
					t.Fatalf("want a new question and the old one untouched, have %d", len(posts))
				}
				h := posts[1].Event.QuestHelp
				if tc.answered && !tc.failed && h.WitnessAt != won {
					t.Fatalf("the win must keep its own time %+v", h)
				}
				if h.usableWin(*c.now) == tc.buys {
					t.Fatalf("answer %+v", h)
				}
				c.tick(residentScriptDeathHold, es...)
				if got := c.buys(late); got != tc.buys {
					t.Fatalf("bought=%v want %v", got, tc.buys)
				}
				if tc.buys {
					return
				}
				// Held from its own loss, and no longer than that.
				c.tick(lost.Add(residentGuardAdviceLife-time.Minute).Sub(*c.now), es...)
				if c.buys(late) {
					t.Fatal("bought within six hours of the loss")
				}
				c.tick(2*time.Minute, es...)
				if !c.buys(late) || len(c.help()) != 2 {
					t.Fatal("held or asked beyond its own loss")
				}
			})
		})
	}
}

// Whatever kept the resident busy past the native hold, the first step after
// it applies the answer before anything can be chosen.
func TestResidentGuardAdviceAfterScriptOrParty(t *testing.T) {
	other := &activities.Script{ID: "test-other", Title: "别的活", Code: [][]string{{"delay", "1"}}}
	for _, busy := range []string{"other script", "own script", "party"} {
		for _, answered := range []bool{false, true} {
			// Unique names: a "#01" in the path cuts the SQLite URI short and leaves
			// the database behind for the next run.
			t.Run(fmt.Sprintf("%s/answered=%v", busy, answered), func(t *testing.T) {
				runGuardAdvice(t, 2, true, func(c *guardAdviceCase) {
					author, peer := c.es[0], c.es[1]
					r := author.aiActor.resident
					c.fight(author, "lose")
					native := c.hold(author)
					switch busy {
					case "other script":
						c.w.startResidentScript(author, other)
					case "own script":
						c.w.startResidentScript(author, c.prog)
					case "party":
						author.party = &party{}
					}
					run := r.script
					c.tick(time.Minute, author)
					if answered {
						c.levels(peer, 95, 92)
						c.fight(peer, "win")
					}
					c.tick(residentScriptDeathHold+time.Minute, author)
					if r.script != run {
						t.Fatal("the run was disturbed")
					}
					if moved := !c.hold(author).Equal(native); moved != (answered && busy == "other script") {
						t.Fatalf("hold moved=%v", moved)
					}
					// Another fare drops expired entries from the table.
					c.w.rememberResidentRouteFee(author, "test-fare")
					if author.party = nil; r.script != nil {
						c.w.finishResidentScript(author, "测试结束", false)
					}
					c.w.stepResidentGuardAdvice(author)
					if c.buys(author) == answered {
						t.Fatalf("answered=%v decided the wrong way", answered)
					}
				})
			})
		}
	}
}

// The whole interruption fits between two reads a minute apart, and the native
// hold runs out inside it: read 24:55, step 24:59, answer 25:05, free 25:10.
func TestResidentGuardAdviceAfterShortInterruption(t *testing.T) {
	for _, tc := range []struct {
		name          string
		busy          string // what the 24:59 step sees
		answer        string
		reads, bought bool
	}{
		{"party answered", "party", "win", true, false},
		{"party unanswered", "party", "", true, true},
		{"party other life", "party", "other life", true, true},
		{"party already met", "party", "met", true, true},
		{"own script answered", "own script", "win", true, false},
		{"own script unanswered", "own script", "", true, true},
		// Nothing kept these from reading, so the limit stands.
		{"alone keeps the limit", "", "", false, true},
		{"other script keeps the limit", "other script", "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runGuardAdvice(t, 2, true, func(c *guardAdviceCase) {
				author, peer := c.es[0], c.es[1]
				r := author.aiActor.resident
				lost := *c.now
				step := func(at time.Duration) {
					*c.now = lost.Add(at)
					c.w.stepResidentGuardAdvice(author)
				}
				c.fight(author, "lose")
				native := lost.Add(residentScriptDeathHold)
				if !c.hold(author).Equal(native) || residentScriptDeathHold != 25*time.Minute {
					t.Fatalf("native hold until %v", c.hold(author))
				}
				step(24*time.Minute + 55*time.Second)
				next := lost.Add(25*time.Minute + 55*time.Second)
				if !r.nextGuardAdvice.Equal(next) || r.guardNotes[c.key].Advice != nil {
					t.Fatalf("first read: next %v", r.nextGuardAdvice)
				}

				switch tc.busy {
				case "party":
					author.party = &party{}
				case "own script":
					c.w.startResidentScript(author, c.prog)
				case "other script":
					c.w.startResidentScript(author, &activities.Script{ID: "test-other", Title: "别的活", Code: [][]string{{"delay", "1"}}})
				}
				step(24*time.Minute + 59*time.Second)
				if !r.nextGuardAdvice.Equal(next) || !c.hold(author).Equal(native) {
					t.Fatal("the busy step read or held")
				}

				*c.now = lost.Add(25*time.Minute + 5*time.Second)
				if tc.answer != "" {
					switch tc.answer {
					case "met":
						c.levels(peer, 80, 80)
					case "other life":
						c.levels(peer, 95, 92)
						peer.char.Trans = author.char.Trans + 1
					default:
						c.levels(peer, 95, 92)
					}
					c.fight(peer, "win")
				}
				h := c.help()[0].Event.QuestHelp
				if h.usableWin(*c.now) != (tc.answer == "win" || tc.answer == "met") {
					t.Fatalf("answer %+v", h)
				}

				// Another fare drops expired entries from the table.
				*c.now = lost.Add(25*time.Minute + 9*time.Second)
				c.w.rememberResidentRouteFee(author, "test-fare")
				if author.party = nil; r.script != nil {
					c.w.finishResidentScript(author, "测试结束", false)
				}
				step(25*time.Minute + 10*time.Second)
				if tc.reads {
					next = c.now.Add(residentGuardAdviceEvery)
				}
				if !r.nextGuardAdvice.Equal(next) {
					t.Fatalf("next read %v, want %v", r.nextGuardAdvice, next)
				}
				if held := c.now.Before(c.hold(author)); held == tc.bought {
					t.Fatalf("held=%v", held)
				}
				if c.hold(author).After(lost.Add(residentGuardAdviceLife)) {
					t.Fatal("held beyond its own loss")
				}
				// One release gives one early read.
				step(25*time.Minute + 15*time.Second)
				if !r.nextGuardAdvice.Equal(next) {
					t.Fatal("the release lifted the limit twice")
				}
				if got := c.buys(author); got != tc.bought {
					t.Fatalf("bought=%v want %v", got, tc.bought)
				}
			})
		})
	}
}

// overlap walks everyone by the second, each reading at its own offset, up to
// at. It starts six minutes before the old thread ends.
func (c *guardAdviceCase) overlap(until, at time.Time, offsets map[*entity]time.Duration, check func()) {
	c.t.Helper()
	start := until.Add(-6 * time.Minute)
	if c.now.After(start) {
		c.t.Fatal("the walk starts too late")
	}
	*c.now = start
	for e, offset := range offsets {
		e.aiActor.resident.nextGuardAdvice = start.Add(offset)
	}
	for ; !c.now.After(at); *c.now = c.now.Add(time.Second) {
		for _, e := range c.es {
			if _, ok := offsets[e]; ok {
				c.w.stepResidentGuardAdvice(e)
			}
		}
		check()
	}
	*c.now = at
}

// A loser joins a thread that is three hours old. The native hold is long gone
// when that thread ends, so only a new answer can bridge the change. Every
// counter visit is a run of its own: a purchase changes what follows.
func TestResidentGuardAdviceSurvivesTheThreadChange(t *testing.T) {
	const left = 3 * time.Hour
	type visit struct {
		at   time.Duration // from the end of the old thread
		buys bool
	}
	for _, tc := range []struct {
		name                    string
		answered, again, failed bool
		visits                  []visit
	}{
		{"answered again", true, true, false, []visit{
			{-time.Second, false}, {0, false}, {time.Second, false}, {90 * time.Second, false},
			{left - time.Minute, false}, {left + time.Minute, true}, // six hours from its own loss
		}},
		{"not answered again", true, false, false, []visit{{-time.Second, false}, {0, true}, {time.Second, true}, {90 * time.Second, true}}},
		{"never answered", false, false, false, []visit{{-time.Second, true}, {0, true}, {time.Second, true}}},
		{"refuted before", true, true, true, []visit{{-time.Second, true}, {0, true}, {time.Second, true}, {90 * time.Second, true}}},
	} {
		// The late loser reads at the first offset, the peer at the second.
		reads := [][2]time.Duration{{0, 0}, {0, 59}, {1, 0}, {30, 29}, {59, 58}}
		if !tc.again || tc.failed {
			reads = reads[:2]
		}
		for _, v := range tc.visits {
			for _, offset := range reads {
				t.Run(fmt.Sprintf("%s/%v/%d-%d", tc.name, v.at, offset[0], offset[1]), func(t *testing.T) {
					runGuardAdvice(t, 4, true, func(c *guardAdviceCase) {
						first, late, peer, reader := c.es[0], c.es[1], c.es[2], c.es[3]
						c.fight(first, "lose")
						old, won := c.help()[0], c.now.Unix()
						end := old.Event.Until
						until := time.Unix(end, 0)
						if tc.answered {
							c.levels(peer, 95, 92)
							c.fight(peer, "win")
						}
						if tc.failed {
							c.fight(reader, "lose")
							c.tick(time.Minute, reader)
							c.levels(reader, 95, 92)
							c.fight(reader, "lose")
							if !old.Event.QuestHelp.disputed() {
								t.Fatal("fixture must refute the answer")
							}
						}
						c.tick(until.Add(-left).Sub(*c.now))
						c.fight(late, "lose")
						if !c.now.Equal(until.Add(-left)) || len(c.help()) != 1 {
							t.Fatalf("lost at %v with %d threads", *c.now, len(c.help()))
						}
						c.tick(left-6*time.Minute, late)
						if len(c.help()) != 1 {
							t.Fatal("asked again too early")
						}

						offsets := map[*entity]time.Duration{late: offset[0] * time.Second}
						if tc.again {
							offsets[peer] = offset[1] * time.Second
						}
						c.overlap(until, until.Add(v.at), offsets, func() {
							open := c.now.Before(until.Add(left)) // its own loss still counts
							if held := c.now.Before(c.hold(late)); tc.again && !tc.failed && open && !held {
								t.Fatalf("free to pay %v from the end of the old thread", c.now.Sub(until))
							}
						})

						posts := c.help()
						if len(posts) != 2 || posts[1].Author != late.aiActor.key || old.Event.Until != end {
							t.Fatalf("want one new question and the old one untouched, have %d", len(posts))
						}
						h := posts[1].Event.QuestHelp
						if fresh := tc.again && !tc.failed; h.usableWin(*c.now) != fresh || fresh && h.WitnessAt != won {
							t.Fatalf("answer %+v", h)
						}
						if c.hold(late).After(until.Add(left)) {
							t.Fatal("held beyond its own loss")
						}
						if got := c.buys(late); got != v.buys {
							t.Fatalf("bought=%v want %v", got, v.buys)
						}
					})
				})
			}
		}
	}
}

// Nobody asks ahead when the thread lasts as long as the loss does.
func TestResidentGuardAdviceOwnThreadIsNotRepeated(t *testing.T) {
	runGuardAdvice(t, 2, true, func(c *guardAdviceCase) {
		author, peer := c.es[0], c.es[1]
		c.fight(author, "lose")
		c.levels(peer, 95, 92)
		c.fight(peer, "win")
		until := time.Unix(c.help()[0].Event.Until, 0)
		c.tick(until.Add(-6*time.Minute).Sub(*c.now), author, peer)
		c.overlap(until, until.Add(5*time.Minute), map[*entity]time.Duration{author: 0, peer: 0}, func() {})
		if len(c.help()) != 1 {
			t.Fatalf("asked again for a loss that is over, have %d", len(c.help()))
		}
		if !c.buys(author) {
			t.Fatal("held beyond its own loss")
		}
	})
}

// While two threads carry one win, a reader may have adopted it from either.
// Its result has to reach both, or a refuted win keeps holding on the other.
func TestResidentGuardAdviceResultReachesBothThreads(t *testing.T) {
	for _, from := range []int{0, 1} {
		for _, result := range []string{"win", "lose"} {
			t.Run(fmt.Sprintf("adopted from %d/%s", from, result), func(t *testing.T) {
				runGuardAdvice(t, 4, true, func(c *guardAdviceCase) {
					first, late, peer, reader := c.es[0], c.es[1], c.es[2], c.es[3]
					c.fight(first, "lose")
					until := time.Unix(c.help()[0].Event.Until, 0)
					c.levels(peer, 95, 92)
					c.fight(peer, "win")
					c.tick(3 * time.Hour)
					c.fight(late, "lose")
					c.fight(reader, "lose")
					c.tick(until.Add(-6*time.Minute).Sub(*c.now), late, reader)
					both := map[*entity]time.Duration{late: 0, peer: 0}
					if from == 1 {
						both[reader] = 0
					}
					c.overlap(until, until.Add(-time.Minute), both, func() {})
					posts := c.help()
					if len(posts) != 2 || !posts[0].Event.QuestHelp.usableWin(*c.now) || !posts[1].Event.QuestHelp.usableWin(*c.now) {
						t.Fatalf("want one win on two live threads, have %d", len(posts))
					}
					if a := reader.aiActor.resident.guardNotes[c.key].Advice; a == nil || a.Post != posts[from].ID {
						t.Fatalf("fixture must adopt thread %d, got %+v", from, a)
					}

					c.levels(reader, 95, 92)
					c.fight(reader, result)
					lost := result == "lose"
					for i, p := range posts {
						h := p.Event.QuestHelp
						if h.disputed() != lost || h.Worked+h.Failed != 1 || len(h.Refutals) != h.Failed {
							t.Fatalf("thread %d missed the result %+v", i, h)
						}
					}
					if _, ok := c.w.residentGuardAdvice(late, c.plan.ID); ok == lost {
						t.Fatalf("late loser advised=%v after a %s", ok, result)
					}
					// A step of the hold may still run. It is not renewed.
					c.tick(residentGuardHoldStep, late, peer)
					if got := c.buys(late); got != lost {
						t.Fatalf("bought=%v after a %s", got, result)
					}
				})
			})
		}
	}
}

// One reader has already won at the advised levels when the threads change.
// The next failure must mean the same on both: one win against one failure
// still holds a third reader, a second failure frees it on both.
func TestResidentGuardAdviceRecordSurvivesTheThreadChange(t *testing.T) {
	const left = 3 * time.Hour
	for _, tc := range []struct {
		name             string
		before, failures int // failures before the change, and in all
	}{
		{"failures=1", 0, 1},
		{"failures=2", 0, 2},
		{"failures=1, before the change", 1, 1},
		{"failures=2, one before the change", 1, 2},
	} {
		failures := tc.failures
		for _, ended := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/old thread ended=%v", tc.name, ended), func(t *testing.T) {
				runGuardAdvice(t, 7, true, func(c *guardAdviceCase) {
					// The seventh resident is at home in another village and can
					// never pay at this counter, so it must not be the third reader.
					first, late, peer, third := c.es[0], c.es[1], c.es[2], c.es[3]
					onOld, onNew, winner := c.es[4], c.es[5], c.es[6]
					adopted := func(e *entity, p *ResidentBBSPost) {
						t.Helper()
						if a := e.aiActor.resident.guardNotes[c.key].Advice; a == nil || a.Post != p.ID || a.Level != 95 || a.PetLevel != 92 {
							t.Fatalf("fixture must adopt thread %d, got %+v", p.ID, a)
						}
					}
					c.fight(first, "lose")
					old, won := c.help()[0], c.now.Unix()
					end := old.Event.Until
					until := time.Unix(end, 0)
					c.levels(peer, 95, 92)
					c.fight(peer, "win")
					c.fight(winner, "lose")
					c.tick(time.Minute, winner)
					adopted(winner, old)
					c.levels(winner, 95, 92)
					c.fight(winner, "win")
					if h := old.Event.QuestHelp; h.Worked != 1 || h.Failed != 0 || h.WitnessAt != won {
						t.Fatalf("fixture needs one real success %+v", h)
					}

					c.tick(until.Add(-left).Sub(*c.now))
					for _, e := range []*entity{late, onOld, onNew, third} {
						c.fight(e, "lose")
					}
					c.tick(time.Minute, onOld)
					adopted(onOld, old)
					losers := []*entity{onOld, onNew}
					lose := func(i int) {
						c.levels(losers[i], 95, 92)
						c.fight(losers[i], "lose")
					}
					for i := range tc.before {
						lose(i)
					}
					if h := old.Event.QuestHelp; h.Worked != 1 || h.Failed != tc.before {
						t.Fatalf("fixture needs %d failures before the change %+v", tc.before, h)
					}
					c.tick(until.Add(-6 * time.Minute).Sub(*c.now))
					c.overlap(until, until.Add(-2*time.Minute), map[*entity]time.Duration{late: 0, peer: 0, onNew: 0}, func() {})
					posts := c.help()
					if len(posts) != 2 || posts[0] != old || old.Event.Until != end || posts[1].Author != late.aiActor.key {
						t.Fatalf("want one new question and the old one untouched, have %d", len(posts))
					}
					adopted(onNew, posts[1])

					// Not fatal: the counter below shows what a split record does.
					same := func(worked, failed int) {
						t.Helper()
						for i, p := range posts {
							h := p.Event.QuestHelp
							refutals := 0
							if failed > worked {
								refutals = 1
							}
							if h.WitnessAt != won || h.Worked != worked || h.Failed != failed || len(h.Refutals) != refutals || h.usableWin(*c.now) != (failed <= worked) {
								t.Errorf("thread %d: want %d/%d, got %+v", i, worked, failed, h)
							}
						}
					}
					same(1, tc.before)
					for i := tc.before; i < failures; i++ {
						lose(i)
						same(1, i+1)
					}

					// Its first read. Only the answer can hold it: the native hold
					// ended hours ago.
					if r := third.aiActor.resident; r.guardNotes[c.key].Advice != nil || c.now.Before(c.hold(third)) {
						t.Fatal("the third reader is held by something else")
					}
					c.w.stepResidentGuardAdvice(third)
					if ended {
						// Longer than one step of the hold, so it has to be renewed. The
						// witness repeats its win meanwhile and must not revive it.
						c.tick(2*time.Minute+residentGuardHoldStep+time.Minute, peer, third)
						if c.now.Before(until) || len(c.help()) != 2 || old.Event.Until != end {
							t.Fatal("the old thread must have ended by itself")
						}
					}
					held := failures == 1
					if a := third.aiActor.resident.guardNotes[c.key].Advice; (a != nil && a.Post == posts[1].ID) != held {
						t.Errorf("adopted %+v, want the new thread's answer: %v", a, held)
					}
					if _, ok := c.w.residentGuardAdvice(third, c.plan.ID); ok != held || c.now.Before(c.hold(third)) != held {
						t.Errorf("advised=%v, hold for another %v, want held=%v", ok, c.hold(third).Sub(*c.now), held)
					}
					if got := c.buys(third); got == held {
						t.Errorf("bought=%v after %d failures", got, failures)
					}
					if held {
						// Nothing else kept it from paying: it does so once its own
						// loss is six hours old, with the answer still on the board.
						c.tick(until.Add(left+time.Minute).Sub(*c.now), third)
						if !posts[1].Event.QuestHelp.usableWin(*c.now) || c.now.Unix() >= posts[1].Event.Until || !c.buys(third) {
							t.Error("held beyond its own loss")
						}
					}
				})
			})
		}
	}
}

// The record belongs to one win of one life against one guardian.
func TestResidentGuardAdviceRecordStaysWithItsWin(t *testing.T) {
	for _, tc := range []struct {
		name   string
		ask    time.Duration // from the end of the old thread
		change func(*residentQuestHelp)
		other  bool // another resident answers with its own win
		worked int
	}{
		{"same win", -3 * time.Minute, nil, false, 1},
		{"same win, old thread over", time.Minute, nil, false, 1},
		{"another witness", -3 * time.Minute, nil, true, 0},
		{"another time", -3 * time.Minute, func(h *residentQuestHelp) { h.WitnessAt-- }, false, 0},
		{"another level", -3 * time.Minute, func(h *residentQuestHelp) { h.WitnessLevel++ }, false, 0},
		{"another pet level", -3 * time.Minute, func(h *residentQuestHelp) { h.WitnessPet++ }, false, 0},
		{"another life", -3 * time.Minute, func(h *residentQuestHelp) { h.WitnessTrans++ }, false, 0},
		{"another guardian", -3 * time.Minute, func(h *residentQuestHelp) { h.Guard = "another" }, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runGuardAdvice(t, 4, true, func(c *guardAdviceCase) {
				first, late, peer, winner := c.es[0], c.es[1], c.es[2], c.es[3]
				c.fight(first, "lose")
				old := c.help()[0]
				end := old.Event.Until
				until := time.Unix(end, 0)
				c.levels(peer, 95, 92)
				c.fight(peer, "win")
				c.fight(winner, "lose")
				c.tick(time.Minute, winner)
				c.levels(winner, 95, 92)
				c.fight(winner, "win")
				if h := old.Event.QuestHelp; h.Worked != 1 || h.Failed != 0 {
					t.Fatalf("fixture needs one real success %+v", h)
				}
				if tc.change != nil {
					tc.change(old.Event.QuestHelp)
				}
				witness := peer
				if tc.other {
					witness = winner
				}
				won := witness.aiActor.resident.guardNotes[c.key].WonAt.Unix()
				// next has e lose, ask and get the same witness's win.
				next := func(e *entity, at time.Time, threads int) *ResidentBBSPost {
					t.Helper()
					c.tick(at.Sub(*c.now))
					c.levels(e, 80, 80)
					c.fight(e, "lose")
					c.tick(time.Minute, witness)
					posts := c.help()
					if len(posts) != threads {
						t.Fatalf("want %d threads, have %d", threads, len(posts))
					}
					p := posts[threads-1]
					if h := p.Event.QuestHelp; p.Author != e.aiActor.key || !h.usableWin(*c.now) || h.WitnessAt != won ||
						h.Worked != tc.worked || h.Failed != 0 || old.Event.Until != end {
						t.Fatalf("want %d/0 for the win at %d, got %+v", tc.worked, won, h)
					}
					return p
				}
				p := next(late, until.Add(tc.ask), 2)
				if tc.change == nil && !tc.other {
					// Two earlier copies of one result are still one result.
					next(first, time.Unix(p.Event.Until, 0).Add(-3*time.Minute), 3)
				}
			})
		})
	}
}

// Two residents beat the guardian in the same instant at the same levels, in
// fights of their own. What readers found out about one says nothing about the
// other, whether the first thread has ended or both are live.
func TestResidentGuardAdviceTwoFightsInOneSecond(t *testing.T) {
	for _, ended := range []bool{false, true} {
		for _, reloaded := range []bool{false, true} {
			for _, fails := range []bool{false, true} {
				t.Run(fmt.Sprintf("old thread ended=%v/reloaded=%v/fails=%v", ended, reloaded, fails), func(t *testing.T) {
					runGuardAdvice(t, 6, true, func(c *guardAdviceCase) {
						const first, late, a, b, third, winner = 0, 1, 2, 3, 4, 5
						// Part of a second is all that a save could lose here.
						*c.now = c.now.Add(123456789)
						c.fight(c.es[first], "lose")
						until, won := time.Unix(c.help()[0].Event.Until, 0), c.now.Unix()
						for _, i := range []int{a, b} {
							c.levels(c.es[i], 95, 92)
							c.fight(c.es[i], "win")
						}
						c.fight(c.es[winner], "lose")
						c.tick(time.Minute, c.es[winner])
						c.levels(c.es[winner], 95, 92)
						c.fight(c.es[winner], "win")
						c.tick(until.Add(-3 * time.Hour).Sub(*c.now))
						c.fight(c.es[third], "lose")
						c.tick(time.Minute, c.es[third]) // it notes its native hold

						if reloaded {
							re, done := c.reload(c.w.game, *c.now)
							defer done()
							c = re
						}
						mark := func(i int) string { return guardWitness(c.es[i], c.key, c.es[i].aiActor.resident.guardNotes[c.key]) }
						old := c.help()[0].Event.QuestHelp
						if len(c.help()) != 1 || old.Witness != mark(a) || old.Witness == mark(b) || old.WitnessAt != won || old.Worked != 1 || old.Failed != 0 {
							t.Fatalf("fixture needs the first fight with one real success %+v", old)
						}

						at := until.Add(-3 * time.Minute)
						if ended {
							at = until.Add(time.Minute)
						}
						c.tick(at.Sub(*c.now))
						c.fight(c.es[late], "lose")
						c.tick(time.Minute, c.es[b])
						if len(c.help()) != 2 {
							t.Fatalf("want one new question, have %d", len(c.help()))
						}
						post := c.help()[1]
						h := post.Event.QuestHelp
						same := func(when string, failed int) {
							t.Helper()
							if h.Witness != mark(b) || h.WitnessAt != won || h.WitnessLevel != 95 || h.WitnessPet != 92 || h.Worked != 0 || h.Failed != failed || len(h.Refutals) != failed {
								t.Errorf("%s: want 0/%d for the second fight, got %+v", when, failed, h)
							}
							if old.Witness != mark(a) || old.Worked != 1 || old.Failed != 0 || len(old.Refutals) != 0 {
								t.Errorf("%s: the first fight's record changed %+v", when, old)
							}
						}
						same("answered", 0)
						c.tick(time.Minute, c.es[late])
						if got := c.es[late].aiActor.resident.guardNotes[c.key].Advice; got == nil || got.Post != post.ID || got.Witness != mark(b) {
							t.Fatalf("fixture must adopt the second fight, got %+v", got)
						}
						failed := 0
						if fails {
							failed = 1
							c.levels(c.es[late], 95, 92)
							c.fight(c.es[late], "lose")
						}
						same("fought", failed)

						if c.now.Before(c.hold(c.es[third])) {
							t.Fatal("the third reader is held by something else")
						}
						if fails && !ended {
							// The first fight's own answer still stands, to its own end.
							c.w.stepResidentGuardAdvice(c.es[third])
							if got, ok := c.w.residentGuardAdvice(c.es[third], c.plan.ID); !ok || got.Post != c.help()[0].ID {
								t.Errorf("the first answer went with the second %+v %v", got, ok)
							}
							if c.buys(c.es[third]) {
								t.Error("bought against the first answer")
							}
						}
						// Past the old thread and one step of the hold. Both
						// winners go on reading and must not revive the answer.
						c.tick(2*time.Minute+residentGuardHoldStep+time.Minute, c.es[a], c.es[b], c.es[third])
						same("later", failed)
						if _, ok := c.w.residentGuardAdvice(c.es[third], c.plan.ID); ok == fails {
							t.Errorf("advised=%v after failures=%d", ok, failed)
						}
						if got := c.buys(c.es[third]); got != fails {
							t.Errorf("bought=%v after failures=%d", got, failed)
						}
					})
				})
			}
		}
	}
}

// The thread moves from the adopted win to an easier one, and back to the
// first levels. Only the fight that was adopted takes the reader's result: a
// peer's fight in the same second does not, nor does one nobody can tell
// apart any more because an older version saved it without the mark.
func TestResidentGuardAdviceSettlesTheAdoptedFight(t *testing.T) {
	for _, tc := range []struct {
		name         string
		other        bool // the peer's fight comes back instead
		post, advice bool // the mark was dropped there
		counted      bool
	}{
		{"same fight", false, false, false, true},
		{"another fight", true, false, false, false},
		{"post without a mark", false, true, false, false},
		{"adoption without a mark", false, false, true, false},
		{"neither has a mark", false, true, true, false},
		{"another fight, neither has a mark", true, true, true, false},
	} {
		for _, reloaded := range []bool{false, true} {
			for _, result := range []string{"win", "lose"} {
				t.Run(fmt.Sprintf("%s/reloaded=%v/%s", tc.name, reloaded, result), func(t *testing.T) {
					runGuardAdvice(t, 5, true, func(c *guardAdviceCase) {
						reader, a, b, easier, other := c.es[0], c.es[1], c.es[2], c.es[3], c.es[4]
						*c.now = c.now.Add(123456789)
						c.fight(reader, "lose")
						c.fight(other, "lose")
						won := c.now.Unix()
						for _, e := range []*entity{a, b} {
							c.levels(e, 95, 92)
							c.fight(e, "win")
						}
						c.tick(time.Minute, reader)
						adopted := c.help()[0].Event.QuestHelp.Witness
						c.levels(easier, 90, 88)
						c.fight(easier, "win")
						c.tick(time.Minute, other)
						c.levels(other, 90, 88)
						c.fight(other, "lose")
						if h := c.help()[0].Event.QuestHelp; h.WitnessLevel != 90 || !h.disputed() {
							t.Fatalf("fixture must refute the easier win %+v", h)
						}
						back := a
						if tc.other {
							back = b
						}
						c.tick(time.Minute, back)
						h := c.help()[0].Event.QuestHelp
						note := reader.aiActor.resident.guardNotes[c.key]
						if h.WitnessAt != won || h.WitnessLevel != 95 || h.Worked != 0 || h.Failed != 0 || (h.Witness == adopted) == tc.other ||
							note.Advice == nil || note.Advice.Witness != adopted || note.Advice.Won != won {
							t.Fatalf("fixture must come back to the same second, got %+v and %+v", h, note.Advice)
						}
						// The save holds the mark. No text or history does.
						saved, err := json.Marshal(c.help()[0])
						if err != nil || !strings.Contains(string(saved), h.Witness) {
							t.Fatalf("the post is saved without its mark: %v", err)
						}
						for _, e := range c.es {
							for _, line := range e.aiActor.history {
								if text := fmt.Sprint(line); strings.Contains(text, h.Witness) || strings.Contains(text, adopted) {
									t.Fatalf("a mark reached the history: %s", text)
								}
							}
						}
						if text := residentBBSEventText(c.help()[0].Event); strings.Contains(text, h.Witness) {
							t.Fatalf("a mark reached the text: %s", text)
						}

						if tc.post {
							h.Witness = ""
							c.w.saveResidentBBSPost(c.help()[0])
						}
						if tc.advice {
							without := *note.Advice
							without.Witness = ""
							note.Advice = &without
							reader.aiActor.resident.guardNotes[c.key] = note
						}
						if reloaded {
							re, done := c.reload(c.w.game, *c.now)
							defer done()
							c = re
							reader = c.es[0]
						}
						c.levels(reader, 95, 92)
						c.fight(reader, result)
						worked, failed := 0, 0
						if tc.counted && result == "win" {
							worked = 1
						} else if tc.counted {
							failed = 1
						}
						if h := c.help()[0].Event.QuestHelp; h.WitnessLevel != 95 || h.Worked != worked || h.Failed != failed {
							t.Fatalf("want %d/%d, got %+v", worked, failed, h)
						}
						if reader.aiActor.resident.guardNotes[c.key].Advice != nil {
							t.Fatal("the adoption must be settled once")
						}
					})
				})
			}
		}
	}
}

// The post and the adoption are saved apart, each with the mark and the second
// of the win. The same mark does not make up for a second that differs in one
// of them: both must match before a result is counted or an answer holds.
func TestResidentGuardAdviceNeedsTheSameSecond(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		advice, adopted, peer int64 // seconds the saved copy is off by
		held                  bool  // the adopted answer still holds
		counted               [2]bool
	}{
		{"all the same", 0, 0, 0, true, [2]bool{true, true}},
		{"adoption earlier", -1, 0, 0, false, [2]bool{}},
		{"adoption later", 1, 0, 0, false, [2]bool{}},
		{"adopted thread earlier", 0, -1, 0, false, [2]bool{}},
		{"adopted thread later", 0, 1, 0, false, [2]bool{}},
		{"other thread earlier", 0, 0, -1, true, [2]bool{true, false}},
		{"other thread later", 0, 0, 1, true, [2]bool{true, false}},
	} {
		for _, result := range []string{"win", "lose"} {
			t.Run(tc.name+"/"+result, func(t *testing.T) {
				runGuardAdvice(t, 3, true, func(c *guardAdviceCase) {
					reader, late, peer := c.es[0], c.es[1], c.es[2]
					c.fight(reader, "lose")
					until, won := time.Unix(c.help()[0].Event.Until, 0), c.now.Unix()
					c.levels(peer, 95, 92)
					c.fight(peer, "win")
					c.tick(time.Minute, reader)
					c.tick(until.Add(-3 * time.Minute).Sub(*c.now))
					c.fight(late, "lose")
					c.tick(time.Minute, peer)

					posts, note := c.help(), reader.aiActor.resident.guardNotes[c.key]
					if len(posts) != 2 || note.Advice == nil || note.Advice.Post != posts[0].ID || note.Advice.Won != won {
						t.Fatalf("want the first of two threads adopted, have %d and %+v", len(posts), note.Advice)
					}
					mark, times := note.Advice.Witness, [2]int64{won + tc.adopted, won + tc.peer}
					for i, p := range posts {
						if h := p.Event.QuestHelp; h.Witness != mark || h.WitnessAt != won || h.Worked != 0 || h.Failed != 0 {
							t.Fatalf("thread %d must carry the same win %+v", i, h)
						}
						p.Event.QuestHelp.WitnessAt = times[i]
						c.w.saveResidentBBSPost(p)
					}
					moved := *note.Advice
					moved.Won += tc.advice
					note.Advice = &moved
					reader.aiActor.resident.guardNotes[c.key] = note

					re, done := c.reload(c.w.game, *c.now)
					defer done()
					reader, posts = re.es[0], re.help()
					// kept: the adoption is still the one loaded, and nothing but
					// the second can keep it from its thread.
					kept := func(when string) {
						t.Helper()
						note := reader.aiActor.resident.guardNotes[re.key]
						a := note.Advice
						if len(posts) != 2 || a == nil || a.Post != posts[0].ID || a.Witness != mark || !guardWitnessKnown(mark) || a.Won != won+tc.advice ||
							a.Level != 95 || a.PetLevel != 92 || !re.now.Before(a.Until) || !re.w.guardLossStands(reader, re.key, note) {
							t.Fatalf("%s: the adoption changed or ended: %+v", when, a)
						}
						for i, p := range posts {
							h := p.Event.QuestHelp
							if h.Witness != mark || h.WitnessAt != times[i] || h.WitnessLevel != 95 || h.WitnessPet != 92 || h.WitnessTrans != reader.char.Trans ||
								!h.usableWin(*re.now) || re.now.Unix() >= p.Event.Until {
								t.Fatalf("%s: thread %d is unusable for another reason: %+v", when, i, h)
							}
						}
					}
					kept("loaded")
					if _, ok := re.w.residentGuardAdvice(reader, re.plan.ID); ok != tc.held {
						t.Errorf("advised=%v, want %v", ok, tc.held)
					}
					// At the advised levels a step keeps the adoption as it was.
					re.levels(reader, 95, 92)
					re.tick(time.Minute, reader)
					kept("after a step")

					re.fight(reader, result)
					for i, p := range posts {
						worked, failed := 0, 0
						if tc.counted[i] && result == "win" {
							worked = 1
						} else if tc.counted[i] {
							failed = 1
						}
						if h := p.Event.QuestHelp; h.Worked != worked || h.Failed != failed || len(h.Refutals) != failed || h.Witness != mark || h.WitnessAt != times[i] {
							t.Errorf("thread %d: want %d/%d and the same win, got %+v", i, worked, failed, h)
						}
					}
					if reader.aiActor.resident.guardNotes[re.key].Advice != nil || len(re.help()) != 2 {
						t.Error("the adoption must be settled once, on the two threads")
					}
				})
			})
		}
	}
}

// The same resident repeats the same win on a newer thread after a reload. The
// record goes with it, unless an older version saved the post without the
// mark: then it starts empty. A refuted win stays refuted either way.
func TestResidentGuardAdviceRecordSurvivesAReload(t *testing.T) {
	unmarked := func(h *residentQuestHelp) { h.Witness = "" }
	for _, tc := range []struct {
		name           string
		failures       int
		change         func(*residentQuestHelp)
		worked, failed int // on the new thread
		refuted        bool
	}{
		{"one success", 0, nil, 1, 0, false},
		{"one success, one failure", 1, nil, 1, 1, false},
		{"one success, no mark", 0, unmarked, 0, 0, false},
		{"one success, one failure, no mark", 1, unmarked, 0, 0, false},
		{"broken mark", 1, func(h *residentQuestHelp) { h.Witness = strings.ToUpper(h.Witness[:31]) + "G" }, 0, 0, false},
		{"refuted", 2, nil, 0, 0, true},
		{"refuted, no mark", 2, unmarked, 0, 0, true},
		{"refuted, only the count left", 2, func(h *residentQuestHelp) { h.Witness, h.Refutals = "", nil }, 0, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runGuardAdvice(t, 6, true, func(c *guardAdviceCase) {
				peer, winner, losers := c.es[2], c.es[3], c.es[4:6]
				*c.now = c.now.Add(123456789)
				c.fight(c.es[0], "lose")
				until := time.Unix(c.help()[0].Event.Until, 0)
				c.levels(peer, 95, 92)
				c.fight(peer, "win")
				readers := append([]*entity{winner}, losers...)
				for _, e := range readers {
					c.fight(e, "lose")
				}
				c.tick(time.Minute, readers...)
				c.levels(winner, 95, 92)
				c.fight(winner, "win")
				for _, e := range losers[:tc.failures] {
					c.levels(e, 95, 92)
					c.fight(e, "lose")
				}
				old := c.help()[0].Event.QuestHelp
				mark := old.Witness
				if !guardWitnessKnown(mark) || old.Worked != 1 || old.Failed != tc.failures || old.disputed() != tc.refuted {
					t.Fatalf("fixture %+v", old)
				}
				if tc.change != nil {
					tc.change(old)
					c.w.saveResidentBBSPost(c.help()[0])
				}

				re, done := c.reload(c.w.game, until.Add(time.Minute))
				defer done()
				if re.help()[0].Event.QuestHelp.Witness != old.Witness {
					t.Fatal("the reload changed the mark")
				}
				re.fight(re.es[1], "lose")
				re.tick(time.Minute, re.es[2])
				if len(re.help()) != 2 {
					t.Fatalf("want one new question, have %d", len(re.help()))
				}
				h := re.help()[1].Event.QuestHelp
				if tc.refuted {
					if h.Proof != "" || h.Witness != "" || len(h.Refutals) != 1 {
						t.Fatalf("a refuted win came back %+v", h)
					}
					return
				}
				if !h.usableWin(*re.now) || h.Witness != mark || h.Worked != tc.worked || h.Failed != tc.failed {
					t.Fatalf("want %d/%d and the same mark, got %+v", tc.worked, tc.failed, h)
				}
			})
		})
	}
}

// An older version saved a live answer without its mark. It holds nobody until
// the witness answers again from its own record.
func TestResidentGuardAdviceUnmarkedAnswerIsGivenAgain(t *testing.T) {
	runGuardAdvice(t, 2, true, func(c *guardAdviceCase) {
		c.fight(c.es[0], "lose")
		c.levels(c.es[1], 95, 92)
		c.fight(c.es[1], "win")
		c.help()[0].Event.QuestHelp.Witness = ""
		c.w.saveResidentBBSPost(c.help()[0])
		c.tick(time.Minute, c.es[0]) // it notes its native hold
		re, done := c.reload(c.w.game, *c.now)
		defer done()
		re.tick(residentScriptDeathHold+time.Minute, re.es[0])
		if _, ok := re.w.residentGuardAdvice(re.es[0], re.plan.ID); ok || re.now.Before(re.hold(re.es[0])) {
			t.Fatal("an unmarked answer holds a reader")
		}
		re.tick(time.Minute, re.es[1])
		re.tick(time.Minute, re.es[0])
		h := re.help()[0].Event.QuestHelp
		if len(re.help()) != 1 || h.Witness != guardWitness(re.es[1], re.key, re.es[1].aiActor.resident.guardNotes[re.key]) || !h.usableWin(*re.now) {
			t.Fatalf("not answered again %+v", h)
		}
		if a, ok := re.w.residentGuardAdvice(re.es[0], re.plan.ID); !ok || a.Witness != h.Witness || re.buys(re.es[0]) {
			t.Fatalf("the new answer does not hold %+v %v", a, ok)
		}
	})
}

// A mark tells person, guardian and instant apart, and survives a save.
func TestResidentGuardWitnessMarksOneFight(t *testing.T) {
	one := &entity{aiActor: &aiActorProfile{key: "one"}}
	two := &entity{aiActor: &aiActorProfile{key: "two"}}
	note := residentGuardNote{WonAt: time.Date(2026, 12, 9, 21, 0, 0, 123456789, time.FixedZone("", 9*60*60)), WonLevel: 95, WonPet: 92}
	mark := guardWitness(one, "guard", note)
	later := note
	later.WonAt = later.WonAt.Add(time.Nanosecond)
	for name, other := range map[string]string{
		"person": guardWitness(two, "guard", note), "guardian": guardWitness(one, "other", note), "instant": guardWitness(one, "guard", later),
	} {
		if !guardWitnessKnown(other) || other == mark {
			t.Errorf("another %s has the same mark %q", name, other)
		}
	}
	raw, err := json.Marshal(note)
	var saved residentGuardNote
	if err != nil || json.Unmarshal(raw, &saved) != nil || guardWitness(one, "guard", saved) != mark || !guardWitnessKnown(mark) {
		t.Errorf("the save changed the mark %q: %s", mark, raw)
	}
}
