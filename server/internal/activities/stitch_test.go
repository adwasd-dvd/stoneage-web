package activities

import (
	"slices"
	"strings"
	"testing"
)

func stitchPart(id string, from, to int, req ContractRequires, produces ContractProduces) *Script {
	req.At = &ContractPlace{Floor: from, Anchor: Point{1, 1}}
	produces.At = &ContractPlace{Floor: to, Anchor: Point{2, 2}}
	return &Script{ID: id, Title: id, Category: "交通", Floor: from, Code: [][]string{{"end"}},
		Contract: &ScriptContract{Status: ContractConfirmed, Requires: req, Produces: produces,
			Consumes: ContractConsumes{Minutes: 3}}}
}

func TestStitchFeedsEachPartFromTheOneBefore(t *testing.T) {
	pass := ContractItem{ID: 2422, Name: "通行证"}
	a := stitchPart("a", 100, 200, ContractRequires{CharLevel: 20}, ContractProduces{Items: []ContractItem{pass}, Events: []int{7}})
	b := stitchPart("b", 200, 300, ContractRequires{CharLevel: 30, Items: []ContractItem{pass}, Events: []int{7, 9}}, ContractProduces{Pets: []string{"杨格斯"}})
	byID := map[string]*Script{"a": a, "b": b}
	s, err := Stitch(StitchSpec{ID: "big", Title: "大脚本", Parts: []string{"a", "b"}}, byID)
	if err != nil {
		t.Fatal(err)
	}
	c := s.Contract
	if s.Category != StitchedCategory || !s.Composite() || len(s.Code) != 2 || s.Code[1][1] != "b" {
		t.Errorf("stitched script must run its parts in order: %+v", s.Code)
	}
	if c.Status != ContractPending || c.Requires.At.Floor != 100 || c.Produces.At.Floor != 300 || c.Consumes.Minutes != 6 {
		t.Errorf("unexpected combined place, status or time: %+v", c)
	}
	if c.Requires.CharLevel != 30 || len(c.Requires.Items) != 0 || !slices.Equal(c.Requires.Events, []int{9}) {
		t.Errorf("what the first part produces must not be required at the start: %+v", c.Requires)
	}
	if !slices.Equal(c.Produces.Pets, []string{"杨格斯"}) {
		t.Errorf("produced pets lost: %+v", c.Produces)
	}
	if err := ValidateSegments([]*Script{a, b, s}); err != nil {
		t.Error(err)
	}
}

