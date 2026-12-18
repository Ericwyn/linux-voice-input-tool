package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"linux-voice-input/audio"
	"linux-voice-input/config"
	"linux-voice-input/corrector"
	"linux-voice-input/doctor"
	"linux-voice-input/engine"
	"linux-voice-input/input"
	"linux-voice-input/models"
	"linux-voice-input/session"
	"linux-voice-input/ui"
	"linux-voice-input/version"
)

const (
	socketName     = "linux-voice-input.sock"
	daemonLockName = "linux-voice-input.daemon.lock"
)

func runtimeDir() string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	return dir
}

func socketPath() string {
	return filepath.Join(runtimeDir(), socketName)
}

// errDaemonRunning reports that another daemon already holds the instance lock.
var errDaemonRunning = errors.New("another daemon is already running")

// acquireDaemonLock takes an exclusive, non-blocking flock that is held for the
// daemon's whole lifetime. The kernel drops it when the process exits, so a
// crashed daemon never leaves a stale lock behind.
func acquireDaemonLock() (*os.File, error) {
	file, err := os.OpenFile(filepath.Join(runtimeDir(), daemonLockName), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open daemon lock: %w", err)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errDaemonRunning
		}
		return nil, fmt.Errorf("lock daemon lock: %w", err)
	}
	return file, nil
}

// sendCommand connects to a running instance (daemon or standalone recorder)
// and sends a single command. It returns true if a listener accepted it.
func sendCommand(sock, command string) bool {
	conn, err := net.DialTimeout("unix", sock, 200*time.Millisecond)
	if err != nil {
		return false
	}
	defer conn.Close()

	_, _ = io.WriteString(conn, command+"\n")
	return true
}

func readCommand(r io.Reader) string {
	line, _ := bufio.NewReader(io.LimitReader(r, 64)).ReadString('\n')
	return strings.TrimSpace(line)
}

// The old daemon closes without an acknowledgement. Never report that as applied.
func control(command string) (bool, error) {
	conn, err := net.DialTimeout("unix", socketPath(), time.Second)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(25 * time.Second))
	if _, err = fmt.Fprintln(conn, command); err != nil {
		return true, err
	}
	reply, err := io.ReadAll(io.LimitReader(conn, 4096))
	if err != nil {
		return true, err
	}
	switch msg := strings.TrimSpace(string(reply)); msg {
	case "ok":
		return true, nil
	case "":
		return true, errors.New("旧实例未确认，请重启守护进程")
	default:
		return true, errors.New(msg)
	}
}

// listenSocket binds the control socket. A socket file that still accepts
// connections belongs to a live instance and is left alone; only a stale file
// from a dead process is removed before binding.
func listenSocket(sock string) (net.Listener, error) {
	if conn, err := net.DialTimeout("unix", sock, 200*time.Millisecond); err == nil {
		conn.Close()
		return nil, fmt.Errorf("socket %s is in use by a running instance", sock)
	}
	_ = os.Remove(sock)
	listener, err := net.Listen("unix", sock)
	if err != nil {
		return nil, err
	}
	return listener, nil
}

func logDir() string {
	return config.AppDir()
}

func cleanupOldLogs(dir string) {
	pattern := filepath.Join(dir, "run-*.log")
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return
	}

	cutoff := time.Now().AddDate(0, 0, -2)
	cutoff = time.Date(cutoff.Year(), cutoff.Month(), cutoff.Day(), 0, 0, 0, 0, cutoff.Location())

	for _, path := range matches {
		base := filepath.Base(path)
		datePart := strings.TrimSuffix(strings.TrimPrefix(base, "run-"), ".log")
		logDate, err := time.ParseInLocation("2006-01-02", datePart, time.Local)
		if err != nil {
			continue
		}
		if logDate.Before(cutoff) {
			_ = os.Remove(path)
		}
	}
}

