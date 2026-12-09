# Stream Analyzer Tools

![Stream Analyzer](analyzer-logo.png)

面向音视频流排障、离线文件解析与多协议模拟联调的一体化工作台（Web & 桌面端），全站采用零外部 CDN 依赖的原生 SVG 时序可视化与统一的亮/暗色工程控制台界面。

## 核心能力

| 模块 | 访问路由 | 说明 |
| --- | --- | --- |
| **排障工作台** | `/diagnostics` | 支持 **HTTP-FLV、RTMP/RTMPS、RTSP/RTSPS、WHEP (WebRTC)、HLS/LL-HLS、MPEG-DASH (.mpd)、HTTP/UDP/RTP MPEG-TS** 在线采样；支持断流自动重连、滚动分段采集与多路并发对比；记录网络/信令/ICE/DTLS 阶段耗时、HTTP 头、RTP/RTCP/PLI、SegmentTimeline 缺口与浏览器播放体验，生成可离线复盘的 SHA-256 证据包及 AI 辅助汇总 |
| **ONVIF 探测** | `/diagnostics/onvif` | 局域网 WS-Discovery 设备发现、凭据鉴权与 Media Profile 读取，一键回填 RTSP 采样地址 |
| **协议模拟器** | `/simulators` | 内置 **GB28181**（含平台侧收流）、**ONVIF**、**通用 SIP**、**HLS/LL-HLS**、**RTMP/RTMPS**、**RTSP/RTSPS**、**HTTP-FLV / MPEG-TS**、**WHEP 故障源**（支持 `auth_401` / `not_found_404` / `sdp_reject_406` / `rtp_drop` 故障注入）、多路 RTMP/RTSP/WHIP 推流器（支持本机源地址一键回填）与自动化场景回归（含 WHEP / RTMP 回归预设） |
| **离线解析与复盘** | `/offline`、`/diagnostics/review` | 支持排障证据包（ZIP）离线校验与重算；以及 **`flv` / `mp4` (含 fMP4) / `ts` (含 M2TS) / `ps` (GB28181 含 G.711 转 WAV) / `webm` (MKV 含 AV1/VP8/VP9/Opus) / `dash` (MPEG-DASH `.mpd` 清单) / `annexb` / `raw` / `pcap` (RTMP·RTSP 信令/SDP·SIP/GB28181 信令/SDP/XML·RTP/RTCP·HTTP-FLV·TS)** 离线解析、零依赖原生 SVG 码率/帧大小/GOP/AV 同步图表、逐帧深钻与 Hex 视图、交互式 MP4 Box 树、FFmpeg 黑帧/冻结/静音体检与无损切片、两文件 A/B 对比和独立 HTML/Markdown 报告导出 |
| **任务记录** | `/history` | 统一检索与按协议筛选排障采样、离线解析与模拟器回归记录 |

## 快速开始

### 环境要求

- **Go 1.27.3+**（离线 PCAP 解析不再依赖 `libpcap`；macOS 桌面用 CGO 访问钥匙串）
- **前端开发**：Node.js 与 npm。全站表现层使用 BoardUI（React + Tailwind CSS v4），覆盖导航、表单、表格、统计卡、进度与主要时序图表；源码位于 `frontend/src`。修改后运行 `npm --prefix frontend ci` 和 `npm --prefix frontend run build`，产物内嵌到 Go 静态资源，不依赖外部 CDN。
- **可选依赖**：本地安装 `ffmpeg` / `ffprobe`（放在程序同级目录、加入 `PATH`、通过 Homebrew / MacPorts 安装，或在排障工作台「FFmpeg 工具设置」中指定路径），用于卡顿片段与截图提取、源内容黑帧/冻结/静音检测、G.711 转码预览、离线无损切片及模拟器本地视频推流

### 启动 Web 服务

```bash
go build -o bin/server ./cmd/server
./bin/server -config config.yaml
```

