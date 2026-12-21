# Linux 系统原生播放器技术方案与实施路线

> 本文档调研并设计 go-musicfox 在 Linux 平台上的高性能、高集成、高稳定系统播放器方案，用于补齐 Linux 侧与 macOS（`osx` / AVFoundation）、Windows（`win_media` / WinRT MediaPlayer）的系统原生体验差距。
>
> 状态：Phase 1 ～ Phase 4 代码、配置、单测与 Linux 多架构交叉编译已完成；尚待 Linux 实机运行时回归验证（PipeWire/PulseAudio 音频输出、热切换、频谱音画同步与 WebView 共存）。

---

## 1. 背景与现状分析

### 1.1 改造前基线与三端默认策略

改造前 Linux 默认回落 `beep`，改造后 `engine = "auto"` 统一在 `internal/player/player.go:newAutoPlayer` 延迟分发（避免配置加载阶段触发 `dlopen`/`gst_init_check`）：

| 平台 | 默认引擎 | 底层技术 | 实时频谱 | 系统音频集成 |
| :--- | :--- | :--- | :--- | :--- |
| **macOS** | `osx` (`internal/player/osx_player_darwin.go`) | `AVFoundation` / `AVPlayer`（`purego` 零 CGO 桥接） | `MTAudioProcessingTap` 直取管线 PCM | 原生 CoreAudio、蓝牙/设备热切换、低 CPU |
| **Windows** | `win_media` (`internal/player/win_media_player_windows.go`) | `WinRT Windows.Media.Playback.MediaPlayer` | 进程级 WASAPI Loopback（`internal/windriver/wasapi`） | 原生 WASAPI 会话、SMTC 集成 |
| **Linux（64 位）** | `gstreamer` → `beep` 自动回退 | `libgstreamer-1.0.so.0`（`purego` 零 CGO 桥接） | 管线内 `tee+fakesink` pad probe 直取 `F32LE` PCM（带软音量补偿） | 原生 PipeWire/PulseAudio/ALSA + `stream-properties` |
| **Linux（32 位，改造前全 Linux）** | `beep` (`internal/player/beep_player.go`) | Go 侧解码（`go-mp3`/`minimp3`/`go-flac`）+ `oto/v3`（CGO ALSA） | Go 音频流回调直取 PCM | **弱**（经 ALSA 兼容层接入，非一等音频客户端） |

注：Linux 侧远程控制（MPRIS）已在 `internal/remote_control/mpris_player_linux.go` 独立实现，与播放引擎解耦，新播放引擎无需重复实现 MPRIS。

### 1.2 Linux 默认 `beep` 引擎的核心瓶颈

1. **解码性能与格式限制**：
   - 音频解码在 Go 运行时完成，CPU 占用高于 C/SIMD 原生解码器；
   - `beep_player.go` 固定重采样到 `44.1kHz`，无法原生输出 Hi-Res（`24bit / 96kHz / 192kHz`）无损流；
   - 解码器仅覆盖 MP3/FLAC/OGG/WAV，缺少 AAC/M4A/Opus/ALAC 等常见格式（云盘、UnblockNeteaseMusic 或高阶音源易受限）。
2. **底层输出走 CGO ALSA（非 PipeWire/PulseAudio 原生）**：
   - `vendor/github.com/ebitengine/oto/v3/driver_unix.go` 通过 CGO 调用 `libasound` 打开 `"default"` / `"plug:default"`；
   - 在现代 Linux 桌面（PipeWire / PulseAudio）下仅依赖 `pipewire-alsa` / `alsa-plugins` 兼容桥，缺少应用级流元数据（应用名、图标、`media.role=music`），难以融入 GNOME/KDE 混音器与通话自动压低（corking）；
   - 耳机插拔、蓝牙 A2DP 切换或休眠唤醒时，ALSA PCM 句柄易出现 `EPIPE`/`ENODEV` 导致卡死或无声。
3. **现有备选引擎（`mpv` / `mpd`）的局限**：
   - 需用户额外安装外部进程并维护 IPC 通信（`mpv_player.go` 需单独维护命令/事件双连接与 watchdog）；
   - 无法获取解码后 PCM，**不支持实时频谱与示波器**；
   - 不具备开箱即用作为 Linux 默认引擎的条件。

