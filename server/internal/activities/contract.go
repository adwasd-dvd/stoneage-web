package activities

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// ScriptContract declares what a program needs, spends and yields so that
// programs can be checked before they start and chained by a planner (#530).
// The format is described in docs/脚本契约.md. Inferred contracts stay
// ContractPending until enough measured runs match them.
type ScriptContract struct {
	Status   string           `json:"status"`
	Evidence string           `json:"evidence,omitempty"`
	Requires ContractRequires `json:"requires"`
	Consumes ContractConsumes `json:"consumes"`
	Produces ContractProduces `json:"produces"`
}

const (
	// ContractPending marks an inferred contract (待确认).
	ContractPending = "待确认"
	// ContractConfirmed marks a contract that measured runs have matched (已确认).
	ContractConfirmed = "已确认"
)

type ContractPlace struct {
	Floor  int   `json:"floor"`
	Anchor Point `json:"anchor"`
}

// ContractItem names an item by server ID, by script name (the same matching
// as the script's own item commands: exact, wildcard or feather:<floor>), or
// both. Count 0 means one. In JSON a bare string is a single item by name.
type ContractItem struct {
	ID    int    `json:"id,omitempty"`
	Name  string `json:"name,omitempty"`
	Count int    `json:"count,omitempty"`
}

func (i ContractItem) Need() int { return max(1, i.Count) }

func (i ContractItem) Label() string {
	label := i.Name
	if label == "" {
		label = fmt.Sprintf("道具 %d", i.ID)
	}
	if floor, ok := strings.CutPrefix(label, "feather:"); ok {
		label = "精灵的羽毛（飞往地图 " + floor + "）"
	}
	if i.Need() > 1 {
		label += fmt.Sprintf(" ×%d", i.Need())
	}
	return label
}

func (i *ContractItem) UnmarshalJSON(raw []byte) error {
	var name string
	if err := json.Unmarshal(raw, &name); err == nil {
		*i = ContractItem{Name: name}
		return nil
	}
	type plain ContractItem
	var v plain
	if err := json.Unmarshal(raw, &v); err != nil {
		return err
	}
	*i = ContractItem(v)
	return nil
}

func (i ContractItem) MarshalJSON() ([]byte, error) {
	if i.ID == 0 && i.Count <= 1 {
		return json.Marshal(i.Name)
	}
	type plain ContractItem
	return json.Marshal(plain(i))
}

// ContractPet is a requirement on the battle pet the program fights with.
type ContractPet struct {
	Name      string `json:"name,omitempty"` // a specific species (script name matching)
	Level     int    `json:"level,omitempty"`
	Loyalty   int    `json:"loyalty,omitempty"`
	HPPercent int    `json:"hpPercent,omitempty"`
}

type ContractRequires struct {
	At           *ContractPlace `json:"at,omitempty"`
	CharLevel    int            `json:"charLevel,omitempty"` // lowest character level
	MaxLevel     int            `json:"maxLevel,omitempty"`  // highest character level, 0 for none
	WildLevel    [2]int         `json:"wildLevel,omitempty"` // enemy levels met on the way (advice, not checked)
	Pet          *ContractPet   `json:"pet,omitempty"`
	Items        []ContractItem `json:"items,omitempty"`
	Gold         int            `json:"gold,omitempty"`
	Events       []int          `json:"events,omitempty"` // finished quest flags (ENDEV)
	FreeBag      int            `json:"freeBag,omitempty"`
	FreePetSlots int            `json:"freePetSlots,omitempty"`
	// Gates are NPCs that let the route pass on conditions, written as
	// "NPC 名：FREE 条件" in the native condition syntax the server checks.
	Gates []string `json:"gates,omitempty"`
}

type ContractConsumes struct {
	Minutes int            `json:"minutes,omitempty"`
	Gold    int            `json:"gold,omitempty"`
	Items   []ContractItem `json:"items,omitempty"`
}

