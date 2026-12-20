package world

const mmBindingPaused = "MM 专训暂停 · 无法唯一核对原战宠及归属，已保留 MM"

// Capped pets have no persistent serial number. Compare their training
// records, excluding mutable health, loyalty, equipment and assignments.
type mmVeteranRecord struct {
	Owner                int64
	TempNo, EnemyID      int
	GetLevel, Rank       int
	Vital, Str, Tgh, Dex int
	Alloc, Born          [4]int
	HasBorn              bool
}

type mmVeteranBinding struct {
	Profile string
	Pet     mmVeteranRecord
	Revoked bool
}

func mmVeteran(p *Pet) mmVeteranRecord {
	r := mmVeteranRecord{
		Owner: p.Owner, TempNo: p.TempNo, EnemyID: p.EnemyID, GetLevel: p.GetLevel, Rank: p.Rank,
		Vital: p.Vital, Str: p.Str, Tgh: p.Tgh, Dex: p.Dex, Alloc: p.Alloc,
	}
	if p.Born != nil {
		r.Born, r.HasBorn = *p.Born, true
	}
	return r
}

func (b *mmVeteranBinding) matches(p *Pet) bool {
	return b != nil && p != nil && p.Level == MaxLevel && p.Trans == 0 && !petIsMarefia(p) && b.Pet == mmVeteran(p)
}

func (b *mmVeteranBinding) resolve(e *entity) *Pet {
	if b == nil || b.Revoked || !residentCampaignProfile(e) || b.Profile != e.aiActor.key ||
		b.Pet.Owner <= 0 || b.Pet.Owner != e.char.ID || e.pets == nil || b.matches(e.pets.Following) {
		return nil
	}
	var target *Pet
	for _, p := range e.pets.Pets {
		if b.matches(p) {
			if target != nil {
				return nil
			}
			target = p
		}
	}
	for _, p := range e.pets.Pool {
		if b.matches(p) {
			return nil
		}
	}
	return target
}

// Only the initial capped pair may designate a veteran. An older save
// already on the MM quest cannot recover that choice from today's lineup.
func (w *World) startMMTarget(e *entity) bool {
	if w.aiActors == nil || !w.aiActors.petFirstCampaign || !residentCampaignProfile(e) || e.aiActor.mmBinding != nil ||
		e.aiActor.owner != nil || e.aiActor.commission.State == "accepted" || e.char.Level != MaxLevel || e.char.Trans != 0 ||
		e.eventNow(69) || e.eventDone(69) || e.eventNow(70) || e.eventDone(70) || e.eventNow(71) || e.eventDone(71) {
		return false
	}
	pair := w.selectedTrainingPair(e)
	if pair.level() != MaxLevel || pair.battle == pair.ride || pair.battle.Trans != 0 || petIsMarefia(pair.battle) {
		return false
	}
	for _, pet := range e.pets.Pets {
		if petIsMarefia(pet) {
			return false
		}
	}
	a := e.aiActor
	// Loading an unavailable battle assignment may automatically choose
	// another pet. That fallback never counts as an explicit selection.
	a.mmBinding = &mmVeteranBinding{Profile: a.key, Pet: mmVeteran(pair.battle), Revoked: a.mmBattleFallback}
	a.mmTarget = a.mmBinding.resolve(e)
	return true
}

// Never let a replacement object, or the sole survivor of an ambiguous
// pair, acquire authority just because the resident leaves and rejoins.
func (a *aiActorProfile) savedMMBinding(e *entity) *mmVeteranBinding {
	if a.mmBinding == nil || e.eventNow(71) || e.char.Trans != 0 {
		return nil
	}
	b := *a.mmBinding
	if a.mmTarget == nil || b.resolve(e) != a.mmTarget {
		b.Revoked = true
	}
	return &b
}

// Do not start another paid leg if a dedicated career cannot prove the
// original beneficiary. Independent care-only trials do not request a rebirth.
func (w *World) pauseUnboundMM(e *entity) bool {
	if w.aiActors == nil || !w.aiActors.petFirstCampaign || !residentCampaignProfile(e) || e.char.Trans != 0 || e.char.Level != MaxLevel || e.eventNow(71) || e.eventDone(71) || !e.eventDone(4) || kingGateIncomplete(e) {
		return false
	}
	a := e.aiActor
	r := a.resident
	if a.mmCareOnly || a.owner != nil || a.commission.State == "accepted" || e.party != nil || e.busy() || e.window != nil || e.bus != nil || e.follow != nil || r.script != nil || r.sharedAssist != nil || e.assistTask != nil || r.returning || r.defeats > 0 || residentHasFreight(e) || r.scriptCheckpoint != nil || w.residentTripCommitment(e) != "" {
		return false
	}
	if a.mmTarget != nil && a.mmBinding.resolve(e) == a.mmTarget {
		return false
	}
	if a.mmBinding == nil && !e.eventNow(69) && !e.eventDone(69) && !e.eventDone(70) && !e.eventNow(70) {
		if !w.startMMTarget(e) {
			return false
		}
		w.saveAIActor(e)
		if a.mmTarget != nil {
			return false
		}
	}
	if a.goal != mmBindingPaused {
		a.goal = mmBindingPaused
		w.saveAIActor(e)
	}
	return true
}
