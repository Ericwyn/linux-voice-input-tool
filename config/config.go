package config

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"

	"gopkg.in/yaml.v3"

	"linux-voice-input/corrector"
	"linux-voice-input/models"
)

const (
	Fast            = "fast"
	Accurate        = "accurate"
	MaxHotwordBytes = 224
	MaxHotwords     = 48
)

type QwenConfig struct {
	NumThreads int      `yaml:"num_threads"`
	Hotwords   []string `yaml:"hotwords"`
}

type SenseVoiceConfig struct {
	// ModelDir is the shared root. Only derived paths refer to individual files.
	ModelDir string `yaml:"model_dir"`
	Model    string `yaml:"-"`
	Tokens   string `yaml:"-"`

	// Language is the recognition language: auto/zh/en/yue/ja/ko. "auto" lets
	// the model detect among Chinese/Cantonese/English/Japanese/Korean.
	Language string `yaml:"language"`
	// UseITN enables inverse text normalization, which also yields punctuation.
	UseITN     bool `yaml:"use_itn"`
	NumThreads int  `yaml:"num_threads"`

	// PreviewIntervalMs is the base period, in milliseconds, at which the
	// accumulated audio is re-recognized to produce a live preview. A value > 0
	// enables the pseudo-streaming preview; <= 0 disables it (recognition then
	// runs only once when recording stops). It is the floor of the adaptive
	// schedule: short recordings re-run at this cadence.
	PreviewIntervalMs int `yaml:"preview_interval_ms"`

	// PreviewMaxIntervalMs caps the adaptive preview cadence. Because SenseVoice
	// is non-streaming, each preview re-recognizes the whole accumulated buffer,
	// so a single re-run grows with recording length. To stop long recordings
	// from monopolizing the CPU, the next re-run is delayed in proportion to how
	// long the last one took (see PreviewBackoffFactor), but never beyond this
	// ceiling. <= 0 disables the ceiling.
	PreviewMaxIntervalMs int `yaml:"preview_max_interval_ms"`

	// PreviewBackoffFactor sets how much idle time to leave between preview
	// re-runs, as a multiple of the last re-run's duration: the wait before the
	// next re-run is lastRun * factor (floored at PreviewIntervalMs, capped at
	// PreviewMaxIntervalMs). A factor of 1.0 keeps the CPU duty cycle around 50%
	// for long recordings. <= 0 falls back to 1.0.
	PreviewBackoffFactor float64 `yaml:"preview_backoff_factor"`
}

type AudioConfig struct {
	SampleRate int `yaml:"sample_rate"`
}

// StatisticsConfig controls privacy-preserving local usage aggregation. The
// data directory is intentionally fixed under AppDir so configuration only
// needs an opt-in switch and historical files remain easy to find.
type StatisticsConfig struct {
	Enabled bool `yaml:"enabled"`
}

type NotificationsConfig struct {
	Start             bool `yaml:"start"`
	Success           bool `yaml:"success"`
	Ignored           bool `yaml:"ignored"`
	RecordStartFailed bool `yaml:"record_start_failed"`
	RecordStopFailed  bool `yaml:"record_stop_failed"`
	SaveFailed        bool `yaml:"save_failed"`
	TranscribeFailed  bool `yaml:"transcribe_failed"`
	EmptyResult       bool `yaml:"empty_result"`
	PasteFailed       bool `yaml:"paste_failed"`
}

type Config struct {
	Mode                  string                 `yaml:"mode"`
	SenseVoice            SenseVoiceConfig       `yaml:"sensevoice"`
	Qwen                  QwenConfig             `yaml:"qwen3_asr"`
	Audio                 AudioConfig            `yaml:"audio"`
	Notifications         NotificationsConfig    `yaml:"notifications"`
	Statistics            StatisticsConfig       `yaml:"statistics"`
	Dictionary            string                 `yaml:"dictionary,omitempty"`
	Replacements          corrector.Replacements `yaml:"replacements,omitempty"`
	ConvertChineseNumbers bool                   `yaml:"convert_chinese_numbers"`
	RestoreClipboard      bool                   `yaml:"restore_clipboard"`
	RemoveTrailingSymbols bool                   `yaml:"remove_trailing_symbols"`
	Hotkey                string                 `yaml:"hotkey"`
	HotkeyEnabled         bool                   `yaml:"hotkey_enabled"`
	revision              [32]byte
}