type ContractProduces struct {
	At     *ContractPlace `json:"at,omitempty"`
	Pets   []string       `json:"pets,omitempty"`
	Items  []ContractItem `json:"items,omitempty"`
	Events []int          `json:"events,omitempty"`
	XP     bool           `json:"xp,omitempty"` // a training loop: experience is measured, not declared
	// Recovery a care program yields: the character's HP and MP, the
	// pets' HP (HPPercent) and charm (Charm, the points one visit adds),
	// which raises every pet's loyalty through the native formula.
	CharHPPercent int          `json:"charHpPercent,omitempty"`
	Pet           *ContractPet `json:"pet,omitempty"`
	Charm         int          `json:"charm,omitempty"`
	// Supplies are the kinds of goods a resupply program restocks (装备,
	// 气力药, 宠物食品, 回村羽毛); one run's own items are listed in Items.
	Supplies []string `json:"supplies,omitempty"`
	// Goal is a goal segment's condition in words (goal.go).
	Goal string `json:"goal,omitempty"`
}

// GateCondition splits a gate into the NPC name and its native condition.
func GateCondition(gate string) (name, condition string) {
	name, condition, ok := strings.Cut(gate, "：")
	if !ok {
		return "", gate
	}
	return name, condition
}

// InferSpace adds conservative lower bounds from the straight-line prefix
// only. Catch names are alternative targets, not one slot per species.
// Comparisons and timeout branches provide no unconditional requirement.
func (r *ContractRequires) InferSpace(code [][]string) {
	for _, s := range code {
		if len(s) == 0 {
			continue
		}
		switch s[0] {
		case "set":
			if len(s) >= 3 && s[1] == "捉宠名称" && strings.Trim(s[2], " |,\t\r\n") != "" {
				r.FreePetSlots = max(r.FreePetSlots, 1)
			}
		case "buy":
			if len(s) >= 3 && strings.TrimSpace(s[1]) != "" {
				if quantity, err := strconv.Atoi(s[2]); err == nil && quantity > 0 {
					r.FreeBag = max(1, r.FreeBag)
				}
			}
		case "waitmap", "waitpos", "waitdlg", "waititem", "waitpet":
			timeout := 3
			if s[0] == "waitmap" {
				timeout = 2
			}
			if len(s) > timeout {
				n, err := strconv.Atoi(s[timeout])
				if err != nil || n <= 0 || strings.HasPrefix(s[timeout], "+") || len(s) > timeout+1 {
					return
				}
			}
		case "goto", "call", "return", "end", "check", "run", "logout":
			return
		default:
			if strings.HasPrefix(s[0], "if") {
				return
			}
		}
	}
}

// Requirements returns what the program needs before it starts: its
// contract's requires merged with the older per-program fields
// (auto_min_level, required_items, start_item), so every program is checked
// through the same requirement list.
func (s *Script) Requirements() ContractRequires {
	var req ContractRequires
	if s.Contract != nil {
		req = s.Contract.Requires
		req.Items = slices.Clone(req.Items)
		req.Events = slices.Clone(req.Events)
		req.Gates = slices.Clone(req.Gates)
	}
	req.CharLevel = max(req.CharLevel, s.AutoMinLevel)
	for _, id := range s.RequiredItems {
		if !slices.ContainsFunc(req.Items, func(i ContractItem) bool { return i.ID == id }) {
			req.Items = append(req.Items, ContractItem{ID: id})
		}
	}
	if s.StartItem != "" && !slices.ContainsFunc(req.Items, func(i ContractItem) bool { return i.Name == s.StartItem }) {
		req.Items = append(req.Items, ContractItem{Name: s.StartItem})
	}
	if req.At == nil && s.Floor > 0 {
		req.At = &ContractPlace{Floor: s.Floor, Anchor: s.Anchor}
	}
	return req
}

// Starts reports whether the program can start on floor: its contract place
// or any listed entry. A program without a start place starts anywhere.
func (s *Script) Starts(floor int) bool {
	req := s.Requirements()
	if req.At == nil && len(s.Entries) == 0 {
		return true
	}
	if req.At != nil && req.At.Floor == floor {
		return true
	}
	return slices.ContainsFunc(s.Entries, func(e ScriptEntry) bool { return e.Floor == floor })
}

// SegmentCategory marks a program cut out of a longer one. It runs inside its
// composite, or on its own when assigned or chained by a planner.
const SegmentCategory = "片段"

// Composite reports whether the program only chains other programs.
func (s *Script) Composite() bool { return len(s.Segments) > 0 }

