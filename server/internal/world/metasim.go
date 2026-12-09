package world

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

// MetaSim gives the offline batch simulator (tools/metasim, #577) the world's
// own battle setup without a running world: characters, battle pets and
// mounts are built by playerFighter, petFighter and mount, and experience is
// settled by battleExp and battleExperience under the given rules. It never
// touches the network, the store, timers or the world loop.
type MetaSim struct {
	w *World
}

// NewMetaSim returns a harness over loaded game data. The seed drives item
// rolls, pet growth and enemy generation.
func NewMetaSim(game *data.Game, rules Rules, seed uint64) *MetaSim {
	return &MetaSim{w: &World{game: game, Rules: rules, rnd: rand.New(rand.NewPCG(seed, 1)), now: time.Now}}
}

// Reseed restarts the harness random stream, so one run is reproducible on its own.
func (s *MetaSim) Reseed(seed uint64) { s.w.rnd = rand.New(rand.NewPCG(seed, 1)) }

// Rand is the harness random stream, shared with the battle so that a seed fixes a whole run.
func (s *MetaSim) Rand() *rand.Rand { return s.w.rnd }

// Rules is the rule set the harness settles with.
func (s *MetaSim) Rules() Rules { return s.w.Rules }

// MetaSimBuild is a synthetic character. Stats are allocated points, as in the status window.
type MetaSimBuild struct {
	Level, Trans             int
	Vital, Str, Tgh, Dex     int
	Earth, Water, Fire, Wind int // 0..10 each, as chosen at character creation
	Charm                    int // 0 means InitialCharm + CharmPerLevel per level, capped at 100
	Luck                     int // 0 means 1
	Sprite                   int // 0 means 100000
	Equip                    []int
	Pet, Mount               *MetaSimPet
}

// MetaSimPet is a pet created from an enemy entry at level From (1 when
// zero), as a capture or pet box does, then raised to Level with the native
// level-up growth and the loyalty those level-ups add.
type MetaSimPet struct {
	EnemyID int
	Level   int
	From    int
	Learn   []int // pet skills learned afterwards, written into slots 1.. within the pet's skill slots
}

// MetaSimMember is one simulated character in a battle.
type MetaSimMember struct {
	s  *MetaSim
	e  *entity
	ft *fight
}

// MetaSimXP is the settled award of one battle, after expRate and the level-gap rule.
type MetaSimXP struct {
	Char, Pet, Mount          int
	RawChar, RawPet, RawMount int
}

// Pet builds a pet from an enemy entry at level from and raises it to level.
func (s *MetaSim) Pet(enemyID, from, level int) (*Pet, error) {
	w := s.w
	bd := w.game.Battle
	en := bd.Enemies[enemyID]
	if en == nil || bd.Temps[en.TempNo] == nil {
		return nil, fmt.Errorf("enemy %d has no template", enemyID)
	}
	f := battle.NewEnemy(battle.EnemySpec{Enemy: en, Temp: bd.Temps[en.TempNo], Level: max(1, from)}, battle.EnemySlot(0), bd.Skills, w.rnd)
	p := petFromFighter(f, 0)
	for p.Level < min(level, petMaxLevel(p)) { // the level-ups of petGainExp, loyalty included
		p.Level++
		w.petLevelUp(p)
		p.addVariableAI(battle.AIFixPetLevelUp)
	}
	p.HP = w.petMaxHP(p)
	return p, nil
}