func DefaultModelDir() string { return filepath.Join(AppDir(), "models") }
func DefaultConfig() *Config {
	baseDir := DefaultModelDir()
	sensePaths := models.SenseVoicePathsFor(baseDir)
	return &Config{
		Mode: Fast,
		Qwen: QwenConfig{NumThreads: 4},
		SenseVoice: SenseVoiceConfig{
			ModelDir:             baseDir,
			Model:                sensePaths.Model,
			Tokens:               sensePaths.Tokens,
			Language:             "auto",
			UseITN:               true,
			NumThreads:           4,
			PreviewIntervalMs:    1000,
			PreviewMaxIntervalMs: 5000,
			PreviewBackoffFactor: 1.0,
		},
		Audio: AudioConfig{
			SampleRate: 16000,
		},
		Notifications: NotificationsConfig{
			Start:             true,
			Success:           true,
			Ignored:           true,
			RecordStartFailed: true,
			RecordStopFailed:  true,
			SaveFailed:        true,
			TranscribeFailed:  true,
			EmptyResult:       true,
			PasteFailed:       true,
		},
		RestoreClipboard:      true,
		RemoveTrailingSymbols: true,
		Hotkey:                "alt+shift+g",
		HotkeyEnabled:         true,
	}
}

func AppDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "linux-voice-input")
	}
	return filepath.Join(home, ".linux-voice-input")
}

// RuntimeLibDir returns the directory in which the sherpa-onnx native shared
// libraries should live for the binary to find them via its baked-in
// $ORIGIN/lib rpath: a `lib` subdirectory next to the executable. It falls back
// to a relative `lib` when the executable path cannot be determined. The CLI uses this when repairing the bundle.
func RuntimeLibDir() string {
	exePath, err := os.Executable()
	if err != nil {
		return "lib"
	}
	return filepath.Join(filepath.Dir(exePath), "lib")
}

func ConfigPath() string {
	return filepath.Join(AppDir(), "config.yaml")
}

// StatsDir returns the root containing YYYY/MM/DD.json aggregate files.
func StatsDir() string {
	return filepath.Join(AppDir(), "stats")
}

func legacyConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "linux-voice-input", "config.yaml")
}

func (c *Config) Models() []models.Model { return models.Required(c.Mode == Accurate) }
func (c *Config) ModelBaseDir() string {
	if c.SenseVoice.ModelDir == "" {
		return DefaultModelDir()
	}
	return c.SenseVoice.ModelDir
}

func (c *Config) ModeLabel() string {
	if c.Mode == Accurate {
		return "高精度"
	}
	return "快速"
}

func (c *Config) ResolveModelPaths() {
	s := &c.SenseVoice
	s.ModelDir = c.ModelBaseDir()
	paths := models.SenseVoicePathsFor(s.ModelDir)
	s.Model = paths.Model
	s.Tokens = paths.Tokens
}

func ParseHotwords(text string) ([]string, error) {
	var words []string
	seen := map[string]bool{}
	for _, word := range strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune("\n\r,，、;；", r) }) {
		word = strings.TrimSpace(word)
		key := strings.ToLower(word)
		if word == "" || seen[key] {
			continue
		}
		if len(word) > 64 || strings.IndexFunc(word, unicode.IsControl) != -1 || strings.Contains(word, "<|") {
			return nil, errors.New("每个热词最多 64 字节，不能含控制符或特殊标记")
		}
		words = append(words, word)
		seen[key] = true
	}
	// Bound even byte-level BPE in the 512-token decoder context.
	if len(words) > MaxHotwords || len(strings.Join(words, ",")) > MaxHotwordBytes {
		return nil, fmt.Errorf("最多 %d 个热词、合计 %d 字节（含分隔符）", MaxHotwords, MaxHotwordBytes)
	}
	return words, nil
}

func (c *Config) Validate() error {
	if c.Mode != Fast && c.Mode != Accurate {
		return fmt.Errorf("mode 必须为 fast 或 accurate")
	}
	if c.Audio.SampleRate != 16000 {
		return fmt.Errorf("仅支持 16000 Hz 录音")
	}
	if c.HotkeyEnabled && strings.TrimSpace(c.Hotkey) == "" {
		return errors.New("启用热键时必须指定快捷键")
	}
	s := &c.SenseVoice
	if s.ModelDir != "" && !filepath.IsAbs(s.ModelDir) {
		return errors.New("请填写模型根目录的绝对路径，或留空使用默认值")
	}
	if s.NumThreads < 1 || s.NumThreads > 128 || c.Qwen.NumThreads < 1 || c.Qwen.NumThreads > 128 {
		return errors.New("线程数范围为 1–128")
	}
	if s.PreviewIntervalMs < 0 || s.PreviewMaxIntervalMs < 0 || s.PreviewIntervalMs > 3600000 || s.PreviewMaxIntervalMs > 3600000 || s.PreviewBackoffFactor > 1000 || s.PreviewBackoffFactor < 0 || math.IsNaN(s.PreviewBackoffFactor) || math.IsInf(s.PreviewBackoffFactor, 0) {
		return errors.New("预览间隔限 0–3600000 毫秒，退避系数限 0–1000")
	}
	switch s.Language {
	case "auto", "zh", "en", "ja", "ko", "yue":
	default:
		return errors.New("SenseVoice 语种无效")
	}
	words, err := ParseHotwords(strings.Join(c.Qwen.Hotwords, "\n"))
	if err != nil {
		return err
	}
	c.Qwen.Hotwords = words
	c.ResolveModelPaths()
	return nil
}