---

## 2. Linux 候选技术方案对比

Linux 没有由操作系统内核唯一绑定的官方播放器，以下是桌面生态中所有主流可行方案的横向对比：

| 候选方案 | 桌面发行版预装率 | 性能 / Hi-Res | 音频服务集成（PipeWire / Pulse / ALSA） | 实时频谱（PCM 采集） | 无缝播放（Gapless） | Go 集成与交叉编译 | 稳定性与维护成本 |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **GStreamer (`playbin3`/`playbin`) via `purego`** | **高**（Ubuntu/Fedora/Debian/openSUSE 等桌面版均默认预装） | **高**（C/SIMD 原生解码、原采样率直通、15–30MB 内存） | **极高**（`autoaudiosink` 自动 `pipewiresink`→`pulsesink`→`alsasink`，支持 `media.role=music` 与热切换） | **极佳**（管线内 `tee+appsink` 或 pad probe 零权限直取 `F32LE` PCM） | **原生支持**（`about-to-finish` 信号） | **好**（1.0 ABI 稳定 10+ 年，`purego` 零 CGO 头文件依赖） | **高**（需做好运行时插件探测与非变参封装） |
| **`libmpv` (`libmpv.so.2`) via `purego`** | **低**（主流发行版默认不预装，需手动安装） | **极高**（FFmpeg 全格式 + 极强网络流缓冲/Seek/重连） | **极高**（原生 `pipewire`/`pulse`/`alsa` AO，支持 client name） | **差**（无官方 PCM 回调，只能另写 PipeWire/Pulse 环回采集） | **原生支持**（`gapless-audio=yes` + `loadfile append`） | **极佳**（纯 C 非变参 API，封装量约 GStreamer 的 1/3） | **极高**（但强制 `LC_NUMERIC=C` 需隔离评估） |
| **PipeWire / PulseAudio 直连 + 解码器** | **极高**（现代桌面 95%+） | 取决于解码器（若沿用 Go 解码则性能与格式短板仍在） | **极高**（本身即系统音频服务） | **极佳**（完全掌控 PCM 缓冲） | **极佳**（完全掌控样本边界） | 中（仅替换输出层，仍需自建解码/HTTP/Seek 管线） | 中（适合作为 `beep` 输出层改良，而非完整系统播放器） |
| **FFmpeg (`libav*`) 直调 + 音频输出** | 中（版本高度碎片） | **极高** | 需另接 PipeWire/Pulse/ALSA | **极佳** | 可自实现 | **极差**（SONAME `.58/.59/.60/.61` 频繁变化且依赖结构体偏移，不适合 `purego`；CGO 动态链接跨发行版易崩） | 差（分发与兼容成本过高） |
| **`libvlc` (`libvlc.so.5`)** | **低**（未预装） | 高 | 中（依赖自身插件体系，较重） | 差（接管音频回调后需自写输出） | **差**（切歌长期存在明显间隙） | 中 | 中（初始化较慢、体积重） |

### 选型结论

1. **首选方案（Linux 系统默认播放器）：GStreamer（`libgstreamer-1.0.so.0` + `playbin3`/`playbin`，经 `purego` 运行时动态加载）**
   - 唯一同时满足**高预装率、C 原生高性能、PipeWire/PulseAudio 一等公民集成、管线内原生 PCM 频谱、原生 Gapless、ABI 长期稳定、零 CGO 交叉编译**的方案；
   - 与项目既有 `internal/webkitgtk/webkitgtk.go`（`purego` 调 GLib/GTK 生态 + 缺失静默降级）完全同构。
2. **兜底策略**：`engine = "auto"` 在 Linux 下按 **`gstreamer`（运行时插件探测通过）→ `beep`** 自动降级，保证无桌面服务器 / 精简容器 / 缺插件环境开箱可用。
3. **补充方案（高阶 / 现有 `mpv` 演进）：`libmpv`（`libmpv.so.2` via `purego`）**
   - 适合作为现有 `mpv` 引擎的进程内升级形态（探测到 `libmpv.so.2` 时走进程内直调，缺失时回退外部 `mpv` 子进程），弥补极简环境或发烧友对全格式/强网络缓冲的需求，但不替代 GStreamer 作为系统默认播放器。
