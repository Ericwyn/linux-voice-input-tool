# 使用指南

[项目首页](../README.md) · [安装与构建](build.md) · [语音识别](#语音识别) · [热词与纠错](#热词与纠错) · [命令行](#命令行) · [配置文件](#配置文件) · [排查问题](#排查问题)

## 桌面与快捷键

从应用菜单启动 **Linux Voice Input**，或运行 `linux-voice-input --daemon`。默认快捷键是 `Alt+Shift+G`：按一次开始录音，再按一次结束。录音不足一秒会被忽略。想取消录音，点击托盘菜单里的「录音中」即可。

在托盘菜单里选择「设置」，或运行 `linux-voice-input --settings`。GNOME AppIndicator 单击打开菜单，双击打开或唤回设置；其他桌面可能是单击打开设置、右键打开菜单。关闭设置不会退出托盘。

- **语音识别**：选择模式，设置语种、预览间隔和推理线程数。
- **热词与纠错**：设置个人热词、中文数字转换和强制替换。
- **常规设置**：修改快捷键、开机自启、剪贴板恢复、句尾标点和桌面通知。
- **模型与诊断**：下载所选模式需要的模型，或点击「运行检查」查看缺失项。
- **使用统计**：选择是否记录本地汇总数据，查看输入次数、字数和耗时。
- [关于](../assets/about.png)：查看版本、作者和反馈入口。

点击「保存并应用」或按 `Ctrl+S`，改动从下次录音起生效。如果提示配置已在别处修改，先用「重新载入」读取磁盘上的配置再编辑。

### GNOME Wayland 授权

首次启动时，确认系统分配的全局快捷键。实际按键以 GNOME 的授权为准，之后可在系统「设置 → 应用 → Linux Voice Input → 全局快捷键」中调整。

首次粘贴时，GNOME 可能请求「远程控制」权限。程序通过桌面门户模拟 `Ctrl+V`，通过 XWayland 写入剪贴板。请松开快捷键并保持目标输入框有焦点。授权令牌保存在 `~/.linux-voice-input/remote-desktop.token`。

### 使用系统自定义快捷键

不想常驻托盘时，可以在系统键盘设置中把快捷键绑定到 `linux-voice-input --record`（必要时填写程序绝对路径）。第一次触发启动录音，第二次触发完成输入并退出。若托盘已在运行，命令会转发给它。不要让系统和托盘同时注册同一组按键。

### 开机自启

打开「设置 → 常规设置 → 开机自启」，切换后点「保存并应用」。下次当前用户登录图形桌面时自动启动托盘，不弹出设置窗口。关闭开关不会结束正在运行的守护进程。新装默认关闭，安装包不会替用户修改登录偏好。

开关读取 `$XDG_CONFIG_HOME/autostart`（默认 `~/.config/autostart`）里的 `io.github.ericwyn.LinuxVoiceInput.desktop`，也识别旧的 `linux-voice-input.desktop`。关闭时会设置 `Hidden=true`，保留其他自定义内容。标准安装会使用 `linux-voice-input --daemon`；请确保桌面登录环境的 `PATH` 包含程序所在目录。若命令不在 `PATH`，保存时会使用当前程序的绝对路径。

[查看开机自启设置截图](../assets/startup.png)

## 语音识别

默认的快速模式只需 SenseVoice。首次使用时，在「模型与诊断」中点击「下载所选模式的模型」。要使用高精度模式，先在「语音识别」中选择「高精度」，再下载模型，最后点击「保存并应用」。面板按当前选择下载，不必先保存。

![识别模式和语音预览](../assets/settings.png)

两种模式都用 SenseVoice 预览，长句会自动降低预览频率。高精度模式在停录后用 Qwen3-ASR 识别，最终文字可能与预览不同。超过 12 秒的录音会在音量较低的位置分段处理。Qwen 缺失、校验失败或未返回可用文本时，程序会提示并改用 SenseVoice 识别整段录音。

只有 SenseVoice 常驻内存。高精度模式在开始录音时后台加载 Qwen，空闲 10 秒或切回快速模式后卸载。连续录音可复用模型；短句可能要等待首次加载。如果希望降低识别时的内存峰值，请选快速模式。

### 模型下载与离线部署

SenseVoice INT8 压缩包约 155 MB，来自 GitHub Releases。高精度模式额外下载约 942 MiB 的 Qwen3-ASR 0.6B INT8 文件，来自 ModelScope 的 `zengshuishui/Qwen3-ASR-onnx`，逐个校验 SHA-256。已有的有效文件可以复用。

命令行按已保存的模式下载并检查运行库。网络受限时，可仅为这次下载设置代理，请按实际情况修改地址：

```bash
HTTPS_PROXY=http://127.0.0.1:10808 linux-voice-input --download-models
```

默认模型目录为 `~/.linux-voice-input/models/`。手动部署时，SenseVoice 子目录为 `sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17/`，Qwen 子目录为 `sherpa-onnx-qwen3-asr-0.6B-int8-2026-03-25/`，对应文件和摘要见 [models/qwen.go](../models/qwen.go)。保持 `tokenizer/` 层级，不能直接使用 PyTorch 权重。

## 热词与纠错

![中文数字转换、个人热词和强制替换](../assets/corrections.png)

### 中文数字转阿拉伯数字

在第二个页签「热词与纠错」中打开「中文数字转阿拉伯数字」，点击「保存并应用」。该开关默认关闭。开启后，快速、高精度、回退识别和 `--test` 都会转换最终文字，不改变录音预览。

| 识别文字 | 转换结果 |
| --- | --- |
| 三千一百二十八 | `3128` |
| 一点五四、一.五四、负零点零五零 | `1.54`、`1.54`、`-0.050` |
| 一千二、一千零二、两万五 | `1200`、`1002`、`25000` |
| 验证码零零六九、版本零点二十点零 | `验证码0069`、`版本0.20.0` |
| 幺九二点幺六八点零点幺 | `192.168.0.1` |
| 百分之十二点五、四分之一 | `12.5%`、`1/4` |
| 下午三点十五分、等待三点五分钟 | `下午3点15分`、`等待3.5分钟` |

**先应用强制替换，再转换数字。** 数字里的「幺」已按 `1` 处理，不用单独配置。如果「幺九二」常被听成「腰九二」，可以填 `腰九二,一九二`，让程序先纠正错字，再转换整个 IP 地址。

转换按本地规则判断上下文，尽量保留「一起」「一点问题」「星期一」等说法。遇到有歧义的专名、口语或成语仍可能误判。

这个开关不会改变 SenseVoice 的「内置标点与数字规整」设置。关闭后，模型本身输出的阿拉伯数字仍会保留。

### 个人热词

输入正确写法，例如 `Golang`、`Redis`、`线程池`，每行一词，或用中英文逗号分隔。保存时自动去重，保留首次拼写。切回快速模式不会丢失词表。清空并保存即可关闭热词提示。

热词只在高精度模式的 Qwen 最终识别中使用。建议优先写最常用且容易错的专有名词，不要填整句或大量无关词。例如，加入 `C++` 后，若句尾识别为 `C++。`，去尾功能会保留 `++`。最多可填 48 个热词，每个词不超过 64 个 UTF-8 字节，合计不超过 224 字节（含分隔符）。

### 强制替换

打开「设置 → 热词与纠错」，在「强制替换」里每行写一条 `原词,纠错词`，然后点击「保存并应用」。例如：

```text
金牌模型,精排模型
瑞迪斯,Redis
现成池,线程池
```

无论使用快速、高精度还是回退识别，原文 `用瑞迪斯缓存金牌模型的结果` 都会变成 `用Redis缓存精排模型的结果`。它不会改变预览或占用热词额度。清空并保存即可关闭。

规则区分大小写，按字面匹配，支持中英文逗号。空行忽略，重复行去重，同一原词指定不同结果时会提示冲突行号。同一位置优先匹配长词，替换结果不再参与下一次匹配。建议写完整术语，避免过短的词误伤其他内容。

## 命令行

```text
linux-voice-input [选项]

选项:
  --record           触发录音开关：有守护进程则转发给它，否则独立运行一次
  --daemon           以常驻守护进程运行（系统托盘 + 全局热键；编辑配置后可从托盘重载）
  --test             测试模式：录音 3 秒并识别，用于验证配置是否正确
  --settings         打开 MyGo 原生设置窗口
  --download-models  下载当前模式所需模型与运行库
  --check-config     检查配置与环境依赖，并打印报告
  --stats            查看统计；可附加 --days N 或 --month YYYY-MM
  -v, --version      显示版本号
  -h, --help         显示本帮助信息（无参数时默认显示）
```

## 配置文件

配置路径为 `~/.linux-voice-input/config.yaml`。示例只列常用字段，省略项继承默认值。手动修改后用托盘「重载配置」。

```yaml
mode: fast                       # fast 或 accurate
sensevoice:
  model_dir: ""                  # 留空使用默认模型根目录；自定义请填绝对路径
  language: auto                 # auto / zh / en / yue / ja / ko
  use_itn: true
  num_threads: 4
  preview_interval_ms: 1000      # 0 关闭预览
  preview_max_interval_ms: 5000  # 0 不封顶
  preview_backoff_factor: 1.0
qwen3_asr:
  num_threads: 4
  hotwords: []                   # 例：[Redis, Docker, 线程池]
replacements: |-                 # 可选，每行：原词,纠错词
  金牌模型,精排模型
  瑞迪斯,Redis
audio:
  sample_rate: 16000
hotkey: alt+shift+g
hotkey_enabled: true
restore_clipboard: true
remove_trailing_symbols: true
convert_chinese_numbers: false   # 中文数字转阿拉伯数字，独立于 SenseVoice 的 use_itn
statistics:
  enabled: false
```

旧版配置没有 `mode` 时按快速模式载入，保留支持的本地偏好、热键、统计及模型目录。首次保存带废弃字段的配置时，先留一份仅用户可读写的 `config.yaml.pre-dual-mode`，随后原子写入精简版。备份可能含旧凭据，请勿公开。旧模型文件不主动删除。升级前退出旧版守护进程；回滚时一并恢复旧配置和旧可执行文件及其运行库。

原先启用的纯文本替换词典仍可用，由 `dictionary` 指定路径，空值关闭。旧词典的 `正确词=误识别词` 写法只适用于该文件，见[示例](corrections.example.txt)。粘贴前依次应用旧词典、可选的去尾处理、强制替换和可选的数字转换。新用户只需在面板填写强制替换规则。

## 本地统计

```bash
linux-voice-input --stats                  # 今日、最近 7/30 天、全部累计
linux-voice-input --stats --days 30        # 最近 30 个本地自然日
linux-voice-input --stats --month 2026-08  # 指定月份
```

统计开启后，只有成功执行 `Ctrl+V` 的语音输入会被计入；取消、过短、空结果、识别失败、粘贴失败和 `--test` 均不统计。统计日文件不会保存识别文本、纠错后文本或逐次输入记录。普通运行日志不记录预览和最终识别文本；`--test` 会在终端显示本次结果。

每个本地自然日写入一个 JSON 文件，并按年月分目录：

```text
~/.linux-voice-input/stats/YYYY/MM/DD.json
```

例如 `~/.linux-voice-input/stats/2026/08/26.json`。每个文件包含当天总计和按识别引擎汇总，主要字段为：

| 字段 | 口径 |
| --- | --- |
| `successful_inputs` | 成功粘贴次数 |
| `characters` | 排除 Unicode 空白后的 rune 数；标点和 emoji 也计入 |
| `han_characters` | 其中属于 Unicode Han 字符集的汉字数 |
| `recording_duration_ms` | 开始录音到用户停止录音的累计毫秒数 |
| `input_duration_ms` | 开始录音到文字实际注入窗口的累计毫秒数，包含识别和纠错，不含剪贴板恢复等待 |
| `corrected_inputs` | 最终文本与识别原文不同的输入次数（包括去尾符号） |
| `correction_edits` | 纠错前后文本的 rune 级 Levenshtein 编辑数 |
| `correction_strategy_inputs` | 每个纠错策略实际产生修改的输入次数 |

日文件是唯一数据源；最近 7/30 天、指定月份和全部累计都在查询时合并，不维护可能与日文件不一致的第二份总计。关闭统计只停止新增文件更新，不删除历史数据。

## 排查问题

先打开「模型与诊断 → 运行检查」，或在终端执行 `linux-voice-input --check-config`。

| 问题 | 处理方法 |
| --- | --- |
| GNOME 看不到托盘 | 安装 `gnome-shell-extension-appindicator`，在「扩展」中启用 AppIndicator 后重新登录。也可以直接运行 `linux-voice-input --settings`。 |
| 识别结果为空 | 检查麦克风和模型状态。运行 `linux-voice-input --test` 录音 3 秒，在终端查看识别结果。 |
| X11 无法粘贴 | 确认已安装 `xdotool`，并检查 `xdotool getactivewindow` 是否能获取窗口。无需安装 `xclip`。 |
| GNOME Wayland 无法粘贴 | 确认已安装桌面项、XWayland 和桌面门户。若授权失效，移除 `~/.linux-voice-input/remote-desktop.token` 后重试授权。 |
| 缺少 `.so` 文件 | 重新安装完整的 [deb 或自包含包](build.md)，不要只复制可执行文件。 |

运行 `tail -f ~/.linux-voice-input/run.log` 可查看配置路径、阶段耗时和错误。日志保留最近 3 天。
