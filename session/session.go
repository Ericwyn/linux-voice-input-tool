// Package session provides a reusable recording/recognition/paste controller
// shared by both the resident daemon (SenseVoice kept resident) and
// the standalone one-shot process (models loaded on demand). It is agnostic to
// the recognition engine, delegating all recognition work to engine.Engine and
// engine.Session.
package session

import (
	"errors"
	"log"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"linux-voice-input/audio"
	"linux-voice-input/config"
	"linux-voice-input/corrector"
	"linux-voice-input/engine"
	"linux-voice-input/input"
	"linux-voice-input/notify"
	"linux-voice-input/stats"
)

// minRecordingDuration guards against accidental double-taps: recordings
// shorter than this are ignored (not transcribed, not pasted).
const minRecordingDuration = time.Second

// toggleDebounce ignores toggle calls that arrive closer together than this.
// X11 keyboard auto-repeat emits KeyPress events roughly every 30-70ms while a
// key is held; without debouncing, a single hotkey press would rapidly fire
// start/stop/start/stop. A human tapping the key twice is always far slower.
const toggleDebounce = 400 * time.Millisecond

// previewNotifyInterval is the minimum gap between live preview notifications
// during recording. Each notification is a D-Bus call to the notification
// server, so updating on every audio frame would overwhelm the session bus.
const previewNotifyInterval = 300 * time.Millisecond

type statisticsTracker interface {
	Enabled() bool
	SetEnabled(bool)
	Record(stats.Event)
	Flush() error
	Close() error
}

type pasteTextFunc func(text string, restoreClipboard bool, targetWindow string) (input.PasteResult, error)

type transcriptionResult struct {
	RawText           string
	Text              string
	AppliedStrategies []string
}

// Controller owns the recording lifecycle and drives the recognition engine.
// All public methods are safe for concurrent use.
type Controller struct {
	mu  sync.Mutex
	cfg *config.Config

	// engine is the recognition strategy selected by config. It may be nil if
	// the configured engine name is unknown; the recording path guards for it.
	engine engine.Engine
	// Keep preloading after a reload, even if the original model was missing.
	preloaded bool

	// The lifetime includes Stop/Cancel teardown, not just microphone capture.
	active     chan struct{}
	pending    *config.Config
	closed     bool
	dictionary *corrector.Corrector
	// statistics owns the opt-in asynchronous daily-file writer. pasteText is a
	// narrow dependency seam that keeps the success-only recording boundary
	// testable without invoking the X11 clipboard/xdotool integration.
	statistics statisticsTracker
	pasteText  pasteTextFunc

	// Active recording session state.
	recording bool
	recorder  *audio.Recorder

	// activeSession is the recognition session for the current recording,
	// non-nil only while recording.
	activeSession engine.Session
	// feedDone is closed when the audio-feeding goroutine drains the recorder's
	// stream after recording stops.
	feedDone chan struct{}

	startTime    time.Time
	targetWindow string

	// lock is the system-wide recording lock held for the current session,
	// preventing any other process from recording concurrently.
	lock *recordLock

	// lastToggle records when Toggle last acted, used to debounce X11
	// keyboard auto-repeat.
	lastToggle time.Time

	onStateChange func(recording bool)
}

// New creates a controller and builds the recognition engine from config
// without preloading any heavy resources. Suitable for the standalone one-shot
// process where models are loaded lazily per session. An unknown engine name
// is logged and leaves the engine nil; recording will then report an init
// failure rather than crashing.
func New(cfg *config.Config) *Controller {
	c := &Controller{
		cfg:        cfg,
		statistics: stats.NewTracker(config.StatsDir(), cfg.Statistics.Enabled),
		pasteText:  input.PasteText,
	}
	eng, err := engine.New(cfg)
	if err != nil {
		log.Printf("Engine init failed: %v", err)
	}
	c.engine = eng
	c.dictionary = corrector.New(cfg.Dictionary)
	return c
}

func (c *Controller) StatisticsEnabled() bool {
	c.mu.Lock()
	tracker := c.statistics
	c.mu.Unlock()
	return tracker != nil && tracker.Enabled()
}

