package world

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

const (
	seqPetDepotMenu   = 511
	seqPetDepotAdd    = 512
	seqPetDepotGet    = 513
	seqPetDepotAskAdd = 514
	seqPetDepotAskGet = 515

	petDepotSlots = 30
)

func (w *World) loadPetDepot(p *entity) (string, []*Pet, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	raw, err := w.db.GetPetDepot(ctx, p.char.AccountID)
	if err != nil || raw == "" {
		return raw, nil, err
	}
	var pets []*Pet
	if err := json.Unmarshal([]byte(raw), &pets); err != nil {
		return "", nil, err
	}
	if len(pets) > petDepotSlots || slices.Contains(pets, nil) {
		return "", nil, errors.New("宠物仓库数据无效")
	}
	return raw, pets, nil
}

func (w *World) openPetDepot(p, n *entity) {
	w.sendWindow(p, n, "select", BtnCancel, seqPetDepotMenu,
		"3\n              使用宠物仓库\n◆特别注意：请勿将贵重宠物存入公共仓库\n　　　　　　『宠物公共仓库』\n          ＜＜＜存放宠物＞＞＞\n          ＜＜＜取回宠物＞＞＞")
}

func (w *World) petDepotResult(p, n *entity, text string) {
	w.sendWindow(p, n, "message", BtnOK, seqPetShopEnd, text)
}

func (w *World) petDepotList(p, n *entity, raw string, pets []*Pet, page int) {
	page = clamp(page, 0, max(0, len(pets)-1)/poolPerPage)
	start := page * poolPerPage
	buttons := BtnCancel
	if page > 0 {
		buttons |= BtnPrev
	}
	if start+poolPerPage < len(pets) {
		buttons |= BtnNext
	}
	var text strings.Builder
	text.WriteString("2\n　　　　请选择要从仓库取出的宠物\n\n")
	for i := start; i < start+poolPerPage; i++ {
		if i < len(pets) {
			pet := pets[i]
			fmt.Fprintf(&text, "LV.%3d MaxHP %3d %s\n", pet.Level, w.petMaxHP(pet), pet.displayName())
		} else {
			text.WriteByte('\n')
		}
	}
	w.sendWindow(p, n, "select", buttons, seqPetDepotGet, text.String())
	p.window.event, p.window.depotState = page, raw
}

func (w *World) petDepotReply(p, n *entity, win *npcWindow, button, sel int) {
	if button == BtnCancel {
		w.petShopWindow(p, n, 0, -1, 0)
		return
	}
	if win.seq == seqPetDepotAdd {
		pet := w.petAt(p, sel-1)
		if button != 0 || pet == nil {
			return
		}
		if p.char.Gold < petPoolCost(p) {
			w.petDepotResult(p, n, petShopMsg(n, "cost_msg"))
			return
		}
		w.sendWindow(p, n, "message", BtnYesNo, seqPetDepotAskAdd, fmt.Sprintf("\n寄放[%s]\n\n    寄放价格            %d stone\n", pet.displayName(), petPoolCost(p)))
		p.window.event, p.window.depotPet = sel-1, pet
		return
	}

	raw, pets, err := w.loadPetDepot(p)
	if err != nil {
		w.log.Warn("读取宠物仓库失败", "error", err)
		w.petDepotResult(p, n, "宠物仓库资料读取失败！")
		return
	}
	switch win.seq {
	case seqPetDepotMenu:
		switch sel {
		case 1:
			w.petDepotChooseDeposit(p, n, pets)
		case 2:
			if p.pets.free() < 0 {
				w.petDepotResult(p, n, "身上宠物栏位已满！")
				return
			}
			w.petDepotList(p, n, raw, pets, 0)
		}
	case seqPetDepotGet:
		page := win.event
		idx := page*poolPerPage + sel - 1
		switch {
		case button == BtnPrev && win.buttons&BtnPrev != 0:
			w.petDepotList(p, n, raw, pets, page-1)
		case button == BtnNext && win.buttons&BtnNext != 0:
			w.petDepotList(p, n, raw, pets, page+1)
		case button != 0 || raw != win.depotState || sel < 1 || sel > poolPerPage || idx >= len(pets):
			w.petDepotList(p, n, raw, pets, page)
		default:
			w.sendWindow(p, n, "message", BtnYesNo, seqPetDepotAskGet, fmt.Sprintf("\n领回[%s]", pets[idx].displayName()))
			p.window.event, p.window.depotState = idx, raw
		}
	case seqPetDepotAskAdd:
		if button == BtnYes {
			w.petDepotDeposit(p, n, win, raw, pets)
		} else {
			w.petDepotChooseDeposit(p, n, pets)
		}
	case seqPetDepotAskGet:
		switch {
		case button != BtnYes:
			w.petDepotList(p, n, raw, pets, 0)
		case raw != win.depotState || win.event >= len(pets):
			w.petDepotResult(p, n, "宠物仓库已变更，请重新选择。")
		default:
			w.petDepotWithdraw(p, n, win.event, raw, pets)
		}
	}
}

