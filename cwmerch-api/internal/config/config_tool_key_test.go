package config

import (
	"testing"
	"time"
)

func TestAIToolKeyTTL(t *testing.T) {
	for value, want := range map[string]time.Duration{
		"":    2 * time.Hour,
		"abc": 2 * time.Hour,
		"0":   2 * time.Hour,
		"5":   5 * time.Hour,
	} {
		t.Setenv("CWMERCH_AI_TOOL_KEY_TTL_HOURS", value)
		if got := Load().AIToolKeyTTL; got != want {
			t.Errorf("CWMERCH_AI_TOOL_KEY_TTL_HOURS=%q: AIToolKeyTTL = %v; want %v", value, got, want)
		}
	}
}
