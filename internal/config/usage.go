package config

import (
	"encoding/json"
	"fmt"
	"strings"
)

type Usage struct {
	Prices string `koanf:"prices"`
}

type Price struct {
	Input     float64 `json:"input"`
	Output    float64 `json:"output"`
	CacheRead float64 `json:"cacheRead"`
}

func (c *Config) PriceMap() (map[string]Price, error) {
	out := map[string]Price{}
	if strings.TrimSpace(c.Usage.Prices) == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(c.Usage.Prices), &out); err != nil {
		return nil, fmt.Errorf("usage.prices is not a JSON map of model to {input, output, cacheRead}: %w", err)
	}
	for model, p := range out {
		if p.Input < 0 || p.Output < 0 || p.CacheRead < 0 {
			return nil, fmt.Errorf("usage.prices: the prices of %q must not be negative", model)
		}
	}
	return out, nil
}