func (s *MetaSim) entity(b MetaSimBuild) (*entity, error) {
	w := s.w
	if b.Level < 1 || b.Level > MaxLevel {
		return nil, fmt.Errorf("level %d out of range", b.Level)
	}
	charm := b.Charm
	if charm <= 0 {
		charm = min(100, data.InitialCharm+CharmPerLevel*(b.Level-1))
	}
	sprite := b.Sprite
	if sprite == 0 {
		sprite = 100000
	}
	c := store.Character{ID: 1, Name: "metasim", Sprite: sprite, Level: b.Level, Trans: b.Trans, HP: -1, MP: 1000,
		Vital: b.Vital, Str: b.Str, Tgh: b.Tgh, Dex: b.Dex, Earth: b.Earth, Water: b.Water, Fire: b.Fire, Wind: b.Wind,
		Charm: charm, Luck: max(1, b.Luck)}
	e := &entity{id: 1, kind: "player", char: c, sprite: sprite, inv: &inventory{}, pets: parsePets(""), magic: &battle.MagicSkill{}}
	for _, id := range b.Equip {
		def := w.game.Items[id]
		if def == nil {
			return nil, fmt.Errorf("item %d does not exist", id)
		}
		slot := w.playerEquipSlot(e, def)
		if slot == data.SlotDeco1 && e.inv[slot] != nil {
			slot = data.SlotDeco2
		}
		if slot < 0 || slot >= data.EquipSlots || e.inv[slot] != nil {
			return nil, fmt.Errorf("item %d (%s) has no free equipment slot", id, def.Name)
		}
		it := w.newItem(def)
		if err := w.canEquip(e, it, slot); err != nil {
			return nil, fmt.Errorf("item %d (%s): %w", id, def.Name, err)
		}
		e.inv[slot] = it
	}
	w.refreshEquipmentSuit(e)
	for i, spec := range []*MetaSimPet{b.Pet, b.Mount} {
		if spec == nil {
			continue
		}
		p, err := s.Pet(spec.EnemyID, spec.From, spec.Level)
		if err != nil {
			return nil, err
		}
		for k, id := range spec.Learn {
			if w.game.Battle.Skills[id] == nil {
				return nil, fmt.Errorf("pet skill %d does not exist", id)
			}
			if k+1 >= min(p.Slot, petSkillMax) {
				return nil, fmt.Errorf("%s has %d skill slots, too few to learn %v", p.Name, p.Slot, spec.Learn)
			}
			p.Skills[k+1] = id
		}
		e.pets.Pets[i] = p
	}
	if b.Pet != nil {
		e.pets.Battle = 0
	}
	if b.Mount != nil {
		e.pets.Licence = [3]uint32{^uint32(0), ^uint32(0), ^uint32(0)} // assume the riding certificate is learned
		if need := w.rideRequirements(e, e.pets.Pets[1], true); need != "ok" {
			return nil, fmt.Errorf("mount %s cannot be ridden: %s", e.pets.Pets[1].Name, need)
		}
		e.pets.Ride = 1
	}
	c.HP, c.MP = w.maxHPMP(e)
	e.char.HP, e.char.MP = c.HP, c.MP
	return e, nil
}

// Join builds the character, battle pet and mount and adds them to b at slot (pet at slot+5).
func (s *MetaSim) Join(b *battle.Battle, build MetaSimBuild, slot int) (*MetaSimMember, error) {
	if side := slot / battle.SideOffset; slot < 0 || slot%battle.SideOffset >= 5 || side > 1 {
		return nil, errors.New("player slot must be 0..4 or 10..14")
	}
	e, err := s.entity(build)
	if err != nil {
		return nil, err
	}
	ft := &fight{b: b, slot: slot, pet: -1}
	e.fight = ft
	b.Add(s.w.playerFighter(e, slot))
	if e.pets.Battle >= 0 {
		ft.pet = e.pets.Battle
		b.Add(s.w.petFighter(e, e.pets.Battle, slot+5))
	}
	return &MetaSimMember{s: s, e: e, ft: ft}, nil
}

// NewBattle is the PvE battle setup of startBattleEncounter under the harness rules.
func (s *MetaSim) NewBattle() *battle.Battle {
	b := battle.New(s.w.rnd)
	b.EndWithoutPlayers = true
	b.ShareExp = s.w.Rules.ShareExp
	b.GuardScale, b.NoEnemyGuard = s.w.Rules.EnemyGuardRate, s.w.Rules.EnemyGuardRate <= 0
	b.AttMagics, b.Magics = s.w.game.Battle.AttMagics, s.w.game.Battle.Magics
	return b
}

// NewDuel is the player-versus-player setup of startDuel: escapes always
// succeed, no capture, no revival on players, and a side loses only when its
// characters and pets are all down.
func (s *MetaSim) NewDuel() *battle.Battle {
	b := battle.New(s.w.rnd)
	b.PvP = true
	b.CanCapture = func(a, d *battle.Fighter) bool { return false }
	b.AttMagics, b.Magics = s.w.game.Battle.AttMagics, s.w.game.Battle.Magics
	return b
}

// Encounter rolls one wild group in an encounter area, as startBattle does.
func (s *MetaSim) Encounter(area *data.EncountArea) []*battle.Fighter {
	bd := s.w.game.Battle
	specs := battle.PickEnemies(bd, area, s.w.rnd, battle.EncounterCharacter{})
	out := make([]*battle.Fighter, len(specs))
	for i, spec := range specs {
		spec.DropRate = s.w.Rules.DropRate
		out[i] = battle.NewEnemy(spec, battle.EnemySlot(i), bd.Skills, s.w.rnd)
	}
	return out
}

