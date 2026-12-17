package world

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResidentGuideAddsRelevantExcerptsToModel(t *testing.T) {
	model := make(actorBrainRecorder, 2)
	brain := NewAIDialogue(model, 0, "probe", "").NewActorBrain()
	source := filepath.Join(t.TempDir(), "玩家资料库.md")
	const guide = `# 玩家攻略
## 合成
旧版装备合成说明。
## 五兄弟之谜
先到吉鲁(343,191)，清五格背包，第二题是424KG。
## 老虎系
格鲁西斯，查看自己的人物形象和对应的骑乘资格。
## 封包脚本
### 五兄弟之谜
测试用排除标记。
`
	if err := os.WriteFile(source, []byte(guide), 0600); err != nil {
		t.Fatal(err)
	}
	if err := brain.LoadResidentGuide(source, false); err != nil {
		t.Fatal(err)
	}
	w := &World{aiContext: t.Context()}
	for _, tt := range []struct {
		prompt string
		input  actorObservation
		want   string
	}{
		{AIActorPlanPrompt, actorObservation{Career: &residentCareer{Name: "解五兄弟之谜"}}, "424KG"},
		{AIActorTellPrompt(false), actorObservation{Message: "老虎可以骑乘吗？"}, "格鲁西斯"},
	} {
		w.askAIActor(w.aiContext, brain, tt.prompt, tt.input)
		req := <-model
		var input actorObservation
		if err := json.Unmarshal([]byte(req.input), &input); err != nil {
			t.Fatal(err)
		}
		if len(input.Guide) != 1 || !strings.Contains(input.Guide[0].Text, tt.want) ||
			strings.Contains(req.input, "测试用排除标记") || !strings.Contains(req.instructions, "以眼前游戏状态为准") {
			t.Errorf("unexpected guide snippets in %s", req.input)
		}
	}
}

func TestResidentRebirthGuide(t *testing.T) {
	b := &AIActorBrain{guide: indexResidentGuide("# 漆黑洞窟\n旧版未校验标记转生去6楼捉宠\n# 合成\n合成装备")}
	for _, tc := range []struct{ title, want string }{
		{"成人仪式", "15 格"}, {"四大精灵洞窟连做", "碧青"}, {"漆黑洞窟迷宫", "12 楼"}, {"精灵王人物转生", "碎片"},
	} {
		got := b.residentGuideFor(actorObservation{ActiveScript: &residentScriptBrief{Title: tc.title}})
		if len(got) != 2 || !strings.Contains(got[0].Text+got[1].Text, tc.want) || strings.Contains(got[0].Text+got[1].Text, "旧版未校验标记") {
			t.Errorf("%s %+v", tc.title, got)
		}
	}
	o := actorObservation{Message: "合成", ActiveScript: &residentScriptBrief{Title: "漆黑洞穴连做"}}
	if got := b.residentGuideFor(o); len(got) != 1 || got[0].Title != "合成" {
		t.Fatal(got)
	}
	for _, msg := range []string{"伊甸精灵王", "水的守护兽"} {
		if rebirthGuideFor(actorObservation{Message: msg}) != nil {
			t.Error(msg)
		}
	}
}

func TestResidentGuideWithoutIndex(t *testing.T) {
	b := &AIActorBrain{}
	for _, o := range []actorObservation{
		{Message: "转生怎么做"}, {Message: "人物六转要先做宠物转生吗"}, {Message: "六转要什么"}, {Career: &residentCareer{Name: "完成成人礼"}}, {Career: &residentCareer{Name: "冒险"}, NearbyScripts: []residentScriptBrief{{Title: "四大精灵洞窟连做"}}},
	} {
		got := b.residentGuideFor(o)
		if len(got) == 0 || len(got) > 3 {
			t.Errorf("missing guide %+v", o)
			continue
		}
		if o.Message == "六转要什么" && (!strings.Contains(got[1].Text, "雷尔") || strings.Contains(got[0].Text, "8 楼")) {
			t.Error(got)
		}
	}
}

func TestResidentGuideCareerPriority(t *testing.T) {
	b := &AIActorBrain{}
	e := &entity{}
	e.char.Level = 45
	e.setEventDone(4)
	e.setEventDone(31)
	c := playerResidentCareer(e)
	got := b.residentGuideFor(actorObservation{Goal: "练级", Career: &c, NearbyScripts: []residentScriptBrief{{Title: "四大精灵洞窟连做"}}})
	if len(got) != 2 || got[0].Title != rebirthGuide[1].Title {
		t.Error(got)
	}
	e.char.Trans = transMax
	c = playerResidentCareer(e)
	if got := b.residentGuideFor(actorObservation{Career: &c}); len(got) != 0 {
		t.Error(got)
	}
	if got := b.residentGuideFor(actorObservation{Message: "转生要先做宠物转生吗"}); len(got) != 3 || !strings.Contains(got[0].Text, "无需") {
		t.Error(got)
	}
}