func decode(raw []byte) (*Config, error) {
	c := DefaultConfig()
	if err := yaml.Unmarshal(raw, c); err != nil {
		return nil, err
	}
	var old struct {
		Mode  *string `yaml:"mode"`
		Sense struct {
			Dir string `yaml:"model_dir"`
		} `yaml:"sensevoice"`
		Sherpa struct {
			Dir string `yaml:"model_dir"`
		} `yaml:"sherpa"`
		Corrections struct {
			Enabled bool   `yaml:"enabled"`
			Dict    string `yaml:"dict_path"`
		} `yaml:"corrections"`
		Correction *string `yaml:"correction_mode"`
	}
	if err := yaml.Unmarshal(raw, &old); err != nil {
		return nil, err
	}
	if old.Mode == nil {
		if old.Sense.Dir == "" && old.Sherpa.Dir != "" {
			c.SenseVoice.ModelDir = old.Sherpa.Dir
		}
		if (old.Correction == nil && old.Corrections.Enabled) || (old.Correction != nil && (*old.Correction == "local" || *old.Correction == "combined")) {
			c.Dictionary = old.Corrections.Dict
			if c.Dictionary == "" {
				c.Dictionary = filepath.Join(AppDir(), "corrections.txt")
			}
		}
		if c.SenseVoice.ModelDir != "" && !filepath.IsAbs(c.SenseVoice.ModelDir) {
			dir, err := filepath.Abs(c.SenseVoice.ModelDir)
			if err != nil {
				return nil, err
			}
			c.SenseVoice.ModelDir = dir
		}
		c.Audio.SampleRate = 16000
		if c.SenseVoice.NumThreads <= 0 {
			c.SenseVoice.NumThreads = 4
		}
		if c.SenseVoice.Language == "" {
			c.SenseVoice.Language = "auto"
		}
		if c.SenseVoice.PreviewIntervalMs < 0 {
			c.SenseVoice.PreviewIntervalMs = 0
		}
	}
	c.revision = sha256.Sum256(raw)
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}

func Load() (*Config, error) {
	raw, err := os.ReadFile(ConfigPath())
	if err == nil {
		return decode(raw)
	}
	if !os.IsNotExist(err) {
		return nil, err
	}
	cfg := DefaultConfig()
	if raw, err = os.ReadFile(legacyConfigPath()); err == nil {
		cfg, err = decode(raw)
		if err != nil {
			return nil, err
		}
		cfg.revision = [32]byte{}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if err = Save(cfg); errors.Is(err, ErrChanged) {
		return Load()
	}
	return cfg, err
}

var ErrChanged = errors.New("配置已在别处修改，请重新载入再保存")

// Save serializes panel and tray edits. revision is deliberately not exported to YAML.
func Save(c *Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(AppDir(), 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(ConfigPath()+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	old, err := os.ReadFile(ConfigPath())
	var revision [32]byte
	if err == nil {
		revision = sha256.Sum256(old)
	} else if !os.IsNotExist(err) {
		return err
	}
	if c.revision != revision {
		return ErrChanged
	}
	if len(old) > 0 {
		var keys map[string]yaml.Node
		if err = yaml.Unmarshal(old, &keys); err != nil {
			return err
		}
		for _, k := range []string{"engine", "sherpa", "whisper", "api", "llm_correction", "corrections", "correction_mode"} {
			if _, ok := keys[k]; !ok {
				continue
			}
			path := ConfigPath() + ".pre-dual-mode"
			if _, err = os.Lstat(path); os.IsNotExist(err) {
				if err = atomicWrite(path, old); err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
			break
		}
	}
	b, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	if err = atomicWrite(ConfigPath(), b); err == nil {
		c.revision = sha256.Sum256(b)
	}
	return err
}

func atomicWrite(path string, data []byte) error {
	f, err := os.CreateTemp(AppDir(), ".config-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
