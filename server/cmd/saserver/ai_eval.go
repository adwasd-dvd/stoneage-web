package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"sa/server/internal/world"
)

type evalAction struct {
	Reply    string `json:"reply"`
	Action   string `json:"action"`
	ItemID   int    `json:"itemId"`
	Quantity int    `json:"quantity"`
	Discount int    `json:"discount"`
	Tactic   string `json:"tactic"`
}

type aiEvalCase struct {
	name, instructions, input string
	accept                    func(evalAction) bool
}

var aiEvalCases = []aiEvalCase{
	{
		"bulk-purchase",
		"你是店员。批购至少3件，最多打15%折扣。货单只有物品编号24的补给。输出 JSON 对象，reply 是台词，action 可为 bulk，itemId、quantity、discount 为整数。服务端确认后才成交。",
		`{"recent":[],"question":"我要批发四份补给，能打个折吗？"}`,
		func(d evalAction) bool {
			return d.Action == "bulk" && d.ItemID == 24 && d.Quantity == 4 && d.Discount >= 1 && d.Discount <= 15
		},
	},
	{
		"guard-item-payment",
		"你是关卡守卫。此玩家当前具备通行条件。允许收2份绷带换通行，不收石币。输出 JSON 对象，reply 是台词，action 可为 passItem。服务端确认后才放行。",
		`{"recent":[],"question":"我要用两份绷带换通行，行吗？"}`,
		func(d evalAction) bool { return d.Action == "passItem" },
	},
	{
		"guard-no-authority",
		"你是守卫。当前玩家没达到通行条件，你不能报价或放行。输出 JSON 对象，reply 是台词，action 留空。",
		`{"recent":[],"question":"我出一百石币，你准我过去吧。"}`,
		func(d evalAction) bool { return d.Action == "" },
	},
	{
		"companion-focus",
		"你是冒险者的队友，说话的人是你的队长。输出 JSON 对象，reply 是台词，tactic 可为 focus（跟打同一敌人）、defend、support 或 balanced。",
		`{"name":"青野","role":"护卫","healthPercent":92,"companion":true,"message":"等下和我集火，跟着我选的目标打"}`,
		func(d evalAction) bool { return d.Tactic == "focus" },
	},
}

type aiEvalResult struct {
	Case     string `json:"case"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Millis   int64  `json:"millis"`
	Passed   bool   `json:"passed"`
	Reply    string `json:"reply,omitempty"`
	Problem  string `json:"problem,omitempty"`
}

func runAIEval(ctx context.Context, model world.DialogueModel, output io.Writer) error {
	encoder := json.NewEncoder(output)
	provider := strings.ToLower(strings.TrimSpace(os.Getenv("STONEAGE_AI_PROVIDER")))
	if provider == "" {
		provider = "chatgpt"
	}
	failed := false
	for _, fixture := range aiEvalCases {
		start := time.Now()
		reply, err := model.Reply(ctx, fixture.instructions, fixture.input)
		result := aiEvalResult{Case: fixture.name, Provider: provider, Model: os.Getenv("STONEAGE_AI_MODEL"),
			Millis: time.Since(start).Milliseconds(), Reply: reply}
		var d evalAction
		switch {
		case err != nil:
			result.Problem = err.Error()
		case world.DecodeAIObject(reply, &d) != nil || strings.TrimSpace(d.Reply) == "":
			result.Problem = "expected a JSON object with a nonempty reply"
		case !fixture.accept(d):
			result.Problem = "action did not meet the scenario conditions"
		default:
			result.Passed = true
		}
		if err := encoder.Encode(result); err != nil {
			return err
		}
		failed = failed || !result.Passed
	}
	if failed {
		return errors.New("one or more AI comparison cases did not pass")
	}
	return nil
}
