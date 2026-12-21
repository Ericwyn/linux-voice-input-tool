# 安装与构建

[项目首页](../README.md) · [使用指南](usage.md) · [从源码构建](#从源码构建) · [打包](#打包)

目标平台为 Linux amd64，支持 X11 和 GNOME Wayland。MyGo 托盘和设置窗口需要 GTK 4.14 或更高版本。以下命令以 Ubuntu / Debian 为例。

## 安装发行包

在 [GitHub Releases](https://github.com/Ericwyn/linux-voice-input-tool/releases) 下载 deb 或 ZIP，选择一种方式安装即可。两者都包含程序、识别运行库、图标和桌面项，不包含模型。安装后按[使用指南](usage.md#语音识别)下载模型。

### deb 系统安装

在下载目录执行以下命令。若有多个版本，请用要安装的文件名替换通配符。

```bash
sudo apt install ./linux-voice-input_*_amd64.deb
```

程序安装在 `/usr/lib/linux-voice-input/`，命令为 `/usr/bin/linux-voice-input`。卸载用 `sudo apt remove linux-voice-input`。

### ZIP 用户安装

无需 Go 或 make。先安装系统运行依赖，再进入解压后的 `linux-voice-input/` 目录运行安装脚本：

```bash
sudo apt install libportaudio2 libgtk-4-1 xdg-utils
./install.sh
```

脚本默认安装到 `~/.local`，无需 sudo。命令行找不到程序时，请确认 `~/.local/bin` 在 `PATH` 中。卸载用同目录下的 `./uninstall.sh`。若解压工具未保留执行权限，可改用 `bash install.sh` 和 `bash uninstall.sh`。

### 桌面依赖

- X11：安装 `xdotool`，用于激活窗口和模拟粘贴。
- GNOME Wayland：需要 XWayland、`xdg-desktop-portal` 和 `xdg-desktop-portal-gnome`。请通过上述安装方式或 `make install` 注册桌面项，详见[首次授权](usage.md#gnome-wayland-授权)。
- 桌面通知默认通过 D-Bus 发送，必要时可安装 `libnotify-bin` 作为备用。

### 从用户安装切换到 deb

先退出设置和托盘。确认 apt 安装成功后，在源码目录执行 `make uninstall`，或在原 ZIP 解压目录执行 `./uninstall.sh`，均无需 sudo。运行 `hash -r` 后从应用菜单启动，或执行 `/usr/bin/linux-voice-input --daemon`。

打开「常规设置」检查开机自启并保存，更新旧的启动路径。两种安装共享 `~/.linux-voice-input/` 下的模型、配置和统计，卸载程序不会删除这些数据。

## 从源码构建

需要支持 CGO 的 Go 工具链，最低版本见 [go.mod](../go.mod)。先安装[桌面依赖](#桌面依赖)，然后执行：

```bash
sudo apt install git build-essential pkg-config portaudio19-dev libgtk-4-1 xdg-utils
git clone https://github.com/Ericwyn/linux-voice-input-tool.git linux-voice-input
cd linux-voice-input
make install
```

`make install` 和 ZIP 的 `install.sh` 使用相同的安装脚本。默认安装到当前用户目录，卸载用 `make uninstall`。只想编译时运行 `make build`，然后用 `./linux-voice-input --help` 查看用法。

| 文件 | 默认用户安装路径 |
| --- | --- |
| 程序和运行库 | `~/.local/share/linux-voice-input/` |
| 命令链接 | `~/.local/bin/linux-voice-input` |
| 应用图标 | `~/.local/share/icons/hicolor/512x512/apps/linux-voice-input.png` |
| 桌面项 | `~/.local/share/applications/io.github.ericwyn.LinuxVoiceInput.desktop` |

可用 `PREFIX` 调整源码安装前缀，或给 ZIP 的脚本传 `--prefix`。卸载时请使用相同的前缀，避免覆盖 apt 管理的文件。

## 打包

```bash
make deb     # 生成 dist/ 下的 amd64 deb，需要 dpkg-deb
make bundle  # 生成 dist/linux-voice-input/ 和 linux-voice-input-linux-x64.tar.gz
```

两个目标共用 `bundle-dir`，可以用 `make bundle deb` 一起生成。打包无需 sudo，不会安装或启动程序。GitHub Actions 另外生成 ZIP，并在发布 Release 时附上 ZIP 和 deb。

- **deb**：默认包版本为 [应用版本](../version/version.go) 加 `-1`。可以通过 `DEB_VERSION` 覆盖，或用 `sudo apt install --reinstall ./文件名.deb` 重装同版本。若要检查布局，用 `make install PREFIX=/usr DESTDIR=/绝对路径/临时目录` 暂存。
- **自包含包**：将压缩包复制到目标机器，解压后运行 `./install.sh`。也可在解压目录内运行 `./linux-voice-input --daemon`，但 GNOME Wayland 需要注册桌面项。

### 运行库

`make build` 生成的开发版可能依赖本机的 Go 模块缓存。分发包通过 `$ORIGIN/lib` 查找同目录下的 `lib/`，请保留其中的 `.so` 文件。若程序已因缺库而无法启动，`--download-models` 也无法运行，应先重新安装完整的包。

手动补齐开发版运行库时，下载与 [go.mod](../go.mod) 中 `sherpa-onnx-go-linux` 匹配的共享库，放在可执行文件旁的 `lib/` 中。在项目根目录执行：

```bash
version=$(go list -m -f '{{.Version}}' github.com/k2-fsa/sherpa-onnx-go-linux)
bundle="sherpa-onnx-${version}-linux-x64-shared-lib"
curl -fLO "https://github.com/k2-fsa/sherpa-onnx/releases/download/${version}/${bundle}.tar.bz2"
tar xjf "${bundle}.tar.bz2"
mkdir -p lib && cp "$bundle"/lib/*.so lib/
./linux-voice-input --check-config
```

## 开发与测试

```bash
go test ./...
go vet ./...
go test -race ./...
# 可选：指定录音台解压目录（manifest.jsonl、hotwords.txt 和 wav/）及本地模型目录
LVI_TEST_CORPUS=/path/to/corpus LVI_TEST_MODELS=/path/to/models go test ./engine -run TestLocalRecordings -count=1
```

设计说明见 [双模式与原生设置规格](specs/261218-dual-mode/261218-dual-mode-overview.md)。
