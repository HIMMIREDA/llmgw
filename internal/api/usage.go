package api

import "time"

type UsageResponse struct {
	Client       string       `json:"client"`
	From         time.Time    `json:"from"`
	To           time.Time    `json:"to"`
	TotalCostUSD float64      `json:"total_cost_usd"`
	Models       []ModelUsage `json:"models"`
}

type ModelUsage struct {
	Model            string  `json:"model"`
	Provider         string  `json:"provider"`
	Requests         int     `json:"requests"`
	CachedRequests   int     `json:"cached_requests"`
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	CostUSD          float64 `json:"cost_usd"`
}
