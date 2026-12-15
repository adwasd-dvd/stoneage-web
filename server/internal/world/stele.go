package world

// NPC_Alldoman_selectWindow. Keep each reader's page in their own window.
// Only the village memorial is available. No SAAC hero records are loaded.
const (
	steleFirst = iota + 1
	steleSecond
	steleThird
	steleMenu
	steleList
)

const steleOpening = "英雄战场纪念碑\n\n圣饼历４８５４４７年，机暴席卷吉鲁。\n各村长老召集勇士，在海底隧道入口\n迎战。敌众我寡，勇士们伤亡惨重。"

func (w *World) steleReply(p, n *entity, seq, button int, choice string) {
	if p.busy() || !faceToFace(n, p, 1) {
		return
	}
	switch seq {
	case steleFirst:
		if button == BtnNext {
			w.sendWindow(p, n, "message", BtnNext, steleSecond, "幸存的勇士退守霍特尔海底通路入口。\n他们拼死抵抗，为村民争取了时间。\n在机暴涌入之前，村民终于封住了\n所有通往吉鲁的海底通道。")
		}
	case steleSecond:
		if button == BtnNext {
			w.sendWindow(p, n, "message", BtnOK, steleThird, "圣饼历４８５５５０年，为纪念牺牲的\n勇士，在此立碑，将地洞命名为\n「英雄战场」。愿后人铭记他们的勇气。\n\n　　　　　英雄战场制作委员会")
		}
	case steleThird:
		if button == BtnOK {
			// Blank lines count in the original SELECT reply indices (2, 4, 6).
			w.sendWindow(p, n, "select", 0, steleMenu, "0\n\n　　　　刻写石碑\n\n　　　　检视其他勇者\n\n　　　　取消")
		}
	case steleMenu:
		if button != 0 {
			return
		}
		switch choice {
		case "2":
			// Only floor 8200 with a valid WORKHEROFLOOR may inscribe.
			w.sysMsg(p, "这里只能给真正的英雄刻写！", colorRed)
		case "4":
			w.sendWindow(p, n, "message", BtnOK, steleList, "英雄战场的战绩尚未接入，暂时无法查看榜单。")
		}
	}
}
