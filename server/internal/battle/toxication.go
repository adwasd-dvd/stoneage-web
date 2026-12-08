package battle

const ToxicationRecoveryMessage = "因中毒无法补HP。"

func (b *Battle) toxicationBlocksHealing(target *Fighter) bool {
	if !target.Toxicated {
		return false
	}
	b.say(target, ToxicationRecoveryMessage)
	return true
}
