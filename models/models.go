// Package models describes the sherpa-onnx model bundles the app depends on,
// derives their on-disk paths from a single base directory, and can check for
// and download/extract missing models.
package models

import (
	"archive/tar"
	"compress/bzip2"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Model describes one bundle under baseDir/Dir. SenseVoice ships as an
// archive; Qwen has individually verified assets. Files are relative to Dir.
type Model struct {
	Label  string
	Dir    string
	URL    string
	Files  []string
	assets []asset
}

// All lists the three models used by the sherpa engine: streaming ASR (live
// preview), offline ASR (accurate final pass), and punctuation restoration.
var All = []Model{
	{
		Label: "流式 ASR (实时预览)",
		Dir:   "sherpa-onnx-streaming-paraformer-bilingual-zh-en",
		URL:   "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/sherpa-onnx-streaming-paraformer-bilingual-zh-en.tar.bz2",
		Files: []string{"encoder.int8.onnx", "decoder.int8.onnx", "tokens.txt"},
	},
	{
		Label: "离线 ASR (精确识别)",
		Dir:   "sherpa-onnx-paraformer-zh-2023-09-14",
		URL:   "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/sherpa-onnx-paraformer-zh-2023-09-14.tar.bz2",
		Files: []string{"model.int8.onnx", "tokens.txt"},
	},
	{
		Label: "标点恢复",
		Dir:   "sherpa-onnx-punct-ct-transformer-zh-en-vocab272727-2024-04-12",
		URL:   "https://github.com/k2-fsa/sherpa-onnx/releases/download/punctuation-models/sherpa-onnx-punct-ct-transformer-zh-en-vocab272727-2024-04-12.tar.bz2",
		Files: []string{"model.onnx"},
	},
}

// senseVoiceModels lists the single bundle used by the local SenseVoice engine.
// One model covers ASR plus punctuation (via inverse text normalization), so it
// replaces the sherpa engine's separate offline-ASR and punctuation models.
var senseVoiceModels = []Model{
	{
		Label: "SenseVoice (识别+标点)",
		Dir:   "sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17",
		// Slimmed repackage of the official k2-fsa bundle: only the int8 model
		// and tokens this engine actually loads, dropping the unused 895 MB
		// fp32 model.onnx and test files, cutting the download from ~700 MB to
		// ~155 MB. Same archive format and inner directory as upstream, so the
		// extractor and SenseVoicePathsFor are unaffected.
		URL:   "https://github.com/Ericwyn/linux-voice-input-tool/releases/download/sensevoice-int8-min/sensevoice-int8-min.tar.bz2",
		Files: []string{"model.int8.onnx", "tokens.txt"},
	},
}

// Correction strategy identifiers are shared with config and the local model
// factory. Keeping their model bundles here makes every download URL live next
// to the existing ASR/punctuation/runtime URLs rather than being duplicated in
// CLI and tray code.
const (
	CorrectionStrategyMDCSpell = "macbert-mdcspell-v2"
	CorrectionStrategyMacBERT  = "macbert4csc"
)

var correctionModels = map[string]Model{
	CorrectionStrategyMDCSpell: {
		Label: "中文纠错 MDCSpell-v2 (INT8)",
		Dir:   "macbert-mdcspell-v2",
		URL:   "https://github.com/Ericwyn/linux-voice-input-tool/releases/download/correction-models-int8-v1/macbert-mdcspell-v2-int8-onnx.tar.bz2",
		Files: []string{"model.int8.onnx", "vocab.txt"},
	},
	CorrectionStrategyMacBERT: {
		Label: "中文纠错 MacBERT4CSC (INT8)",
		Dir:   "macbert4csc",
		URL:   "https://github.com/Ericwyn/linux-voice-input-tool/releases/download/correction-models-int8-v1/macbert4csc-int8-onnx.tar.bz2",
		Files: []string{"model.int8.onnx", "vocab.txt"},
	},
}

// ForCorrectionStrategy returns the one model bundle needed by the selected
// neural correction strategy. Empty/unknown names return nil; an empty name is
// the supported dictionary-only mode.
func ForCorrectionStrategy(strategy string) []Model {
	model, ok := correctionModels[strategy]
	if !ok {
		return nil
	}
	model.Files = append([]string(nil), model.Files...)
	return []Model{model}
}

// DownloadRequest describes all optional model families required by the live
// configuration without importing config (which already imports models).
type DownloadRequest struct {
	EngineName         string
	EngineBaseDir      string
	CorrectionsEnabled bool
	CorrectionStrategy string
	CorrectionBaseDir  string
}

// DownloadGroup is one model set sharing an extraction base directory.
type DownloadGroup struct {
	Label   string
	BaseDir string
	Models  []Model
}

// RequiredDownloads returns the recognition and correction groups that should
// be checked/downloaded for a configuration. A remote whisper engine may still
// need a local correction model. Dictionary-only correction adds no group.
func RequiredDownloads(request DownloadRequest) ([]DownloadGroup, error) {
	var groups []DownloadGroup
	if set := ForEngine(request.EngineName); len(set) > 0 {
		groups = append(groups, DownloadGroup{
			Label:   "识别模型",
			BaseDir: request.EngineBaseDir,
			Models:  set,
		})
	}
	if !request.CorrectionsEnabled || request.CorrectionStrategy == "" {
		return groups, nil
	}
	set := ForCorrectionStrategy(request.CorrectionStrategy)
	if len(set) == 0 {
		return nil, fmt.Errorf("unknown correction strategy %q", request.CorrectionStrategy)
	}
	groups = append(groups, DownloadGroup{
		Label:   "中文纠错模型",
		BaseDir: request.CorrectionBaseDir,
		Models:  set,
	})
	return groups, nil
}

// ForEngine returns the model bundles a given engine needs under the base
// directory. Engines that use no local models (e.g. the remote whisper API, or
// an unknown engine name) return nil, for which Check and DownloadMissing are
// no-ops.
func ForEngine(engineName string) []Model {
	switch engineName {
	case "sherpa":
		return All
	case "sensevoice":
		return senseVoiceModels
	default:
		return nil
	}
}

// SherpaPaths holds the six concrete model file paths the recognizer needs.
type SherpaPaths struct {
	Encoder       string
	Decoder       string
	Tokens        string
	OfflineModel  string
	OfflineTokens string
	PunctModel    string
}

// Paths derives the six model file paths from a single base directory.
func Paths(baseDir string) SherpaPaths {
	streaming := filepath.Join(baseDir, All[0].Dir)
	offline := filepath.Join(baseDir, All[1].Dir)
	punct := filepath.Join(baseDir, All[2].Dir)
	return SherpaPaths{
		Encoder:       filepath.Join(streaming, "encoder.int8.onnx"),
		Decoder:       filepath.Join(streaming, "decoder.int8.onnx"),
		Tokens:        filepath.Join(streaming, "tokens.txt"),
		OfflineModel:  filepath.Join(offline, "model.int8.onnx"),
		OfflineTokens: filepath.Join(offline, "tokens.txt"),
		PunctModel:    filepath.Join(punct, "model.onnx"),
	}
}

// SenseVoicePaths holds the two concrete file paths the SenseVoice recognizer
// needs: the quantized model and its tokens table.
type SenseVoicePaths struct {
	Model  string
	Tokens string
}

// SenseVoicePathsFor derives the SenseVoice model file paths from a single base
// directory.
func SenseVoicePathsFor(baseDir string) SenseVoicePaths {
	dir := filepath.Join(baseDir, senseVoiceModels[0].Dir)
	return SenseVoicePaths{
		Model:  filepath.Join(dir, "model.int8.onnx"),
		Tokens: filepath.Join(dir, "tokens.txt"),
	}
}

// MissingFile describes a model file that is expected but not found on disk.
type MissingFile struct {
	Model string
	Path  string
}

// Check reports which files in the given model set are missing under baseDir. A
// nil/empty result means every model in the set is present. A nil/empty set
// (e.g. an engine with no local models) reports nothing missing.
func Check(baseDir string, set []Model) []MissingFile {
	var missing []MissingFile
	for _, model := range set {
		for _, file := range model.Files {
			path := filepath.Join(baseDir, model.Dir, file)
			if !present(path, model, file) {
				missing = append(missing, MissingFile{Model: model.Label, Path: path})
			}
		}
	}
	return missing
}

func present(path string, model Model, file string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return false
	}
	for _, a := range model.assets {
		if a.Name == file {
			return info.Size() == a.Size
		}
	}
	return true
}