4. **开源协议合规性**：本项目采用 GPLv3；GStreamer 为 LGPL-2.1+，`libmpv` 为 GPLv2+/LGPL-2.1+，均完全兼容，且运行时 `dlopen` 系统共享库不增加发布包体积。

---

## 3. 首选方案详细架构设计（GStreamer + `purego`）

### 3.1 设计原则

- **零 CGO / 零构建链侵入**：沿用 `internal/webkitgtk` 范式，纯 `purego.Dlopen` + `Dlsym` + `RegisterFunc`，不修改 `.goreleaser.yaml` 的 Linux `amd64/arm64/arm` 交叉编译镜像，不引入 `libgstreamer-dev` 编译期依赖。
- **探测失败静默降级**：库不存在、符号缺失或关键插件不完整时绝不 panic，`Available()` 返回 `false`；`auto` 模式下自动回退 `beep`。
- **不依赖 `GMainLoop`**：使用独立 goroutine 轮询 `GstBus`，彻底规避与 `internal/webkitgtk`（WebView 登录）或 Wails GUI（`-tags gui`）的 GTK 主循环冲突，并原生支持 `headless` 无桌面模式。
- **契约完整对齐**：完整实现 `player.Player`、`player.GaplessPlayer`、`player.SpectrumProvider`、`player.SpectrumAvailabilityProvider`。

### 3.2 目录与文件规划

```text
internal/
├── linuxdriver/
│   ├── gstreamer/
│   │   ├── types.go                  # Pipeline 接口、State/BusEvent/ProbeResult/StreamSource 契约
│   │   ├── pcm.go                    # F32LE 解交织零分配缓冲复用
│   │   ├── source.go                 # 本地文件 & HTTP Range 可 Seek appsrc 数据源（复用 DefaultTransport 代理）
│   │   ├── gstreamer_linux.go        # 64 位 Linux purego 绑定、Probe()、GValue、GstBus/Playbin/appsrc/pad probe
│   │   ├── gstreamer_stub.go         # 非 64 位 Linux 空桩（Available() == false，返回 ErrUnsupported）
│   │   ├── gstreamer_test.go         # 跨平台解交织、ProbeResult、HTTP Range Seek 并发单测
│   │   └── gstreamer_linux_test.go   # 64 位 Linux 实机探测与生命周期单测（缺库自动 Skip）
│   └── libmpv/
│       ├── types.go / libmpv_linux.go / libmpv_stub.go / libmpv_test.go / libmpv_linux_test.go
└── player/
    ├── gst_player_core.go            # 跨平台 gstPlayer 状态机、Gapless、频谱音量补偿（可单测）
    ├── gst_player_linux.go           # Linux NewGstPlayer 入口与缺包/架构提示
    ├── gst_player.go                 # !linux 空桩
    ├── gst_player_test.go            # 播放状态机、外部 STATE_CHANGED、Gapless、appsrc、频谱单测
    ├── libmpv_player_{core,linux,test}.go & libmpv_player.go
    └── player.go                     # NewPlayerFromConfig 注册 types.GstPlayer、auto 延迟分发与 libmpv 优先回退
```

### 3.3 动态加载与运行时完备性探测

#### 动态库加载清单（`RTLD_LAZY | RTLD_LOCAL` 或兼容现有 `RTLD_GLOBAL` 策略）
- 核心必需：`libgstreamer-1.0.so.0`、`libgobject-2.0.so.0`、`libglib-2.0.so.0`
- 频谱可选：`libgstapp-1.0.so.0`（用于 `appsink` 取 PCM；若采用纯 pad probe + `gst_buffer_map` 甚至可不依赖 `libgstapp`，降级风险更低）

#### 关键插件探测（`gst_element_factory_find`）
不能只检测 `.so` 是否加载成功（极简发行版可能只装了核心库而缺少插件包），`Probe()` 必须验证以下能力：

