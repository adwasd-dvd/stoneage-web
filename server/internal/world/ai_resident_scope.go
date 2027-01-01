package world

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

// Only the typed projections in this file may send data through a restricted
// brain. Do not infer permission from the prompt, option IDs, or saved text.
type scopedResidentRequest struct{}
type scopedResidentModel struct{ provider DialogueModel }

func (m scopedResidentModel) Reply(ctx context.Context, instructions, input string) (string, error) {
	if ctx.Value(scopedResidentRequest{}) != true {
		return "", errors.New("unscoped resident model request")
	}
	return m.provider.Reply(ctx, instructions, input)
}

// NewResidentOnlyActorBrain keeps the native shared budgets but accepts only
// autonomous, projected requests. Do not install it as an NPC dialogue.
func NewResidentOnlyActorBrain(provider DialogueModel) *AIActorBrain {
	brain := (&AIDialogue{model: scopedResidentModel{provider}}).NewActorBrain()
	brain.residentOnly = true
	return brain
}

// Legacy prompts without a typed projection are deliberately unavailable in
// resident-only mode. Callers that distinguish no model from a busy model must
// take their no-model path before attempting admission.
func (b *AIActorBrain) acceptsUnscopedResidentPrompt() bool {
	return b != nil && !b.residentOnly
}

const scopedResidentPrompt = "自主居民决策。只从 options 选择一个 id 填入 goal。kind 是原生动作类别；收益、数量和花费只用于比较已核实的选择，不扩大授权。耐久不足先补给，保留诊费及待还本金。kind 为 keep 时保留原计划。只返回 JSON，可用简短中文说明 reason。"

type scopedResidentOption struct {
	ID             string  `json:"id"`
	Kind           string  `json:"kind"`
	Rate           float64 `json:"rate,omitempty"`
	XPPerHour      int     `json:"xpPerHour,omitempty"`
	SetupMinutes   int     `json:"setupMinutes,omitempty"`
	Have           int     `json:"have,omitempty"`
	Need           int     `json:"need,omitempty"`
	Gold           *int    `json:"goldCost,omitempty"`
	FreeSlots      int     `json:"freeSlots,omitempty"`
	PetTargetLevel int     `json:"petTargetLevel,omitempty"`
}

type scopedResidentFacts struct {
	Options          []scopedResidentOption `json:"options"`
	Level            int                    `json:"level"`
	HealthPercent    int                    `json:"healthPercent"`
	EnergyPercent    int                    `json:"energyPercent"`
	Gold             int                    `json:"gold"`
	Reserve          int                    `json:"clinicCashReserve"`
	Debt             int                    `json:"debtPrincipal"`
	FreeSlots        int                    `json:"freeBagSlots"`
	WaitMinutes      int                    `json:"waitMinutes,omitempty"`
	PreviousAttempts int                    `json:"previousAttempts,omitempty"`
	Defeats          int                    `json:"consecutiveDefeats,omitempty"`
	Returning        bool                   `json:"returningToVillage"`
	Interrupted      bool                   `json:"hasInterruptedWork"`
	Blocked          int                    `json:"blockedWorkCount,omitempty"`
}

// IDs and labels in loaded memory, social observations, scripts and even item
// names are not safe by shape. Never marshal the original observation or send
// original option IDs in the provider's response schema. IDs here live for a
// single request; resolution still goes through the original World checks.
func askScopedResident(ctx context.Context, brain *AIActorBrain, in actorObservation) actorDecision {
	if len(in.Options) == 0 {
		return actorDecision{}
	}
	facts := scopedResidentFacts{
		Level: in.Level, HealthPercent: in.Health, EnergyPercent: in.Energy, Gold: in.Gold,
		Reserve: in.CashReserve, Debt: in.Debt, FreeSlots: in.BagFree, Defeats: in.Defeats, Returning: in.Returning,
		Blocked: len(in.LedgerPlanGaps),
	}
	if in.Ledger != nil {
		facts.Interrupted = in.Ledger.Interrupted != ""
		facts.Blocked = max(facts.Blocked, len(in.Ledger.Blocked))
	}
	if in.Stall != nil {
		facts.PreviousAttempts = len(in.Stall.Attempts)
	}
	if in.Decision != nil {
		facts.WaitMinutes = in.Decision.WaitMinutes
	}
	// A wish choice may change persisted priorities. Offer it only when a
	// fixed kind identifies exactly one local choice in this request.
	wishCounts := make(map[string]int)
	for _, id := range in.Options {
		if kind := scopedResidentWishKind(id); kind != "" {
			wishCounts[kind]++
		}
	}
	aliases := make([]string, 0, len(in.Options))
	original := make(map[string]string, len(in.Options))
	for _, id := range in.Options {
		alias := "option-" + strconv.Itoa(len(aliases)+1)
		var option scopedResidentOption
		if strings.HasPrefix(id, "wish/") {
			kind := scopedResidentWishKind(id)
			if kind == "" || wishCounts[kind] != 1 {
				continue // No blind promotion; keep the native fallback.
			}
			option = scopedResidentOption{ID: alias, Kind: kind}
		} else {
			option = projectScopedResidentOption(alias, id, in)
		}
		original[alias] = id
		aliases = append(aliases, alias)
		facts.Options = append(facts.Options, option)
	}
	if len(aliases) == 0 {
		return actorDecision{}
	}
	ctx = context.WithValue(ctx, scopedResidentRequest{}, true)
	if len(LedgerChoices(ctx)) > 0 {
		ctx = WithLedgerChoices(ctx, aliases)
	}
	decision := askActorModel(ctx, brain, scopedResidentPrompt, facts)
	if id, ok := original[decision.Goal]; ok {
		return actorDecision{Goal: id, Reason: decision.Reason, Diagnosis: decision.Diagnosis}
	}
	return actorDecision{}
}

