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