func modelPresent(baseDir string, model Model) bool { return len(Check(baseDir, []Model{model})) == 0 }

// DownloadProgress reports byte-level download progress for one model bundle.
// It tracks the compressed download stream (the actual network transfer), so
// Downloaded/Total are compressed bytes. Total is -1 when the server sends no
// Content-Length.
type DownloadProgress struct {
	Model       string
	Downloaded  int64
	Total       int64
	BytesPerSec float64
}

// String renders progress for display. With a known total it shows a
// percentage; otherwise just the downloaded amount. Both include speed.
func (p DownloadProgress) String() string {
	const mb = 1024.0 * 1024.0
	downloadedMB := float64(p.Downloaded) / mb
	speedMB := p.BytesPerSec / mb
	if p.Total > 0 {
		totalMB := float64(p.Total) / mb
		percent := float64(p.Downloaded) / float64(p.Total) * 100
		return fmt.Sprintf("下载中: %.1f/%.1f MB (%.1f%%) %.1f MB/s",
			downloadedMB, totalMB, percent, speedMB)
	}
	return fmt.Sprintf("下载中: %.1f MB %.1f MB/s", downloadedMB, speedMB)
}

// progressReader wraps an io.Reader, counting bytes read and periodically
// invoking onProgress with the running total and a recent-window speed. Reports
// are throttled to progressReportInterval to avoid flooding the caller.
type progressReader struct {
	reader     io.Reader
	total      int64
	model      string
	onProgress func(DownloadProgress)

	downloaded      int64
	start           time.Time
	lastReportTime  time.Time
	lastReportBytes int64
}