// CombineContracts derives a composite's contract from its segments in run
// order: the first segment's start, the items each segment needs beyond what
// earlier segments leave in the bag, every other requirement that an earlier
// segment does not itself satisfy, the summed consumption and the last
// segment's result. It stays pending until the composite itself is measured.
func CombineContracts(parts []*ScriptContract) *ScriptContract {
	if len(parts) == 0 {
		return nil
	}
	c := &ScriptContract{Status: ContractPending, Evidence: "由片段契约合成"}
	// Items are counted along the chain: what the character must bring at the
	// start is whatever a segment needs beyond what is still in the bag from
	// the start and from earlier segments' production, after their consumption.
	if slices.Contains(parts, nil) {
		return nil
	}
	items := newItemLedger(parts)
	events := map[int]bool{}
	for i, p := range parts {
		r := p.Requires
		if i == 0 {
			c.Requires.At = r.At
		}
		c.Requires.CharLevel = max(c.Requires.CharLevel, r.CharLevel)
		if r.MaxLevel > 0 && (c.Requires.MaxLevel == 0 || r.MaxLevel < c.Requires.MaxLevel) {
			c.Requires.MaxLevel = r.MaxLevel
		}
		c.Requires.WildLevel = mergeLevels(c.Requires.WildLevel, r.WildLevel)
		if r.Pet != nil && c.Requires.Pet == nil {
			pet := *r.Pet
			c.Requires.Pet = &pet
		} else if r.Pet != nil {
			c.Requires.Pet.Level = max(c.Requires.Pet.Level, r.Pet.Level)
			c.Requires.Pet.Loyalty = max(c.Requires.Pet.Loyalty, r.Pet.Loyalty)
			c.Requires.Pet.HPPercent = max(c.Requires.Pet.HPPercent, r.Pet.HPPercent)
		}
		// Gold spent earlier must still leave enough for a later segment.
		c.Requires.Gold = max(c.Requires.Gold, c.Consumes.Gold+segmentGold(p))
		for _, ev := range r.Events {
			if !events[ev] && !slices.Contains(c.Requires.Events, ev) {
				c.Requires.Events = append(c.Requires.Events, ev)
			}
		}
		c.Requires.FreeBag = max(c.Requires.FreeBag, r.FreeBag)
		c.Requires.FreePetSlots = max(c.Requires.FreePetSlots, r.FreePetSlots)
		for _, gate := range r.Gates {
			if !slices.Contains(c.Requires.Gates, gate) {
				c.Requires.Gates = append(c.Requires.Gates, gate)
			}
		}
		c.Consumes.Minutes += p.Consumes.Minutes
		c.Consumes.Gold += p.Consumes.Gold
		items.run(r.Items, p.Consumes.Items, p.Produces.Items)
		for _, ev := range p.Produces.Events {
			events[ev] = true
			c.Produces.Events = append(c.Produces.Events, ev)
		}
		for _, pet := range p.Produces.Pets {
			if !slices.Contains(c.Produces.Pets, pet) {
				c.Produces.Pets = append(c.Produces.Pets, pet)
			}
		}
		c.Produces.XP = c.Produces.XP || p.Produces.XP
		c.Produces.CharHPPercent = max(c.Produces.CharHPPercent, p.Produces.CharHPPercent)
		c.Produces.Charm += p.Produces.Charm
		for _, kind := range p.Produces.Supplies {
			if !slices.Contains(c.Produces.Supplies, kind) {
				c.Produces.Supplies = append(c.Produces.Supplies, kind)
			}
		}
		if p.Produces.Pet != nil {
			c.Produces.Pet = p.Produces.Pet
		}
		if p.Produces.Goal != "" {
			c.Produces.Goal = p.Produces.Goal
		}
		if p.Produces.At != nil {
			c.Produces.At = p.Produces.At
		}
	}
	// Net over the whole chain: what must be brought, what is left short of
	// it at the end, and what is left over.
	for _, k := range items.order {
		e := items.entries[k]
		if e.start > 0 {
			c.Requires.Items = append(c.Requires.Items, e.item.withCount(e.start))
		}
		switch {
		case e.balance < e.start:
			c.Consumes.Items = append(c.Consumes.Items, e.item.withCount(e.start-e.balance))
		case e.balance > e.start:
			c.Produces.Items = append(c.Produces.Items, e.item.withCount(e.balance-e.start))
		}
	}
	return c
}

// itemLedger follows one item kind's count through a chain of segments,
// relative to what the character holds when the chain starts. A segment may
// name an item, number it, or both; every spelling of one item shares a count.
type itemLedger struct {
	order   []string
	entries map[string]*itemLedgerEntry
	names   map[string]string // item name → key of the entry that counts it
	ids     map[string]int    // item name → its number, from any segment
}

