package api

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"

	sherpa "github.com/k2-fsa/sherpa-onnx-go/sherpa_onnx"

	"linux-voice-input/models"
)

// QwenRecognizer owns the offline model. Prompt text belongs to the stream, not
// the weights: a saved word list can change without reloading a gigabyte.
type QwenRecognizer struct {
	mu  sync.Mutex
	rec *sherpa.OfflineRecognizer
}

func NewQwenRecognizer(base string, threads int) (*QwenRecognizer, error) {
	dir := filepath.Join(base, models.QwenDir)
	if err := models.VerifyQwen(dir); err != nil {
		return nil, err
	}
	cfg := sherpa.OfflineRecognizerConfig{DecodingMethod: "greedy_search"}
	m := &cfg.ModelConfig
	m.Provider = "cpu"
	m.NumThreads = threads
	q := &m.Qwen3ASR
	q.ConvFrontend = filepath.Join(dir, "conv_frontend.onnx")
	q.Encoder = filepath.Join(dir, "encoder.int8.onnx")
	q.Decoder = filepath.Join(dir, "decoder.int8.onnx")
	q.Tokenizer = filepath.Join(dir, "tokenizer")
	q.Seed = 42
	q.Temperature = 1e-6
	q.MaxNewTokens = 128
	q.MaxTotalLen = 512
	r := sherpa.NewOfflineRecognizer(&cfg)
	trimNativeHeap() // release temporary buffers used when loading the weights
	if r == nil {
		return nil, errors.New("Qwen3-ASR 初始化失败")
	}
	return &QwenRecognizer{rec: r}, nil
}

func (q *QwenRecognizer) Close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.rec != nil {
		sherpa.DeleteOfflineRecognizer(q.rec)
		q.rec = nil
		trimNativeHeap()
	}
}

func (q *QwenRecognizer) Transcribe(samples []float32, hotwords string) (string, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.rec == nil {
		return "", errors.New("Qwen3-ASR 已关闭")
	}
	// Drop temporary decoding buffers while retaining the model for the
	// next short burst. Never trim between chunks of the same recording.
	defer trimNativeHeap()
	var parts []string
	for len(samples) > 0 {
		n := chunkSize(samples)
		text := q.decode(samples[:n], hotwords)
		if text == "" {
			return "", errors.New("Qwen3-ASR 片段无结果")
		}
		parts = append(parts, text)
		samples = samples[n:]
	}
	return strings.Join(parts, " "), nil
}

func (q *QwenRecognizer) decode(samples []float32, words string) string {
	s := sherpa.NewOfflineStream(q.rec)
	if s == nil {
		return ""
	}
	defer sherpa.DeleteOfflineStream(s)
	if words != "" {
		s.SetOption("hotwords", words)
	}
	s.AcceptWaveform(16000, samples)
	q.rec.Decode(s)
	if res := s.GetResult(); res != nil {
		return strings.TrimSpace(res.Text)
	}
	return ""
}

// Keep prompt + speech + answer within the INT8 decoder's 512 tokens. For
// longer utterances, cut near a pause, retaining all samples on either side.
func chunkSize(samples []float32) int {
	const hz = 16000
	if len(samples) <= 12*hz {
		return len(samples)
	}
	end := min(12*hz, len(samples)-hz)
	cut := end
	best := float32(1e20)
	const frame = hz / 20
	for i := end - frame; i >= 8*hz; i -= frame {
		var energy float32
		for _, v := range samples[i : i+frame] {
			energy += v * v
		}
		if energy < best {
			best = energy
			cut = i + frame/2
		}
	}
	return cut
}
