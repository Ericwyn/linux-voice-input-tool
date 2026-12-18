package session

import (
	"testing"

	"linux-voice-input/config"
	"linux-voice-input/corrector"
)

func TestReplacementsAcrossModes(t *testing.T) {
	cfg := config.DefaultConfig()
	var err error
	cfg.Replacements, err = corrector.ParseReplacements("金牌模型,精排模型\n西加加,C++\nC#,C Sharp")
	if err != nil {
		t.Fatal(err)
	}
	c := &Controller{cfg: cfg, dictionary: corrector.New("")}
	for _, tc := range []struct{ mode, model string }{{config.Fast, "sensevoice"}, {config.Accurate, "qwen3_asr"}, {config.Accurate, "sensevoice"}} {
		cfg.Mode = tc.mode
		out := c.finalize("金牌模型和西加加。", tc.model)
		if out.RawText != "金牌模型和西加加。" || out.Text != "精排模型和C++" || len(out.AppliedStrategies) != 1 || out.AppliedStrategies[0] != "replacement" {
			t.Fatal(tc, out)
		}
		if got := c.finalize("试试 C#。", tc.model).Text; got != "试试 C Sharp" {
			t.Fatal(got)
		}
		if got := c.finalize("保持原样", tc.model); len(got.AppliedStrategies) > 0 {
			t.Fatal(got)
		}
	}
}