// SetStatisticsEnabled pauses or resumes collection without deleting any
// existing daily files.
func (c *Controller) SetStatisticsEnabled(enabled bool) {
	c.mu.Lock()
	c.cfg.Statistics.Enabled = enabled
	tracker := c.statistics
	c.mu.Unlock()
	if tracker != nil {
		tracker.SetEnabled(enabled)
	}
}

// FlushStatistics waits for events already queued by this controller. It is
// intended for interactive reads and orderly shutdown, not the paste path.
func (c *Controller) FlushStatistics() error {
	c.mu.Lock()
	tracker := c.statistics
	c.mu.Unlock()
	if tracker == nil {
		return nil
	}
	return tracker.Flush()
}

// Preload keeps SenseVoice ready for previews. Qwen is loaded asynchronously
// only when starting a high-accuracy recording.
func (c *Controller) Preload() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.engine == nil {
		return nil
	}
	c.preloaded = true
	return c.engine.Preload()
}

// SetOnStateChange registers a callback invoked whenever the recording state
// changes, used by the tray to update its status item.
func (c *Controller) SetOnStateChange(fn func(recording bool)) {
	c.mu.Lock()
	c.onStateChange = fn
	c.mu.Unlock()
}

// IsRecording reports whether a recording session is currently active.
func (c *Controller) IsRecording() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.recording
}

func (c *Controller) notifyStateChange(recording bool) {
	c.mu.Lock()
	fn := c.onStateChange
	c.mu.Unlock()
	if fn != nil {
		fn(recording)
	}
}

// Toggle starts recording when idle, or stops and transcribes when recording.
// Calls arriving within toggleDebounce of the previous accepted toggle are
// ignored to filter out X11 keyboard auto-repeat.
func (c *Controller) Toggle() {
	c.mu.Lock()
	now := time.Now()
	if now.Sub(c.lastToggle) < toggleDebounce {
		c.mu.Unlock()
		return
	}
	c.lastToggle = now
	recording := c.recording
	c.mu.Unlock()

	if recording {
		c.StopAndTranscribe()
	} else {
		if err := c.StartRecording(); err != nil {
			log.Printf("Start recording failed: %v", err)
		}
	}

	// Re-stamp after the (possibly long) transcription completes. The hotkey
	// callback runs synchronously on the X event loop, so any auto-repeat
	// KeyPress events that arrived while transcribing are queued and delivered
	// now; re-stamping keeps them inside the debounce window so they do not
	// spuriously start a new recording.
	c.mu.Lock()
	c.lastToggle = time.Now()
	c.mu.Unlock()
}

// StartRecording begins a new recording session.
func (c *Controller) StartRecording() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.recording {
		return nil
	}

	// Acquire the system-wide recording lock so no other process (another
	// daemon, or a standalone one-shot invocation) can record concurrently.
	if c.closed || c.active != nil {
		return errors.New("录音控制器正忙或已关闭")
	}
	if c.engine == nil {
		return errors.New("识别引擎不可用")
	}
	lock, err := acquireRecordLock()
	if err != nil {
		notify.FinalIf(c.cfg.Notifications.RecordStartFailed, "语音输入", "已有录音进行中")
		return err
	}

	c.targetWindow = input.GetActiveWindow()
	log.Printf("Target window: %s", c.targetWindow)

	recorder := audio.NewRecorder(c.cfg.Audio.SampleRate)
	if err := recorder.Start(); err != nil {
		lock.release()
		notify.FinalIf(c.cfg.Notifications.RecordStartFailed, "语音输入", "录音启动失败")
		return err
	}

	started := time.Now()
	sess, err := c.engine.NewSession()
	if err != nil {
		_ = recorder.Stop()
		lock.release()
		notify.FinalIf(c.cfg.Notifications.TranscribeFailed, "语音输入", "识别引擎初始化失败："+err.Error())
		return err
	}
	c.lock = lock
	c.recorder = recorder
	c.recording = true
	c.active = make(chan struct{})
	c.startTime = started
	notify.If(c.cfg.Notifications.Start, "语音输入", "录音中", false)
	c.activeSession = sess
	c.startFeedLoop(recorder, sess)
	log.Println("Recording started")
	go c.notifyStateChange(true)
	return nil
}

