package world

import (
	"strconv"
	"strings"

	"sa/server/internal/data"
)

// Use the executing frame, not the caller. In particular, STW bridge scripts
// check for a charm in either slot 104 or 105, not in both.
func (w *World) scriptInventoryCondition(e *entity, run *residentScriptRun, pet, check bool, subject, op, want, target string) (bool, string, bool) {
	if run == nil || run.script == nil || !strings.HasPrefix(run.script.ID, "assa-") {
		match, valid := scriptCompare(w.residentScriptInventoryValue(e, pet, subject, want), op, want)
		return match, target, valid
	}
	match, valid := w.assaInventoryCondition(e, pet, check, subject, op, want)
	return match, target, valid
}

// ASSA sees one page of bag slots, independent of the resident's space budget.
const assaBagSlots = 15

func (w *World) assaInventoryCondition(e *entity, pet, check bool, subject, op, want string) (bool, bool) {
	if subject == "" || want == "" || strings.HasPrefix(subject, "@") || strings.HasPrefix(want, "@") {
		return false, false
	}
	limit := assaBagSlots
	if pet {
		limit = PetSlots
	}
	if subject == "?" || subject == "*" {
		// Wildcard != means absence, not one different item.
		negative := op == "!=" || op == "<>"
		if negative {
			op = "="
		}
		if op != "=" && !strings.EqualFold(op, "LIKE") {
			return false, false
		}
		first := 1
		if !pet && subject == "*" {
			first -= data.EquipSlots
		}
		for i := first; i <= limit; i++ {
			n := i
			if i < 1 {
				n = 101 + i - first
			}
			match, valid := w.assaSlotMatches(e, pet, n, op, want)
			if !valid || match {
				return !negative && valid, valid
			}
		}
		return negative, true
	}

	stack := check && !pet && strings.HasPrefix(subject, "*")
	if stack {
		subject = subject[1:]
	}
	explicit := strings.Trim(subject, "0123456789|-") == ""
	if explicit && !stack {
		return w.assaSlotListMatches(e, pet, limit, subject, op, want)
	}
	if _, err := strconv.Atoi(want); err != nil || strings.EqualFold(op, "LIKE") || strings.Contains(subject, "|") {
		return false, false
	}
	if explicit { // check 道具,*4 counts the pile in the fourth bag slot.
		n, err := strconv.Atoi(subject)
		if err != nil || n < 1 || n > limit {
			return false, false
		}
		_, pile := w.assaSlot(e, false, n, "")
		return scriptCompare(strconv.Itoa(pile), op, want)
	}
	if stack && (strings.ContainsAny(subject, "*?") || subject == "空位") {
		return false, false
	}
	// An unprefixed name counts matching slots. Only *name sums piles.
	count := 0
	for n := 1; n <= limit; n++ {
		name, pile := w.assaSlot(e, pet, n, subject)
		if subject == "空位" {
			if pile == 0 {
				count++
			}
		} else if pile > 0 && name == subject {
			if stack {
				count += pile
			} else {
				count++
			}
		}
	}
	return scriptCompare(strconv.Itoa(count), op, want)
}

// Every selected slot must satisfy the predicate. Validate even the tail of
// a list after a mismatch, so an invalid reference stops the script.
func (w *World) assaSlotListMatches(e *entity, pet bool, limit int, subject, op, want string) (bool, bool) {
	if op != "=" && op != "!=" && op != "<>" && !strings.EqualFold(op, "LIKE") {
		return false, false
	}
	all := true
	for _, part := range strings.Split(subject, "|") {
		lo, hi, ok := scriptSlotRange(part)
		if !ok {
			n, err := strconv.Atoi(part)
			if err != nil {
				return false, false
			}
			lo, hi = n, n
		}
		inBag := lo >= 1 && hi <= limit
		equipped := !pet && lo >= 101 && hi < 101+data.EquipSlots
		if !inBag && !equipped {
			return false, false
		}
		for n := lo; n <= hi; n++ {
			match, valid := w.assaSlotMatches(e, pet, n, op, want)
			if !valid {
				return false, false
			}
			all = all && match
		}
	}
	return all, true
}

func (w *World) assaSlotMatches(e *entity, pet bool, n int, op, want string) (bool, bool) {
	name, pile := w.assaSlot(e, pet, n, want)
	match, valid := scriptCompare(name, op, want)
	if pile == 0 || want == "空位" {
		empty := pile == 0 && want == "空位"
		return empty != (op == "!=" || op == "<>"), valid
	}
	return match, valid
}

// Slot numbers have already been bounded by the selector. Keep the existing
// destination reference for feathers translated by the importer.
func (w *World) assaSlot(e *entity, pet bool, n int, needle string) (string, int) {
	if pet {
		if p := e.pets.Pets[n-1]; p != nil {
			return p.Name, 1
		}
	} else if item, ok := scriptSlotItem(e, n); ok && item != nil {
		name := w.itemName(item)
		if strings.HasPrefix(needle, "feather:") && scriptItemMatches(w.itemDef(item), name, needle) {
			name = needle
		}
		return name, item.count()
	}
	return "空位", 0
}
