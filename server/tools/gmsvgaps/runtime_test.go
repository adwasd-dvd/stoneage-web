package main

import (
	"sa/server/internal/data"
	"testing"
)

func TestEntryPoint(t *testing.T) {
	const src = `package test
 func unrelated(){if it.UseFunc=="ITEM_Elsewhere" { consume() }}
 func itemUse(){
 if it.UseFunc=="ITEM_First"||it.UseFunc=="ITEM_Second"{use();return}
 switch it.UseFunc{
 case "ITEM_Active","ITEM_Also":use()
 case "ITEM_Empty":
 case "ITEM_Return":return
 }
 switch it.Name{case "ITEM_Lookalike":use()}
 }`
	d := dispatch{}
	if err := d.scan("test.go", "itemUse", "UseFunc", src); err != nil {
		t.Fatal(err)
	}
	if len(d) != 6 || !d["ITEM_Active"] || !d["ITEM_Also"] || !d["ITEM_First"] || !d["ITEM_Second"] || d["ITEM_Empty"] || d["ITEM_Return"] {
		t.Fatalf("dispatch %v", d)
	}
	if err := d.scan("test.go", "renamed", "UseFunc", src); err == nil {
		t.Fatal("missing method was silently accepted")
	}
}
func TestNPCBindings(t *testing.T) {
	for _, c := range []struct{ typ, fn, kind, name string }{
		{"scenery", "", "npc-empty-functionset", "scenery"},
		{"lost", "", "npc-reference-only", "Ranking"},
		{"unknown", "", "npc-no-template", "unknown"},
		{"ignored", "", "npc-unbound", "Shop"},
		{"new", "New", "npc-check-talk", "New"},
		{"live", "Talk", "", ""},
	} {
		k, n := npcGap(data.NPC{Type: c.typ, Function: c.fn}, map[string]string{"scenery": "", "ignored": "Shop"}, map[string]string{"scenery": "Other", "lost": "Ranking"}, dispatch{"Talk": true})
		if k != c.kind || n != c.name {
			t.Errorf("%s got %q %q", c.typ, k, n)
		}
	}
}
