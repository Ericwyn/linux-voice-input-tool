// Package settings implements the on-demand native settings window. It does
// not open a web server or initialize audio / recognition sessions.
package settings

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"linux-voice-input/assets"
	"linux-voice-input/config"
	"linux-voice-input/corrector"
	"linux-voice-input/doctor"
	"linux-voice-input/models"
	"linux-voice-input/portal"
	"linux-voice-input/stats"
)

type Control func(command string) (connected bool, err error)

func Run(cfg *config.Config, control Control) error {
	app := mygo.App
	app.SetName("Linux Voice Input Settings")
	if !app.RequestSingleInstanceLock() {
		return nil
	}

	// SetIcon supplies the X11 window icon, but Wayland finds it through
	// <app_id>.desktop. MyGo honors GLib's program name if set before Run.
	// Keep GLib loaded through GTK initialization; only --settings needs it.
	glib, err := purego.Dlopen("libglib-2.0.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return fmt.Errorf("load GLib: %w", err)
	}
	defer purego.Dlclose(glib)
	setName, err := purego.Dlsym(glib, "g_set_prgname")
	if err != nil {
		return fmt.Errorf("resolve g_set_prgname: %w", err)
	}
	var setProgramName func(string)
	purego.RegisterFunc(&setProgramName, setName)
	setProgramName(portal.AppID)

	var win *mygo.Window
	app.OnSecondInstance(func(_ []string, _ string) {
		if win != nil && !win.IsDestroyed() {
			if win.IsMinimized() {
				win.Restore()
			}
			win.Show()
			win.Focus()
		}
	})
	app.WhenReady(func() {
		p := newPanel(cfg, control)
		win = mygo.NewWindow(mygo.WindowOptions{Title: "Linux Voice Input · 设置", Width: 740, Height: 704, MinWidth: 590, MinHeight: 500, Content: ui.View(p.view)})
		p.window = win
		_ = win.SetIcon(assets.AppIconPNG)
		win.OnClosed(func() {
			if p.cancel != nil {
				p.cancel()
			}
		})
	})
	return app.Run()
}

type panel struct {
	window  *mygo.Window
	control Control
	base    config.Config
	tab     *ui.Signal[int]

	mode, words, dir, hotkey, language  *ui.Signal[string]
	replacements                        *ui.Signal[string]
	preview, maxInterval, backoff       *ui.Signal[string]
	threads, qthreads                   *ui.Signal[string]
	listen, restore, trim, itn, collect *ui.Signal[bool]
	convertNumbers                      *ui.Signal[bool]
	notifications                       []preference
	startOnLogin                        *ui.Signal[bool]
	startup                             startupState
	startupError                        *ui.Signal[string]

	status, progress, checks, counts *ui.Signal[string]
	busy, downloading                *ui.Signal[bool]
	refresh                          *ui.Signal[int]
	cancel                           context.CancelFunc
}

type preference struct {
	label string
	value *ui.Signal[bool]
	field func(*config.NotificationsConfig) *bool
}

func notice(label string, field func(*config.NotificationsConfig) *bool) preference {
	return preference{label, ui.NewSignal(false), field}
}

func newPanel(cfg *config.Config, control Control) *panel {
	text := func() *ui.Signal[string] { return ui.NewSignal("") }
	p := &panel{
		control: control, tab: ui.NewSignal(0),
		startOnLogin: ui.NewSignal(false), startupError: text(),
		convertNumbers: ui.NewSignal(false),
		mode:           text(), words: text(), replacements: text(), dir: text(), hotkey: text(), language: text(),
		preview: text(), maxInterval: text(), backoff: text(), threads: text(), qthreads: text(),
		listen: ui.NewSignal(false), restore: ui.NewSignal(false), trim: ui.NewSignal(false), itn: ui.NewSignal(false), collect: ui.NewSignal(false),
		status: text(), progress: text(), checks: text(), counts: text(), busy: ui.NewSignal(false), downloading: ui.NewSignal(false), refresh: ui.NewSignal(0),
		notifications: []preference{
			notice("开始录音和预览", func(n *config.NotificationsConfig) *bool { return &n.Start }),
			notice("输入成功", func(n *config.NotificationsConfig) *bool { return &n.Success }),
			notice("录音过短", func(n *config.NotificationsConfig) *bool { return &n.Ignored }),
			notice("启动录音失败", func(n *config.NotificationsConfig) *bool { return &n.RecordStartFailed }),
			notice("停止录音失败", func(n *config.NotificationsConfig) *bool { return &n.RecordStopFailed }),
			notice("识别失败", func(n *config.NotificationsConfig) *bool { return &n.TranscribeFailed }),
			notice("没有识别到内容", func(n *config.NotificationsConfig) *bool { return &n.EmptyResult }),
			notice("粘贴失败", func(n *config.NotificationsConfig) *bool { return &n.PasteFailed }),
		}}
	p.reset(cfg)
	return p
}

