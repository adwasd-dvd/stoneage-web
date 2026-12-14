package main

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"

	"sa/server/internal/data"
)

func TestCatalog(t *testing.T) {
	gear := &data.ItemDef{Type: data.ItemFist, Name: "a\tb"}
	token := &data.ItemDef{Type: data.ItemNecklace, UseFunc: "ITEM_AngelToken"}
	ring := &data.ItemDef{Type: data.ItemOther, UseFunc: "ITEM_LoverSelectUser", Field: 2}
	other := *ring
	other.Argument = "x"
	other.Target = 1
	ref := map[int]*data.ItemDef{0: gear, 2884: token, 1682: ring, 20770: {Name: "ring", Type: data.ItemDish, UseFunc: "ITEM_SetLoverUser"}, 3: {Type: data.ItemOther, UseFunc: "eat", Field: 1}}
	live := map[int]*data.ItemDef{0: gear, 2884: token, 1682: &other, 20770: {Name: "ticket", Type: data.ItemOther}, 4: {Type: data.ItemOther}}
	var out, stats bytes.Buffer
	if err := compareCatalogs(&out, &stats, ref, live); err != nil {
		t.Fatal(err)
	}
	r := csv.NewReader(&out)
	r.Comma = '\t'
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 7 || rows[1][0] != "0" || rows[1][3] != "a\tb" || rows[2][1] != "reference-only" || rows[2][7] != "battle" || rows[3][1] != "runtime-only" || rows[4][2] != "target,argument" || rows[4][7] != "map" || rows[5][11] != "equip" || rows[6][1] != "identity-difference" || rows[6][2] != "name,type,use" {
		t.Fatalf("unexpected comparison %v", rows)
	}
	if !strings.Contains(stats.String(), "runtime candidates: total=5 map=3 battle=2 battle-equipment=2 battle-equipment-without-use=1") {
		t.Fatal(stats.String())
	}
	if compareCatalogs(&out, &stats, ref, nil) == nil {
		t.Fatal("empty input accepted")
	}
}

func TestCatalogNecklaceModifiers(t *testing.T) {
	a := data.ItemDef{ID: 19672, Type: data.ItemOther, UseFunc: "ITEM_useOtherEditBase", Field: 2, Target: 1}
	b := a
	b.Mods[data.ModAtk] = [2]int{1, 2}
	if kind, fields := catalogDiff(&a, &b); kind != "entry-difference" || fields != "mods" {
		t.Fatalf("missed MM modifiers: %s %s", kind, fields)
	}
	b.CanPile = true
	if _, fields := catalogDiff(&a, &b); fields != "mods,pile" {
		t.Fatal(fields)
	}
}
