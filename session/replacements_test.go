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

func TestNumberConversionAcrossModes(t *testing.T) {
	cfg := config.DefaultConfig()
	c := &Controller{cfg: cfg, dictionary: corrector.New("")}
	if out := c.finalize("一点五四。", "sensevoice"); out.Text != "一点五四" || len(out.AppliedStrategies) != 0 {
		t.Fatal("changed original text with switch off", out)
	}
	cfg.ConvertChineseNumbers = true
	cfg.SenseVoice.UseITN = false
	var err error
	cfg.Replacements, err = corrector.ParseReplacements("幺,一\n腰九二,一九二\n192.168.0.1,网关")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ mode, model string }{{config.Fast, "sensevoice"}, {config.Accurate, "qwen3_asr"}, {config.Accurate, "sensevoice"}} {
		cfg.Mode = tc.mode
		const raw = "幺九二点幺六八点零点幺，百分之十二点五。"
		out := c.finalize(raw, tc.model)
		if out.RawText != raw || out.Text != "192.168.0.1，12.5%" || FinalText(cfg, raw, tc.model) != out.Text {
			t.Fatal(tc, out)
		}
		if len(out.AppliedStrategies) != 2 || out.AppliedStrategies[0] != "replacement" || out.AppliedStrategies[1] != "numbers" {
			t.Fatal(out.AppliedStrategies)
		}
		if got := c.finalize("腰九二点幺六八点零点幺。", tc.model).Text; got != "192.168.0.1" {
			t.Fatal(tc, got)
		}
		if out := c.finalize("阈值是25%！", tc.model); out.Text != "阈值是25%" || len(out.AppliedStrategies) > 0 {
			t.Fatal(tc, out)
		}
		if got := c.finalize("阈值是二十五%。", tc.model).Text; got != "阈值是25%" {
			t.Fatal(tc, got)
		}
	}
}
