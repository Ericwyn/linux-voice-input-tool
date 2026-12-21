package settings

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"linux-voice-input/assets"
	"linux-voice-input/config"
	"linux-voice-input/models"
	"linux-voice-input/version"
)

const (
	statsTab = 4
	aboutTab = 5
)

var (
	muted = s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	title = s.Of(s.FontSize(16), s.FontWeight(s.Bold))
	row   = s.Of(s.Align(s.Center), s.Gap(12))
	card  = s.Of(s.Padding(18), s.Gap(13), s.Radius(12), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
)

func (p *panel) view() {
	ui.Shortcut(ui.Cmd, ui.KeyS, p.save)
	ui.Shortcut(ui.Cmd, ui.KeyW, func() {
		if p.window != nil {
			p.window.Close()
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		ui.Row().Style(row, s.Padding(22, 26, 14, 26)).Children(func() {
			if icon, err := ui.DecodeBitmap(assets.TrayIconPNG); err == nil {
				ui.Image(icon).Style(s.Width(40), s.Height(40))
			}
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text("语音输入设置").Style(s.FontSize(21), s.FontWeight(s.Bold))
				ui.Text(version.Name + "  ·  v" + version.Version).Style(muted)
			})
			ui.Spacer()
			ui.Text("本地离线识别").Style(muted)
		})
		ui.Row().Style(s.PaddingX(18)).Children(func() {
			ui.Tabs(p.tab, "语音识别", "热词与纠错", "常规设置", "模型与诊断", "使用统计", "关于").Label("设置分区")
		})
		ui.Divider()
		ui.TabPanels(p.tab,
			func() { scroll(p.recognition) },
			func() { scroll(p.corrections) },
			func() { scroll(p.general) },
			func() { scroll(p.tools) },
			func() { scroll(p.statistics) },
			func() { scroll(about) },
		)
		ui.Show(func() bool { return p.tab.Get() != aboutTab }, func() {
			ui.Divider()
			ui.Row().Style(row, s.Padding(14, 24)).Children(func() {
				ui.Text(p.status).Style(muted, s.Grow(1), s.MinWidth(0))
				ui.Button("重新载入").Disabled(p.busy).OnClick(p.reload)
				ui.PrimaryButton("保存并应用").Disabled(p.busy).OnClick(p.save)
			})
		})
	})
	ui.Watch(p.tab.Get, func(int, int) {
		if p.tab.Peek() == statsTab && !p.busy.Peek() {
			p.refreshStats()
		}
	})
}

func scroll(fn func()) {
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() { ui.Column().Style(s.Gap(18), s.Padding(20, 26)).Children(fn) })
}

func (p *panel) choice(mode, label, description string) {
	ui.RadioBase(p.mode, mode).Label(label).Style(s.Direction(s.Vertical), s.Align(s.Start), s.Grow(1), s.Width(0), s.Gap(7), s.Padding(15, 17), s.Radius(11), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Checked(s.BorderColor(s.Palette.Accent))).Children(func() {
		ui.Row().Style(row, s.Width(s.Fill)).Children(func() {
			ui.Text(label).Style(title)
			ui.Spacer()
			ui.Column().Style(s.Width(15), s.Height(15), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong), s.Dynamic(func() s.Attr {
				if p.mode.Get() == mode {
					return s.Of(s.BorderColor(s.Palette.Accent), s.BorderWidth(5))
				}
				return s.Attr{}
			}))
		})
		ui.Text(description).Style(muted)
	})
}

func (p *panel) recognition() {
	ui.Column().Style(s.Gap(14)).Children(func() {
		ui.Text("识别模式").Style(title)
		ui.RadioGroup(func() {
			p.choice(config.Fast, "快速", "SenseVoice 预览与识别 · 默认")
			p.choice(config.Accurate, "高精度", "SenseVoice 预览 · Qwen3-ASR 识别")
		}).Label("识别模式").Style(s.Direction(s.Horizontal), s.Gap(12))
		ui.Text(p.readiness).Style(muted)
	})
	group("语音与预览", func() {
		ui.Row().Style(row).Children(func() {
			ui.Text("SenseVoice 识别语种")
			ui.Spacer()
			ui.SelectNamed(p.language, []string{"auto", "zh", "en", "yue", "ja", "ko"}, func(v string) string {
				return map[string]string{"auto": "自动检测", "zh": "普通话", "en": "英语", "yue": "粤语", "ja": "日语", "ko": "韩语"}[v]
			}).Label("识别语种").Style(s.Width(205))
		})
		toggle("SenseVoice 内置标点与数字规整", p.itn)
		fieldPair("预览间隔 (ms)", p.preview, "间隔上限 (ms)", p.maxInterval)
		ui.Text("预览间隔设为 0 可关闭预览，间隔上限设为 0 表示不限。").Style(muted)
		field("预览退避系数", p.backoff)
		fieldPair("SenseVoice 线程数", p.threads, "Qwen3-ASR 线程数", p.qthreads)
	})
}