func setupLogging() *os.File {
	dir := logDir()
	if err := os.MkdirAll(dir, 0755); err != nil {
		log.Printf("create log dir failed: %v", err)
		return nil
	}

	cleanupOldLogs(dir)

	logPath := filepath.Join(dir, "run-"+time.Now().Format("2006-01-02")+".log")
	file, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		log.Printf("open log file failed: %v", err)
		return nil
	}

	log.SetOutput(io.MultiWriter(os.Stderr, file))

	linkPath := filepath.Join(dir, "run.log")
	_ = os.Remove(linkPath)
	if err := os.Symlink(filepath.Base(logPath), linkPath); err != nil {
		log.Printf("create log symlink failed: %v", err)
	}

	log.Printf("Logging to %s", logPath)
	return file
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--clipboard-owner-helper" {
		if err := input.ServeClipboardOwner(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintf(os.Stdout, "error: %v\n", err)
			os.Exit(1)
		}
		return
	}

	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	logFile := setupLogging()
	if logFile != nil {
		defer logFile.Close()
	}

	mode := parseMode(os.Args[1:])

	// Help and version need no config or models; print and exit immediately.
	if mode == modeHelp {
		printUsage()
		return
	}
	if mode == modeVersion {
		fmt.Println(version.String())
		return
	}

	// For the record path, probe for a running instance before loading any
	// config or models: if the daemon (or a standalone recorder) is listening,
	// just forward a toggle and exit immediately.
	if mode == modeRecord {
		if sendCommand(socketPath(), "toggle") {
			log.Println("Forwarded toggle to running instance")
			return
		}
	}

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	log.Printf("Config file: %s", config.ConfigPath())
	log.Printf("Engine: %s", cfg.Engine)

	// The utility subcommands do not need a working engine, so handle them
	// before the whisper API-key gate below.
	switch mode {
	case modeDownloadModels:
		runDownloadModels(cfg)
		return
	case modeCheckConfig:
		runCheckConfig(cfg)
		return
	case modeStats:
		if err := runStatsMode(cfg, os.Args[1:], os.Stdout); err != nil {
			fmt.Fprintf(os.Stderr, "读取语音输入统计失败: %v\n", err)
			os.Exit(1)
		}
		return
	}

	switch cfg.Engine {
	case "sherpa":
		log.Printf("Sherpa encoder: %s", cfg.Sherpa.Encoder)
		log.Printf("Sherpa threads: %d", cfg.Sherpa.NumThreads)
	case "sensevoice":
		log.Printf("SenseVoice model: %s", cfg.SenseVoice.Model)
		log.Printf("SenseVoice language=%s itn=%v threads=%d previewMs=%d",
			cfg.SenseVoice.Language, cfg.SenseVoice.UseITN, cfg.SenseVoice.NumThreads, cfg.SenseVoice.PreviewIntervalMs)
	default:
		// Online engines (whisper): require an API key outside daemon mode.
		if cfg.Whisper.Key == "" && mode != modeDaemon {
			fmt.Printf("请先配置 API Key，编辑配置文件: %s\n", config.ConfigPath())
			os.Exit(1)
		}
		log.Printf("Whisper base URL: %s", cfg.Whisper.BaseURL)
		log.Printf("Whisper model: %s", cfg.Whisper.Model)
	}

	switch mode {
	case modeTest:
		runTestMode(cfg)
	case modeDaemon:
		runDaemon(cfg)
	default:
		runStandalone(cfg)
	}
}

// runDownloadModels downloads every local model required by the live config:
// the selected recognition engine plus the selected correction strategy when
// corrections are enabled. Recognition and correction models have different
// base directories, so they are processed as separate download groups.
func runDownloadModels(cfg *config.Config) {
	groups, err := models.RequiredDownloads(models.DownloadRequest{
		EngineName:         cfg.Engine,
		EngineBaseDir:      cfg.ModelBaseDir(),
		CorrectionsEnabled: cfg.UseLocalCorrection(),
		CorrectionStrategy: cfg.Corrections.Strategy,
		CorrectionBaseDir:  cfg.CorrectionsModelDir(),
	})
	if err != nil {
		fmt.Printf("模型配置错误: %v\n", err)
		os.Exit(1)
	}
	if len(groups) == 0 {
		fmt.Printf("当前引擎为 %q，且未启用神经纠错，无需下载本地模型。\n", cfg.Engine)
		return
	}

	// Milestone messages print on their own line; byte-level progress refreshes
	// in place with a carriage return. inProgress tracks whether the cursor is
	// currently sitting on an unfinished progress line, so a milestone can break
	// to a fresh line first.
	inProgress := false
	status := func(msg string) {
		if inProgress {
			fmt.Println()
			inProgress = false
		}
		fmt.Println(msg)
	}
	progress := func(p models.DownloadProgress) {
		// Left-pad to a fixed width to erase any residue from a longer prior line.
		fmt.Printf("\r%-60s", p.String())
		inProgress = true
	}

	for _, group := range groups {
		fmt.Printf("%s目录: %s\n", group.Label, group.BaseDir)
		if err := models.DownloadMissing(context.Background(), group.BaseDir, group.Models, status, progress); err != nil {
			if inProgress {
				fmt.Println()
				inProgress = false
			}
			fmt.Printf("下载失败: %v\n", err)
			os.Exit(1)
		}
		if inProgress {
			fmt.Println()
			inProgress = false
		}
	}

	// Local engines also link the sherpa-onnx native shared libraries. Populate
	// a `lib/` directory next to the binary so the whole directory becomes a
	// portable, self-contained bundle (the binary is built with an $ORIGIN/lib
	// rpath). Note: because those .so files are hard NEEDED dependencies loaded
	// at startup, this cannot bootstrap a binary whose libraries are entirely
	// missing (it would not have started); it makes an already-running dev build
	// self-contained and repairs a partially populated lib dir.
	libDir := config.RuntimeLibDir()
	fmt.Printf("运行库目录: %s\n", libDir)
	inProgress = false
	if err := models.DownloadRuntimeLibrary(context.Background(), libDir, status, progress); err != nil {
		if inProgress {
			fmt.Println()
		}
		fmt.Printf("运行库下载失败: %v\n", err)
		os.Exit(1)
	}
	if inProgress {
		fmt.Println()
	}
}