// startFeedLoop launches the goroutine that feeds recorded audio frames to the
// session and, for engines that support it, emits throttled live-preview
// notifications. Caller must hold c.mu.
func (c *Controller) startFeedLoop(recorder *audio.Recorder, session engine.Session) {
	done := make(chan struct{})
	c.feedDone = done

	supportsPreview := c.engine.SupportsPreview()
	notificationsStart := c.cfg.Notifications.Start
	audioStream := recorder.AudioStream

	go func() {
		defer close(done)
		// Throttle preview notifications: each notify.Persistent is a D-Bus call
		// to the notification server, so firing it on every ~64ms audio frame
		// would swamp the session bus. Only update when the text changed and at
		// most every previewNotifyInterval.
		var lastPreview string
		var lastNotifyTime time.Time
		for samples := range audioStream {
			session.FeedAudio(samples)
			if !notificationsStart || !supportsPreview {
				continue
			}
			partial := session.PartialText()
			now := time.Now()
			if partial != "" && partial != lastPreview &&
				now.Sub(lastNotifyTime) >= previewNotifyInterval {
				notify.Persistent("语音输入", "录音中: "+partial)
				lastPreview = partial
				lastNotifyTime = now
			}
		}
	}()
}

// StopAndTranscribe stops the active recording, runs recognition, and pastes
// the result into the previously focused window.
func (c *Controller) StopAndTranscribe() {
	c.mu.Lock()
	if !c.recording {
		c.mu.Unlock()
		return
	}

	recorder := c.recorder
	activeSession := c.activeSession
	feedDone := c.feedDone
	startTime := c.startTime
	targetWindow := c.targetWindow
	lock := c.lock
	stopTime := time.Now()
	notifications := c.cfg.Notifications
	restoreClipboard := c.cfg.RestoreClipboard
	pasteText := c.pasteText
	statisticsTracker := c.statistics

	c.recording = false
	c.recorder = nil
	c.activeSession = nil
	c.feedDone = nil
	c.lock = nil
	c.mu.Unlock()

	defer c.endSession()
	go c.notifyStateChange(false)

	// Finally-style guarantee: whichever path ends this recording — success,
	// any error return, or even a panic — the resident (never-expiring) live
	// preview bubble is torn down so it can never linger on screen. It is a
	// no-op once a result/error notification has already replaced the preview,
	// so it only fires when nothing else closed it (notably the silent success
	// path below, which shows no result notification of its own).
	defer notify.EndPreview()

	defer func() {
		if activeSession != nil {
			activeSession.Close()
		}
		// Release the system-wide recording lock only after transcription
		// finishes, so a queued toggle cannot start a new recording mid-flight.
		lock.release()
	}()

	// Stop closes the input even on device errors. Drain it before releasing
	// the session or allowing a queued configuration to replace the models.
	stopErr := recorder.Stop()
	if feedDone != nil {
		<-feedDone
	}
	if stopErr != nil {
		notify.FinalIf(notifications.RecordStopFailed, "语音输入", "录音停止失败")
		log.Printf("Stop recording failed: %v", stopErr)
		return
	}

	recordingDuration := stopTime.Sub(startTime)
	log.Printf("Recording stopped, duration: %.3fs", recordingDuration.Seconds())

	if recordingDuration < minRecordingDuration {
		log.Printf("Recording ignored, shorter than %.3fs", minRecordingDuration.Seconds())
		notify.FinalIf(notifications.Ignored, "语音输入", "录音过短，已忽略")
		return
	}

	transcription := c.transcribe(recorder, activeSession)

	if transcription.Text == "" {
		notify.FinalIf(notifications.EmptyResult, "语音输入", "未识别到内容")
		log.Println("Empty transcription result")
		return
	}

	engineName := activeSession.FinalModel()
	if c.cfg.Mode == config.Accurate && engineName == "sensevoice" {
		notify.NotifyAux("语音输入", "本次已回退至 SenseVoice，请检查高精度模型", true)
	}
	pasteResult, err := pasteAndRecordStatistics(
		pasteText,
		transcription,
		restoreClipboard,
		targetWindow,
		statisticsTracker,
		engineName,
		startTime,
		recordingDuration,
	)
	if err != nil {
		notify.FinalIf(notifications.PasteFailed, "语音输入", "粘贴失败")
		log.Printf("Paste failed: %v", err)
		return
	}
	if pasteResult.ClipboardRestoreError != nil {
		notify.FinalIf(notifications.PasteFailed, "语音输入", "文字已输入，但剪贴板恢复失败")
		log.Printf("Text was pasted, but clipboard restore failed: %v", pasteResult.ClipboardRestoreError)
		return
	}

	// On success the preview already showed the text and it is now in the input
	// box, so tear the preview down silently; engines without a preview still
	// get a confirmation notification when enabled.
	notify.FinalSuccess(notifications.Success, "语音输入", "已输入："+transcription.Text)
	log.Println("Done")
}

