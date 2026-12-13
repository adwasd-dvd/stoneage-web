package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sa/server/internal/world"
)

func TestResidentExperienceForumEmpty(t *testing.T) {
	resp := httptest.NewRecorder()
	ResidentExperienceForum(nil).ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/bbs/experience", nil))
	if resp.Code != http.StatusOK || !strings.Contains(resp.Body.String(), "暂无任务攻略") {
		t.Fatal("missing empty forum page")
	}
}

func TestResidentExperienceForumGuideEscapesTitle(t *testing.T) {
	var out strings.Builder
	err := residentExperiencePage.Execute(&out, []residentExperienceBoard{{
		Line: 1, Guides: []world.ResidentExperienceGuide{{
			Program: "<map>", Step: 3, Item: "精灵羽毛", Count: 1, Succeeded: 2, Status: "两名以上居民独立验证",
		}},
	}})
	if err != nil || strings.Contains(out.String(), "<map>") ||
		!strings.Contains(out.String(), "&lt;map&gt;") || !strings.Contains(out.String(), "原步骤推进 2 次") {
		t.Fatal("guide did not present escaped game information and aggregate results")
	}
}
