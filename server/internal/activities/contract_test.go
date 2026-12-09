package activities

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestContractItemReadsNamesAndCounts(t *testing.T) {
	var req ContractRequires
	if err := json.Unmarshal([]byte(`{"items":["通行证",{"id":2422,"name":"通行证","count":3},{"name":"feather:2000"}]}`), &req); err != nil {
		t.Fatal(err)
	}
	want := []ContractItem{{Name: "通行证"}, {ID: 2422, Name: "通行证", Count: 3}, {Name: "feather:2000"}}
	if !reflect.DeepEqual(req.Items, want) {
		t.Fatalf("items = %+v", req.Items)
	}
	raw, err := json.Marshal(req.Items)
	if err != nil || string(raw) != `["通行证",{"id":2422,"name":"通行证","count":3},"feather:2000"]` {
		t.Fatalf("a single named item stays a bare string: %s %v", raw, err)
	}
	if got := req.Items[1].Label(); got != "通行证 ×3" {
		t.Errorf("label = %q", got)
	}
	if got := req.Items[2].Label(); got != "精灵的羽毛（飞往地图 2000）" {
		t.Errorf("feather label = %q", got)
	}
}

func TestRequirementsMergeOlderProgramFields(t *testing.T) {
	p := &Script{ID: "x", Floor: 1000, Anchor: Point{1, 2}, AutoMinLevel: 30, RequiredItems: []int{2422}, StartItem: "机票",
		Contract: &ScriptContract{Requires: ContractRequires{CharLevel: 20, Items: []ContractItem{{ID: 2422}}}}}
	req := p.Requirements()
	if req.CharLevel != 30 || len(req.Items) != 2 || req.Items[1].Name != "机票" || req.At == nil || req.At.Floor != 1000 {
		t.Fatalf("requirements = %+v", req)
	}
	if len(p.Contract.Requires.Items) != 1 {
		t.Error("Requirements must not change the stored contract")
	}
	if !p.Starts(1000) || p.Starts(2000) {
		t.Error("start map")
	}
}

func TestCombineContractsChainsSegments(t *testing.T) {
	walk := &ScriptContract{Requires: ContractRequires{At: &ContractPlace{Floor: 1}, WildLevel: [2]int{1, 10}},
		Consumes: ContractConsumes{Minutes: 3}, Produces: ContractProduces{At: &ContractPlace{Floor: 2}}}
	buy := &ScriptContract{Requires: ContractRequires{Gold: 200, FreeBag: 1},
		Consumes: ContractConsumes{Minutes: 1, Gold: 200}, Produces: ContractProduces{Items: []ContractItem{{ID: 2422, Name: "通行证"}}}}
	gate := &ScriptContract{Requires: ContractRequires{CharLevel: 30, Gold: 50, Items: []ContractItem{{ID: 2422, Name: "通行证"}},
		Events: []int{4}, Gates: []string{"关卡：ITEM=2422"}, WildLevel: [2]int{20, 40}},
		Consumes: ContractConsumes{Minutes: 2, Gold: 50}, Produces: ContractProduces{At: &ContractPlace{Floor: 3}, XP: true}}
	c := CombineContracts([]*ScriptContract{walk, buy, gate})
	if c.Status != ContractPending || c.Requires.At.Floor != 1 || c.Produces.At.Floor != 3 || !c.Produces.XP {
		t.Fatalf("combined = %+v", c)
	}
	if len(c.Requires.Items) != 0 {
		t.Errorf("an item an earlier segment buys is not required up front: %+v", c.Requires.Items)
	}
	if c.Requires.Gold != 250 || c.Consumes.Gold != 250 || c.Consumes.Minutes != 6 {
		t.Errorf("gold and time add up along the chain: %+v %+v", c.Requires, c.Consumes)
	}
	if c.Requires.CharLevel != 30 || c.Requires.WildLevel != [2]int{1, 40} || !reflect.DeepEqual(c.Requires.Events, []int{4}) ||
		len(c.Requires.Gates) != 1 || c.Requires.FreeBag != 1 {
		t.Errorf("requirements = %+v", c.Requires)
	}
	if CombineContracts([]*ScriptContract{walk, nil}) != nil {
		t.Error("a segment without a contract leaves the composite without one")
	}
}

func TestGateConditionSplitsNameAndCondition(t *testing.T) {
	if name, cond := GateCondition("洞窟的守门人：LV>64&ENDEV=4"); name != "洞窟的守门人" || cond != "LV>64&ENDEV=4" {
		t.Errorf("got %q %q", name, cond)
	}
	if name, cond := GateCondition("LV>1"); name != "" || cond != "LV>1" {
		t.Errorf("got %q %q", name, cond)
	}
}
