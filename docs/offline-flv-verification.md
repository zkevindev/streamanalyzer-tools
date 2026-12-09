# 离线 FLV 提取：基线与验收

范围是一个本地 H.264/AAC FLV 从打开到完成分析、生成帧报告并关闭裸流文件的时间。它不是桌面启动、实时采集或全仓速度。没有删除协议、归档兼容或 UI 功能。FLV 和原始 RTMP 复用编解码判断；保留各自的传输状态、进度、告警和参数集处理。

## 复现

在仓库根目录运行；需要 Go（见 go.mod）、Git、Bash、Python 3 和带 libx264、AAC 的 FFmpeg/ffprobe。

```sh
CGO_ENABLED=0 go test ./internal/codec ./internal/offline ./internal/mp4parse
CGO_ENABLED=0 go test ./internal/codec -run '^$' -fuzz '^FuzzNALFraming$' -fuzztime 10s
./scripts/bench-offline-flv.sh
```

脚本默认从本地 `fb5d7cbfe5` 解包基线，在临时副本中制作「仅缓冲读」对照，同当前工作区构建三份二进制，不切换分支。浅克隆须先有这个提交。生成一段 60 秒的本地测试图与正弦音；也可用 `STREAMANALYZER_BENCH_FLV=/absolute/path/60.flv` 指定同类本地短片。三组用同一文件、同一测试代码，先验收内容，再轮换出场顺序计时五轮。输出每轮 ns/op、MB/s、B/op、分配次数及中位数。无需采集网络流；首次构建需已安装工具链与 Go 依赖。

## 一次实测

Apple M3，Darwin/arm64，Go 1.27.4，CGO 关闭，GOMAXPROCS=1。FFmpeg 7.0.2；320×180、25 fps、H.264（含 B 帧）、44.1 kHz AAC，文件 2,428,881 字节。输入 SHA-256 `df6f5d840a2b9f6d6abae94a4eb72e2c3d888b83570450dcde7ed7379b977f3f`。不同编码器构建可能产生不同字节。五轮交错、预热本地文件缓存；不含素材生成、FFprobe、完整桌面或文件系统冷启动。以下是同一份材料首次三方案实验的原始单次均值（ms，每轮计时至少 350 ms）。

| 方案 | 5 轮耗时（ms） | 中位数 |
| --- | --- | ---: |
| 原始文件读/写 | 49.97, 48.98, 48.91, 48.59, 48.76 | 48.91 |
| 仅输入 64 KiB | 30.97, 30.73, 31.32, 30.67, 30.96 | 30.96 |
| 输入和每条输出各 64 KiB | 14.73, 14.05, 13.78, 14.44, 13.74 | 14.05 |

第三组是基线的 **3.48 倍**，每次分配总量约从 13.33 MB 到 13.52 MB，不是内存峰值。H.264 + AAC 两条轨最多额外使用三个 64 KiB 缓冲。进度统计的是解码器实际消费数，不是预读数；每次逻辑读和每个 tag 都保留取消检查。先刷新并关闭两条输出，再读取大小并发布报告。写盘失败不是成功。没有观察到 100 倍，不能把本结果外推到其他协议或慢盘。

用本页的一键脚本独立复跑时另有编译任务争用 CPU，三组中位数分别为 82.45、68.66、23.07 ms；相对基线约 3.57 倍。绝对时间不能跨负载横比。脚本将三组报告的路径都规范为文件名后得到相同 SHA-256：报告 `2fa3a87e6884147206dda844a19a44951af311ac8d7539b098f9e67decb54d91`、视频 `493ed4fa69877c3dffb27982f4195d33d9232403f55eee44d1a2e3f3db360aba`、音频 `1e184db82853d647a61e5c19773b6d6d3c24ffeafec5e566e9eaeab3f07cb0ba`。

## 比对与性质

* 测试将同一份合法 A/V 消息重新封装成 RTMP 块，走公开的 `rtmpraw.ParseRTMPRaw`，对比 FLV 路径导出的 Annex B 和 ADTS 字节、轨道、时间和范围。ffprobe 提供独立的包时间轴，不把两个共享实现的一致当作独立证明。样本含 1,500 个视频包、2,585 个音频包；检查全部包总数及报告按产品约定保留的前 2,000 条详情。测试同时比对三个变体的完整报告 JSON 和两条裸流 SHA-256，只把路径规范为文件名。对默认模拟器素材，无 ffprobe 时仅跳过外部预言机；一键脚本要求安装它。
* **时间戳**：在本样本 1 ms 的同一时间基，`PTS = DTS + signed CTS`。按解码顺序不能断言 PTS 单调。有 B 帧的另一份本地短片，前三个 (DTS, PTS) 为 (0,80)、(40,200)、(80,120) ms。`TestFLVSignedCompositionOffsets` 同时使用正、负偏移。
* **NAL 顺序**：假设输入为完整合法的长度前缀和非空 NAL 的串联，宽度为 1、2 或 4 字节，且偏移可用宿主的 int 表示。初始消费 0 个 NAL，输出为空。每一步读取当前长度 n、发出四字节起始码及原顺序的 n 个字节，偏移增加 width+n；下一次迭代恰位于下一单元边界。归纳得到无重排、遗漏或重复，且在输入尾部终止。H.264 的 IDR 标志是已消费 NAL 类型等于 5 的逻辑或。`FuzzNALFraming` 构造合法序列，`TestAnnexBLengthWidths` 另验跨字节长度边界。证明适用于成功转换的数学模型，不涵盖任意输入、内存/I/O 故障或所有编解码器。
* **ADTS 长度**：7 字节无 CRC 头、固定合法 AAC-LC ASC、正载荷 n∈[1,8184]。帧长 n+7 的高 2 位、中 8 位、低 3 位恰好划分 13 位，拼回原值。`TestADTSFrameLengthDomain` 同时穷举实际 Go 实现的整个长度域。未声称证明 ASC 的全部语义。

## 历史行为清单（这次改动的边界）

| 来源 | 应保留的行为 | 验证方式 |
| --- | --- | --- |
| `fcc5192`、`497adf9`：离线提取和帧检查 | FLV 的配置记录不是媒体帧；逐帧偏移仍可定位裸流 | 保留 `TestRunFLVProfileAndEnhancedAVC`、`TestInspectFrameAcrossFormatsFLVAnnexBMP4TS`；新增 FLV/RTMP 逐字节比对与 ffprobe 时间轴 |
| `6f92205`：旧 HLS 吞吐证据回放 | 接受旧的说明文字，数值仍由记录决定 | 已有旧版观测用例 `TestValidateStoredThroughputAcceptsLegacyHLSBoundary`；不在本次抽取路径改写归档 |
| `73d6d5c`、`a48e198`：RTMP 切换和切回 | 视频跟踪模式下，音频不能遮住视频停顿；切回仍等稳定窗口与关键帧 | 已有本地协议集成用例 `TestRTMPFailoverWhenVideoStallsAndAudioContinues`、`TestRTMPFailoverWhenPrimaryKeepsConnection`；不合并主备状态机 |
| `014c196`：HLS 播放引擎 | HLS.js 可用时优先使用；原生 HLS 是能力回退 | 需要浏览器/MSE 能力矩阵和实际播放，不是离线 Go 性质；此处不声称覆盖浏览器验收 |

这不是“历史上所有缺陷已覆盖”。源码和可查历史只支持以上有界结论。性能变化按相同输出衡量；删除量只计一方生产源码，不把移除测试、样本、第三方包或构建产物算作收益。
