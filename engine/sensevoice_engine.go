package engine

import (
	"log"
	"strings"
	"sync"
	"time"

	"linux-voice-input/api"
	"linux-voice-input/audio"
	"linux-voice-input/config"
)

type senseDecoder interface {
	Transcribe([]float32) (string, error)
	Close()
}

type qwenDecoder interface {
	Transcribe([]float32, string) (string, error)
	Close()
}

type senseVoiceEngine struct {
	cfg   *config.Config
	sense senseDecoder
	qwen  qwenCache
}

func newSenseVoiceEngine(cfg *config.Config) *senseVoiceEngine { return &senseVoiceEngine{cfg: cfg} }
func (e *senseVoiceEngine) SupportsPreview() bool              { return e.cfg.SenseVoice.PreviewIntervalMs > 0 }

// Called with no live session. Changing only preferences or hotwords is cheap.
func (e *senseVoiceEngine) Configure(c *config.Config) {
	old, s := e.cfg.SenseVoice, c.SenseVoice
	if e.sense != nil && (old.Model != s.Model || old.Tokens != s.Tokens || old.NumThreads != s.NumThreads || old.Language != s.Language || old.UseITN != s.UseITN) {
		e.sense.Close()
		e.sense = nil
	}
	if c.Mode != config.Accurate || old.ModelDir != s.ModelDir || e.cfg.Qwen.NumThreads != c.Qwen.NumThreads {
		e.qwen.close()
	}
	e.cfg = c
}

func (e *senseVoiceEngine) Preload() error {
	if e.sense == nil {
		r, err := api.NewSenseVoiceRecognizer(e.cfg.SenseVoice)
		if err != nil {
			return err
		}
		e.sense = r
	}
	return nil
}

func (e *senseVoiceEngine) NewSession() (Session, error) {
	if err := e.Preload(); err != nil {
		return nil, err
	}
	s := &senseVoiceSession{
		recognizer:         e.sense,
		previewInterval:    time.Duration(e.cfg.SenseVoice.PreviewIntervalMs) * time.Millisecond,
		previewMaxInterval: time.Duration(e.cfg.SenseVoice.PreviewMaxIntervalMs) * time.Millisecond,
		previewBackoff:     e.cfg.SenseVoice.PreviewBackoffFactor,
	}
	if e.cfg.Mode == config.Accurate {
		s.qwen = e.qwen.acquire(e.cfg.ModelBaseDir(), e.cfg.Qwen.NumThreads)
		s.hotwords = strings.Join(e.cfg.Qwen.Hotwords, ",")
	}
	s.start()
	return s, nil
}

func (e *senseVoiceEngine) Close() {
	if e.sense != nil {
		e.sense.Close()
		e.sense = nil
	}
	e.qwen.close()
}

type senseVoiceSession struct {
	recognizer senseDecoder
	qwen       *qwenLoad
	hotwords   string
	usedQwen   bool
	// previewInterval is the base/floor cadence between preview re-runs.
	previewInterval time.Duration
	// previewMaxInterval caps the adaptive cadence; <= 0 means no ceiling.
	previewMaxInterval time.Duration
	// previewBackoff multiplies the last re-run's duration to decide the idle
	// gap before the next one; <= 0 falls back to 1.0.
	previewBackoff float64

	mu      sync.Mutex
	buffer  []float32 // audio accumulated so far (appended by FeedAudio)
	preview string    // most recent preview text, read cheaply by PartialText

	stopCh chan struct{}
	doneCh chan struct{}
}

// start launches the background preview loop when preview is enabled and a
// recognizer is available. With no recognizer or a non-positive interval it
// does nothing, leaving the session in a preview-less mode.
func (s *senseVoiceSession) start() {
	if s.recognizer == nil || s.previewInterval <= 0 {
		return
	}
	s.stopCh = make(chan struct{})
	s.doneCh = make(chan struct{})
	go s.previewLoop()
}

// FeedAudio appends one frame to the accumulated buffer. It is intentionally
// cheap (no recognition): the background loop does the heavy work.
func (s *senseVoiceSession) FeedAudio(samples []float32) {
	if s.previewInterval <= 0 || s.recognizer == nil {
		return
	}
	s.mu.Lock()
	s.buffer = append(s.buffer, samples...)
	s.mu.Unlock()
}