// runCheckConfig runs the doctor environment/configuration checks and prints a
// report, exiting non-zero if any check failed. Shares the same entry point
// (doctor.Run) as the settings window button.
func runCheckConfig(cfg *config.Config) {
	results := doctor.Run(cfg)
	fmt.Println("配置与环境检查:")
	for _, r := range results {
		mark := "✓"
		if !r.OK {
			mark = "✗"
		}
		fmt.Printf("  [%s] %s: %s\n", mark, r.Name, r.Detail)
	}
	if !doctor.AllOK(results) {
		fmt.Println("\n存在问题，请按上面提示处理。")
		os.Exit(1)
	}
	fmt.Println("\n全部检查通过。")
}

type runMode int

const (
	// modeHelp is the default when no arguments are given; it prints usage and
	// exits without loading any config or models.
	modeHelp runMode = iota
	modeRecord
	modeDaemon
	modeTest
	modeDownloadModels
	modeCheckConfig
	modeStats
	modeVersion
)

func parseMode(args []string) runMode {
	for _, arg := range args {
		switch arg {
		case "-h", "--help":
			return modeHelp
		case "-v", "--version":
			return modeVersion
		case "--record":
			return modeRecord
		case "--test":
			return modeTest
		case "--daemon":
			return modeDaemon
		case "--download-models":
			return modeDownloadModels
		case "--check-config":
			return modeCheckConfig
		case "--stats":
			return modeStats
		}
	}
	// No recognized arguments: show help rather than silently recording.
	return modeHelp
}

// printUsage prints the command-line help. It intentionally needs no config so
// it can run before any config/model loading.
func printUsage() {
	fmt.Print(version.String() + ` - 面向 Ubuntu（X11 / GNOME Wayland）的轻量语音输入工具

用法:
  linux-voice-input [选项]

选项:
  --record           触发录音开关：有守护进程则转发给它，否则独立运行一次
  --daemon           以常驻守护进程运行（系统托盘 + 全局热键；配置通过编辑配置文件后在托盘“重载配置”生效）
  --test             测试模式：录音 3 秒并识别，用于验证配置是否正确
  --download-models  下载当前配置所需的识别模型、纠错模型与运行库
  --check-config     检查配置与环境依赖，并打印报告
  --stats            查看统计；可附加 --days N 或 --month YYYY-MM
  -v, --version      显示版本号
  -h, --help         显示本帮助信息（无参数时默认显示）

配置文件:
  ` + config.ConfigPath() + `
`)
}

// runStandalone reproduces the original one-shot behavior for when no daemon is
// running: the first invocation records and listens on the socket; a second
// invocation forwards a toggle that stops this recording. Models are loaded on
// demand and released when the process exits.
func runStandalone(cfg *config.Config) {
	sock := socketPath()

	listener, err := listenSocket(sock)
	if err != nil {
		log.Fatalf("Failed to create socket: %v", err)
	}
	defer func() {
		listener.Close()
		os.Remove(sock)
	}()

	if err := audio.Init(); err != nil {
		log.Fatalf("Failed to initialize audio: %v", err)
	}
	defer audio.Terminate()

	controller := session.New(cfg)
	defer controller.Close()

	if err := controller.StartRecording(); err != nil {
		log.Fatalf("Failed to start recording: %v", err)
	}

	stopCh := make(chan struct{})
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
			cmd := readCommand(conn)
			conn.Close()
			if cmd == "toggle" || cmd == "stop" {
				close(stopCh)
				return
			}
		}
	}()

	select {
	case <-stopCh:
		log.Println("Stop command received")
	case <-sigCh:
		log.Println("Signal received, stopping")
	}

	controller.StopAndTranscribe()
}