| 检查项 | 探测元素（任一存在即通过） | 所属常见包 | 缺失处理 |
| :--- | :--- | :--- | :--- |
| 播放管线 | `playbin3`（优先）或 `playbin` | `gst-plugins-base` | 判定不可用，降级 `beep` |
| 音频输出 | `autoaudiosink` 或 `pipewiresink` / `pulsesink` / `alsasink` | `gst-plugins-good` / `base` / `pipewire-gstreamer` | 判定不可用，降级 `beep` |
| 核心音频解码 | `mpg123audiodec`/`avdec_mp3`/`mad` **且** `flacdec` | `gst-plugins-good`（自 GStreamer 1.14 起 MP3/FLAC/WAV 均在 good） | 判定不可用，降级 `beep` |
| 网络流源（URI 直播模式） | `souphttpsrc` 或 `curlhttpsrc` | `gst-plugins-good` / `bad` | 缺失时标记不支持直接 HTTP URI（V1 判定不可用并提示缺包；V2 可回退 Go `appsrc` 灌流） |
| 频谱分流（可选） | `tee` + `queue` + `audioconvert` + `capsfilter` | `gstreamer` / `gst-plugins-base` | 仅关闭频谱（`SpectrumAvailable() == false`），不影响正常播放 |

### 3.4 管线拓扑与核心能力设计

#### 1) 播放核心与音频输出
- 优先实例化 `playbin3`（原生改进流切换与资源管理），老版本环境回退 `playbin`。
- 通过 `flags` 属性关闭视频与字幕流（仅启用 `audio | soft-volume`，典型值 `0x0002 | 0x0010`），避免无谓加载视频解码器。
- 音量控制：线性/立方音量映射（`playbin` 原生 `volume` 属性 `0.0–1.0`，或采用立方曲线贴合人耳听感），与现有 `0–100` 整数音量区间一致。
- 系统音频集成：
  - 默认 `autoaudiosink` 自动选择 `pipewiresink` → `pulsesink` → `alsasink`；
  - 若底层使用 `pulsesink`/`pipewiresink`，注入 `stream-properties`（如 `application.name=go-musicfox`、`media.role=music`），确保系统混音器正确显示应用名称、图标，并支持蓝牙切换与通话自动暂停。

#### 2) 实时频谱（管线内 PCM 采集）
仅在启用可视化（`configs.AppConfig.Main.Visualizer.Enable`）且探测通过时挂载自定义 `audio-sink` bin：

```text
[playbin3 decoded audio]
        │
        ▼
     ┌─────┐
     │ tee │
     └──┬──┴────────────────────────────────────────────────────────┐
        │ (主播放分支)                                                │ (频谱旁路分支，绝不阻塞主播放)
        ▼                                                            ▼
   [queue]                                         [queue leaky=downstream max-size-buffers=2]
        │                                                            │
        ▼                                                            ▼
 [autoaudiosink]                                              [audioconvert]
 (PipeWire/Pulse/ALSA)                                               │
                                                                     ▼
                                                   [capsfilter: audio/x-raw,format=F32LE,channels=2]
                                                                     │
                                                                     ▼
                                                        [fakesink sync=true + pad probe]
                                                       (或 appsink sync=true drop=true max-buffers=2)
                                                                     │
                                                                     ▼
                                                   解交织 L/R float32 → PCMAnalyzer.NewConsumer()
```

- **同步关键点**：旁路 sink 必须设 `sync=true`，保证提取到的 PCM 与扬声器实际发声时间对齐（避免解码超前导致频谱抢跑）；`queue` 设 `leaky=downstream`，确保频谱分析慢时直接丢弃旧帧，**永不阻塞主播放管线**。
- **能力对齐**：由于输出为双声道原始 `float32` PCM，`PCMAnalyzer` 现有的 `Spectrum()` 与 `RawSamples()` 自动生效，Linux 下一次性支持 `bar`/`mirror_bar`/`line`/`dot`/`oscilloscope`/`vectorscope`/`spectrogram` 全部 7 种可视化样式。

#### 3) 无缝播放（`GaplessPlayer`）
- 监听 `playbin3` 的 `about-to-finish` 信号；
- 当 `core.Player` 通过 `Preload(next URLMusic)` 预载好下一曲时，`about-to-finish` 回调直接写入 `playbin3` 的 `uri` 属性（`CancelPreload()` 清空待切状态）；
- 收到 `GST_MESSAGE_STREAM_START` 且匹配预载曲目时，计算上一曲实际 `PlayedTime` 并向 `GaplessTransitionChan()` 发送 `GaplessTransition` 事件。