// progressReportInterval is the minimum gap between progress callbacks.
const progressReportInterval = 300 * time.Millisecond

func (r *progressReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if n > 0 {
		r.downloaded += int64(n)
	}

	now := time.Now()
	if r.onProgress != nil && now.Sub(r.lastReportTime) >= progressReportInterval {
		window := now.Sub(r.lastReportTime).Seconds()
		var speed float64
		if window > 0 {
			speed = float64(r.downloaded-r.lastReportBytes) / window
		}
		r.onProgress(DownloadProgress{
			Model:       r.model,
			Downloaded:  r.downloaded,
			Total:       r.total,
			BytesPerSec: speed,
		})
		r.lastReportTime = now
		r.lastReportBytes = r.downloaded
	}
	return n, err
}

// DownloadMissing downloads and extracts any models in the given set whose
// files are missing under baseDir. status, if non-nil, is called with
// human-readable milestone messages ("开始下载", "完成", ...). progress, if
// non-nil, is called with byte-level download progress for the CLI/UI to render
// speed and percentage. Models already present are skipped. A nil/empty set
// (e.g. an engine with no local models) is a no-op.
//
// Cancelling ctx aborts the in-flight transfer promptly: the underlying HTTP
// request is bound to ctx, so an in-progress read returns a context error, and
// the caller receives that error wrapped. A partial file from an
// interrupted request is not published. A later retry reuses complete files.
func DownloadMissing(ctx context.Context, baseDir string, set []Model, status func(string), progress func(DownloadProgress)) error {
	report := func(format string, args ...interface{}) {
		if status != nil {
			status(fmt.Sprintf(format, args...))
		}
	}

	if err := os.MkdirAll(baseDir, 0755); err != nil {
		return fmt.Errorf("create model dir: %w", err)
	}

	for _, model := range set {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(model.assets) > 0 {
			for _, a := range model.assets {
				dest := filepath.Join(baseDir, model.Dir, a.Name)
				if a.valid(dest) {
					continue
				}
				report("正在下载 %s · %s", model.Label, a.Name)
				if err := a.download(ctx, dest, progress); err != nil {
					return fmt.Errorf("%s: %w", a.Name, err)
				}
			}
			continue
		}
		if modelPresent(baseDir, model) {
			report("已存在，跳过: %s", model.Label)
			continue
		}
		report("开始下载: %s", model.Label)
		if err := downloadAndExtract(ctx, model.URL, baseDir, model.Label, progress); err != nil {
			return fmt.Errorf("download %s: %w", model.Label, err)
		}
		if !modelPresent(baseDir, model) {
			return fmt.Errorf("%s 模型包不完整", model.Label)
		}
		report("完成: %s", model.Label)
	}
	report("全部模型就绪")
	return nil
}

