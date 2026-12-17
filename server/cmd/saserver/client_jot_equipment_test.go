package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// Run the shipped, HTTP-patched list and click handlers with the loaded
// item definitions. Include a map-only control and an under-level click.
func TestClientJOTBattleItems(t *testing.T) {
	dir, pack := os.Getenv("STONEAGE_TEST_CLIENT"), os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" || pack == "" {
		t.Skip("set client and game data directories")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	defs, err := data.LoadItems(pack)
	if err != nil {
		t.Fatal(err)
	}
	var items []proto.InvItem
	for i, id := range []int{1063, 2109, 2110, 2111, 20128} {
		d := defs[id]
		if d == nil {
			t.Fatal(id)
		}
		items = append(items, proto.InvItem{ID: id, Slot: data.EquipSlots + i, Equip: data.EquipSlot(d.Type), Name: d.Name, Level: d.Level, Field: d.Field, Target: d.Target})
	}
	raw, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	fs := os.DirFS(dir)
	handler := clientFieldCompatibility(http.FileServerFS(fs), fs)
	extract := func(file, pattern string) string {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest("GET", "/dist/"+file, nil))
		part := regexp.MustCompile(pattern).FindString(res.Body.String())
		if res.Code != 200 || part == "" {
			t.Fatalf("%s missing battle list", file)
		}
		return part
	}
	code := extract("items.js", `(?s)function battleItems\([^}]+\}`) + "\nconst screen={" + extract("battle.js", `(?ms)^ +itemList\(\) \{.*?^  \}`) + "};"
	script := `const assert=require("node:assert/strict"),EQUIP_SLOTS=9,FONT={},items=JSON.parse(process.argv[1]).map(i=>({target:0,field:0,...i}));
 ` + code + `
 const calls=[], seen=[];
 items.push({...items[0],field:2,slot:14});
 const ui={mouse:{},window(){},hovered(){return false},text(x,y,text,color,key){
 if(key?.startsWith('bitem-')&&!key.startsWith('bitem-page-')){seen.push(text);return key===clicked}
 return false;
 }};
 let level=95,clicked="";
 Object.assign(screen,{host:{ui,itemLevel:()=>level,inventory:()=>({items})},itemPage:0,me:2,submitItem:(slot,target)=>calls.push([slot,target])});
 for(const it of items.slice(0,5)){
 clicked="bitem-"+it.slot;seen.length=0;screen.itemList();
 assert.equal(seen.length,5);assert.ok(seen.includes("装备 "+it.name));
 if(it.id===20128){assert.equal(calls.length,0);level=120;screen.itemList()}
 assert.deepEqual(calls.pop(),[it.slot,2]);
 }`
	cmd := exec.Command(node, "-e", script, string(raw))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, strings.TrimSpace(string(output)))
	}
}
