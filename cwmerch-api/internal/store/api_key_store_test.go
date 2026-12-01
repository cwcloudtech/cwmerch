package store

import (
	"regexp"
	"testing"
)

var toolKeyNamePattern = regexp.MustCompile(`^ai-agent-[a-z0-9]{6}$`)

func TestNewToolKeyName(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		name, err := NewToolKeyName()
		if err != nil {
			t.Fatalf("NewToolKeyName: %v", err)
		}
		if !toolKeyNamePattern.MatchString(name) {
			t.Fatalf("NewToolKeyName() = %q; want ai-agent- + 6 [a-z0-9]", name)
		}
		seen[name] = true
	}
	if len(seen) < 190 {
		t.Errorf("only %d distinct names out of 200: not random enough", len(seen))
	}
}

// IsToolKeyName is what flags the assistant's keys in the listing (aiAgent) and
// reserves the prefix; the users' own keys are not flagged.
func TestIsToolKeyName(t *testing.T) {
	for name, want := range map[string]bool{
		"ai-agent-a1b2c3":   true,
		"AI-AGENT-a1b2c3":   true,
		" ai-agent-zzzzzz ": true,
		"ai-agent-":         true,
		"my ai-agent key":   false,
		"ai agent":          false,
		"backup script":     false,
		"":                  false,
	} {
		if got := IsToolKeyName(name); got != want {
			t.Errorf("IsToolKeyName(%q) = %v; want %v", name, got, want)
		}
	}
}