// RuntimeLibrary describes the sherpa-onnx native shared libraries the local
// engines link against. Unlike models (data files loaded at runtime), these
// .so files are hard NEEDED dependencies of the binary: the dynamic linker
// loads them at process startup, so a binary shipped without them cannot start
// at all. They are therefore normally bundled next to the binary (see
// `make bundle`); this type also lets --download-models populate a local
// `lib/` directory so a freshly built binary can be turned into a portable,
// self-contained bundle.
type RuntimeLibrary struct {
	Label string
	URL   string
	// Files are the shared-library file names expected after install, matched
	// by base name during extraction (the tarball nests them under an inner
	// directory, which is flattened away).
	Files []string
}

// sherpaRuntimeLibrary points at the official prebuilt shared-library bundle.
// IMPORTANT: the version in the URL must match the sherpa-onnx-go-linux version
// in go.mod (currently v1.13.4); the Go binding and the .so share one ABI, so a
// mismatch can crash at load time. Update both together.
var sherpaRuntimeLibrary = RuntimeLibrary{
	Label: "sherpa-onnx 运行库",
	URL:   "https://github.com/k2-fsa/sherpa-onnx/releases/download/v1.13.4/sherpa-onnx-v1.13.4-linux-x64-shared-lib.tar.bz2",
	Files: []string{
		"libsherpa-onnx-c-api.so",
		"libonnxruntime.so",
		"libsherpa-onnx-cxx-api.so",
	},
}

// RuntimeLibraryURL returns the download URL of the sherpa-onnx shared-library
// bundle, exposed so build tooling (e.g. the Makefile's bundle target) can
// share a single source of truth for the version.
func RuntimeLibraryURL() string {
	return sherpaRuntimeLibrary.URL
}

// RuntimeLibraryFiles returns the shared-library file names the local engines
// require.
func RuntimeLibraryFiles() []string {
	return append([]string(nil), sherpaRuntimeLibrary.Files...)
}

// RuntimeLibrariesPresent reports whether all required sherpa-onnx shared
// libraries already exist (non-empty) in libDir.
func RuntimeLibrariesPresent(libDir string) bool {
	for _, name := range sherpaRuntimeLibrary.Files {
		path := filepath.Join(libDir, name)
		if info, err := os.Stat(path); err != nil || info.Size() == 0 {
			return false
		}
	}
	return true
}

// DownloadRuntimeLibrary downloads the sherpa-onnx shared-library bundle and
// extracts the required .so files (flattened by base name) into libDir. If the
// libraries are already present it is a no-op. status/progress mirror
// DownloadMissing's callbacks for CLI/UI reporting. Cancelling ctx aborts the
// in-flight transfer the same way DownloadMissing does.
func DownloadRuntimeLibrary(ctx context.Context, libDir string, status func(string), progress func(DownloadProgress)) error {
	report := func(format string, args ...interface{}) {
		if status != nil {
			status(fmt.Sprintf(format, args...))
		}
	}

	if RuntimeLibrariesPresent(libDir) {
		report("已存在，跳过: %s（%s）", sherpaRuntimeLibrary.Label, libDir)
		return nil
	}

	if err := os.MkdirAll(libDir, 0755); err != nil {
		return fmt.Errorf("create lib dir: %w", err)
	}

	wanted := make(map[string]bool, len(sherpaRuntimeLibrary.Files))
	for _, name := range sherpaRuntimeLibrary.Files {
		wanted[name] = true
	}

	report("开始下载: %s", sherpaRuntimeLibrary.Label)
	if err := downloadAndExtractFiles(ctx, sherpaRuntimeLibrary.URL, libDir, sherpaRuntimeLibrary.Label, wanted, progress); err != nil {
		return fmt.Errorf("download %s: %w", sherpaRuntimeLibrary.Label, err)
	}

	if !RuntimeLibrariesPresent(libDir) {
		return fmt.Errorf("下载后仍缺少运行库文件（%s）", libDir)
	}
	report("完成: %s（%s）", sherpaRuntimeLibrary.Label, libDir)
	return nil
}