#### 4) 网络流与缓存策略（两阶段演进）
- **V1（简洁、对标 AVPlayer / WinRT）**：上游 `track.Manager` 磁盘缓存命中直接传 `file://` URI，在线播放传 HTTP/HTTPS URL 给 `playbin3`（支持通过 `[player.gstreamer].bufferDurationMs` 配置 `buffer-duration`）。
- **V2（已落地）**：引入 `appsrc` 数据源（`stream-type=seekable`），由 Go 侧克隆自 `http.DefaultTransport`（支持 `ProxyFromEnvironment` 系统代理与 HTTP Range Seek）的 `http.Client` 拉流并响应 `seek-data` 信号，彻底消除发行版缺少 `souphttpsrc` 或 TLS CA 差异问题。

### 3.5 状态机、事件泵与并发模型

- **单一控制循环 + 独立 Bus 泵**：
  - `busLoop` goroutine 持续调用 `gst_bus_timed_pop_filtered(bus, 100*time.Millisecond, mask)` 读取消息：
    - `GST_MESSAGE_EOS`：触发播放结束（对齐 `Stopped` / 切下一首）；
    - `GST_MESSAGE_ERROR`：解析 `GError` 记录 `slog.Warn/Error`，停止当前曲目并触发重试/失败状态；
    - `GST_MESSAGE_STATE_CHANGED`（仅过滤 pipeline 自身消息）：同步 `Playing`/`Paused`/`Stopped` 状态到 `stateChan`；
    - `GST_MESSAGE_BUFFERING`：网络流缓冲百分率 < 100 时暂停播放等待缓冲完成，>= 100 时恢复；
    - `GST_MESSAGE_STREAM_START`：识别无缝切歌提交点。
- **时间与进度追踪**：
  - 按 `frameRate` 定时器调用 `gst_element_query_position(playbin, GST_FORMAT_TIME, &posNs)` 向 `timeChan` 推送真实硬件时钟进度（纳秒级精度，避免纯定时器漂移）；
  - `Seek(duration)` 调用 `gst_element_seek_simple(playbin, GST_FORMAT_TIME, GST_SEEK_FLAG_FLUSH|GST_SEEK_FLAG_KEY_UNIT, posNs)`。
- **切歌代际防竞态**：
  - 切歌时递增 `generation uint64`，防止旧曲目的延迟 `EOS` / `ERROR` / 频谱帧污染新曲目状态。

### 3.6 关键工程坑点与避坑规范

1. **严禁通过 `purego` 调用 C 变参函数，且仅在 64 位 Linux 启用 `purego` 原生驱动**：
   - `g_object_set` / `g_object_get` 为变参函数，在 `linux/arm64` 等架构上存在调用约定差异，统一封装非变参的 `g_object_set_property(obj, name, &gvalue)`（并传指针 `*gValue` 保证 GC/栈安全）；
   - `ebitengine/purego` 在 32 位平台（`linux/arm` / `linux/386`）对 64 位整数入参会截断为单槽 `uintptr` 且回调不支持 64 位参数对齐，因此 `gstreamer`/`libmpv` `purego` 绑定限定在 64 位 Linux（`amd64`/`arm64`/`loong64`/`ppc64le`/`riscv64`），32 位架构自动编译空桩并在 `auto` / `mpv` 模式下静默回退 `beep` / CLI `mpv`。
2. **`purego.NewCallback` 槽位限制**：
   - `purego` 内部全局回调数量存在上限；
   - **规范**：进程内复用同一个 `playbin3` 实例与固定回调句柄（`about-to-finish`、pad probe），**严禁每切一首歌重新注册回调**。
3. **GLib / GStreamer 引用计数防泄漏**：
   - `gst_bus_timed_pop_filtered` 返回的 `GstMessage`、`gst_element_get_bus` 返回的 `GstBus`、`gst_sample_get_buffer` / `gst_buffer_map`、`GError` 字符串与结构体必须严格 `defer unref/unmap/free`，防止长期挂机（尤其是 `headless` daemon 模式）内存泄漏。