func (w *World) petDepotChooseDeposit(p, n *entity, pets []*Pet) {
	if len(pets) >= petDepotSlots {
		w.petDepotResult(p, n, "宠物仓库已满！")
		return
	}
	w.sendWindow(p, n, "petselect", BtnCancel, seqPetDepotAdd, "")
}

func (w *World) petDepotDeposit(p, n *entity, win *npcWindow, raw string, pets []*Pet) {
	slot := win.event
	pet := w.petAt(p, slot)
	cost := petPoolCost(p)
	switch {
	case pet == nil || pet != win.depotPet:
		w.petDepotResult(p, n, "宠物栏位已变更，请重新选择。")
	case len(pets) >= petDepotSlots:
		w.petDepotResult(p, n, "宠物仓库已满！")
	case p.char.Gold < cost:
		w.petDepotResult(p, n, petShopMsg(n, "cost_msg"))
	case slot == p.pets.Ride:
		w.petDepotResult(p, n, "骑乘中的宠物无法存入仓库喔！")
	case pet.Guard || pet.Away || strings.HasPrefix(pet.Name, "*"):
		w.petDepotResult(p, n, "这只宠物无法存入公共仓库！")
	default:
		bag := *p.pets
		bag.Pets[slot] = nil
		if bag.Battle == slot {
			bag.Battle = -1
		}
		bag.Standby &^= 1 << slot
		w.commitPetDepot(p, n, bag, p.char.Gold-cost, raw, append(pets, pet))
	}
}

func (w *World) petDepotWithdraw(p, n *entity, idx int, raw string, pets []*Pet) {
	slot := p.pets.free()
	pet := pets[idx]
	switch {
	case slot < 0:
		w.petDepotResult(p, n, petShopMsg(n, "getfull_msg"))
	case !w.canCareForPet(p, pet):
		w.petDepotResult(p, n, "你无法照顾这只宠物。")
	case pet.Away || strings.HasPrefix(pet.Name, "*"):
		w.petDepotResult(p, n, "这只宠物无法取出公共仓库！")
	default:
		bag := *p.pets
		w.resetEggTimer(pet) // 和宠物店一样：取出的宠物蛋重新计时（#584）
		bag.Pets[slot] = pet
		w.commitPetDepot(p, n, bag, p.char.Gold, raw, slices.Delete(pets, idx, idx+1))
	}
}

func (w *World) commitPetDepot(p, n *entity, bag petBag, gold int, before string, pets []*Pet) {
	after, err := json.Marshal(pets)
	if err != nil {
		w.petDepotResult(p, n, "宠物仓库资料存档失败！")
		return
	}
	c := p.char
	c.Gold, c.Pets = gold, bag.String()
	finished := make(chan error, 1)
	// Queue behind older character saves before publishing the new in-world state.
	w.saves <- func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		finished <- w.db.CommitPetDepot(ctx, c, before, string(after))
	}
	if err := <-finished; err != nil {
		if errors.Is(err, store.ErrExists) {
			w.petDepotResult(p, n, "宠物仓库已变更，请重新选择。")
			return
		}
		w.log.Warn("保存宠物仓库失败", "error", err)
		w.petDepotResult(p, n, "宠物仓库资料存档失败！")
		return
	}
	*p.pets, p.char.Gold, p.char.Pets = bag, c.Gold, c.Pets
	w.sendPets(p)
	w.sendInventory(p)
	w.petDepotResult(p, n, petShopMsg(n, "pooltanks_msg"))
}

// PetDepotView answers the pet window's read-only warehouse list (#623): the
// account's public pet depot and the pets left at the pet shop. Nothing is
// changed; taking a pet out still happens at the NPC as in the original.
func (w *World) PetDepotView(charID int) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil {
			return
		}
		msg := &proto.PetDepot{Pets: []proto.DepotPet{}}
		add := func(kind string, p *Pet) {
			hp := max(0, p.HP)
			maxHP := w.petMaxHP(p)
			msg.Pets = append(msg.Pets, proto.DepotPet{Kind: kind, Name: p.displayName(), Sprite: w.petSprite(p), Level: p.Level,
				HP: min(hp, maxHP), MaxHp: maxHP, Trans: p.Trans})
		}
		if _, pets, err := w.loadPetDepot(e); err == nil {
			for _, p := range pets {
				add("depot", p)
			}
		}
		for _, p := range e.pets.Pool {
			if p != nil {
				add("pool", p)
			}
		}
		e.client.Send(msg)
	})
}
