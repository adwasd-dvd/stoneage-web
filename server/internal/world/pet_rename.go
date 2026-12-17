package world

// CHAR_CDKEY (alias CHAR_NPCARGUMENT) protects a nickname, independently of
// CHAR_OWNERCDKEY. Residents have no shared login, so keep their persistent
// character IDs in a separate namespace. Never send the key to a client.
func petNameKey(e *entity) int64 {
	if e.aiActor == nil && e.char.AccountID > 0 {
		return e.char.AccountID
	}
	return -e.char.ID
}

func (p *Pet) nameAllowed(e *entity) bool {
	// Older saves only recorded Owner. Preserve their existing permissions
	// until an explicit rename or an unlock, without guessing a prior author.
	if p.NameKey == nil {
		return p.Owner == 0 || p.Owner == e.char.ID
	}
	return *p.NameKey == 0 || *p.NameKey == petNameKey(e)
}

// CHAR_inputUserPetName releases the lock for an empty or original name.
func (p *Pet) setNickname(e *entity, name string) {
	var key int64
	if name != "" && name != p.Name {
		key = petNameKey(e)
	}
	p.FreeName = name
	p.NameKey = &key
}

// ITEM_changePetOwner clears only the rename lock. Save the pen and pet
// together. The current holder, quest provenance and nickname stay intact.
func (w *World) usePetPen(e *entity, slot int, p *Pet) {
	switch {
	case p == nil:
		w.sysMsg(e, "这只能用在宠物身上喔。", colorYellow)
	case p.Guard || p.Away || p.CommissionID != 0 || p.incubating():
		w.sysMsg(e, "这只宠物现在无法改名。", colorYellow)
	case p.nameAllowed(e):
		w.sysMsg(e, "这只宠物已经可以改名，不需要使用魔术笔。", colorYellow)
	default:
		p.NameKey = new(int64)
		w.useUp(e, slot)
		w.publishPets(e)
		w.itemsChanged(e)
		w.sysMsg(e, "现在你可以帮这只宠物改名字了。", colorYellow)
	}
}