func TestStitchRejectsBrokenChains(t *testing.T) {
	a := stitchPart("a", 100, 200, ContractRequires{}, ContractProduces{})
	far := stitchPart("far", 500, 600, ContractRequires{}, ContractProduces{})
	bare := &Script{ID: "bare", Title: "bare", Code: [][]string{{"end"}}}
	byID := map[string]*Script{"a": a, "far": far, "bare": bare}
	for name, spec := range map[string]StitchSpec{
		"gap":      {ID: "x", Title: "x", Parts: []string{"a", "far"}},
		"unknown":  {ID: "x", Title: "x", Parts: []string{"a", "nope"}},
		"contract": {ID: "x", Title: "x", Parts: []string{"a", "bare"}},
		"single":   {ID: "x", Title: "x", Parts: []string{"a"}},
		"reuse":    {ID: "a", Title: "x", Parts: []string{"a", "far"}},
	} {
		if _, err := Stitch(spec, byID); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if _, err := Stitch(StitchSpec{ID: "x", Title: "x", Parts: []string{"a", "far"}}, byID); err == nil ||
		!strings.Contains(err.Error(), "does not start where") {
		t.Errorf("a gap must name the broken link: %v", err)
	}
}

func TestShippedStitchedScriptsChainInThePilotLibrary(t *testing.T) {
	specs, err := StitchSpecs()
	if err != nil {
		t.Fatal(err)
	}
	programs, err := LoadScripts("imports/script2-pilot.json")
	if err != nil {
		t.Fatal(err)
	}
	stitched, err := StitchLibrary(specs, programs)
	if err != nil {
		t.Fatal(err)
	}
	if len(stitched) != len(specs) || len(specs) < 2 {
		t.Fatalf("stitched %d of %d shipped scripts", len(stitched), len(specs))
	}
	if err := ValidateSegments(append(programs, stitched...)); err != nil {
		t.Error(err)
	}
	for _, s := range stitched {
		if s.Contract == nil || s.Contract.Requires.At == nil || s.Contract.Produces.At == nil && (s.Goal == nil || !s.Goal.Return) {
			t.Errorf("%s: combined contract lacks its places", s.ID)
		}
	}
	// A library without the parts simply has no stitched scripts.
	if none, err := StitchLibrary(specs, nil); err != nil || len(none) != 0 {
		t.Errorf("empty library stitched %d scripts: %v", len(none), err)
	}
}

func TestGoalSegmentProducesItsConditionAndNeedsALimit(t *testing.T) {
	a := stitchPart("a", 100, 200, ContractRequires{}, ContractProduces{})
	byID := map[string]*Script{"a": a}
	catch := &GoalCondition{Catch: &GoalCatch{Template: 755, Name: "杨格斯"}, Minutes: 60}
	s, err := Stitch(StitchSpec{ID: "g", Title: "抓", Parts: []string{"a"}, Goal: catch}, byID)
	if err != nil {
		t.Fatal(err)
	}
	p := s.Contract.Produces
	if s.Goal == nil || !slices.Contains(p.Pets, "杨格斯") || !strings.Contains(p.Goal, "捕获 Lv.1 杨格斯 ×1") ||
		p.At == nil || s.Contract.Consumes.Minutes != 3+60 {
		t.Errorf("goal produces: %+v consumes %+v", p, s.Contract.Consumes)
	}
	level, err := Stitch(StitchSpec{ID: "l", Title: "练", Parts: []string{"a"},
		Goal: &GoalCondition{CharLevel: 80, Minutes: 120, Return: true}}, byID)
	if err != nil || !level.Contract.Produces.XP || level.Contract.Produces.At != nil {
		t.Errorf("level goal with a return: %v %+v", err, level)
	}
	for name, goal := range map[string]*GoalCondition{
		"no condition": {Minutes: 10},
		"no limit":     {CharLevel: 10},
		"bad catch":    {Catch: &GoalCatch{Name: "x"}, Minutes: 10},
	} {
		if _, err := Stitch(StitchSpec{ID: "x", Title: "x", Parts: []string{"a"}, Goal: goal}, byID); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if _, err := Stitch(StitchSpec{ID: "x", Title: "x", Parts: []string{"a"}}, byID); err == nil {
		t.Error("a single part without a goal is not a stitched script")
	}
	if got := (GoalCondition{PetBelowChar: 5}).PetTarget(40); got != 35 {
		t.Errorf("pet target %d, want 35", got)
	}
}

// A goal segment is one more part of the chain's ledger: its gold limit is
// spending the ledger asks to have on hand after the parts' own spending,
// and a free return leaves the end place unknown.
func TestGoalSegmentJoinsTheChainLedger(t *testing.T) {
	a := stitchPart("a", 100, 200, ContractRequires{Gold: 30}, ContractProduces{})
	a.Contract.Consumes.Gold = 20
	byID := map[string]*Script{"a": a}
	goal := &GoalCondition{PetBelowChar: 5, Gold: 50, Minutes: 30, Return: true,
		Item: &ContractItem{Name: "苹果", Count: 2}}
	s, err := Stitch(StitchSpec{ID: "g", Title: "练宠", Parts: []string{"a"}, Goal: goal}, byID)
	if err != nil {
		t.Fatal(err)
	}
	c := s.Contract
	if c.Requires.Gold != 70 || c.Consumes.Gold != 70 || c.Requires.Pet == nil || c.Produces.At != nil ||
		c.Produces.Goal == "" || len(c.Produces.Items) != 1 || c.Produces.Items[0].Count != 2 {
		t.Errorf("goal in the ledger: requires %+v consumes %+v produces %+v", c.Requires, c.Consumes, c.Produces)
	}
	// The per-segment flow agrees: the goal segment starts with what the
	// part left.
	flow := NewItemFlow([]*ScriptContract{a.Contract, goal.Contract()}, func(ContractItem) int { return 0 }, 60)
	flow.Step(a.Contract)
	if _, gold := flow.Step(goal.Contract()); gold.Have != 40 || gold.Need != 50 || gold.Short() != 10 {
		t.Errorf("goal gold check %+v", gold)
	}
	if goal.Contract().Produces.XP {
		t.Error("a pet goal does not declare character experience")
	}
}
