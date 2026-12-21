# Linux Voice Input

Linux 桌面的离线语音输入工具。按默认快捷键 **Alt+Shift+G** 开始录音，再按一次结束，文字会自动粘贴到当前输入框。

支持 X11 和 GNOME Wayland，可与 IBus、Fcitx 等输入法一起使用。录音和识别都在本机完成，无需 API 密钥。

![语音输入演示](assets/demo.gif)

## 快速开始

1. 从 [GitHub Releases](https://github.com/Ericwyn/linux-voice-input-tool/releases) 下载 Linux x86_64 安装包。Ubuntu / Debian 用户可以[安装 deb](docs/build.md#deb-系统安装)，也可[解压 ZIP 安装](docs/build.md#zip-用户安装)。
2. 从应用菜单启动 **Linux Voice Input**，打开托盘「设置 → 模型与诊断」，点击「下载所选模式的模型」。
3. 下载完成后，把光标放进输入框，按快捷键试说一句话。GNOME Wayland 用户请按系统提示[授权快捷键和粘贴](docs/usage.md#gnome-wayland-授权)。

找不到托盘时，可运行 `linux-voice-input --settings` 打开设置。「常规设置」里可以开启登录自启和剪贴板恢复。

## 识别与纠错

- **快速（默认）**：用 SenseVoice 预览和识别，只需一个模型，适合日常输入。
- **高精度**：用 SenseVoice 预览，停录后由 Qwen3-ASR 0.6B 识别。下载第二个模型后，可在「个人热词」里填入 `Redis`、`精排模型` 等术语的正确写法。

在[「热词与纠错」](docs/usage.md#热词与纠错)里，可以开启中文数字转换（`一点五四` → `1.54`），也可以设置强制替换（`金牌模型,精排模型`）。两种模式均可用，不影响预览。

[查看设置截图](assets/settings.png) · [使用指南](docs/usage.md) · [常见问题](docs/usage.md#排查问题) · [源码构建与打包](docs/build.md)

## 致谢

[SenseVoice](https://huggingface.co/FunAudioLLM/SenseVoiceSmall) · [Qwen3-ASR](https://huggingface.co/Qwen/Qwen3-ASR-0.6B) · [sherpa-onnx](https://github.com/k2-fsa/sherpa-onnx) · [MyGo](https://github.com/egoist/mygo) · [systray](https://github.com/gogpu/systray)
