package engine

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"linux-voice-input/config"
)

// TestSenseVoicePreviewToggle verifies the preview interval drives whether the
// engine advertises live-preview support.
func TestSenseVoicePreviewToggle(t *testing.T) {
	tests := []struct {
		name       string
		intervalMs int
		want       bool
	}{
		{name: "enabled default", intervalMs: 1000, want: true},
		{name: "disabled zero", intervalMs: 0, want: false},
		{name: "disabled negative", intervalMs: -1, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &config.Config{}
			cfg.Mode = config.Fast
			cfg.SenseVoice.PreviewIntervalMs = tt.intervalMs

			eng := newSenseVoiceEngine(cfg)
			if got := eng.SupportsPreview(); got != tt.want {
				t.Fatalf("SupportsPreview() = %v, want %v", got, tt.want)
			}
		})
	}
}

type stubSense struct {
	calls  int
	closed bool
}

func (s *stubSense) Transcribe(_ []float32) (string, error) { s.calls++; return "快速", nil }
func (s *stubSense) Close()                                 { s.closed = true }

type stubQwen struct {
	words  string
	closed bool
	output string
}

func (q *stubQwen) Transcribe(_ []float32, words string) (string, error) {
	q.words = words
	return q.output, nil
}

func (q *stubQwen) Close() { q.closed = true }

func TestFinalSelection(t *testing.T) {
	cfg := config.DefaultConfig()
	sv := &stubSense{}
	e := newSenseVoiceEngine(cfg)
	e.sense = sv
	run := func(want, model string) {
		t.Helper()
		sess, err := e.NewSession()
		if err != nil {
			t.Fatal(err)
		}
		defer sess.Close()
		out, err := sess.(*senseVoiceSession).finish([]float32{.25})
		if err != nil || out != want || sess.FinalModel() != model {
			t.Fatal(out, sess.FinalModel(), err)
		}
	}
	run("快速", "sensevoice")
	if e.qwen.current != nil {
		t.Fatal("fast loaded Qwen")
	}
	precise := *cfg
	precise.Mode = config.Accurate
	precise.Qwen.Hotwords = []string{"Redis", "协程"}
	q := &stubQwen{output: "准确"}
	e.qwen.open = func(string, int) (qwenDecoder, error) { return q, nil }
	e.Configure(&precise)
	run("准确", "qwen3_asr")
	if q.words != "Redis,协程" || sv.calls != 1 {
		t.Fatal(q.words, sv.calls)
	}
	empty := precise
	empty.Qwen.Hotwords = nil
	e.Configure(&empty)
	run("准确", "qwen3_asr")
	if q.words != "" || q.closed {
		t.Fatal("did not clear hotwords")
	}
	q.output = ""
	run("快速", "sensevoice")
	e.Configure(cfg)
	if !q.closed || sv.closed {
		t.Fatal("mode change closed wrong model")
	}
	e.Close()
	if !sv.closed {
		t.Fatal("SenseVoice not closed")
	}
}

func TestMissingModels(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.SenseVoice.ModelDir = t.TempDir()
	cfg.ResolveModelPaths()
	cfg.Mode = config.Accurate
	e := newSenseVoiceEngine(cfg)
	defer e.Close()
	if _, err := e.NewSession(); err == nil {
		t.Fatal("missing base")
	}
	e.sense = &stubSense{}
	s, err := e.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	text, _ := s.(*senseVoiceSession).finish([]float32{0})
	if text != "快速" {
		t.Fatal(text)
	}
}

// A high-precision session still previews exclusively via SenseVoice. Closing
// without Finish (cancel) must never enter Qwen, even with an in-flight preview.
func TestPreviewAndCancel(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Mode = config.Accurate
	cfg.SenseVoice.PreviewIntervalMs = 2
	cfg.Qwen.Hotwords = []string{"API"}
	e := newSenseVoiceEngine(cfg)
	sv := &stubSense{}
	q := &stubQwen{}
	e.sense = sv
	e.qwen.open = func(string, int) (qwenDecoder, error) { return q, nil }
	sess, err := e.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	sess.FeedAudio([]float32{1, 2, 3})
	end := time.Now().Add(time.Second)
	for sess.PartialText() == "" && time.Now().Before(end) {
		time.Sleep(time.Millisecond)
	}
	sess.Close()
	sess.Close()
	if sess.PartialText() != "快速" || sv.calls == 0 || q.words != "" {
		t.Fatal("preview routing")
	}
	e.Close()
}

func TestQwenOnlyLivesDuringRecordingBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := config.DefaultConfig()
		cfg.Mode = config.Accurate
		cfg.SenseVoice.PreviewIntervalMs = 0
		e := newSenseVoiceEngine(cfg)
		e.sense = &stubSense{}
		defer e.Close()
		first := &stubQwen{output: "first"}
		second := &stubQwen{output: "second"}
		started := make(chan struct{})
		loaded := make(chan struct{})
		count := 0
		e.qwen.open = func(string, int) (qwenDecoder, error) {
			count++
			if count == 1 {
				close(started)
				<-loaded
				return first, nil
			}
			return second, nil
		}
		if err := e.Preload(); err != nil || e.qwen.current != nil {
			t.Fatal("unexpected eager load", err)
		}
		start := func() *senseVoiceSession {
			s, err := e.NewSession()
			if err != nil {
				t.Fatal(err)
			}
			return s.(*senseVoiceSession)
		}
		a := start()
		<-started
		a.Close() // cancellation must not wait for native initialization
		b := start()
		close(loaded)
		if text, err := b.finish([]float32{1}); err != nil || text != "first" {
			t.Fatal(text, err)
		}
		b.Close()
		time.Sleep(qwenIdleTimeout - time.Second)
		c := start()
		time.Sleep(qwenIdleTimeout + time.Second)
		synctest.Wait()
		if first.closed || count != 1 {
			t.Fatal("expired during recording or duplicate load")
		}
		c.Close()
		time.Sleep(qwenIdleTimeout + time.Millisecond)
		synctest.Wait()
		if !first.closed || e.qwen.current != nil {
			t.Fatal("retained Qwen after idle deadline")
		}
		d := start()
		if text, err := d.finish([]float32{1}); err != nil || text != "second" || count != 2 {
			t.Fatal(text, err, count)
		}
		d.Close()
		e.Close()
		if !second.closed {
			t.Fatal("shutdown left a live decoder")
		}
	})
}

func TestQwenRetriesAfterFailure(t *testing.T) {
	var cache qwenCache
	defer cache.close()
	attempts := 0
	cache.open = func(string, int) (qwenDecoder, error) {
		attempts++
		if attempts == 1 {
			return nil, errors.New("missing")
		}
		return &stubQwen{output: "ok"}, nil
	}
	q := cache.acquire("", 4)
	if _, err := q.transcribe(nil, ""); err == nil {
		t.Fatal("unexpected success")
	}
	q.release()
	q = cache.acquire("", 4)
	if text, err := q.transcribe(nil, ""); err != nil || text != "ok" {
		t.Fatal(text, err)
	}
	q.release()
}
