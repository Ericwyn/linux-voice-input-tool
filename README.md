# Linux Voice Input

[v0.20.0 发布说明](docs/releases/v0.20.0.md) · [安装 deb](#打包并安装-debubuntu--debian-amd64) · [强制替换](#强制替换)

面向 Ubuntu 桌面（X11 与 GNOME Wayland）的轻量语音输入工具。按一次快捷键开始录音，再按一次停止并识别，识别结果自动粘贴到当前光标所在的输入框。

- **不与输入法冲突**：识别结果通过「写入剪贴板 + 模拟 `Ctrl+V`」上屏，既不注入也不注册为输入法框架，因此与 ibus / fcitx 等中文输入法完全兼容、互不干扰，可与现有输入习惯并存。
- **两种本地模式**：默认用 SenseVoice 快速输入；可以改用 Qwen3-ASR 0.6B 做带个人热词的最终识别。语音和识别文本不发到云端。
- **原生设置**：托盘 → 设置，或 `linux-voice-input --settings`。MyGo 原生 Go 窗口，无浏览器、无 HTTP 设置服务。
- **桌面集成**：保留全局快捷键、录音中预览/取消、剪贴板恢复、通知开关、可选的本机统计与环境检查。

![录音演示](./assets/demo.gif)

## 选择模式

| 模式 | 录音预览 | 停录后最终识别 | 模型 |
|---|---|---|---|
| 快速（默认） | SenseVoice | SenseVoice | 只需 SenseVoice INT8 |
| 高精度 | SenseVoice | Qwen3-ASR 0.6B INT8 | 两个都需要 |

SenseVoice 预览按间隔重新识别已录音频，长句自动退避。两种模式均支持关闭预览。

**内存与响应时间**：守护进程只常驻 SenseVoice。高精度在开始录音时后台加载 Qwen，停录后才用它识别。会话结束后保留 10 秒供连续输入复用，空闲到期或切回快速时卸载。很短的录音可能还要等模型加载完成。该策略降低空闲内存，不限制推理峰值；如需全程保持低占用，请选择快速模式。

高精度的预览文字和最终结果可能不同。长于 12 秒的录音按低音量位置分段解码；个别跨段的术语或标点可能受影响。Qwen 缺失、校验失败或没有返回可用文本时，使用整段音频回退到 SenseVoice 并提示，统计按实际最终模型记录。

### 首次使用高精度

![MyGo 原生设置：识别模式、个人热词和强制替换](./assets/settings.png)

1. 从托盘打开「设置」→「识别与热词」，选 **高精度**。
2. 在「模型与诊断」点 **下载所选模式的模型**。无需先保存；已有正确的文件会复用。等待提示完成。
3. 在「识别与热词」填入正确写法，例如 `Golang`、`Redis`、`线程池`，每行一个词，也支持中英文逗号。点击 **保存并应用**（Ctrl+S）。保存时去重，保留首次拼写；切回快速模式不会丢失词表。
4. 下次录音生效；录音或粘贴中保存不会打断当前会话。热词只是识别提示，不是文本替换，不保证固定拼写。要关闭提示，清空并保存即可。

热词只在高精度模式的 Qwen 最终识别中使用。建议优先写最常用且容易错的专有名词，不要填整句或大量无关词。例如，加入 `C++` 后，若句尾识别为 `C++。`，去尾功能会保留 `++`。为给 512 token 的上下文留出声音和文本空间，应用限制最多 48 个词、单词最多 64 个 UTF-8 字节、合计最多 224 字节（含分隔符）。

### 强制替换

打开「设置 → 识别与热词」，在「强制替换」里每行写一条 `原词,纠错词`，然后点击「保存并应用」。例如：

```text
金牌模型,精排模型
瑞迪斯,Redis
现成池,线程池
```

无论使用快速、高精度还是回退识别，原文 `用瑞迪斯缓存金牌模型的结果` 都会变成 `用Redis缓存精排模型的结果`。它不会改变预览或占用热词额度。清空并保存即可关闭。

规则区分大小写，按字面匹配，支持中英文逗号。空行忽略，重复行去重，同一原词指定不同结果时会提示冲突行号。同一位置优先匹配长词，替换结果不再参与下一次匹配。建议写完整术语，避免过短的词误伤其他内容。

## 快速开始

### 1. 安装系统依赖

Ubuntu / Debian：

```bash
sudo apt install -y \
  build-essential pkg-config \
  portaudio19-dev libgtk-4-1 \
  xdotool   # 仅 X11 需要，Wayland 可省略
```

| 依赖 | 用途 |
| --- | --- |
| `build-essential`、`pkg-config` | 编译 cgo 依赖（gcc、make、查找 portaudio） |
| `libgtk-4-1` | MyGo 原生设置窗口需要 GTK 4.14+，不需要安装浏览器或 WebKitGTK |
| `portaudio19-dev` | 麦克风录音（编译时需要） |
| `xdotool` | 仅 X11：获取 / 激活窗口并模拟 `Ctrl+V`（Wayland 不需要） |

X11 剪贴板读写由程序通过 Go 的 `xgb` 依赖直接完成，不需要安装 `xclip`。

桌面通知直接通过会话总线的 freedesktop `org.freedesktop.Notifications` D-Bus 接口发送，无需 `gdbus`，兼容 GNOME / KDE / XFCE / dunst 等任意符合规范的通知服务。若会话总线不可用，会退化到 `notify-send`（来自 `libnotify-bin`）作为可选兜底，需要时再安装即可：

```bash
sudo apt install -y libnotify-bin
```

> **Wayland（如 Ubuntu 26.04 的 GNOME）**：程序会自动识别会话类型并切换实现，不需要 `xdotool`。
>
> - 剪贴板经 XWayland 写入，GNOME 会同步给原生 Wayland 应用。
> - `Ctrl+V` 通过 XDG 桌面门户的 RemoteDesktop 接口发送。首次粘贴时 GNOME 会弹出“远程控制”授权，允许后令牌保存在 `~/.linux-voice-input/remote-desktop.token`，之后不再询问；每次粘贴时顶栏会短暂出现远程控制图标。
> - 守护进程热键通过 GlobalShortcuts 门户注册，首次启动时 GNOME 会请求确认快捷键（可在弹窗中修改）。之后 GNOME 会一直使用已保存的快捷键，配置文件里的 `hotkey` 不再生效；要修改请到系统“设置 → 应用 → Linux Voice Input → 全局快捷键”。
> - 粘贴前会等热键松开再发送 `Ctrl+V`。如果仍按着 Alt/Shift 等修饰键，`Ctrl+V` 会变成别的组合键而粘贴失败，所以说完后请松开热键。
> - Wayland 不允许读取或切换其他窗口的焦点，结果会粘贴到粘贴时的焦点窗口。录音期间请不要切换窗口。
> - 门户依赖桌面项 `io.github.ericwyn.LinuxVoiceInput.desktop` 来识别本应用，`make install` 和 deb 都会安装该桌面项。

### 2. 构建

需要 Go 1.27.3+ 与 CGO（sherpa-onnx 的 C 共享库通过 Go 模块自动引入）。

```bash
git clone https://github.com/Ericwyn/linux-voice-input-tool.git linux-voice-input
cd linux-voice-input
go build -o linux-voice-input .
```

或使用 Makefile：

```bash
make build        # 编译二进制到当前目录
```

#### 安装到用户目录（可选）

`make install` 会编译、组装一个自包含目录（二进制 + 运行库），再调用分发包里的 `install.sh` 装到当前用户的 XDG 目录（无需 sudo）。本机安装与[分发到其他机器](#打包分发给其他机器自包含)走的是**同一套脚本**，行为一致：

```bash
make install
```

- 应用目录（二进制 + `lib/*.so`）→ `~/.local/share/linux-voice-input/`
- 命令链接 → `~/.local/bin/linux-voice-input`（软链到上面的二进制）
- 图标 → `~/.local/share/icons/hicolor/512x512/apps/linux-voice-input.png`
- 桌面项 → `~/.local/share/applications/io.github.ericwyn.LinuxVoiceInput.desktop`

> 与直接把二进制丢进 `bin/` 不同，这里把二进制连同它的运行库 `.so` 一起装进独立的应用目录，再用软链接暴露到 `PATH`。这样即使之后清理了 Go 模块缓存（`go clean -modcache`），已安装的应用仍能正常启动。

安装后可在应用菜单中搜索 “Linux Voice Input” 直接点击启动（以 `--daemon` 守护进程模式运行，自带托盘和全局热键）。若要卸载：

```bash
make uninstall
```

> 想装到系统级路径可传入 `PREFIX`，例如 `sudo make install PREFIX=/usr/local`（卸载需用相同的 `PREFIX`）。若 `~/.local/bin` 不在 `PATH` 中，命令行调用请先将其加入 `PATH`。

#### 打包并安装 deb（Ubuntu / Debian amd64）

在已满足构建依赖的机器上运行 `make deb`（也可运行 `./packaging/build-deb.sh`）。需要 `dpkg-deb`，打包不需要 sudo，不会安装或启动应用。默认文件名为 `dist/linux-voice-input_<应用版本>-1_amd64.deb`，其中应用版本来自 `version/version.go`。

```bash
make deb
# 按实际产物名选择一个文件，不要把旧版本一起传给 apt
sudo apt install ./dist/linux-voice-input_0.20.0-1_amd64.deb
```

两种安装都使用 `bundle-dir` 和 `packaging/install.sh`，包含相同的可执行文件、私有运行库、图标和桌面入口，不打包模型和个人数据。区别是安装范围与文件由谁管理：

| | `make install` 默认 | deb |
|---|---|---|
| 范围 | 当前用户，无需 sudo | 系统所有用户，apt 管理依赖 |
| 程序与运行库 | `~/.local/share/linux-voice-input/` | `/usr/lib/linux-voice-input/` |
| 命令 | `~/.local/bin/linux-voice-input` | `/usr/bin/linux-voice-input` |
| 卸载 | `make uninstall` | `sudo apt remove linux-voice-input` |

**从用户安装切换到 deb**：先退出设置和托盘，确认 apt 安装成功后，在源码目录执行 `make uninstall`（不要 sudo）并运行 `hash -r`，避免用户级命令或桌面项仍指向旧版本。运行 `/usr/bin/linux-voice-input --daemon` 或从应用菜单启动。打开「常规设置」检查开机自启并点一次「保存并应用」，可更新以前写死的启动路径。同一用户继续使用 `~/.linux-voice-input/` 下的配置、模型和历史统计。

同版本本地重打包可以用 `sudo apt install --reinstall ./dist/对应文件.deb`，也可以用 `make deb DEB_VERSION=0.20.0-2` 提升包修订号。

GitHub Actions 在主分支推送、PR、手动触发和发布 Release 时执行 `make bundle deb`，将 ZIP 与 deb 分别保存为工作流制品。发布 Release 时，两者也会直接附在该版本下。要在本地比较安装内容，可用 `make install PREFIX=/usr DESTDIR=/绝对路径/临时目录` 暂存，不要直接覆盖 apt 管理的文件。

#### 打包分发给其他机器（自包含）

本地引擎依赖 sherpa-onnx 的 C 共享库（`libsherpa-onnx-c-api.so`、`libonnxruntime.so`）。在本机开发时，这些 `.so` 通过 Go 模块自动引入、由链接时写入的 rpath 指向模块缓存，因此 `go build` 出来的二进制直接可跑。但若把二进制单独拷到**没有 Go 环境**的其他机器，它会因找不到这些 `.so` 而无法启动。

`make bundle` 会生成一个自包含、可直接拷走的目录（及对应压缩包），把二进制、所需 `.so`、图标以及安装脚本一起打包：

```bash
make bundle
```

产物：

- 目录 `dist/linux-voice-input/`，含二进制、同级 `lib/*.so`、`icon.png`、`install.sh`、`uninstall.sh`
- 压缩包 `dist/linux-voice-input-linux-x64.tar.gz`

二进制在构建时额外写入了 `$ORIGIN/lib` 相对 rpath，因此会优先加载同目录下 `lib/` 里的 `.so`。把压缩包拷到任意 x86_64 Linux 机器上，目标机器无需 Go 和 make，但需有 `libportaudio2`、GTK 4.14+（设置窗口）及对应桌面环境依赖。

**方式一：安装为本地应用（推荐）**

解压后进入目录运行内置的 `install.sh`，它会把应用装到用户目录并在应用菜单中注册：

```bash
tar xzf linux-voice-input-linux-x64.tar.gz
cd linux-voice-input
./install.sh                              # 每用户安装到 ~/.local（无需 sudo）
# 或系统级安装：
sudo ./install.sh --prefix /usr/local
```

安装内容：

- 应用目录（二进制 + `lib/`）→ `<prefix>/share/linux-voice-input/`（前缀为 `/usr` 时使用 `/usr/lib/linux-voice-input/`）
- 命令链接 → `<prefix>/bin/linux-voice-input`（软链，`$ORIGIN` 按真实路径解析，仍能找到运行库）
- 图标 → `<prefix>/share/icons/hicolor/512x512/apps/`
- 桌面项 → `<prefix>/share/applications/`（用绝对路径以 `--daemon` 启动）

安装后可在应用菜单搜索 “Linux Voice Input” 点击启动，或在终端运行 `linux-voice-input --daemon`。卸载运行同目录的 `./uninstall.sh`（与安装用相同的 `--prefix`），它保留 `~/.linux-voice-input` 下的配置与模型。

**方式二：免安装，直接运行**

```bash
tar xzf linux-voice-input-linux-x64.tar.gz
./linux-voice-input/linux-voice-input --daemon
```

> `make bundle` 里的 `.so` 直接取自 Go 模块缓存，与二进制链接的版本严格一致（版本由 `go.mod` 里的 `sherpa-onnx-go-linux` 决定），无需联网。

#### 手动补齐运行库（缺 `.so` 时）

如果一个二进制启动时报 `error while loading shared libraries: libsherpa-onnx-c-api.so: cannot open shared object file`，说明运行库缺失。有两种补法：

- **让程序自动下载**：`./linux-voice-input --download-models` 在下载模型的同时，会把运行库下载并解压到二进制同目录的 `lib/`（前提是二进制本身还能启动，例如开发构建）。
- **手动下载放置**：从官方 Release 下载对应版本的共享库包（版本需与 `go.mod` 中的 `sherpa-onnx-go-linux` 一致，当前为 v1.13.4），解压后把 `lib/` 下的 `.so` 放到二进制同目录的 `lib/` 里：

```bash
curl -fLO https://github.com/k2-fsa/sherpa-onnx/releases/download/v1.13.4/sherpa-onnx-v1.13.4-linux-x64-shared-lib.tar.bz2
tar xjf sherpa-onnx-v1.13.4-linux-x64-shared-lib.tar.bz2
mkdir -p lib && cp sherpa-onnx-v1.13.4-linux-x64-shared-lib/lib/*.so lib/
```

放好后运行 `./linux-voice-input --check-config`，「sherpa-onnx 库」一项应显示为就绪，并列出实际解析到的目录。

### 3. 下载模型

```bash
./linux-voice-input --download-models
```

默认只下载精简的 SenseVoice INT8 包（压缩包约 155 MB，来自 GitHub Release）。高精度追加 Qwen3-ASR 0.6B（约 942 MiB，来自 ModelScope `zengshuishui/Qwen3-ASR-onnx`）。Qwen 文件逐个校验 SHA-256 后落盘。CLI 按已保存的配置下载模型并检查运行库；面板按当前选中的模式下载模型。只有主动下载才需要联网。网络受限时，可以只为本次命令指定 `HTTPS_PROXY`：

```bash
HTTPS_PROXY=http://127.0.0.1:10808 ./linux-voice-input --download-models
```

默认模型目录为 `~/.linux-voice-input/models/`。手动部署时，SenseVoice 子目录为 `sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17/`，Qwen 子目录为 `sherpa-onnx-qwen3-asr-0.6B-int8-2026-03-25/`，对应文件和摘要见 [models/qwen.go](models/qwen.go)。保持 `tokenizer/` 层级，不能直接使用 PyTorch 权重。

### 4. 验证与运行

检查环境依赖和模型是否就绪：

```bash
./linux-voice-input --check-config
```

录音 3 秒做一次识别，验证整条链路：

```bash
./linux-voice-input --test
```

一切正常后，即可通过 [Ubuntu 快捷键](#ubuntu-快捷键) 或 [守护进程](#图形界面守护进程--托盘) 使用。

---

## 使用方式

### 命令行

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

> 从 v0.1.0 起，无参数运行会显示帮助信息；触发录音请使用 `--record`（Ubuntu 快捷键也应绑定到 `--record`）。

统计查询示例：

```bash
linux-voice-input --stats                    # 今日、最近 7/30 天、全部累计
linux-voice-input --stats --days 30          # 最近 30 个本地自然日
linux-voice-input --stats --month 2026-08    # 指定月份
```

### 图形界面（守护进程 + 托盘）

```bash
./linux-voice-input --daemon
# 另一个终端也可以直接打开设置：
./linux-voice-input --settings
```

- 托盘保留录音状态（录音中点击取消）、启用热键监听、识别模式提示、设置、打开配置目录、重载配置、版本和退出。
- GNOME AppIndicator 上单击托盘图标展开菜单，双击打开或唤回设置窗口。其他桌面的点击方式由托盘宿主决定，也可以直接选择菜单里的「设置」。
- 设置窗口按需启动，与安装的桌面项使用相同的应用 ID，Dock 从该桌面项读取图标。面板提供「识别与热词」「常规设置」「模型与诊断」「使用统计」及[「关于」](./assets/about.png)。关闭设置不退出守护进程；未保存的草稿不会写盘。
- 保存后面板通过现有 Unix socket 请求重载，无守护进程时下次启动读取。只改热词不重载权重。若提示配置已在别处修改，用「重新载入」读取磁盘文件再编辑。

> **GNOME 托盘图标不显示？** GNOME 默认不显示系统托盘，安装并启用 AppIndicator 扩展：
>
> ```bash
> sudo apt install -y gnome-shell-extension-appindicator
> ```
>
> 安装后在 GNOME「扩展」中启用 “AppIndicator and KStatusNotifierItem Support”，然后重新登录。

### Ubuntu 快捷键

打开 `Settings → Keyboard → Keyboard Shortcuts → Custom Shortcuts`，添加：

- **Name**：`Linux Voice Input`
- **Command**：`/path/to/linux-voice-input --record`
- **Shortcut**：例如 `Alt+Shift+G`

使用方式：

1. 把光标放到目标输入框。
2. 按一次快捷键开始录音。
3. 再按一次快捷键停止录音并自动输入。

`--record` 运行时，程序会先探测是否有守护进程在跑：

- **有**：把 toggle 转发给守护进程，复用已加载的模型（快），随即退出。
- **没有**：退化为独立的一次性进程，加载模型 → 录音 → 识别 → 粘贴 → 退出。

因此快捷键方式与守护进程方式可以并存：开了守护进程后，原有的 Ubuntu 快捷键会自动通过 socket 转发给它而变快，无需任何改动。

---

## 配置与升级

配置文件是 `~/.linux-voice-input/config.yaml`。示例只列常用字段，省略项继承默认值。手动修改后用托盘「重载配置」。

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
statistics:
  enabled: false
```

旧版配置没有 `mode` 时按快速模式载入，保留支持的本地偏好、热键、统计及模型目录。首次保存带废弃字段的配置时，先留一份仅用户可读写的 `config.yaml.pre-dual-mode`，随后原子写入精简版。备份可能含旧凭据，请勿公开。旧模型文件不主动删除。升级前退出旧版守护进程；回滚时一并恢复旧配置和旧可执行文件及其运行库。

不再提供旧引擎、在线请求或模型纠错。原先启用的纯文本替换词典仍可用，由 `dictionary` 指定路径，空值关闭。旧词典的 `正确词=误识别词` 写法只适用于该文件，见[示例](docs/corrections.example.txt)。粘贴前依次应用旧词典、可选的去尾处理和新强制替换。新用户只需在面板填写强制替换规则。

### 本地语音输入统计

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

日文件是唯一数据源；最近 7/30 天、指定月份和全部累计都在查询时合并，不维护可能与日文件不一致的第二份总计。关闭统计只停止新增文件更新，不删除历史数据。当前只记录客观耗时，不配置传统打字速度，也不计算节省时间，后续分析工具可直接读取这些日文件。

## 排查问题

**没有自动输入 / 粘贴失败**

1. 运行 `./linux-voice-input --check-config`，确认会话类型被正确识别。
2. X11：确认已安装 `xdotool`（剪贴板读写已内置，不需要 `xclip`），并确认 `xdotool getactivewindow` 可用。
3. Wayland：确认已通过 `make install` 安装桌面项。如果误点了“远程控制”授权的拒绝，删除 `~/.linux-voice-input/remote-desktop.token` 后重试，会重新弹出授权。
4. 查看日志：`tail -f ~/.linux-voice-input/run.log`。

**识别结果为空**

1. 运行 `./linux-voice-input --check-config` 确认模型就绪。
2. 运行 `./linux-voice-input --test` 验证识别链路。
3. 缺失模型时运行 `./linux-voice-input --download-models`。

**误触发保护**：录音时长小于 1 秒会被忽略，不识别、不粘贴，并提示「录音过短，已忽略」。

---

## 其他

### 桌面通知

本地引擎录音过程中，通知会持续更新显示实时识别文字；最终结果通知会在几秒后自动关闭。常见状态：

- `录音中: <实时识别文字>`
- `已输入：<最终结果>`
- `录音过短，已忽略`
- `识别失败`

通知开关可在设置窗口中逐项配置。

### 日志

```bash
tail -f ~/.linux-voice-input/run.log
```

日志包含配置路径、阶段耗时、错误等，自动保留最近 3 天。

### 开机自启（守护进程）

打开「设置 → 常规设置 → 开机自启」，切换后点「保存并应用」。下次当前用户登录图形桌面时自动启动托盘，不弹出设置窗口。关闭开关不会结束正在运行的守护进程。新装默认关闭，安装包不会替用户修改登录偏好。

开关读取 `$XDG_CONFIG_HOME/autostart`（默认 `~/.config/autostart`）里的 `io.github.ericwyn.LinuxVoiceInput.desktop`，也识别旧的 `linux-voice-input.desktop`。禁用用 `Hidden=true` 标记，保留自定义内容。标准安装会使用 `linux-voice-input --daemon`；请确保桌面登录环境的 `PATH` 包含程序所在目录。若命令不在 `PATH`，保存时会使用当前程序的绝对路径。

[查看开机自启设置截图](./assets/startup.png)

### 开发与测试

```bash
go test ./...
go vet ./...
go test -race ./...
# 可选：指定录音台解压目录（manifest.jsonl、hotwords.txt 和 wav/）及本地模型目录
LVI_TEST_CORPUS=/path/to/corpus LVI_TEST_MODELS=/path/to/models go test ./engine -run TestLocalRecordings -count=1
```

设计说明见 [双模式与原生设置规格](docs/specs/261218-dual-mode/261218-dual-mode-overview.md)。

### 致谢

识别运行时为 [sherpa-onnx](https://github.com/k2-fsa/sherpa-onnx)，模型为 [SenseVoiceSmall](https://huggingface.co/FunAudioLLM/SenseVoiceSmall) 与 [Qwen3-ASR-0.6B](https://huggingface.co/Qwen/Qwen3-ASR-0.6B)。设置窗口使用 [MyGo](https://github.com/egoist/mygo) 的 `ui.View`，托盘使用 `gogpu/systray`。