// runDaemon starts the resident background process: it preloads models, listens
// on the socket for forwarded toggles, registers the global hotkey, and runs
// the systray-based app whose tray menu drives all interaction.
func runDaemon(cfg *config.Config) {
	lock, err := acquireDaemonLock()
	if errors.Is(err, errDaemonRunning) {
		log.Println("Daemon is already running, exiting")
		return
	}
	if err != nil {
		log.Fatalf("Failed to acquire daemon lock: %v", err)
	}
	defer lock.Close()

	sock := socketPath()

	listener, err := listenSocket(sock)
	if err != nil {
		log.Fatalf("Failed to create socket (is a daemon already running?): %v", err)
	}
	defer func() {
		listener.Close()
		os.Remove(sock)
	}()

	if err := audio.Init(); err != nil {
		log.Fatalf("Failed to initialize audio: %v", err)
	}
	defer audio.Terminate()

	controller := session.New(cfg)
	defer controller.Close()
	if err := controller.Preload(); err != nil {
		log.Printf("Model preload failed (will retry lazily): %v", err)
	}

	app := ui.NewApp(cfg, controller)
	go acceptToggleLoop(listener, controller, app.Reload)
	go handleSignals(app)

	app.Run()
	log.Println("Daemon exiting")
}

// acceptToggleLoop serves the daemon's remote-control socket. Each accepted
// connection sends one command; "toggle" drives the shared controller.
func acceptToggleLoop(listener net.Listener, controller *session.Controller, reload func() error) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		go func(c net.Conn) {
			defer c.Close()
			_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
			cmd := readCommand(c)
			var err error
			switch cmd {
			case "toggle", "stop":
				controller.Toggle()
				return
			case "reload":
				err = reload()
			case "flush":
				err = controller.FlushStatistics()
			default:
				return
			}
			if err != nil {
				fmt.Fprintln(c, err)
				return
			}
			fmt.Fprintln(c, "ok")
		}(conn)
	}
}

func handleSignals(app *ui.App) {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	log.Println("Signal received, quitting daemon")
	app.Quit()
}

func runTestMode(cfg *config.Config) {
	const testDuration = 3 * time.Second

	if err := audio.Init(); err != nil {
		log.Fatalf("Failed to initialize audio: %v", err)
	}
	defer audio.Terminate()

	eng, err := engine.New(cfg)
	if err != nil {
		log.Fatalf("Failed to create engine: %v", err)
	}
	defer eng.Close()

	sess, err := eng.NewSession()
	if err != nil {
		log.Fatalf("Failed to create session: %v", err)
	}
	defer sess.Close()

	recorder := audio.NewRecorder(cfg.Audio.SampleRate)

	fmt.Println("[TEST] 开始录音，持续 3 秒...")
	if err := recorder.Start(); err != nil {
		log.Fatalf("Failed to start recording: %v", err)
	}

	// Feed audio frames to the session while recording. For engines without a
	// streaming stage (e.g. whisper) FeedAudio is a no-op.
	feedDone := make(chan struct{})
	go func() {
		defer close(feedDone)
		for samples := range recorder.AudioStream {
			sess.FeedAudio(samples)
		}
	}()

	time.Sleep(testDuration)
	fmt.Println("[TEST] 录音结束")

	if err := recorder.Stop(); err != nil {
		log.Fatalf("Failed to stop recording: %v", err)
	}
	<-feedDone

	// The per-stage timing (streaming/offline/punctuation) is logged inside the
	// sherpa engine's Finish and surfaces here via the stderr MultiWriter.
	fmt.Println("[TEST] 开始识别...")
	startTime := time.Now()
	text, err := sess.Finish(recorder)
	if err != nil {
		log.Fatalf("Transcription failed: %v", err)
	}

	text = applyConfiguredCorrections(cfg, text)
	if text == "" {
		fmt.Println("[TEST] 识别结果: (空，未识别到内容)")
	} else {
		fmt.Printf("[TEST] 识别结果 (总耗时 %dms): %s\n", time.Since(startTime).Milliseconds(), text)
	}
}

// applyConfiguredCorrections gives --test the same final-text behavior as the
// daemon/controller path while keeping the audio test setup independent of the
// session package. Every failure is fail-open and leaves the recognition text
// available for diagnostics.
func applyConfiguredCorrections(cfg *config.Config, text string) string {
	if text == "" || cfg == nil || !cfg.UseLocalCorrection() {
		return text
	}
	service, err := corrector.NewServiceFromConfig(cfg)
	if err != nil {
		log.Printf("Test-mode correction setup failed: %v", err)
		return text
	}
	defer service.Close()

	ctx := context.Background()
	cancel := func() {}
	if cfg.Corrections.TimeoutMs > 0 {
		ctx, cancel = context.WithTimeout(ctx, time.Duration(cfg.Corrections.TimeoutMs)*time.Millisecond)
	}
	result := service.Correct(ctx, text)
	cancel()
	for _, failure := range result.Failures {
		log.Printf("Test-mode correction strategy %s failed: %v", failure.Strategy, failure.Err)
	}
	if result.Text != text {
		fmt.Printf("[TEST] 纠错结果 (%dms, %s): %s\n",
			result.Duration.Milliseconds(), strings.Join(result.Applied, ","), result.Text)
	}
	return result.Text
}
