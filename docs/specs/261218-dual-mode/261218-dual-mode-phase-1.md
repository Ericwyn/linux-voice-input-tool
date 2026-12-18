# Phase 1 · 单一模式配置与资源

## 数据契约

`~/.linux-voice-input/config.yaml` 在默认值上解析。示例只列关键字段：

```yaml
mode: fast
sensevoice:
  model_dir: /path/to/models
  language: auto
  use_itn: true
  num_threads: 4
  preview_interval_ms: 1000
qwen3_asr:
  num_threads: 4
  hotwords: [Golang, Redis, 线程池]
```

模式只接受 `fast`、`accurate`。旧 `engine` / `api.engine` 不再决定模型：没有 `mode` 就是快速；新值拼写错误应报错。共用模型根目录，保留 SenseVoice 目录、旧 sherpa 根目录回退、预览退避和非模型偏好。仍读取旧配置位置，保存时只写新结构。启用过本地文本词典的用户保留原路径和开关，不能把“正确词=误识别”当作热词。第一次覆盖包含废弃字段的文件前留存私有备份，密钥不写入新配置、界面和日志。临时文件 + 原子重命名；窗口保存检测外部变更，避免覆盖并发的托盘操作。用户自行回滚时先退出新版，再用备份和旧二进制恢复。

## 模型资产

- `models` 集中定义两个集合、路径与缺件检查。复用 SenseVoice INT8 原包和模型目录。快速不拉取、检查或加载 Qwen；高精度再追加 Qwen 0.6B 的 conv_frontend、encoder.int8、decoder.int8 与 tokenizer 文件，使用本次验证过的来源和摘要。
- Qwen 文件分项下载到临时文件；校验长度及 SHA-256 后原子落盘。取消、失败不把残片当作就绪，已有通过校验的文件可复用。诊断输出具体问题与下载提示。保留安装包中的动态库和 CLI 修复入口。
- `--download-models` / GUI 下载 / `--check-config` 依据同一配置和清单；GUI 可以在保存前先下载目标模式。无静默网络访问，不删旧文件。

## 验收

测默认值、旧引擎/旧目录迁移、配置权限、备份、错误输入、冲突、热词去重/清空；用临时目录和伪下载源测缺件、校验失败、成功重试。配置坏掉时不覆盖原文。