type itemLedgerEntry struct {
	key     string
	item    ContractItem
	start   int // must be in the bag at the start
	balance int // in the bag now: start plus produced minus consumed
}

// segmentGold is the gold a segment needs on hand when it starts: its own
// requirement, or what it spends when that is more.
func segmentGold(c *ScriptContract) int { return max(c.Requires.Gold, c.Consumes.Gold) }

// newItemLedger starts a ledger for a chain of contracts. It learns every
// name's number up front: a segment may name an item before any segment
// gives its number.
func newItemLedger(parts []*ScriptContract) *itemLedger {
	l := &itemLedger{}
	for _, p := range parts {
		if p == nil {
			continue
		}
		for _, list := range [][]ContractItem{p.Requires.Items, p.Consumes.Items, p.Produces.Items} {
			for _, item := range list {
				l.alias(item)
			}
		}
	}
	return l
}

// ItemFlow follows item counts through a chain of segments in run order,
// with the same ledger, item matching and per-segment aggregation as
// CombineContracts, so a chain's per-segment status agrees with its
// combined contract. Count gives what the character holds of an item when
// the chain starts, gold the gold on hand.
type ItemFlow struct {
	parts  []*ScriptContract
	ledger *itemLedger // every segment's needs, consumption and production
	bagged *itemLedger // the same without production: what the start bag alone covers
	count  func(ContractItem) int
	gold   int // on hand when the chain starts
	spent  int // by the segments run so far
}

func NewItemFlow(parts []*ScriptContract, count func(ContractItem) int, gold int) *ItemFlow {
	return &ItemFlow{parts: parts, ledger: newItemLedger(parts), bagged: newItemLedger(parts), count: count, gold: gold}
}

// GoldCheck is a segment's gold, checked when the run reaches it.
type GoldCheck struct {
	Have int // on hand when the segment starts, after earlier spending
	Need int // its requirement, or what it spends when that is more
}

func (c GoldCheck) Short() int { return max(0, c.Need-c.Have) }

// ItemCheck is one item a segment needs or consumes, checked when the run
// reaches the segment.
type ItemCheck struct {
	Item    ContractItem // as the ledger knows it, Count set to what the segment needs
	Have    int          // in the bag when the segment starts
	FromBag int          // of Have, what earlier segments' production does not account for
}

// Short is how many the segment lacks.
func (c ItemCheck) Short() int { return max(0, c.Item.Need()-c.Have) }

// Supplied reports whether the segment has enough only because an earlier
// segment produced some.
func (c ItemCheck) Supplied() bool { return c.Short() == 0 && c.FromBag < c.Item.Need() }

// Step checks a segment's items against the running count, then runs the
// segment: its needs and consumption, then its production. Gold is checked
// and spent the same way.
func (f *ItemFlow) Step(c *ScriptContract) ([]ItemCheck, GoldCheck) {
	if c == nil {
		return nil, GoldCheck{}
	}
	gold := GoldCheck{Have: max(0, f.gold-f.spent), Need: segmentGold(c)}
	f.spent += c.Consumes.Gold
	requires, consumes, produces := c.Requires.Items, c.Consumes.Items, c.Produces.Items
	// What the segment needs on entry, aggregated as CombineContracts does:
	// every need held at once, every consumption taken in turn.
	need := newItemLedger(f.parts)
	need.run(requires, consumes, nil)
	var out []ItemCheck
	for _, k := range need.order {
		e := need.entries[k]
		full, bagged := f.ledger.entry(e.item), f.bagged.entry(e.item)
		bag := f.count(full.item)
		out = append(out, ItemCheck{
			Item:    full.item.withCount(e.start),
			Have:    max(0, bag+full.balance-full.start),
			FromBag: max(0, bag+bagged.balance-bagged.start),
		})
	}
	f.ledger.run(requires, consumes, produces)
	f.bagged.run(requires, consumes, nil)
	return out, gold
}

// alias records the number a named item has elsewhere in the chain. The
// first number seen for a name wins.
func (l *itemLedger) alias(item ContractItem) {
	if item.ID == 0 || item.Name == "" {
		return
	}
	if l.ids == nil {
		l.ids = map[string]int{}
	}
	if l.ids[item.Name] == 0 {
		l.ids[item.Name] = item.ID
	}
}