// pasteAndRecordStatistics makes the success boundary explicit: a statistics
// event is queued only after the target-window paste succeeds.
func pasteAndRecordStatistics(
	pasteText pasteTextFunc,
	transcription transcriptionResult,
	restoreClipboard bool,
	targetWindow string,
	tracker statisticsTracker,
	engineName string,
	startTime time.Time,
	recordingDuration time.Duration,
) (input.PasteResult, error) {
	if pasteText == nil {
		pasteText = input.PasteText
	}
	pasteResult, err := pasteText(transcription.Text, restoreClipboard, targetWindow)
	if err != nil {
		return input.PasteResult{}, err
	}
	if tracker != nil {
		tracker.Record(stats.NewEvent(
			pasteResult.InsertedAt,
			engineName,
			transcription.RawText,
			transcription.Text,
			recordingDuration,
			pasteResult.InsertedAt.Sub(startTime),
			transcription.AppliedStrategies,
		))
	}
	return pasteResult, nil
}

// Cancel aborts the active recording without transcribing or pasting: it stops
// the recorder, drains and closes the recognition session, releases the
// system-wide recording lock, and tears down the live-preview bubble silently
// (no result/error notification). It mirrors StopAndTranscribe's teardown so no
// resource leaks, but deliberately skips recognition and paste. It is a no-op
// when no recording is in progress, and is safe to call from the tray or from a
// notification "取消" action.
func (c *Controller) Cancel() {
	c.mu.Lock()
	if !c.recording {
		c.mu.Unlock()
		return
	}

	recorder := c.recorder
	activeSession := c.activeSession
	feedDone := c.feedDone
	lock := c.lock

	c.recording = false
	c.recorder = nil
	c.activeSession = nil
	c.feedDone = nil
	c.lock = nil
	c.mu.Unlock()

	defer c.endSession()
	go c.notifyStateChange(false)

	// The last queued frame may still update the preview until feedDone.
	defer notify.EndPreview()

	if err := recorder.Stop(); err != nil {
		log.Printf("Cancel: stop recording failed: %v", err)
	}
	// Drain the feeding goroutine before closing the session so the closed
	// audio stream is fully consumed and Close is safe.
	if feedDone != nil {
		<-feedDone
	}
	if activeSession != nil {
		activeSession.Close()
	}
	lock.release()

	log.Println("Recording cancelled")
}

// transcribe drives the session to produce the final text. For engines without
// live preview it emits a "recognizing" notification first,
// since there was no preview during recording. A recognition error is reported
// once here and yields empty text.
func (c *Controller) transcribe(recorder *audio.Recorder, activeSession engine.Session) transcriptionResult {
	if activeSession == nil {
		return transcriptionResult{}
	}

	if c.engine != nil && !c.engine.SupportsPreview() {
		notify.If(c.cfg.Notifications.Start, "语音输入", "识别中", false)
	}

	text, err := activeSession.Finish(recorder)
	if err != nil {
		notify.FinalIf(c.cfg.Notifications.TranscribeFailed, "语音输入", "识别失败")
		log.Printf("Transcription failed: %v", err)
		return transcriptionResult{}
	}

	return c.finalize(text, activeSession.FinalModel())
}

// FinalText gives --test the same final output as a real recording without
// creating another engine, opening the clipboard or recording statistics.
func FinalText(cfg *config.Config, text, model string) string {
	c := Controller{cfg: cfg, dictionary: corrector.New(cfg.Dictionary)}
	return c.finalize(text, model).Text
}

