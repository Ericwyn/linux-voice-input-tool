package audio

import (
	"errors"
	"testing"
)

type brokenStream struct {
	err    error
	closed bool
	onStop func()
}

func (s *brokenStream) Stop() error  { s.onStop(); return s.err }
func (s *brokenStream) Close() error { s.closed = true; return nil }

func TestStopOnDeviceError(t *testing.T) {
	r := NewRecorder(16000)
	s := &brokenStream{err: errors.New("device disconnected"), onStop: func() { r.capture([]int16{2}) }}
	r.stream, r.recording = s, true
	r.AudioStream = make(chan []float32, 1)
	r.capture([]int16{1})
	if err := r.Stop(); !errors.Is(err, s.err) || !s.closed {
		t.Fatal(err, s.closed)
	}
	if samples := r.GetSamplesFloat32(); len(samples) != 1 {
		t.Fatalf("late callback appended samples: %d", len(samples))
	}
	if _, ok := <-r.AudioStream; !ok {
		t.Fatal("lost queued frame")
	}
	select {
	case _, ok := <-r.AudioStream:
		if ok {
			t.Fatal("late callback delivered another frame")
		}
	default:
		t.Fatal("preview would block forever")
	}
}