func (l *itemLedger) entry(item ContractItem) *itemLedgerEntry {
	if l.entries == nil {
		l.entries, l.names = map[string]*itemLedgerEntry{}, map[string]string{}
	}
	if item.ID == 0 && l.ids[item.Name] > 0 {
		item.ID = l.ids[item.Name]
	}
	idKey := ""
	var byID, byName *itemLedgerEntry
	if item.ID > 0 {
		idKey = fmt.Sprintf("id:%d", item.ID)
		byID = l.entries[idKey]
	}
	if item.Name != "" {
		byName = l.entries[l.names[item.Name]]
	}
	e := byID
	switch {
	case e == nil:
		if byName != nil && (item.ID == 0 || byName.item.ID == 0) {
			e = byName
		}
	case byName != nil && byName != e && byName.item.ID == 0:
		// Counted by name before the number was known: fold it in.
		e.start += byName.start
		e.balance += byName.balance
		l.drop(byName)
	}
	if e == nil {
		k := idKey
		if k == "" {
			k = "name:" + item.Name
		}
		e = &itemLedgerEntry{key: k, item: ContractItem{ID: item.ID, Name: item.Name}}
		l.entries[k] = e
		l.order = append(l.order, k)
	}
	if e.item.ID == 0 && item.ID > 0 {
		l.rekey(e, idKey)
		e.item.ID = item.ID
	}
	if e.item.Name == "" {
		e.item.Name = item.Name
	}
	// Register the name with the entry it matched, so that a later segment
	// naming the item without its number finds the same count.
	if item.Name != "" && (l.names[item.Name] == "" || l.names[item.Name] == e.key || item.ID == e.item.ID) {
		l.names[item.Name] = e.key
	}
	return e
}

func (l *itemLedger) drop(e *itemLedgerEntry) {
	delete(l.entries, e.key)
	l.order = slices.DeleteFunc(l.order, func(k string) bool { return k == e.key })
	for name, k := range l.names {
		if k == e.key {
			delete(l.names, name)
		}
	}
}

func (l *itemLedger) rekey(e *itemLedgerEntry, k string) {
	old := e.key
	delete(l.entries, old)
	e.key, l.entries[k] = k, e
	l.order[slices.Index(l.order, old)] = k
	for name, v := range l.names {
		if v == old {
			l.names[name] = k
		}
	}
}

// run applies one segment: every need held, then each consumption taken
// in turn, then the production added.
func (l *itemLedger) run(requires, consumes, produces []ContractItem) {
	for _, item := range requires {
		l.hold(item, item.Need())
	}
	for _, item := range consumes {
		l.hold(item, item.Need())
		l.add(item, -item.Need())
	}
	for _, item := range produces {
		l.add(item, item.Need())
	}
}

// hold makes sure n are in the bag, adding the shortfall to the start.
func (l *itemLedger) hold(item ContractItem, n int) {
	e := l.entry(item)
	if e.balance < n {
		e.start += n - e.balance
		e.balance = n
	}
}

func (l *itemLedger) add(item ContractItem, n int) { l.entry(item).balance += n }

func (i ContractItem) withCount(n int) ContractItem {
	i.Count = n
	if n == 1 {
		i.Count = 0
	}
	return i
}

func (i ContractItem) key() string {
	if i.ID > 0 {
		return fmt.Sprint(i.ID)
	}
	return i.Name
}

func mergeLevels(a, b [2]int) [2]int {
	switch {
	case a == [2]int{}:
		return b
	case b == [2]int{}:
		return a
	}
	return [2]int{min(a[0], b[0]), max(a[1], b[1])}
}

// ValidateSegments checks that every composite references programs of the
// same library, in a chain that does not loop back into itself.
func ValidateSegments(programs []*Script) error {
	byID := make(map[string]*Script, len(programs))
	for _, p := range programs {
		byID[p.ID] = p
	}
	var visit func(p *Script, path []string) error
	visit = func(p *Script, path []string) error {
		if slices.Contains(path, p.ID) {
			return fmt.Errorf("composite %q loops through %v", p.ID, path)
		}
		for _, id := range p.Segments {
			child := byID[id]
			if child == nil {
				return fmt.Errorf("composite %q references unknown segment %q", p.ID, id)
			}
			if err := visit(child, append(path, p.ID)); err != nil {
				return err
			}
		}
		return nil
	}
	for _, p := range programs {
		if err := visit(p, nil); err != nil {
			return err
		}
	}
	return nil
}
