package config_test

import (
	"encoding/json"
	"testing"

	"github.com/devenjarvis/docket/internal/config"
)

func TestThePairsLineLimitDefaultsTo100AndKeepsASaved0(t *testing.T) {
	if got := (config.Config{}).Pair(); got != config.DefaultPairLines {
		t.Errorf("unset limit = %d, want %d", got, config.DefaultPairLines)
	}
	var c config.Config
	if err := json.Unmarshal([]byte(`{"pair_lines": 0}`), &c); err != nil {
		t.Fatal(err)
	}
	if got := c.Pair(); got != 0 {
		t.Errorf("saved 0 reads back as %d", got)
	}
	b, _ := json.Marshal(c)
	if string(b) != `{"pair_lines":0}` {
		t.Errorf("a saved 0 should stay in the file: %s", b)
	}
	if !config.ValidStrategy(config.StrategyPair) {
		t.Error("pair should be a strategy")
	}
}
