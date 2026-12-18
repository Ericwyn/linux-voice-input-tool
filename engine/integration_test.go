package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sherpa "github.com/k2-fsa/sherpa-onnx-go/sherpa_onnx"

	"linux-voice-input/config"
)

// Optional, offline: use an exported recorder directory and both model bundles.
// The fixtures are never checked into git. Each row must contain a relative WAV path.
func TestLocalRecordings(t *testing.T) {
	dir := os.Getenv("LVI_TEST_CORPUS")
	base := os.Getenv("LVI_TEST_MODELS")
	if dir == "" || base == "" {
		t.Skip("set LVI_TEST_CORPUS and LVI_TEST_MODELS to use local recordings")
	}
	data, err := os.ReadFile(filepath.Join(dir, "manifest.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	hot, err := os.ReadFile(filepath.Join(dir, "hotwords.txt"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultConfig()
	cfg.SenseVoice.ModelDir = base
	cfg.SenseVoice.PreviewIntervalMs = 0
	cfg.ResolveModelPaths()
	e := newSenseVoiceEngine(cfg)
	defer e.Close()
	var q *qwenLoad
	for _, run := range []string{"sense", "q06", "q06-hot", "q06-cleared"} {
		next := *cfg
		if run != "sense" {
			next.Mode = config.Accurate
		}
		if run == "q06-hot" {
			next.Qwen.Hotwords, err = config.ParseHotwords(string(hot))
			if err != nil {
				t.Fatal(err)
			}
		}
		e.Configure(&next)
		if err = e.Preload(); err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			var r struct {
				ID  int
				Wav string
			}
			if err = json.Unmarshal([]byte(line), &r); err != nil {
				t.Fatal(err)
			}
			if !filepath.IsLocal(r.Wav) {
				t.Fatal("invalid recording path")
			}
			w := sherpa.ReadWave(filepath.Join(dir, r.Wav))
			if w == nil || w.SampleRate != 16000 {
				t.Fatal("need 16kHz WAV")
			}
			s, err := e.NewSession()
			if err != nil {
				t.Fatal(err)
			}
			active := s.(*senseVoiceSession)
			if q != nil && active.qwen != q {
				t.Fatal("changing hotwords reloaded weights")
			}
			q = active.qwen
			text, err := active.finish(w.Samples)
			s.Close()
			if err != nil || text == "" || ((s.FinalModel() == "sensevoice") != (run == "sense")) {
				t.Fatalf("%s #%d: %s, %v", run, r.ID, s.FinalModel(), err)
			}
			if os.Getenv("LVI_TEST_TRANSCRIPTS") == "1" {
				t.Logf("SAMPLE %s %d %s", run, r.ID, text)
			}
			if run == "q06-cleared" && r.ID >= 6 {
				break
			}
		}
	}
}
