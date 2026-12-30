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

const adviceGuardFile = "100/sb_dpd.arg"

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
			Enemies: map[int]*data.Enemy{77: {ID: 77, TempNo: 7, LvMin: 90, LvMax: 90}},
			Temps:   map[int]*data.EnemyTemp{7: {TempNo: 7, Name: "守护兽"}}},
		Quests: []data.JobDaily{{ID: 42, State: "已完成"}},
		Ride:   &data.Ride{}, Elders: map[int]data.Hometown{1: data.Hometowns[1], 5: {Floor: 2000, X: 65, Y: 58}},
		NPCs: map[int][]data.NPC{
			fishingVillage: {npc(fishingVillage, 91, 88, "羽毛店", "ItemShop", "buy_rate:1.0|ItemList:900001")},
			100: {npc(100, 278, 325, "守门人", "WarpMan", "FREE:LV>69&ENDEV=4|WARP:11201,10,10"),
				npc(100, 343, 350, "守护兽", "NPCEnemy", "enemyno:77", "file:"+adviceGuardFile)},
		},
	}
	for _, id := range []int{1000, 1006, 2006, 1400, 11201} {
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
		if h.Failed != 1 || h.usableWin() {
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
		if !h.usableWin() || h.WitnessLevel != 100 || h.Failed != 0 {
			t.Fatalf("new evidence ignored %+v", h)
		}
	})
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
		c.w.saveAIActor(author)
		c.w.saveAIActor(peer)
		if !c.w.Flush(8 * time.Second) {
			t.Fatal("flush timeout")
		}
		w := New(c.w.game, c.w.db, c.w.log, 1)
		defer func() {
			w.Flush(8 * time.Second)
			close(w.saves)
		}()
		// Offline past the native hold: the first step restores it before
		// anything can be chosen, and never beyond the evidence.
		re := newGuardAdviceCase(t, w, 2, true)
		*re.now = lost.Add(time.Hour)
		again := re.es[0]
		if again.aiActor.key != author.aiActor.key || len(again.aiActor.resident.guardNotes) != 1 || len(re.help()) != 1 {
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
		for _, file := range []string{adviceGuardFile, "100/sb_kbu.arg", "100/sb_kgi.arg", "100/sb_go.arg"} {
			if seen[file] == "" {
				t.Errorf("no guardian key for %s", file)
			}
		}
	})
}