func (p *panel) reset(c *config.Config) {
	p.base = *c
	startup, err := readStartup()
	p.startup = startup
	p.startOnLogin.Set(startup.enabled())
	p.startupError.Set("")
	if err != nil {
		p.startupError.Set("无法读取开机自启项：" + err.Error())
	}
	p.mode.Set(c.Mode)
	p.words.Set(strings.Join(c.Qwen.Hotwords, "\n"))
	p.replacements.Set(c.Replacements.String())
	p.convertNumbers.Set(c.ConvertChineseNumbers)
	p.dir.Set(c.ModelBaseDir())
	p.hotkey.Set(c.Hotkey)
	p.language.Set(c.SenseVoice.Language)
	p.preview.Set(strconv.Itoa(c.SenseVoice.PreviewIntervalMs))
	p.maxInterval.Set(strconv.Itoa(c.SenseVoice.PreviewMaxIntervalMs))
	p.backoff.Set(strconv.FormatFloat(c.SenseVoice.PreviewBackoffFactor, 'f', -1, 64))
	p.threads.Set(strconv.Itoa(c.SenseVoice.NumThreads))
	p.qthreads.Set(strconv.Itoa(c.Qwen.NumThreads))
	p.listen.Set(c.HotkeyEnabled)
	p.restore.Set(c.RestoreClipboard)
	p.trim.Set(c.RemoveTrailingSymbols)
	p.itn.Set(c.SenseVoice.UseITN)
	p.collect.Set(c.Statistics.Enabled)
	for _, n := range p.notifications {
		n.value.Set(*n.field(&c.Notifications))
	}
	p.progress.Set("")
	p.checks.Set("")
	p.refresh.Set(p.refresh.Peek() + 1)
	p.status.Set("")
}