4. **`gst_init_check` 进程幂等性**：
   - 通过 `sync.Once` 保证 `gst_init_check(nil, nil, &gerr)` 全局仅执行一次，传入 `nil` 参数避免吞掉/篡改 `os.Args`。

---

## 4. 补充方案：`libmpv` 进程内直调（现有 `mpv` 引擎演进）

| 维度 | 定位与策略 |
| :--- | :--- |
| **定位** | 作为现有 `mpv` 引擎的**高性能升级路径**（而非替代 GStreamer 的默认系统播放器） |
| **加载策略** | 配置 `engine = "mpv"` 时，优先尝试 `purego.Dlopen("libmpv.so.2")`（兼容 `libmpv.so.1`）；加载成功则走进程内直调（彻底消除子进程残留、Unix Socket 粘包、切歌 watchdog 复杂度），缺失则自动回退现有 `mpv` 二进制 IPC 模式 |
| **核心 API（极简）** | `mpv_create`、`mpv_set_option_string`、`mpv_initialize`、`mpv_command`、`mpv_set_property`、`mpv_get_property`、`mpv_wait_event`、`mpv_terminate_destroy` |
| **关键注意事项** | `libmpv` 强制要求进程 `LC_NUMERIC=C`（否则 `mpv_initialize` 返回 `MPV_ERROR_UNSUPPORTED`），需在初始化前调用 `setlocale(LC_NUMERIC, "C")` 并验证与 `webkitgtk`/Wails 共存无副作用；默认不支持实时频谱 |

---

## 5. 配置与接口变更说明

### 5.1 引擎常量与配置项
- `internal/types/constants.go`：新增 `const GstPlayer = "gstreamer"`（或简称 `"gst"`，建议 `"gstreamer"` 语义更清晰，与 `win_media` 风格统一）。
- `internal/configs/player.go` & `utils/filex/embed/config.toml`：
  - `[player].engine` 文档更新增加 `"gstreamer"`；
  - 增加 `[player.gstreamer]` 段落：`audioSink = "auto"`（允许高阶用户指定 `pipewiresink`/`pulsesink`/`alsasink`）、`sourceMode = "auto"`（`"auto"`/`"uri"`/`"appsrc"`，缺 `souphttpsrc` 时自动切换 Go `appsrc`）、`bufferDurationMs`（网络缓冲时长）。
- **无缝播放配置解耦（已落地）**：
  - `internal/ui/player_gapless.go` 已解除对 `Beep.Gapless` 的硬编码，统一通过 `configs.AppConfig.Player.GaplessEnabled()` 与 `EffectiveGaplessPreloadSeconds()` 读取通用配置 `[player].gapless` / `[player].gaplessPreloadSeconds`（同时向后兼容回退 `[player.beep].gapless` / `[player.beep].gaplessPreloadSeconds`，不破坏老用户配置）。

### 5.2 向后兼容保障
- 老配置 `engine = "beep"` / `"mpv"` / `"mpd"` / `"dlna"` 行为零变更；
- 老配置 `engine = "auto"` 在缺少 GStreamer 或缺核心插件的 Linux 上自动静默回退 `beep`，零启动失败风险；
- 遵循项目 `BACKWARD_COMPATIBILITY.md` 原则：运行时动态库加载失败绝不 panic。

---

## 6. 分阶段实施路线（Roadmap）

### Phase 0：技术验证 Spike（预计 1–2 天）
- **目标**：在真实 Linux 环境验证 `purego` 绑定 GStreamer 的关键假设与跨架构 ABI 安全性。
- **任务清单**：
  1. 编写最小原型：通过 `purego` 加载 `libgstreamer-1.0.so.0` + `libgobject-2.0.so.0` + `libglib-2.0.so.0`，完成 `gst_init_check` → 创建 `playbin3` → 用非变参 `g_object_set_property` 设置 `uri` → 播放 MP3/FLAC HTTPS 流 → `GstBus` 轮询收 `EOS`/`ERROR`；
  2. 验证 `fakesink + pad probe`（与 `appsink` 对比）提取 `F32LE` 双声道 PCM 的延迟、CPU 占用与稳定性；
  3. 验证与 `internal/webkitgtk`（WebView 登录窗口）同进程共存时无 GTK/GLib 主循环或线程冲突；
  4. 验证 `GOOS=linux GOARCH=amd64/arm64/arm` 交叉编译通过。