func projectScopedResidentOption(alias, id string, in actorObservation) scopedResidentOption {
	candidate := scopedResidentOption{ID: alias, Kind: scopedResidentAction(id)}
	if in.ScoredOptions != nil {
		for _, bid := range in.ScoredOptions {
			if bid.Goal != "" && (bid.Goal == id || residentLedgerBid(bid).option() == id) {
				candidate.Rate = bid.Rate
				break
			}
		}
	}
	if f := in.LedgerPlanFacts; f != nil {
		for _, supply := range f.Supply {
			if supply.Option == id {
				candidate.Have, candidate.Need, candidate.Gold = supply.Have, supply.Need, &supply.Gold
				break
			}
		}
		if prep := f.Training; prep != nil && prep.Option == id {
			candidate.Kind = "training_preparation"
			candidate.FreeSlots, candidate.PetTargetLevel = prep.Free, prep.PetTarget
		}
	}
	if f := in.Decision; f != nil {
		for _, choice := range f.Options {
			if choice.ID == id {
				candidate.Kind = "recovery"
				if choice.Training {
					candidate.Kind = "train"
				}
				candidate.Rate, candidate.XPPerHour, candidate.SetupMinutes = choice.GainPerHour, choice.XPPerHour, choice.Setup
				break
			}
		}
	}
	return candidate
}

// Match full local IDs, but emit only fixed semantic labels. Do not derive
// these labels from loaded IDs or copy the template's title or text.
func scopedResidentWishKind(id string) string {
	switch id {
	case "wish/rebirth":
		return "wish_reincarnate_and_level"
	case "wish/main_pet":
		return "wish_raise_main_pet"
	case "wish/wealth":
		return "wish_save_gold"
	case "wish/quests":
		return "wish_finish_main_quests"
	case "wish/helper":
		return "wish_help_others"
	case "wish/crafter":
		return "wish_learn_crafting"
	case "wish/collector":
		return "wish_collect_pet_species"
	default:
		return ""
	}
}

func scopedResidentAction(id string) string {
	kind, _, _ := strings.Cut(strings.TrimPrefix(id, "action/"), "/")
	switch kind {
	case "keep", "train", "explore", "rest", "team", "quest", "craft", "market", "freight", "forage", "help", "pet", "script", "build", "supply":
		return kind // constant allowlist, never a whole ID or title
	default:
		return "native_option"
	}
}

func askScopedResidentHelp(ctx context.Context, brain *AIActorBrain, plan assistHelpPlan) actorDecision {
	// No saved checkpoints, free-form notes, location, item names, or player
	// data. World still applies the original gate to the same blocked step.
	var options []string
	for _, option := range plan.Options {
		switch option {
		case "keep", "check", "retry", "fill":
			options = append(options, option)
		}
	}
	if len(options) == 0 {
		return actorDecision{}
	}
	facts := struct {
		Options          []string `json:"options"`
		Attempts         int      `json:"attempts"`
		Need             int      `json:"need"`
		Have             int      `json:"have"`
		FillGold         int      `json:"fillGold"`
		PathReachableNow bool     `json:"pathReachableNow"`
	}{options, plan.Attempts, plan.Need, plan.Have, plan.FillGold, plan.PathReachableNow}
	decision := askActorModel(context.WithValue(ctx, scopedResidentRequest{}, true), brain, plan.prompt(), facts)
	for _, option := range options {
		if option == decision.Goal {
			return actorDecision{Goal: option}
		}
	}
	return actorDecision{}
}