func (c *Controller) finalize(text, model string) transcriptionResult {
	finalText := c.dictionary.Correct(text)
	var applied []string
	if finalText != text {
		applied = []string{"dictionary"}
	}
	if c.cfg.RemoveTrailingSymbols {
		protected := c.cfg.Replacements.ProtectedSources()
		if model == "qwen3_asr" {
			protected = slices.Concat(protected, c.cfg.Qwen.Hotwords)
		}
		trimmed := stripTrailingSymbols(finalText, protected...)
		// Keep the percent sign in both 25%。 and 二十五%。 before conversion.
		if n := len(trimmed); c.cfg.ConvertChineseNumbers && n < len(finalText) {
			if r, size := utf8.DecodeRuneInString(finalText[n:]); strings.ContainsRune("%％‰‱", r) && corrector.EndsInNumeral(trimmed) {
				trimmed = finalText[:n+size]
			}
		}
		finalText = trimmed
	}
	// Repair misheard digits before parsing the entire number or IP address.
	if replaced := c.cfg.Replacements.Apply(finalText); replaced != finalText {
		finalText = replaced
		applied = append(applied, "replacement")
	}
	if c.cfg.ConvertChineseNumbers {
		if converted := corrector.ConvertChineseNumbers(finalText); converted != finalText {
			finalText = converted
			applied = append(applied, "numbers")
		}
	}
	return transcriptionResult{RawText: text, Text: finalText, AppliedStrategies: applied}
}

// Trim punctuation without turning an already recognized hotword like C++
// into C. Only retain a suffix present in the original text; never insert it.
func stripTrailingSymbols(text string, protected ...string) string {
	isSymbol := func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }
	plain := strings.TrimRightFunc(text, isSymbol)
	end := len(plain)
	for _, word := range protected {
		stem := strings.TrimRightFunc(word, isSymbol)
		suffix := word[len(stem):]
		if stem == "" || suffix == "" || len(stem) > len(plain) {
			continue
		}
		if strings.EqualFold(plain[len(plain)-len(stem):], stem) && strings.HasPrefix(text[len(plain):], suffix) {
			end = max(end, len(plain)+len(suffix))
		}
	}
	return text[:end]
}

// Reload is deferred through paste and cancellation. Never close an ONNX
// session currently used by the preview worker or the final recognizer.
func (c *Controller) Reload(cfg *config.Config) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("控制器已关闭")
	}
	if c.active != nil {
		c.pending = cfg
		return nil
	}
	return c.applyLocked(cfg)
}

func (c *Controller) applyLocked(cfg *config.Config) error {
	c.cfg = cfg
	c.dictionary = corrector.New(cfg.Dictionary)
	if c.statistics != nil {
		c.statistics.SetEnabled(cfg.Statistics.Enabled)
	}
	if c.engine == nil {
		e, err := engine.New(cfg)
		if err != nil {
			return err
		}
		c.engine = e
	} else {
		c.engine.Configure(cfg)
	}
	if c.preloaded {
		return c.engine.Preload()
	}
	return nil
}

func (c *Controller) endSession() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active != nil {
		close(c.active)
		c.active = nil
	}
	if p := c.pending; p != nil && !c.closed {
		c.pending = nil
		if err := c.applyLocked(p); err != nil {
			log.Printf("延迟重载: %v", err)
		}
	}
}

// Close drains the active pipeline before releasing the native models.
func (c *Controller) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	active := c.active
	c.mu.Unlock()
	c.Cancel()
	if active != nil {
		<-active
	}
	c.mu.Lock()
	if c.engine != nil {
		c.engine.Close()
	}
	if c.statistics != nil {
		if err := c.statistics.Close(); err != nil {
			log.Printf("Statistics close failed: %v", err)
		}
		c.statistics = nil
	}
	c.preloaded = false
	c.mu.Unlock()

	// A standalone --record process exits immediately after pasting. Hand the
	// selection to the desktop clipboard manager first so the restored image or
	// other multi-format content remains available after this process exits.
	if err := input.PersistClipboard(); err != nil {
		log.Printf("Clipboard persistence on shutdown failed: %v", err)
	}
}