- **验收标准**：
  - 最小原型可在 Ubuntu / Fedora / Arch 上零 CGO 编译并稳定播放本地与在线 MP3/FLAC；
  - 无内存泄漏（连续切歌 50 次 RSS 稳定），无 `purego` 回调耗尽。

---

### Phase 1（P0）：GStreamer 核心播放引擎 MVP（预计 3–5 天）
- **目标**：交付可显式配置使用（`engine = "gstreamer"`）的稳定播放引擎。
- **主要改动文件**：
  - 新增 `internal/linuxdriver/gstreamer/`（动态加载、符号注册、`GValue` 封装、`Probe()` 插件探测）
  - 新增 `internal/player/gst_player_linux.go` 与 `internal/player/gst_player.go`
  - 修改 `internal/types/constants.go`、`internal/configs/player.go`、`internal/player/player.go`、`utils/filex/embed/config.toml`
- **任务清单**：
  1. 实现 `gstreamer.Probe()` 完备性探测与详细缺失插件诊断日志；
  2. 实现 `gstPlayer` 对 `player.Player` 接口的全部方法（`Play`/`Pause`/`Resume`/`Stop`/`Toggle`/`Seek`/`PassedTime`/`PlayedTime`/`TimeChan`/`State`/`StateChan`/`Volume`/`SetVolume`/`UpVolume`/`DownVolume`/`Close`）；
  3. 实现 `GstBus` 事件循环、切歌代际隔离、`BUFFERING` 处理与错误恢复；
  4. 注册 `types.GstPlayer`，配置显式指定 `engine = "gstreamer"` 时若环境不可用给出明确缺包安装提示（如 apt/dnf/pacman 包名）。
- **验收标准**：
  - 单元测试覆盖状态机、音量边界、代际取消、无库降级桩；
  - 手动验证：连续切歌、频繁拖动 Seek、暂停/恢复、网络断开恢复、MPRIS 同步（含进度与 Seeked 信号）、`headless` 模式常驻均正常；
  - `make build` 与 `make test` 全绿。

---

### Phase 2（P1）：实时频谱与无缝播放补齐（预计 2–3 天）
- **目标**：让 Linux GStreamer 引擎的能力完整对齐 macOS `osx` / Windows `win_media` / `beep`。
- **主要改动文件**：
  - `internal/linuxdriver/gstreamer/`（补充 `tee`/`queue`/`audioconvert`/`capsfilter` 与 pad probe / `gst_buffer_map` 绑定）
  - `internal/player/gst_player_core.go`（实现 `SpectrumProvider`、`SpectrumAvailabilityProvider`、`GaplessPlayer`；`gst_player_linux.go` / `gst_player.go` 提供构造与非 Linux 桩）
  - `internal/ui/player_gapless.go` & `internal/configs/player.go`（无缝配置通用化，兼容旧 `player.beep.gapless`）
- **任务清单**：
  1. 接入管线内 PCM 采样分支，解交织 `F32LE` 喂给 `PCMAnalyzer.NewConsumer()`，仅在 visualizer 启用时挂载，不启用时零开销；
  2. 实现 `SpectrumAvailable()` 运行时能力探测，缺失 `audioconvert`/`tee` 时静默关闭频谱不影响播放；
  3. 连接 `playbin3` 的 `about-to-finish` 信号实现 `Preload`/`CancelPreload`/`GaplessTransitionChan()`；
  4. 解除 `ui/player_gapless.go` 对 `Beep.Gapless` 的硬编码限制，支持 GStreamer 与 Beep 共享无缝播放配置。
- **验收标准**：
  - 频谱与示波器样式在 TUI 主界面与独立播放页下均正常工作且音画同步；
  - 播放连续专辑（如 Live/概念专辑 FLAC/MP3）切歌无停顿、进度条与歌名准确切换；
  - `go test -race ./...` 在 Linux 下无数据竞争。

---