func (p *panel) corrections() {
	size := ui.Current().Size()
	ui.Column().Style(card).Children(func() {
		toggle("中文数字转阿拉伯数字", p.convertNumbers)
		ui.Text("三千一百二十八 → 3128　·　一点五四 → 1.54　·　百分之五 → 5%").Style(muted)
	})
	ui.Row().Style(s.Gap(16), s.Align(s.Start)).Children(func() {
		height := func() float32 { return max(150, size.Get().Height-500) }
		editor("个人热词", p.words, height, func() string {
			words, err := config.ParseHotwords(p.words.Get())
			if err != nil {
				return "请检查词表"
			}
			return fmt.Sprintf("%d 词 · %d / %d 字节", len(words), len(strings.Join(words, ",")), config.MaxHotwordBytes)
		}, func() string {
			if p.mode.Get() == config.Fast {
				return "切换到高精度后生效。"
			}
			return "为 Qwen3-ASR 提示正确写法。"
		}, "Golang\nRedis\n线程池", "每行一词，也可用逗号分隔")
		editor("强制替换", p.replacements, height, func() string {
			n := 0
			for line := range strings.SplitSeq(p.replacements.Get(), "\n") {
				if strings.TrimSpace(line) != "" {
					n++
				}
			}
			return fmt.Sprintf("%d 条规则", n)
		}, func() string { return "两种模式均生效，只替换最终文字。" }, "金牌模型,精排模型\n瑞迪斯,Redis", "每行一条：原词,纠错词")
	})
	ui.Text("先应用强制替换，再转换数字。两项都不影响录音预览。").Style(muted)
}

func editor(label string, value *ui.Signal[string], height func() float32, count, hint func() string, example, format string) {
	ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(10)).Children(func() {
		ui.Row().Style(row).Children(func() {
			ui.Text(label).Style(title)
			ui.Spacer()
			ui.Text(count).Style(muted)
		})
		ui.Text(hint).Style(muted)
		ui.TextArea(value).Placeholder(example).Label(label).Style(s.Height(height), s.FontSize(15), s.Padding(12))
		ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
			ui.Text(format).Style(muted, s.Grow(1), s.MinWidth(0))
			ui.Button("清空").Label("清空" + label).Disabled(func() bool { return value.Get() == "" }).OnClick(func() { value.Set("") })
		})
	})
}

func (p *panel) readiness() string {
	p.refresh.Get()
	accurate := p.mode.Get() == config.Accurate
	root := strings.TrimSpace(p.dir.Get())
	if root == "" {
		root = config.DefaultModelDir()
	}
	missing := models.Check(root, models.Required(accurate))
	if len(missing) != 0 {
		return "缺少 " + missing[0].Model + "，请在「模型与诊断」下载。"
	}
	if accurate {
		return "模型文件已就绪   ·   Qwen3-ASR 随录音加载，空闲 10 秒后释放"
	}
	return "模型文件已就绪   ·   SenseVoice INT8"
}

func field(label string, v *ui.Signal[string]) {
	ui.Row().Style(row).Children(func() { ui.Text(label); ui.Spacer(); ui.TextInput(v).Label(label).Style(s.Width(205)) })
}

func fieldPair(left string, a *ui.Signal[string], right string, b *ui.Signal[string]) {
	compact := func(label string, value *ui.Signal[string]) {
		ui.Row().Style(row, s.Grow(1), s.Width(0)).Children(func() {
			ui.Text(label)
			ui.Spacer()
			ui.TextInput(value).Label(label).Style(s.Width(86))
		})
	}
	ui.Row().Style(s.Gap(24)).Children(func() { compact(left, a); compact(right, b) })
}

