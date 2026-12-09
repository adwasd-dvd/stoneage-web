package data

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #543: the four "lv2 免气" weapons describe their equip spell and use images
// the H5 client can draw; stats, spell and MP cost stay as the release data.
func TestFreeMPLv2WeaponDescriptionsAndImages(t *testing.T) {
	if _, err := os.Stat(filepath.Join(realData, "item", "itemset6.txt")); err != nil {
		t.Skip("repository gamedata/item is not checked out")
	}
	items, err := LoadItems(realData)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id, typ, image, magic, attacks int
		name, memo                     string
	}{
		{24137, ItemSpear, 20455, 23, 1, "恩惠lv2之枪(免气)", "攻击+50 敏捷-10 魅力+100；装备后可施放恩惠的精灵Lv4（仅战斗，一方全体耐久力回复300），不耗气"},
		{24138, ItemSpear, 20455, 13, 1, "滋润lv2之枪(免气)", "攻击+50 敏捷-10 魅力+100；装备后可施放滋润的精灵Lv4（单人耐久力回复390，战斗与地图皆可），不耗气"},
		{24139, ItemBow, 20325, 23, 5, "恩惠lv2之弓(免气)", "攻击+50 敏捷-10 魅力+100 攻击次数5；装备后可施放恩惠的精灵Lv4（仅战斗，一方全体耐久力回复300），不耗气"},
		{24140, ItemBow, 20325, 13, 5, "滋润lv2之弓(免气)", "攻击+50 敏捷-10 魅力+100 攻击次数5；装备后可施放滋润的精灵Lv4（单人耐久力回复390，战斗与地图皆可），不耗气"},
	} {
		d := items[tc.id]
		if d == nil {
			t.Fatalf("item %d missing", tc.id)
		}
		if strings.TrimSpace(d.Name) != tc.name || d.Memo != tc.memo || d.Image != tc.image || d.Type != tc.typ {
			t.Errorf("item %d = %q %q image %d type %d", tc.id, d.Name, d.Memo, d.Image, d.Type)
		}
		if d.MagicID != tc.magic || d.MagicMP != 0 || d.AttackMin != tc.attacks || d.AttackMax != tc.attacks {
			t.Errorf("item %d spell %d mp %d attacks %d-%d", tc.id, d.MagicID, d.MagicMP, d.AttackMin, d.AttackMax)
		}
		if d.Mods[ModAtk] != [2]int{50, 50} || d.Mods[ModQuick] != [2]int{-10, -10} || d.Mods[ModCharm] != [2]int{100, 100} {
			t.Errorf("item %d stats changed: %v", tc.id, d.Mods)
		}
	}
	// The replacement images belong to ordinary weapons of the same kind.
	if d := items[1981]; d == nil || d.Image != 20455 || d.Type != ItemSpear {
		t.Errorf("周年庆之枪 image source changed: %+v", d)
	}
	if d := items[2775]; d == nil || d.Image != 20325 || d.Type != ItemBow {
		t.Errorf("精灵王之弓 image source changed: %+v", d)
	}
}
