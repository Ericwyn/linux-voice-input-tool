// Package engine coordinates local preview and final recognition.
package engine

import (
	"fmt"

	"linux-voice-input/audio"
	"linux-voice-input/config"
)

// Controller serializes configuration changes with the lifetime of a Session.
type Engine interface {
	Preload() error
	NewSession() (Session, error)
	SupportsPreview() bool
	Configure(*config.Config)
	Close()
}

type Session interface {
	FeedAudio([]float32)
	PartialText() string
	Finish(*audio.Recorder) (string, error)
	FinalModel() string
	Close()
}

func New(c *config.Config) (Engine, error) {
	if c.Mode != config.Fast && c.Mode != config.Accurate {
		return nil, fmt.Errorf("未知识别模式 %q", c.Mode)
	}
	return newSenseVoiceEngine(c), nil
}
