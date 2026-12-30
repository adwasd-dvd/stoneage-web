package world

import (
	"encoding/json"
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
			11208: {npc(11208, 42, 38, "八楼守护兽", "NPCEnemy", "enemyno:78", "file:"+earlyGuardFile)},
		},
	}
	for _, id := range []int{1000, 1006, 2006, 1400, 11201, 11208} {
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
	w.Do(func() { check(newGuardAdviceCase(t, w, residents, forum)) })
	if w.Panics() != 0 {
		t.Fatal("world panic")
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
	w.Do(func() {
		seen := make(map[string]string)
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
					}
				}
			}
		}
		// Each must also be found through its own quest stage, or a loss to
		// it would be dropped at once.
		plan, e := activityPlanByID(t, residentGuardAdviceQuest), &entity{}
		for _, file := range []string{adviceGuardFile, earlyGuardFile, "100/sb_kgi.arg", "100/sb_go.arg"} {
			if seen[file] == "" || !w.guardAhead(e, plan, seen[file]) {
				t.Errorf("guardian %s: key %q not found on its stage", file, seen[file])
			}
		}
	})
}