### Phase 3（P1）：系统深度集成与 `auto` 默认切换（预计 2 天）
- **目标**：完善桌面音频集成体验，并将 Linux `engine = "auto"` 切换为优先使用 GStreamer。
- **主要改动文件**：
  - `internal/linuxdriver/gstreamer/`（sink `stream-properties` 注入）
  - `internal/player/player.go`（`auto` 延迟探测链：`gstreamer` → `beep`，避免配置加载期触发 `dlopen`/`gst_init_check`）
  - `README.md` / `AGENTS.md` / `utils/filex/embed/config.toml`（文档与注释更新）
- **任务清单**：
  1. 注入 PipeWire/PulseAudio 流属性（`application.name=go-musicfox`、`media.role=music`）；
  2. 实测验证桌面集成场景：蓝牙耳机连接/断开切换、有线耳机热插拔、休眠唤醒、GNOME/KDE 音量混音器独立滑块控制；
  3. 在 `internal/player/player.go:newAutoPlayer` 落地 Linux `auto` 默认策略：`gstreamer.Probe().Ready` 为真且初始化成功时选 `gstreamer`，否则静默回退 `beep` 并记录日志；
  4. 补全多发行版测试矩阵（Ubuntu LTS、Fedora Workstation、Arch Linux、Debian Minimal / 无桌面容器）。
- **验收标准**：
  - 有桌面环境开箱默认走 `gstreamer`，CPU 占用低于 `beep`，热切换音频设备不断流；
  - 无 GStreamer 的精简 Linux 容器启动不崩溃，自动回退 `beep` 或按既有行为提示。

---

### Phase 4（P2，可选）：弱网加固与 `libmpv` 进程内演进（按需排期）
- **方向 A（GStreamer `appsrc` 灌流）**：
  - 若线上反馈部分极简发行版普遍缺少 `souphttpsrc`，或需要复用 Go 侧 HTTP 代理/本地缓存边下边播，可在 `gstPlayer` 增加 `appsrc` 数据源模式，消除对 `libsoup` 的运行时依赖。
- **方向 B（`mpv` 引擎支持 `libmpv.so.2` 进程内模式）**：
  - 新增 `internal/linuxdriver/libmpv/`（`purego` 绑定 `libmpv.so.2`）；
  - `player.go` 工厂在 `engine = "mpv"` 且未指定自定义 `bin` 路径时，Linux 优先尝试进程内 `libmpv`（`libmpv_player_core.go`），不可用时无缝回退现有外部 `mpv` IPC 模式，作为发烧友/极端格式场景的顶级备选引擎。

---

## 7. 风险清单与缓解措施

| 风险项 | 影响 | 缓解措施 |
| :--- | :--- | :--- |
| **极简发行版/容器缺 `gst-plugins-good`** | `libgstreamer` 存在但播不了 MP3/FLAC 或 HTTPS | `Probe()` 强制检查关键元素工厂；`auto` 模式自动回退 `beep`，显式配置时输出具体发行版装包命令 |
| **不同发行版 GStreamer 插件版本差异（1.16 ~ 1.28+）** | `playbin3` 早期版本存在个别无缝切歌/Seek bug | 运行时通过 `gst_version` 读取版本号：≥ 1.20 优先 `playbin3`，旧版本自动回退成熟的 `playbin` |
| **`purego` 多架构 ABI 差异（64 位 vs 32 位）** | 变参函数、Go 指针转 `uintptr` 或 32 位 64-bit 整数截断引发 SIGSEGV | 全面禁用变参调用并传 `*gValue`/`unsafe.Pointer` 保活；`purego` 驱动限定 64 位 Linux（`amd64`/`arm64` 等），32 位（`arm`/`386`）编译空桩自动回退 `beep`/CLI `mpv` |
| **GLib/GTK 共存冲突（WebView 登录 / Wails GUI）** | 抢占主循环或死锁 | GStreamer 全程使用 `GstBus` 轮询而非 `GMainLoop`；`gst_init_check` 仅初始化一次 |
| **长时间运行内存泄漏** | `headless` 守护进程 RSS 持续增长 | 所有 `GstMessage`/`GstBuffer`/`GstCaps`/`GError` 封装为带 `Close()` 的 Go 句柄，并编写长跑切歌压测验证 RSS |