// PartialText returns the cached preview text. It never triggers recognition,
// so the controller can poll it on every audio frame without cost.
func (s *senseVoiceSession) PartialText() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.preview
}

// previewLoop snapshots the accumulated audio, re-recognizes it, and caches the
// result for PartialText, then schedules the next re-run adaptively. Because
// SenseVoice is non-streaming, each re-run processes the whole accumulated
// buffer, so its cost grows with recording length. Rather than firing on a
// fixed interval (which, once a single re-run exceeds the interval, would run
// re-runs back-to-back and peg the CPU), the loop waits after each re-run in
// proportion to how long that re-run took. This keeps the CPU duty cycle
// bounded (~50% at backoff 1.0) so the rest of the system stays responsive on
// long recordings. The loop exits when stopCh is closed.
func (s *senseVoiceSession) previewLoop() {
	defer close(s.doneCh)

	// First re-run uses the base interval; subsequent delays adapt to measured
	// re-run durations.
	timer := time.NewTimer(s.previewInterval)
	defer timer.Stop()

	for {
		select {
		case <-s.stopCh:
			return
		case <-timer.C:
			s.mu.Lock()
			if len(s.buffer) == 0 {
				// Nothing recorded yet; re-check after the base interval.
				s.mu.Unlock()
				timer.Reset(s.previewInterval)
				continue
			}
			snapshot := make([]float32, len(s.buffer))
			copy(snapshot, s.buffer)
			s.mu.Unlock()

			start := time.Now()
			text, err := s.recognizer.Transcribe(snapshot)
			elapsed := time.Since(start)

			if err == nil && text != "" {
				s.mu.Lock()
				s.preview = text
				s.mu.Unlock()
			}

			if err != nil {
				log.Printf("SenseVoice preview error: %v", err)
			} else {
				log.Printf("SenseVoice preview in %dms", elapsed.Milliseconds())
			}

			timer.Reset(s.nextPreviewDelay(elapsed))
		}
	}
}

// nextPreviewDelay computes how long to idle before the next preview re-run,
// based on how long the last re-run took. The gap is lastRun * backoff, floored
// at previewInterval and capped at previewMaxInterval. This leaves the CPU idle
// for roughly as long as the re-run was busy, so a lengthening re-run on a long
// recording stretches the cadence instead of saturating the core.
func (s *senseVoiceSession) nextPreviewDelay(lastRun time.Duration) time.Duration {
	backoff := s.previewBackoff
	if backoff <= 0 {
		backoff = 1.0
	}
	delay := time.Duration(float64(lastRun) * backoff)
	if delay < s.previewInterval {
		delay = s.previewInterval
	}
	if s.previewMaxInterval > 0 && delay > s.previewMaxInterval {
		delay = s.previewMaxInterval
	}
	return delay
}

// Finish waits for an in-flight preview before starting the single final pass.
func (s *senseVoiceSession) Finish(r *audio.Recorder) (string, error) {
	return s.finish(r.GetSamplesFloat32())
}

func (s *senseVoiceSession) finish(samples []float32) (string, error) {
	s.stopPreview()
	start := time.Now()
	defer func() { log.Printf("%s final: %dms", s.FinalModel(), time.Since(start).Milliseconds()) }()
	if s.qwen != nil {
		text, err := s.qwen.transcribe(samples, s.hotwords)
		if err == nil && strings.TrimSpace(text) != "" {
			s.usedQwen = true
			return text, nil
		}
		log.Printf("Qwen3-ASR 无可用结果，回退 SenseVoice: %v", err)
	}
	return s.recognizer.Transcribe(samples)
}

func (s *senseVoiceSession) FinalModel() string {
	if s.usedQwen {
		return "qwen3_asr"
	}
	return "sensevoice"
}

func (s *senseVoiceSession) Close() {
	s.stopPreview()
	if s.qwen != nil {
		s.qwen.release()
		s.qwen = nil
	}
}

// stopPreview signals the preview loop to exit and waits for it, ensuring no
// background re-run touches the recognizer after this returns. Safe to call
// multiple times.
func (s *senseVoiceSession) stopPreview() {
	if s.stopCh == nil {
		return
	}
	close(s.stopCh)
	<-s.doneCh
	s.stopCh = nil
}