默认监听端口由 `config.yaml` 控制（默认 `:8087`），启动后在浏览器访问 [http://localhost:8087](http://localhost:8087)：

- 首页：`/`
- 排障工作台：`/diagnostics`
- 离线文件解析：`/offline`
- 证据包离线复盘：`/diagnostics/review`
- 协议模拟器：`/simulators`
- 任务记录：`/history`

> 排障工作台及对应 API 默认仅接受本机连接，同一数据目录请由单个服务实例使用。

### 5 分钟完成第一次排障

无需真实流地址，可直接使用内置故障源跑通采样、播放器分析、自动补查与离线复盘：

1. 打开 `/simulators/hls`（或 `/simulators/whep` / `/simulators/rtsp`），启动一个正常或故障模拟源，使用页面的一键带入功能进入排障工作台。
2. 确认协议与地址，保持默认 60 秒或缩短采样时间，按需勾选「同时分析播放器体验」与「采样后自动补查并汇总」。
3. 开始采样，在报告中查看请求耗时、首屏与缓冲、收流间隔、RTP/分片明细和「已观测 / 待验证 / 证据不足」的分层排查方向。
4. 下载「证据包 ZIP」，再进入 `/diagnostics/review` 导入，确认无需源流在线也能校验并重算报告。

### 服务配置与数据

| 配置 | 默认值 | 说明 |
| --- | --- | --- |
| `server.addr` | `:8087` | Web 服务监听地址；排障页面和 API 仍只接受本机请求 |
| `server.data_dir` | `./data` | 排障记录、原始产物、离线解析和回归记录的数据目录 |
| `server.max_dump_mb` | `128` | 单次原始产物上限，支持 `1–128` MiB；达到上限会保留可复盘前缀并标记 `size_limit` |

原始流上限同时受可移植证据包格式约束，不支持设为 `0` 或超过 128 MiB。报告会记录本次上限、实际保存字节和结束原因。

## 桌面端（MyGo）

桌面窗口和原生文件对话框使用 [MyGo](https://github.com/egoist/mygo)。桌面和 Web 端共用 Go 分析服务与 React/BoardUI 界面。桌面服务只监听本机回环地址；仍使用系统应用数据目录下的 `Stream Analyzer` 文件夹，也可传入 `-data-dir /path/to/data`。

### 开发运行

需要 Go 1.27.3 和 Node.js 24。Linux 需要 GTK 3 和 WebKitGTK 4.1；Windows 需要 WebView2。macOS 请安装 Xcode Command Line Tools，并使用 CGO，以保留系统钥匙串支持。

```bash
npm --prefix frontend ci
npm --prefix frontend run build
go run ./cmd/desktop
# macOS 显式启用钥匙串支持：CGO_ENABLED=1 go run ./cmd/desktop
```

### 打包与发布

```bash
go tool mygo build
# macOS: CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=12.0 go tool mygo build
```

产物位于 `build/bin/<平台>-<架构>/`。GitHub Actions 原生构建 macOS（arm64 / amd64）、Windows（amd64）和 Linux（amd64）；正式版维持旧客户端识别的升级包名称，并发布新平台安装包。

若要开启 MyGo 客户端的应用内更新，运行 `go tool mygo keygen`，在 GitHub 仓库设置中将公钥内容存入 Actions 变量 `STREAMANALYZER_UPDATE_PUBLIC_KEY`，将私钥内容存入 Actions secret `MYGO_UPDATER_PRIVATE_KEY`。私钥不要提交到仓库。正式发布时，工作流会生成、检查并上传签名更新清单；没配置签名时，客户端需从 GitHub Releases 手动下载安装。Linux 通过 DEB 安装的版本应由包管理器更新。参阅 [MyGo 签名更新文档](https://mygo.run/docs/updates)。

## 大模型配置（可选）

排障工作台支持调用大模型对规则证据与异常截图进行综合解读，支持 **DeepSeek、Anthropic Claude、Google Gemini 及任意 OpenAI 兼容接口**。原始流与播放地址始终保留在本地，仅发送脱敏后的指标、证据 ID 及按需附带的异常截图。

- **桌面端**：在排障工作台右上角打开「模型设置」，可为不同厂商和模型新建命名配置、测试连接，并从已保存的配置中切换当前模型。每套配置有自己的 API Key，密钥保存在系统凭据库（macOS 钥匙串 / Windows 凭据管理器 / Linux Secret Service）。切换后立即用于后续解读，桌面端当前配置优先于环境变量。
- **本地 Agent（ACP）**：在桌面模型设置的新配置里选择「本地 Agent（ACP）」，应用会从常见安装位置查找 Codex ACP、Claude Agent ACP、Gemini CLI 或 OpenCode。找到一个会直接选中，找到多个时按名称选择。也可展开「自定义启动程序」选取文件，按需填写启动参数，每行一个。先在 Agent 自己的客户端完成认证，再测试连接。启用后，在整份报告中点击「用本地 Agent 解读」。自动补查继续采集证据，整体解读由你手动触发。 [ACP 协议](https://agentclientprotocol.com/protocol/v1/overview) · [Agent 兼容列表](https://agentclientprotocol.com/get-started/registry)
- **独立 Web 服务**：通过环境变量配置：

| 环境变量 | 说明 | 示例值 |
| --- | --- | --- |
| `STREAMANALYZER_MODEL_PROVIDER` | 厂商标识：`deepseek` / `anthropic` / `gemini` / `openai-compatible` | `deepseek` |
| `STREAMANALYZER_MODEL_BASE_URL` | 服务端点地址（前三个厂商可留空使用默认值） | 留空或填自定义网关 |
| `STREAMANALYZER_MODEL_NAME` | 模型名称 | `deepseek-flash` |
| `STREAMANALYZER_MODEL_API_KEY` | 接口访问密钥（本地免鉴权网关可留空） | 按厂商填写 |
| `STREAMANALYZER_MODEL_IMAGE_INPUT` | 截图输入策略：`auto`（默认，图文优先并支持回退文本）或 `text` | `auto` |

## 数据与隐私边界

- 原始流、播放地址和任务数据保存在本机数据目录；排障 API 仅接受本机连接，但服务监听地址不等于访问授权机制。
- 大模型只接收受控、脱敏后的指标和证据 ID，以及按设置附带的异常截图；不会上传完整原始流。
- 完整证据包可能包含原始媒体、播放列表、MPD 清单、RTSP/WHEP SDP 和异常片段，外发前应确认内容允许共享；只需协作查看时，可使用默认排除完整原始流的「最小化分享包」。
- SHA-256 清单用于检测证据损坏或篡改，**不代表证据包已加密或完成隐私脱敏**。
- H.265 预览依赖浏览器和系统解码能力；片段提取、G.711 转码及本地视频模拟依赖可选的 FFmpeg/FFprobe。

## 详细文档

为保持主文档简洁，各模块的协议细节、完整接口与回归测试已拆分至 `docs/` 目录：

- **[排障工作台与证据包复盘指南](docs/diagnostics.md)**：各协议原始产物、RTSP/HLS/WHEP/DASH 采样细节、ONVIF 设备探测、播放器体验指标、自动/手动卡顿补查与多模态汇总机制
- **[协议模拟器与场景回归指南](docs/simulators.md)**：GB28181（含平台侧收流）、ONVIF、通用 SIP、HTTP-FLV/MPEG-TS、HLS、RTMP/S、RTSP/S、WHEP 故障源与回归预设使用说明
- **[API 接口与数据格式参考](docs/api-reference.md)**：排障、离线解析与 HLS 交付完整 HTTP API，以及 Enhanced FourCC 归一映射表
- **[端到端回归测试指南](docs/testing.md)**：H.265 / Opus 预览、RTSP 卡顿补查、多模态与自动补查的真实 Chrome 回归命令

## 项目结构

```text
.
├── cmd/
│   ├── desktop/          # MyGo 桌面端入口
│   └── server/           # 独立 Web 服务入口
├── internal/
│   ├── appserver/        # HTTP 服务与配置加载
│   ├── codec/            # H.264 / H.265 / AV1 / AAC 码流头解析
│   ├── dash/             # 纯 Go ISO/IEC 23009-1 MPEG-DASH MPD 解析、模板展开与时间线缺口检测
│   ├── desktop/          # 桌面端壳页面、凭据存储与在线升级
│   ├── diagnostic/       # 多协议排障采样引擎、证据包、播放器体验与 AI 补查
│   ├── handler/          # 路由处理器与零 CDN 内嵌前端静态资源 (static/)
│   ├── hls/              # HLS 拉流客户端（供示例使用）
│   ├── hlsdelivery/      # HLS 播放列表（m3u8）与分片媒体（TS/fMP4）解析库
│   ├── models/           # 公共数据模型
│   ├── mp4parse/         # MP4/fMP4 解析、Box 树与裸流导出
│   ├── offline/          # 离线文件解析（flv / mp4 / ts / ps / webm / dash / annexb / raw / pcap 含 RTSP·SIP/GB28181·RTP / FFmpeg 联动 / A/B 对比 / 报告导出）
│   ├── onvifdiscovery/   # ONVIF 设备发现与 Media Profile 查询
│   ├── pcaprtmp/         # PCAP 抓包 RTMP 会话重组
│   ├── rtmpraw/          # RTMP 裸流解析
│   └── simulator/        # 多协议模拟器、故障注入与场景回归引擎
├── frontend/             # BoardUI / React / Tailwind 组件与 Vite 构建
├── third-party/          # 本地增强的 go-rtmp 与 go-flv
├── example/              # 独立命令行解析与拉流示例
├── docs/                 # 专题技术文档
├── config.yaml           # 服务端默认配置
└── Taskfile.yml          # MyGo 桌面构建任务
```

## 命令行示例

```bash
go run ./example/rtmp_pull_client -url "<rtmp-url>"
go run ./example/http_flv_client -url "<http-flv-url>"
go run ./example/hls_client -url "<hls-m3u8-url>"
```

更多离线解析示例请查看 [`example/README.md`](example/README.md)。

## 致谢与参考

本项目在 `third-party/` 中对开源仓库 `go-rtmp` 与 `go-flv` 进行了本地增强（补全 RTMP 拉流、`onMetaData` 解析、Enhanced RTMP/FLV ExHeader 与 FourCC 兼容等），并参考了 Veovera Enhanced RTMP (V2) 规范。

## License

[MIT](LICENSE)