// NPCEnemies is the enemy line-up of a battle NPC's argument (NPC_Util_getEnemy).
func (s *MetaSim) NPCEnemies(arg string) []*battle.Fighter { return s.w.npcEnemies(arg) }

// Player and BattlePet are this member's fighters.
func (m *MetaSimMember) Player() *battle.Fighter { return m.ft.b.F[m.ft.slot] }

func (m *MetaSimMember) BattlePet() *battle.Fighter {
	if m.ft.pet < 0 {
		return nil
	}
	return m.ft.b.F[m.ft.slot+5]
}

// PetName and MountName describe the generated pets.
func (m *MetaSimMember) PetName() string { return petName(m.e.pets, m.e.pets.Battle) }

func (m *MetaSimMember) MountName() string { return petName(m.e.pets, m.e.pets.Ride) }

func petName(b *petBag, slot int) string {
	if slot < 0 || b.Pets[slot] == nil {
		return ""
	}
	return b.Pets[slot].Name
}

// ItemCommand is BattleCommand's "I|slot|target" for an item the member is assumed to carry.
func (m *MetaSimMember) ItemCommand(itemID, target int) (battle.Command, error) {
	w := m.s.w
	def := w.game.Items[itemID]
	if def == nil || def.UseFunc == "" || def.Field == 2 || !itemTargetValid(def, target, m.ft.slot) {
		return battle.Command{Kind: battle.None}, fmt.Errorf("item %d cannot be used on %d in battle", itemID, target)
	}
	c := battle.Command{Kind: battle.UseItem, Target: target, ItemFunc: def.UseFunc, ItemArg: def.Argument,
		ItemName: def.Name, ItemSlot: data.EquipSlots}
	if def.MagicID >= 0 {
		c.ItemMagic = w.game.Battle.Magics[def.MagicID]
	}
	return c, nil
}

// Experience settles the battle as endMember does for a member still in it.
func (m *MetaSimMember) Experience(win int) MetaSimXP {
	w, e, ft := m.s.w, m.e, m.ft
	p := ft.b.F[ft.slot]
	var out MetaSimXP
	if p.HP <= 0 || p.Escaped || ft.b.DuelPointBattle || !(win == ft.slot/battle.SideOffset || win >= 0 && ft.b.ShareExp) {
		return out
	}
	charExp, petExp, rideExp := w.battleExp(e, ft)
	out.RawChar, out.RawPet, out.RawMount = charExp, petExp, rideExp
	out.Char = w.battleExperience(e, charExp, e.char.Level, MaxLevel, expCharacter)
	// battlePetResults without recalled pets: the simulator never swaps.
	pf := ft.b.F[ft.slot+5]
	if ft.pet >= 0 && pf.Alive() && petExp > 0 {
		out.Pet = w.battlePetExperience(e, e.pets.Pets[ft.pet], petExp, expBattlePet)
	}
	if ride := p.Ride; e.pets.Ride >= 0 && ride != nil && rideExp > 0 {
		recipient := expMount
		if ride.Fell {
			recipient = expBattlePet
		}
		out.Mount = w.battlePetExperience(e, e.pets.Pets[e.pets.Ride], rideExp, recipient)
	}
	return out
}

// EncounterSteps is the expected number of steps between wild battles in an
// area under rollEncounter: the encounter value starts at the area minimum
// after a battle and rises by one per quiet step up to the maximum. Zero
// means the area never starts a battle under these rules.
func (s *MetaSim) EncounterSteps(area *data.EncountArea) float64 {
	if area == nil || area.ProbMax <= 0 || s.w.Rules.EncounterRate <= 0 {
		return 0
	}
	steps, quiet := 0.0, 1.0 // quiet is the chance that no battle has started yet
	cep := area.ProbMin
	for i := 0; i < 100000 && quiet > 1e-9; i++ {
		p := min(1, float64(cep)*s.w.Rules.EncounterRate/EncounterDivisor)
		steps += quiet
		quiet *= 1 - p
		if cep < area.ProbMax {
			cep++
		}
	}
	return steps
}

// StepSeconds is the time of one map step for a human client (about 260 ms at walkSpeed 1).
func (s *MetaSim) StepSeconds() float64 {
	speed := s.w.Rules.WalkSpeed
	if speed <= 0 {
		speed = 1
	}
	return 0.26 / speed
}