// downloadAndExtract streams a .tar.bz2 from url and extracts it into destDir.
// When progress is non-nil, the compressed download stream is wrapped so speed
// and percentage can be reported as bytes arrive, plus a final 100% report.
func downloadAndExtract(ctx context.Context, url, destDir, label string, progress func(DownloadProgress)) error {
	resp, tracker, err := openDownloadStream(ctx, url, label, progress)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var source io.Reader = resp.Body
	if tracker != nil {
		source = tracker
	}

	tarReader := tar.NewReader(bzip2.NewReader(source))
	cleanDest := filepath.Clean(destDir)

	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read tar: %w", err)
		}

		// Guard against path traversal (Zip Slip) from a malicious archive.
		target := filepath.Join(cleanDest, header.Name)
		if target != cleanDest && !strings.HasPrefix(target, cleanDest+string(os.PathSeparator)) {
			return fmt.Errorf("illegal path in archive: %s", header.Name)
		}

		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			if err := writeFile(target, tarReader, os.FileMode(header.Mode)); err != nil {
				return err
			}
		}
	}

	reportFinalProgress(tracker, label, progress)
	return nil
}

// downloadAndExtractFiles streams a .tar.bz2 from url and extracts only the
// regular files whose base name is in wanted, flattening them directly into
// destDir (the archive's inner directory structure is discarded). It is used
// for the shared-library bundle, whose .so files live under an inner directory
// but must land flat in the target lib directory. Progress reporting matches
// downloadAndExtract.
func downloadAndExtractFiles(ctx context.Context, url, destDir, label string, wanted map[string]bool, progress func(DownloadProgress)) error {
	resp, tracker, err := openDownloadStream(ctx, url, label, progress)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var source io.Reader = resp.Body
	if tracker != nil {
		source = tracker
	}

	tarReader := tar.NewReader(bzip2.NewReader(source))
	cleanDest := filepath.Clean(destDir)

	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read tar: %w", err)
		}

		if header.Typeflag != tar.TypeReg {
			continue
		}
		baseName := filepath.Base(header.Name)
		if !wanted[baseName] {
			continue
		}

		// Flatten: write by base name into destDir. baseName comes from
		// filepath.Base so it cannot contain a path separator, ruling out
		// traversal.
		target := filepath.Join(cleanDest, baseName)
		if err := writeFile(target, tarReader, os.FileMode(header.Mode)); err != nil {
			return err
		}
	}

	reportFinalProgress(tracker, label, progress)
	return nil
}

// openDownloadStream performs the HTTP GET and, when progress is non-nil, wraps
// the response body in a progressReader so byte-level speed/percentage can be
// reported as the compressed stream arrives. The caller must close resp.Body.
func openDownloadStream(ctx context.Context, url, label string, progress func(DownloadProgress)) (*http.Response, *progressReader, error) {
	client := &http.Client{Timeout: 30 * time.Minute}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, nil, fmt.Errorf("unexpected HTTP status %d", resp.StatusCode)
	}

	var tracker *progressReader
	if progress != nil {
		now := time.Now()
		tracker = &progressReader{
			reader:         resp.Body,
			total:          resp.ContentLength,
			model:          label,
			onProgress:     progress,
			start:          now,
			lastReportTime: now,
		}
	}
	return resp, tracker, nil
}

// reportFinalProgress emits a closing 100% progress report so the display ends
// at the full downloaded size, which the throttled per-read reports may have
// skipped. It is a no-op when progress/tracker are absent.
func reportFinalProgress(tracker *progressReader, label string, progress func(DownloadProgress)) {
	if tracker == nil || progress == nil {
		return
	}
	elapsed := time.Since(tracker.start).Seconds()
	var avgSpeed float64
	if elapsed > 0 {
		avgSpeed = float64(tracker.downloaded) / elapsed
	}
	progress(DownloadProgress{
		Model:       label,
		Downloaded:  tracker.downloaded,
		Total:       tracker.total,
		BytesPerSec: avgSpeed,
	})
}

func writeFile(path string, src io.Reader, mode os.FileMode) error {
	out, err := os.CreateTemp(filepath.Dir(path), ".model-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	if _, err = io.Copy(out, src); err == nil {
		err = out.Chmod(mode.Perm() | 0600)
	}
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(out.Name(), path)
}