func (p *panel) draft() (*config.Config, error) {
	c := p.base
	c.Mode = p.mode.Peek()
	c.Hotkey = strings.TrimSpace(p.hotkey.Peek())
	c.HotkeyEnabled = p.listen.Peek()
	c.RestoreClipboard = p.restore.Peek()
	c.RemoveTrailingSymbols = p.trim.Peek()
	c.ConvertChineseNumbers = p.convertNumbers.Peek()
	c.Statistics.Enabled = p.collect.Peek()
	sv := &c.SenseVoice
	sv.Language = p.language.Peek()
	sv.ModelDir = strings.TrimSpace(p.dir.Peek())
	sv.UseITN = p.itn.Peek()
	for _, n := range p.notifications {
		*n.field(&c.Notifications) = n.value.Peek()
	}
	for _, f := range []struct {
		name  string
		value *ui.Signal[string]
		dest  *int
	}{
		{"预览间隔", p.preview, &sv.PreviewIntervalMs}, {"预览上限", p.maxInterval, &sv.PreviewMaxIntervalMs}, {"SenseVoice 线程", p.threads, &sv.NumThreads}, {"Qwen 线程", p.qthreads, &c.Qwen.NumThreads},
	} {
		v, err := strconv.Atoi(strings.TrimSpace(f.value.Peek()))
		if err != nil {
			return nil, fmt.Errorf("%s需填写整数", f.name)
		}
		*f.dest = v
	}
	var err error
	sv.PreviewBackoffFactor, err = strconv.ParseFloat(strings.TrimSpace(p.backoff.Peek()), 64)
	if err != nil {
		return nil, fmt.Errorf("退避系数需填写数字")
	}
	c.Qwen.Hotwords = []string{p.words.Peek()}
	c.Replacements, err = corrector.ParseReplacements(p.replacements.Peek())
	if err != nil {
		return nil, err
	}
	if err = c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func (p *panel) reload() {
	c, err := config.Load()
	if err != nil {
		p.status.Set(err.Error())
		return
	}
	p.reset(c)
	p.status.Set("已从磁盘重新载入")
}

func (p *panel) save() {
	if p.busy.Peek() {
		return
	}
	c, err := p.draft()
	if err != nil {
		p.status.Set(err.Error())
		return
	}
	if err = config.Save(c); err != nil {
		p.status.Set(err.Error())
		return
	}
	p.base = *c
	var startupErr error
	if p.startupError.Peek() == "" {
		startupErr = p.startup.save(p.startOnLogin.Peek())
	}
	p.words.Set(strings.Join(c.Qwen.Hotwords, "\n"))
	p.replacements.Set(c.Replacements.String())
	p.dir.Set(c.ModelBaseDir())
	p.busy.Set(true)
	p.status.Set("已保存，正在通知守护进程…")
	go func() {
		online, err := p.control("reload")
		msg := "已保存，下次启动生效"
		if online {
			msg = "已保存，下次录音生效"
		}
		if startupErr != nil {
			msg = "配置已保存，自启设置失败：" + startupErr.Error()
		} else if err != nil {
			msg = "已保存，重载提示：" + err.Error()
		} else if len(models.Check(c.ModelBaseDir(), c.Models())) > 0 {
			msg = "已保存，请在「模型与诊断」下载缺失文件"
		}
		p.update(func() { p.busy.Set(false); p.status.Set(msg) })
	}()
}

// Workers only pass snapshots across threads. All signals and widgets stay on
// the UI thread, even when the user changes tabs or closes during a download.
func (p *panel) update(fn func()) {
	if p.window != nil {
		p.window.Update(fn)
	}
}

func (p *panel) download() {
	if p.busy.Peek() {
		return
	}
	c, err := p.draft()
	if err != nil {
		p.status.Set(err.Error())
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.busy.Set(true)
	p.downloading.Set(true)
	p.progress.Set("正在检查已有文件…")
	p.status.Set("")
	go func() {
		defer cancel()
		emit := func(s string) { p.update(func() { p.progress.Set(s) }) }
		err := models.DownloadMissing(ctx, c.ModelBaseDir(), c.Models(), emit, func(d models.DownloadProgress) { emit(d.Model + " · " + d.String()) })
		p.update(func() {
			p.cancel = nil
			p.busy.Set(false)
			p.downloading.Set(false)
			p.refresh.Set(p.refresh.Peek() + 1)
			switch {
			case err == nil:
				p.progress.Set(c.ModeLabel() + "模式所需模型已就绪。保存并应用后生效。")
			case ctx.Err() != nil:
				p.progress.Set("下载已取消，已完成的文件会保留。")
			default:
				p.progress.Set("下载失败：" + err.Error())
			}
		})
	}()
}

func (p *panel) diagnose() {
	c, err := p.draft()
	if err != nil {
		p.status.Set(err.Error())
		return
	}
	p.busy.Set(true)
	p.checks.Set("检查中…")
	go func() {
		var lines []string
		for _, r := range doctor.Run(c) {
			mark := "通过"
			if !r.OK {
				mark = "注意"
			}
			lines = append(lines, fmt.Sprintf("%s  ·  %s\n%s", mark, r.Name, r.Detail))
		}
		p.update(func() { p.checks.Set(strings.Join(lines, "\n\n")); p.busy.Set(false) })
	}()
}

type period struct {
	Label                                                        string
	Days                                                         int
	SuccessfulInputs, Characters, HanCharacters, CorrectedInputs uint64
	RecordingDuration, InputDuration                             string
}

func statsPeriod(label string, agg stats.Aggregate) period {
	c := agg.Totals
	return period{label, agg.Days, c.SuccessfulInputs, c.Characters, c.HanCharacters, c.CorrectedInputs, stats.FormatDuration(c.RecordingDurationMS), stats.FormatDuration(c.InputDurationMS)}
}

func statsText() string {
	root := config.StatsDir()
	now := time.Now()
	var lines []string
	for _, q := range []struct {
		label string
		days  int
	}{{"今日", 1}, {"最近 30 天", 30}, {"全部累计", 0}} {
		var a stats.Aggregate
		var err error
		if q.days == 0 {
			a, err = stats.LoadAll(root)
		} else {
			a, err = stats.LoadRecent(root, now, q.days)
		}
		if err != nil {
			return err.Error()
		}
		t := statsPeriod(q.label, a)
		lines = append(lines, fmt.Sprintf("%s   ·   %d 次输入   ·   %d 字符（汉字 %d）\n录音 %s    输入总耗时 %s    文本调整 %d 次", t.Label, t.SuccessfulInputs, t.Characters, t.HanCharacters, t.RecordingDuration, t.InputDuration, t.CorrectedInputs))
	}
	return strings.Join(lines, "\n\n")
}

func (p *panel) refreshStats() {
	p.busy.Set(true)
	p.counts.Set("读取中…")
	go func() {
		_, _ = p.control("flush")
		text := statsText()
		p.update(func() { p.counts.Set(text); p.busy.Set(false) })
	}()
}
