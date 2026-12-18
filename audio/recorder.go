package audio

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/gordonklaus/portaudio"
)

type captureStream interface {
	Stop() error
	Close() error
}

type Recorder struct {
	sampleRate  int
	streamMu    sync.Mutex // serializes Start/Stop, never needed by PortAudio callbacks
	stream      captureStream
	buffer      []int16
	mu          sync.Mutex
	recording   bool
	AudioStream chan []float32
}

func NewRecorder(sampleRate int) *Recorder {
	return &Recorder{sampleRate: sampleRate}
}

func Init() error {
	return portaudio.Initialize()
}

func Terminate() {
	portaudio.Terminate()
}

func int16ToFloat32(samples []int16) []float32 {
	result := make([]float32, len(samples))
	for i, sample := range samples {
		result[i] = float32(sample) / 32768.0
	}
	return result
}

func (r *Recorder) Start() error {
	r.streamMu.Lock()
	defer r.streamMu.Unlock()

	if r.stream != nil {
		return fmt.Errorf("already recording")
	}

	stream, err := portaudio.OpenDefaultStream(1, 0, float64(r.sampleRate), 1024, r.capture)
	if err != nil {
		return fmt.Errorf("open audio stream: %w", err)
	}
	r.mu.Lock()
	r.buffer = make([]int16, 0, r.sampleRate*60)
	r.AudioStream = make(chan []float32, 64)
	r.recording = true
	r.mu.Unlock()
	if err := stream.Start(); err != nil {
		r.endCapture()
		return errors.Join(err, stream.Close())
	}
	r.stream = stream
	return nil
}

// PortAudio reuses in after this callback. Copy both representations here;
// serialize the non-blocking preview send with closing the channel in Stop.
func (r *Recorder) capture(in []int16) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.recording {
		return
	}
	r.buffer = append(r.buffer, in...)
	select {
	case r.AudioStream <- int16ToFloat32(in):
	default:
	}
}

func (r *Recorder) endCapture() {
	r.mu.Lock()
	r.recording = false
	close(r.AudioStream)
	r.mu.Unlock()
}

func (r *Recorder) Stop() error {
	r.streamMu.Lock()
	defer r.streamMu.Unlock()
	if r.stream == nil {
		return fmt.Errorf("not recording")
	}
	r.endCapture()

	// Always close the native handle, even if the input device disconnected.
	// Do not hold mu while the native stream waits for callbacks to return.
	err := errors.Join(r.stream.Stop(), r.stream.Close())
	r.stream = nil
	return err
}

// GetSamplesFloat32 returns the recorded audio buffer as float32 samples in range [-1, 1].
func (r *Recorder) GetSamplesFloat32() []float32 {
	r.mu.Lock()
	data := make([]int16, len(r.buffer))
	copy(data, r.buffer)
	r.mu.Unlock()
	return int16ToFloat32(data)
}

func (r *Recorder) SaveWAV(filepath string) error {
	r.mu.Lock()
	data := make([]int16, len(r.buffer))
	copy(data, r.buffer)
	r.mu.Unlock()

	if len(data) == 0 {
		return fmt.Errorf("no audio data recorded")
	}

	f, err := os.Create(filepath)
	if err != nil {
		return err
	}
	defer f.Close()

	numSamples := len(data)
	dataSize := numSamples * 2
	fileSize := 36 + dataSize

	f.Write([]byte("RIFF"))
	binary.Write(f, binary.LittleEndian, int32(fileSize))
	f.Write([]byte("WAVE"))

	f.Write([]byte("fmt "))
	binary.Write(f, binary.LittleEndian, int32(16))
	binary.Write(f, binary.LittleEndian, int16(1))
	binary.Write(f, binary.LittleEndian, int16(1))
	binary.Write(f, binary.LittleEndian, int32(r.sampleRate))
	binary.Write(f, binary.LittleEndian, int32(r.sampleRate*2))
	binary.Write(f, binary.LittleEndian, int16(2))
	binary.Write(f, binary.LittleEndian, int16(16))

	f.Write([]byte("data"))
	binary.Write(f, binary.LittleEndian, int32(dataSize))

	buf := new(bytes.Buffer)
	binary.Write(buf, binary.LittleEndian, data)
	f.Write(buf.Bytes())

	return nil
}
