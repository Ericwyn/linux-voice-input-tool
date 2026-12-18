package models

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const QwenDir = "sherpa-onnx-qwen3-asr-0.6B-int8-2026-03-25"
const qwenURL = "https://modelscope.cn/models/zengshuishui/Qwen3-ASR-onnx/resolve/master/"

type asset struct {
	Name, URL string
	Size      int64
	Digest    string
}

// Exact INT8 export used by the benchmark. Reject changes upstream rather than
// silently mixing an incompatible decoder and tokenizer.
var qwenAssets = []asset{
	{"tokenizer/chat_template.json", qwenURL + "tokenizer/chat_template.json", 1161, "75a8cfca24f00de72d796fbfed6858fc9614ef3dabd8696684cc3bc03a9c58ff"},
	{"tokenizer/config.json", qwenURL + "tokenizer/config.json", 6193, "76d3ae4601ce939830b2517f4a6cadb86cc51316c3900af6b020b051c21a478c"},
	{"tokenizer/merges.txt", qwenURL + "tokenizer/merges.txt", 1671853, "8831e4f1a044471340f7c0a83d7bd71306a5b867e95fd870f74d0c5308a904d5"},
	{"tokenizer/preprocessor_config.json", qwenURL + "tokenizer/preprocessor_config.json", 330, "45e120a4eda2c20c5d7f2ea9354e63536bf35e27aa573fb7cdf78017b378770d"},
	{"tokenizer/tokenizer_config.json", qwenURL + "tokenizer/tokenizer_config.json", 12487, "4942d005604266809309cabc9f4e9cb89ce855d59b14681fdc0e1cc62ea26c4c"},
	{"tokenizer/vocab.json", qwenURL + "tokenizer/vocab.json", 2776833, "ca10d7e9fb3ed18575dd1e277a2579c16d108e32f27439684afa0e10b1440910"},
	{"conv_frontend.onnx", qwenURL + "model_0.6B/conv_frontend.onnx", 44148281, "d22dc4423e0940e49884e903d2ea2f7e5567c14fc1aed97e4e26d6b8f208ef9e"},
	{"decoder.int8.onnx", qwenURL + "model_0.6B/decoder.int8.onnx", 755914231, "4f6885be5959ae26af3089d38ee7972c5fafbeeb1cf8d5e76eab6d8b61ca5771"},
	{"encoder.int8.onnx", qwenURL + "model_0.6B/encoder.int8.onnx", 182491662, "60748d3e6744a57c9c91e1b17424a6c2990567e8adceb0783940c03ed98fa9d9"},
}

func Required(accurate bool) []Model {
	set := []Model{senseVoiceModels[0]}
	if accurate {
		m := Model{Label: "Qwen3-ASR 0.6B INT8", Dir: QwenDir, assets: qwenAssets}
		for _, a := range m.assets {
			m.Files = append(m.Files, a.Name)
		}
		set = append(set, m)
	}
	return set
}

func (a asset) valid(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	s, err := f.Stat()
	if err != nil || !s.Mode().IsRegular() || s.Size() != a.Size {
		return false
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	return err == nil && fmt.Sprintf("%x", h.Sum(nil)) == a.Digest
}

// Validate on each cold load before entering the native runtime.
func VerifyQwen(dir string) error {
	for _, a := range qwenAssets {
		if !a.valid(filepath.Join(dir, a.Name)) {
			return fmt.Errorf("Qwen3-ASR 缺失或校验失败: %s，请重新下载模型", a.Name)
		}
	}
	return nil
}

func (a asset) download(ctx context.Context, path string, progress func(DownloadProgress)) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	resp, tracker, err := openDownloadStream(ctx, a.URL, a.Name, progress)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var source io.Reader = resp.Body
	if tracker != nil {
		source = tracker
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".model-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(source, a.Size+1))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if n != a.Size || fmt.Sprintf("%x", h.Sum(nil)) != a.Digest {
		return fmt.Errorf("模型文件长度或 SHA-256 校验失败")
	}
	reportFinalProgress(tracker, a.Name, progress)
	return os.Rename(f.Name(), path)
}
