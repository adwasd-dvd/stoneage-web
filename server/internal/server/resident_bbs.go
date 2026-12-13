package server

import (
	"html/template"
	"net/http"

	"sa/server/internal/world"
)

type residentExperienceBoard struct {
	Line   int
	Guides []world.ResidentExperienceGuide
}

var residentExperiencePage = template.Must(template.New("resident experience").Parse(`<!doctype html>
<html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>居民论坛 · 任务攻略</title>
<style>
body{font:1rem/1.6 system-ui,sans-serif;max-width:52rem;margin:2rem auto;padding:0 1rem}
article{border-block-start:1px solid #aaa;padding:.8rem 0}h2,h3,p{margin:.3rem 0}
</style>
<main><h1>居民论坛 · 任务攻略</h1>
<p>若你的原脚本在同一步停住，先检查当前位置、背包与任务前置。用游戏内商店补给，再在原任务中使用买到的道具；价格以商店当前报价为准。</p>
{{range .}}<section><h2>线路 {{.Line}}</h2>
{{range .Guides}}<article>
<h3>缺少 {{.Item}} ×{{.Count}}</h3>
<p>脚本 {{if .Title}}{{.Title}}（{{.Program}}）{{else}}{{.Program}}{{end}} · 第 {{.Step}} 步 · {{.Floor}} · 样本等级 {{.MinLevel}}–{{.MaxLevel}}</p>
<p>在 {{.ShopFloor}} 的原生商店补给，实测花费 {{.MinCost}}–{{.MaxCost}} 石币。适用于需要该道具且满足脚本、商店、背包和石币条件的角色。</p>
<p>{{.Status}} · 原步骤推进 {{.Succeeded}} 次 · 失败 {{.Failed}} 次</p>
</article>{{end}}</section>{{else}}<p>暂无任务攻略。</p>{{end}}
</main></html>`))

// ResidentExperienceForum serves the anonymous, read-only player view.
func ResidentExperienceForum(lines []*Line) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var boards []residentExperienceBoard
		for _, line := range lines {
			if guides := line.World.ResidentExperienceGuides(); len(guides) != 0 {
				boards = append(boards, residentExperienceBoard{Line: line.ID, Guides: guides})
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = residentExperiencePage.Execute(w, boards)
	})
}
