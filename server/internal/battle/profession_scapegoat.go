package battle

func (b *Battle) useProfessionScapegoat(f *Fighter, rank int, ev *[]Event) {
	base := f.Side() * SideOffset
	first, last := base, base+SideOffset
	switch {
	case rank < 5:
		first = base + (f.Slot+SideOffset/2)%SideOffset
		last = first + 1
	case rank < 10:
		first += SideOffset / 2
	}
	for slot := first; slot < last; slot++ {
		if slot != f.Slot {
			b.guardian[slot] = f.Slot
		}
	}

	// GMSV changes WORKFIXTOUGH, not WORKDEFENCEPOWER. Ordinary incoming
	// damage still reads the working defense established earlier this round.
	loss := 30 - 2*rank
	old := f.FixDef
	f.FixDef = old * (100 - loss) / 100
	f.scapegoatDefRestore += old - f.FixDef
	f.showProfessionModifier(39, -loss, ev)
}
