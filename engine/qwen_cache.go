package engine

import (
	"log"
	"sync"
	"time"

	"linux-voice-input/api"
)

const qwenIdleTimeout = 10 * time.Second

// Only the session controller starts/closes sessions or applies settings.
// The timer is the one other owner of the cache, synchronized by mu.
type qwenCache struct {
	mu      sync.Mutex
	current *qwenLoad
	idle    *time.Timer
	open    func(string, int) (qwenDecoder, error)
}

// The loader publishes model and err by closing ready. Starting a recording
// never waits for initialization; only the final pass needs the decoder.
type qwenLoad struct {
	cache *qwenCache
	ready chan struct{}
	model qwenDecoder
	err   error
}

func (c *qwenCache) acquire(base string, threads int) *qwenLoad {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopTimerLocked()
	if q := c.current; q != nil {
		select {
		case <-q.ready:
			if q.err == nil {
				return q
			}
			// A missing file may have been downloaded since the last attempt.
		default:
			return q // previous recording was cancelled while loading
		}
	}
	q := &qwenLoad{cache: c, ready: make(chan struct{})}
	c.current = q
	open := c.open
	if open == nil {
		open = func(dir string, n int) (qwenDecoder, error) { return api.NewQwenRecognizer(dir, n) }
	}
	go func() {
		start := time.Now()
		q.model, q.err = open(base, threads)
		close(q.ready)
		if q.err == nil {
			log.Printf("Qwen3-ASR loaded in %dms", time.Since(start).Milliseconds())
		}
	}()
	return q
}

func (q *qwenLoad) transcribe(samples []float32, words string) (string, error) {
	<-q.ready
	if q.err != nil {
		return "", q.err
	}
	return q.model.Transcribe(samples, words)
}

func (q *qwenLoad) release() {
	c := q.cache
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.current != q || c.idle != nil {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(qwenIdleTimeout, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		// Stop cannot revoke an already queued callback. A later session
		// may even have borrowed and returned the very same model by now.
		if c.idle == timer {
			c.idle = nil
			c.dropLocked()
		}
	})
	c.idle = timer
}

func (c *qwenCache) stopTimerLocked() {
	if c.idle != nil {
		c.idle.Stop()
		c.idle = nil
	}
}

func (c *qwenCache) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopTimerLocked()
	c.dropLocked()
}

func (c *qwenCache) dropLocked() {
	if q := c.current; q != nil {
		c.current = nil
		// Do not overlap teardown with another gigabyte-sized allocation.
		<-q.ready
		if q.err == nil {
			q.model.Close()
			log.Print("Qwen3-ASR released")
		}
	}
}
