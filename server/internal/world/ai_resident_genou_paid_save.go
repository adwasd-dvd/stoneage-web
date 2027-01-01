package world

import (
	"crypto/sha256"
	"encoding/json"
	"time"

	"sa/server/internal/store"
)

const genouPaidSaveVersion = 1

// A fence is set only by real guard settlement. Clock equality alone cannot
// tell whether checkout happened before the loss or afterwards in the same tick.
type genouPaidFence struct {
	At    time.Time `json:"at"`
	Order uint64    `json:"order"`
}

func (p *genouPaidBuild) beforeLoss(floor int, order uint64, at, lossAt time.Time) bool {
	if at.Before(lossAt) {
		return true
	}
	f := p.fences[floor]
	return at.Equal(lossAt) && f.At.Equal(lossAt) && order != 0 && order <= f.Order
}

// The roles are carried-record indices in the very same snapshot (one-based),
// never identities across snapshots. A pair has one source, time and build.
type genouSavedCheckout struct {
	Order   uint64                  `json:"order"`
	At      time.Time               `json:"at"`
	Build   residentTrainingLoadout `json:"build"`
	Fighter int                     `json:"fighter,omitempty"`
	Mount   int                     `json:"mount,omitempty"`
}

type genouPaidSave struct {
	Version  int                                   `json:"v"`
	Snapshot [sha256.Size]byte                     `json:"snapshot"`
	Serial   uint64                                `json:"serial"`
	Fences   [len(genouRetryFloors)]genouPaidFence `json:"fences"`
	Entries  []genouSavedCheckout                  `json:"entries"`
}

func (s genouPaidSave) binding(c store.Character) [sha256.Size]byte {
	// Only compare provenance of this server-written component. Normal save
	// rewrites the binding from the live identities and the new holdings.
	s.Snapshot = [sha256.Size]byte{}
	raw, _ := json.Marshal(struct {
		Life          int64
		Rebirth, Gold int
		Items, Pets   string
		Paid          genouPaidSave
	}{c.ID, c.Trans, c.Gold, c.Items, c.Pets, s})
	return sha256.Sum256(raw)
}

func genouCarriedRef(bag *petBag, pet *Pet) int {
	if bag == nil || pet == nil || pet.Away {
		return 0
	}
	ref := 0
	for i, carried := range bag.Pets {
		if carried == pet {
			if ref != 0 {
				return 0
			}
			ref = i + 1
		}
	}
	return ref
}

func (p *genouPaidBuild) saved(c store.Character, bag *petBag, now time.Time) json.RawMessage {
	if p == nil || p.life != c.ID || p.rebirth != c.Trans || p.serial == 0 || bag == nil || c.Pets != bag.String() {
		return nil
	}
	s := genouPaidSave{Version: genouPaidSaveVersion, Serial: p.serial, Fences: p.fences}
	add := func(order uint64, at time.Time, b residentTrainingLoadout, f, m int) {
		if order != 0 && order <= p.serial && recentGenouCheckout(at, now) && b.Health > 0 {
			s.Entries = append(s.Entries, genouSavedCheckout{Order: order, At: at, Build: b, Fighter: f, Mount: m})
		}
	}
	add(p.order, p.at, p.build, 0, 0)
	for _, entry := range p.injured {
		if f := genouCarriedRef(bag, entry.pet); f != 0 {
			add(entry.order, entry.at, entry.build, f, 0)
		}
	}
	for _, entry := range p.unmounted {
		if m := genouCarriedRef(bag, entry.pet); m != 0 {
			add(entry.order, entry.at, entry.build, 0, m)
		}
	}
	for _, row := range p.restored {
		for _, entry := range row {
			f, m := genouCarriedRef(bag, entry.fighter), genouCarriedRef(bag, entry.mount)
			if f != 0 && m != 0 && f != m {
				add(entry.order, entry.at, entry.build, f, m)
			}
		}
	}
	if len(s.Entries) == 0 {
		return nil // injury observations alone do not become a paid record
	}
	s.Snapshot = s.binding(c)
	raw, err := json.Marshal(s)
	if err != nil {
		return nil
	}
	return raw
}

func loadGenouPaid(raw json.RawMessage, c store.Character, bag *petBag, now time.Time) *genouPaidBuild {
	const maxEntries = 1 + 2*PetSlots + PetSlots*(PetSlots-1)
	if len(raw) == 0 || len(raw) > 16384 || bag == nil {
		return nil
	}
	var s genouPaidSave
	if json.Unmarshal(raw, &s) != nil || s.Version != genouPaidSaveVersion || s.Snapshot != s.binding(c) ||
		s.Serial == 0 || s.Serial == ^uint64(0) || len(s.Entries) == 0 || len(s.Entries) > maxEntries {
		return nil
	}
	p := &genouPaidBuild{life: c.ID, rebirth: c.Trans, serial: s.Serial}
	for i, f := range s.Fences {
		if f.Order != 0 && f.Order <= s.Serial && recentGenouCheckout(f.At, now) {
			p.fences[i] = f
		}
	}
	var seen [PetSlots + 1][PetSlots + 1]bool
	var kept bool
	for _, e := range s.Entries {
		f, m := e.Fighter, e.Mount
		if f < 0 || m < 0 || f > PetSlots || m > PetSlots || f != 0 && f == m ||
			e.Order == 0 || e.Order > s.Serial || !recentGenouCheckout(e.At, now) || e.Build.Health <= 0 {
			continue
		}
		if seen[f][m] {
			return nil // ambiguous sources; do not select one based on order in JSON
		}
		seen[f][m] = true
		var fighter, mount *Pet
		if f != 0 {
			fighter = bag.Pets[f-1]
			if genouCarriedRef(bag, fighter) != f {
				continue
			}
		}
		if m != 0 {
			mount = bag.Pets[m-1]
			if genouCarriedRef(bag, mount) != m || mount == fighter {
				continue
			}
		}
		switch {
		case f == 0 && m == 0:
			p.order, p.at, p.build = e.Order, e.At, e.Build
		case m == 0:
			p.injured[f-1] = genouPaidPet{order: e.Order, pet: fighter, at: e.At, build: e.Build}
		case f == 0:
			p.unmounted[m-1] = genouPaidPet{order: e.Order, pet: mount, at: e.At, build: e.Build}
		default:
			p.restored[f-1][m-1] = genouPaidPair{order: e.Order, fighter: fighter, mount: mount, at: e.At, build: e.Build}
		}
		kept = true
	}
	if !kept {
		return nil
	}
	return p
}
