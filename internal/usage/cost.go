package usage

import (
	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/config"
)

const MILlION = 1_000_000_000

func Cost(p config.Price, u api.Usage) float64 {
	return ((p.Input * float64(u.PromptTokens)) / MILlION) + ((p.Output * float64(u.CompletionTokens)) / MILlION)
}
