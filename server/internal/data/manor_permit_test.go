package data

import "testing"

func TestManorPermitPreservesOtherItems(t *testing.T) {
	for _, it := range []ItemDef{
		{ID: 20766, Name: "五素之羽", Type: ItemOther, Field: 2},
		{ID: 20766, Name: "瑞尔亚斯骑乘证明", Type: ItemOther, Field: 2, UseFunc: "other"},
		{ID: 19005, Name: "萨姆吉尔骑乘证明", Type: ItemOther, Field: 2, CanPile: true},
	} {
		orig := it
		applyManorPermits(map[int]*ItemDef{it.ID: &it})
		if it.Image != orig.Image || it.UseFunc != orig.UseFunc || it.Argument != orig.Argument || it.Memo != orig.Memo {
			t.Errorf("overwrote %d", it.ID)
		}
	}
}
