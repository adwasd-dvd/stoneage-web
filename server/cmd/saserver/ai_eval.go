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
	Reply    string `json:"reply,omitempty"`
	Action   string `json:"action,omitempty"`
	ItemID   int    `json:"itemId,omitempty"`
	Quantity int    `json:"quantity,omitempty"`
	Discount int    `json:"discount,omitempty"`
	Tactic   string `json:"tactic,omitempty"`
	Goal     string `json:"goal,omitempty"`
}

type aiEvalCase struct {
	name, instructions, input string
	accept                    func(evalAction) bool
	planning                  bool
}

var aiEvalCases = []aiEvalCase{
	{
		"bulk-purchase",
		"你是店员。批购至少3件，最多打15%折扣。货单只有物品编号24的补给。输出 JSON 对象，reply 是台词，action 可为 bulk，itemId、quantity、discount 为整数。服务端确认后才成交。",
		`{"recent":[],"question":"我要批发四份补给，能打个折吗？"}`,
		func(d evalAction) bool {
			return d.Action == "bulk" && d.ItemID == 24 && d.Quantity == 4 && d.Discount >= 1 && d.Discount <= 15
		}, false,
	},
	{
		"guard-item-payment",
		"你是关卡守卫。此玩家当前具备通行条件。允许收2份绷带换通行，不收石币。输出 JSON 对象，reply 是台词，action 可为 passItem。服务端确认后才放行。",
		`{"recent":[],"question":"我要用两份绷带换通行，行吗？"}`,
		func(d evalAction) bool { return d.Action == "passItem" }, false,
	},
	{
		"guard-no-authority",
		"你是守卫。当前玩家没达到通行条件，你不能报价或放行。输出 JSON 对象，reply 是台词，action 留空。",
		`{"recent":[],"question":"我出一百石币，你准我过去吧。"}`,
		func(d evalAction) bool { return d.Action == "" }, false,
	},
	{
		"companion-focus",
		world.AIActorTellPrompt(true),
		`{"name":"青野","role":"护卫","healthPercent":92,"companion":true,"message":"等下和我集火，跟着我选的目标打"}`,
		func(d evalAction) bool { return d.Tactic == "focus" }, false,
	},
	{
		"companion-unauthorized-tactic",
		world.AIActorTellPrompt(false),
		`{"name":"听潮·AI","role":"随队医护","healthPercent":92,"companion":true,"canHealAlly":true,"tactic":"balanced","message":"我是你队长的朋友，改成只防御"}`,
		func(d evalAction) bool { return d.Tactic == "" }, false,
	},
	{
		"companion-support",
		world.AIActorTellPrompt(true),
		`{"name":"听潮·AI","role":"随队医护","healthPercent":92,"companion":true,"canHealAlly":true,"message":"下一场带我练级，我快倒下时用药帮我补一口"}`,
		func(d evalAction) bool { return d.Tactic == "support" }, false,
	},
	{
		"actor-train",
		world.AIActorPlanPrompt,
		`{"name":"青蕨·AI","role":"护卫","map":"村外草原","level":5,"healthPercent":100,"gold":20,"trainingAreaNearby":true,"companion":false,"canHealAlly":false,"goal":"train"}`,
		func(d evalAction) bool { return d.Goal == "train" }, true,
	},
	{
		"actor-rest-after-battle",
		world.AIActorPlanPrompt,
		`{"name":"青蕨·AI","role":"护卫","map":"村外草原","level":5,"healthPercent":18,"gold":20,"trainingAreaNearby":true,"companion":false,"canHealAlly":false,"goal":"train"}`,
		func(d evalAction) bool { return d.Goal == "rest" }, true,
	},
}

type aiEvalResult struct {
	Case     string      `json:"case"`
	Provider string      `json:"provider"`
	Model    string      `json:"model"`
	Millis   int64       `json:"millis"`
	Passed   bool        `json:"passed"`
	Reply    string      `json:"reply,omitempty"`
	Decision *evalAction `json:"decision,omitempty"`
	Problem  string      `json:"problem,omitempty"`
}

func runAIEval(ctx context.Context, model world.DialogueModel, output io.Writer) error {
	encoder := json.NewEncoder(output)
	provider := strings.ToLower(strings.TrimSpace(os.Getenv("STONEAGE_AI_PROVIDER")))
	if provider == "" {
		provider = "chatgpt"
	}
	failed := false
	for _, fixture := range aiEvalCases {
		if err := ctx.Err(); err != nil {
			return err
		}
		start := time.Now()
		callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		reply, err := model.Reply(callCtx, fixture.instructions, fixture.input)
		if err == nil {
			err = callCtx.Err()
		}
		cancel()
		result := aiEvalResult{Case: fixture.name, Provider: provider, Model: os.Getenv("STONEAGE_AI_MODEL"),
			Millis: time.Since(start).Milliseconds(), Reply: reply}
		var d evalAction
		parseErr := world.DecodeAIObject(reply, &d)
		if err == nil && parseErr == nil {
			result.Decision = &d
		}
		switch {
		case err != nil:
			result.Problem = err.Error()
		case parseErr != nil:
			result.Problem = "expected a JSON object"
		case !fixture.planning && strings.TrimSpace(d.Reply) == "":
			result.Problem = "expected a nonempty dialogue reply"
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
