package world

import (
	"fmt"
	"strings"
	"time"
)

func (f *family) setupHint() string {
	return fmt.Sprintf("尚未正式成立，含族长%d/%d名。", f.joinNum(), fmSetupNum)
}

// Correct obsolete help in family/familyman.conf at display time. Keep
// shared definitions, SELECT row numbers and unrelated custom pages intact.
func familyHelpText(no int, text string) string {
	switch {
	case no == 2:
		return strings.Replace(text, "九大庄园", "庄园申请与挑战", 1)
	case no == 1011 && strings.Contains(text, "七天以内"):
		return fmt.Sprintf("填写家族名称和主旨，选择守护精灵\n和守护兽，按确定提交。\n\n正式成员满%d名，家族正式成立。\n族长计入人数，待审核者不计。", fmSetupNum)
	case no == 1022 && strings.Contains(text, "１００人"):
		return fmt.Sprintf("在家族列表选中想加入的家族，\n按加入，等待族长或长老审核。\n\n每个家族最多容纳%d人，\n包括正在等待审核的申请人。", fmMaxMember)
	case (no == 1032 || no == 2102) && strings.Contains(text, "解散"):
		return "家族守护兽不能寄放在宠物店。\n族长可到家族管理员处，\n在家族列表中选中自己的家族，\n再指定随身宠物作为守护兽。"
	case no == 1033 && strings.Contains(text, "被迫解散"):
		return fmt.Sprintf("正式成员少于%d名时，家族将失去\n正式资格，补足人数即可恢复。\n\n族长主动退出会解散家族，\n家族共同账户的存款也会清除。", fmSetupNum)
	case no == 5400 && strings.Contains(text, "只有拥有庄园"):
		return "家族医疗与银行\n\n庄园里的家族小护士可免费治疗。\n四大村的村长家也有家族银行，\n没有庄园也能办理个人存取款。\n退族后的提款说明请看下一页。"
	case no == 5401 && strings.Contains(text, "九大庄园"):
		return "家族银行有个人账户和共同账户。\n退出或解散家族后，个人存款仍保留。\n尚有个人存款时，可向银行领取。\n\n解散家族会清除共同账户的存款。"
	case no == 4000 && strings.Contains(text, "九大庄园"):
		return fmt.Sprintf("申请空庄园\n\n正式成员至少%d名，家族声望达到%d。\n家族未占庄园时，由族长申请。\n\n已有主人的庄园请向踢馆登记人查询。", fmPointJoin, fmPointFame/100)
	case no == 4001 && strings.Contains(text, "一周"):
		return fmt.Sprintf("挑战已有主人的庄园\n\n无庄园的正式家族可由族长下战书。\n选定次日晚上的进场时间。\n进场准备%d分钟，挑战方胜则接管。\n战后休战%d天。", manorWarPrepare, manorWarPeace/(24*time.Hour))
	}
	return text
}