func TestResidentGuideRebirthSubject(t *testing.T) {
	b := &AIActorBrain{guide: indexResidentGuide("# 漆黑洞窟\n旧版未校验标记转生去6楼捉宠")}
	if got := b.residentGuideFor(actorObservation{Message: "四洞怎么做？"}); len(got) == 0 || got[0].Title != rebirthGuide[1].Title {
		t.Error(got)
	}
	for _, msg := range []string{"人物一转要先做宠物转生吗？", "转生要先做宠物转生吗？", "宠物转生和人物转生有什么区别？"} {
		if got := b.residentGuideFor(actorObservation{Message: msg}); len(got) == 0 || !strings.Contains(got[0].Text, "无需先做") {
			t.Error(msg, got)
		}
	}
	for _, msg := range []string{"宠物转生", "宠物转生后还能再转生几次？", "宠物二转怎么做", "玛蕾菲雅宠转以后还能转生吗"} {
		if got := b.residentGuideFor(actorObservation{Message: msg, ActiveScript: &residentScriptBrief{Title: "漆黑洞窟"}}); len(got) != 1 || got[0].Title != "宠物转生" || !strings.Contains(got[0].Text, "最多转生两次") {
			t.Error(msg, got)
		}
	}
}

func TestResidentGuideCaveAliases(t *testing.T) {
	if got := rebirthTopic("帕拉火洞窟练级"); len(got) != 0 {
		t.Error(got)
	}
	for _, alias := range []string{"玄黄洞窟", "风之洞窟", "地之洞窟", "火之洞窟", "水之洞窟", "风之竖琴", "大地之羽", "自动解四洞", "碧清", "蓝洞", "红洞"} {
		if got := rebirthTopic(alias + "怎么做？"); len(got) == 0 || got[0].Title != rebirthGuide[1].Title {
			t.Error(alias, got)
		}
	}
}

func TestResidentGuidePetSteps(t *testing.T) {
	b := &AIActorBrain{}
	for _, msg := range []string{"想给宠物转生，怎么办？", "宠物如何转生", "人物80级了，怎样转宠", "有了79级玛蕾菲雅之后呢？", "玛雷菲雅 79 级下一步去哪"} {
		got := b.residentGuideFor(actorObservation{Message: msg, ActiveScript: &residentScriptBrief{Title: "漆黑洞窟"}})
		if len(got) != 1 || strings.Contains(got[0].Text, "找新藏") == strings.Contains(msg, "79") {
			t.Fatal(msg, got)
		}
		for _, want := range []string{"只认401", "精灵王（31,28）", "交出玛蕾菲雅", "清除背包", "解除骑乘", "移除"} {
			if len(got) != 1 || !strings.Contains(got[0].Text, want) {
				t.Fatalf("%s missing %s: %v", msg, want, got)
			}
		}
	}
}

func TestResidentGuidePetBoundary(t *testing.T) {
	for _, s := range []string{"人物80级了，宠物转生和一转有什么区别？", "人物80级了，宠物转生是人物一转的前置吗？", "六转要带79级玛蕾菲雅去转生吗？", "宠物转生是6转前置吗", "六转宠物要乌力乌力吗", "人物一转要先做宠物转生吗", "角色转生与宠物转生有什么区别"} {
		if petRebirthAnswer(s) != "" {
			t.Fatal(s)
		}
	}
	for _, s := range []string{petRebirthStart, petRebirthNext, petRebirthCost} {
		if len([]rune(s)) > MaxChatRunes {
			t.Fatal(s)
		}
	}
}

func TestResidentGuideForestryPermit(t *testing.T) {
	b := new(AIActorBrain)
	for _, q := range []string{"乌鲁力办证", "南岛怎么取票办证", "英雄岛要的采伐许可证怎么领", "采伐许可证", "伐木许可证在哪领"} {
		hits := b.QueryGuide(q)
		if len(hits) != 1 || hits[0].Source != "本版内置攻略" {
			t.Fatalf("%s: %+v", q, hits)
		}
		for _, term := range []string{"15级", "巴尔（60,75）", "水壶", "石斧", "介绍信", "赛尚（114,69）", "道具寄放店", "加加村羽毛", "留2格", "折断的斧头", "15格", "16格", "14份", "消耗证", "年轻人（46,55）"} {
			if !strings.Contains(hits[0].Excerpt, term) {
				t.Fatalf("%s lacks %s", q, term)
			}
		}
	}
	active := &residentScriptBrief{Title: residentForestryPermitScript.Title}
	if got := b.residentGuideFor(actorObservation{ActiveScript: active}); len(got) != 1 || got[0].Text != permitGuide {
		t.Fatal(got)
	}
	for _, q := range []string{"去乌鲁力", "南岛交通", "办完采伐许可证后，涛之圣石怎么领", "乌鲁力办证后怎么去英雄岛", "已有采伐许可证，怎么去英雄岛", "拿到采伐许可证后去英雄岛", "办证", "成人仪式"} {
		for _, note := range b.residentGuideFor(actorObservation{Message: q, ActiveScript: active}) {
			if note.Text == permitGuide {
				t.Fatal(q)
			}
		}
	}
}