func toggle(label string, v *ui.Signal[bool]) {
	ui.Row().Style(row).Children(func() { ui.Text(label); ui.Spacer(); ui.Switch(v, "").Label(label) })
}

func group(label string, fn func()) {
	ui.Column().Style(card).Children(func() { ui.Text(label).Style(title); fn() })
}

func (p *panel) general() {
	group("启动", func() {
		ui.Row().Style(row).Children(func() {
			ui.Text("开机自启")
			ui.Spacer()
			ui.Switch(p.startOnLogin, "").Label("开机自启").Disabled(func() bool { return p.startupError.Get() != "" })
		})
		ui.Text(func() string {
			if msg := p.startupError.Get(); msg != "" {
				return msg
			}
			return "登录桌面后自动启动托盘，不弹出设置窗口。"
		}).Style(muted)
	})
	group("热键与输入", func() {
		toggle("启用全局热键", p.listen)
		field("录音快捷键", p.hotkey)
		ui.Text("GNOME Wayland 的实际快捷键由系统授权面板决定。").Style(muted)
		toggle("粘贴后还原剪贴板", p.restore)
		toggle("去掉句尾标点和符号", p.trim)
	})
	group("桌面通知", func() {
		for _, n := range p.notifications {
			toggle(n.label, n.value)
		}
	})
}

func (p *panel) tools() {
	group("本地模型", func() {
		ui.Text(p.readiness)
		ui.Text("模型根目录").Style(muted)
		ui.TextInput(p.dir).Label("模型根目录").Placeholder(config.DefaultModelDir())
		ui.Text("快速只需 SenseVoice。高精度还需约 942 MiB 的 Qwen3-ASR 0.6B INT8 文件。").Style(muted)
		ui.Row().Style(row).Children(func() {
			ui.Button("下载所选模式的模型").Disabled(p.busy).OnClick(p.download)
			ui.Show(p.downloading, func() {
				ui.Button("取消下载").OnClick(func() {
					if p.cancel != nil {
						p.cancel()
					}
				})
			})
		})
		ui.Text(p.progress).Style(muted)
	})
	group("环境检查", func() {
		ui.Text("按当前选项检查模型、运行库和桌面环境，无需先保存。").Style(muted)
		ui.Button("运行检查").Disabled(p.busy).OnClick(p.diagnose)
		ui.Text(p.checks).Style(muted)
	})
}

func (p *panel) statistics() {
	group("使用统计", func() {
		toggle("记录本地使用统计", p.collect)
		ui.Text("仅按日汇总输入次数、字符数与耗时，不在统计中存储识别文本。").Style(muted)
	})
	group("输入情况", func() { ui.Text(p.counts); ui.Button("刷新统计").Disabled(p.busy).OnClick(p.refreshStats) })
}

func about() {
	ui.Column().Style(s.Align(s.Center), s.Gap(6), s.Padding(8, 0, 10, 0)).Children(func() {
		if icon, err := ui.DecodeBitmap(assets.AppIconPNG); err == nil {
			ui.Image(icon).Style(s.Width(88), s.Height(88))
		}
		ui.Text(version.Name).Style(s.FontSize(24), s.FontWeight(s.Bold))
		ui.Text("版本 v" + version.Version).Style(muted)
		ui.Text("面向 Linux 桌面的离线语音输入工具").Style(muted)
	})
	ui.Column().Style(card).Children(func() {
		projectLink("作者", version.Author, "https://github.com/"+version.Author)
		ui.Divider()
		projectLink("GitHub", version.Repository, version.Repository)
		ui.Divider()
		projectLink("版本发布", "查看所有版本 ↗", version.Repository+"/releases")
		ui.Divider()
		projectLink("问题反馈", "提交 Issue ↗", version.Repository+"/issues")
	})
	ui.Row().Style(s.Justify(s.Center)).Children(func() {
		ui.Text("SenseVoice  ·  Qwen3-ASR  ·  sherpa-onnx  ·  MyGo").Style(muted)
	})
}

func projectLink(label, text, url string) {
	ui.Row().Style(row).Children(func() {
		ui.Text(label)
		ui.Spacer()
		ui.Link(text, url)
	})
}
