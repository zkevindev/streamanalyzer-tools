# Stream Analyzer 架构

桌面端继续使用 **MyGo WebView**，不需要 CGO；独立 Web 服务不链接 MyGo。
两者复用排障、离线解析、模拟器和 React/BoardUI 工作台，不维护两份协议实现。

```text
cmd/desktop（或仓库根目录）
  → mygodesktop        MyGo 窗口、文件对话框、系统更新
  → desktop            本地会话、桌面路由、模型配置
     ↓
cmd/server ──────────→ appserver  组装服务、监听、关闭顺序
                       → handler    HTTP 路由、参数、响应
                       → diagnostic / offline / simulator
                                           └── history   模拟器历史记录持久化
```

## 模块边界

- **`internal/mygodesktop`** 是桌面生产代码中唯一直接依赖 MyGo 的模块。打包生成绑定时不启动服务、不打开数据目录。窗口未就绪时，正在等待的文件对话框可随请求或桌面退出而取消。
- **`internal/desktop`** 管理桌面会话与自定义 scheme。该 scheme 只处理外壳、原生对话框请求、模型设置与更新。工作台页面、WebSocket、静态资源和本地媒体从同一套回环 HTTP 服务加载，不走原生 scheme。
- **`internal/appserver`** 管理每个进程的服务实例和生命周期：停止阻塞回放中的请求、关闭 HTTP，再收尾离线作业、模拟器、发现管理器和诊断存储。HTTP 路由不负责创建或销毁服务。
- **`internal/handler`** 映射 HTTP 到服务。模拟器历史记录通过读写接口访问存储，锁、编号与 JSON 写入不依赖 Gin。现有 `simulator-runs.json`、数据目录、模型钥匙串服务名和 HTTP 路由保持兼容。
- **`internal/offline` / `internal/mp4parse`** 将取消信号传入 MP4 扫描和逐样本导出；离线工作者取消时清理自己的未完成产物，不触碰原始输入。示例工具继续使用原有同步入口。

## 从哪里改

| 需求 | 入口 |
| --- | --- |
| 窗口大小、原生选择器、签名更新 | `internal/mygodesktop` |
| 桌面外壳、模型配置、保存产物 | `internal/desktop` |
| Web 工作台、API 路由和协议服务接入 | `internal/handler`、`internal/appserver` |
| 单个协议的采集、分析或模拟 | `internal/diagnostic`、`internal/offline`、`internal/simulator/<协议>` |

## 回归

```bash
export CGO_ENABLED=0
go test ./cmd/server ./internal/desktop ./internal/mygodesktop ./internal/handler ./internal/mp4parse ./internal/offline ./internal/simulator/history
go test ./internal/appserver -run 'TestRouteContract|TestOfflineMixedCaptureHTTPAndShutdown|TestSimulatorHistoryRestartHTTP'
```

先用路由契约和隔离素材验证行为，再在目标平台验证原生窗口、钥匙串、网络发现和播放。下一步优先为大型抓包加内存上限、减少重复扫描；这些属于解析层，不需要再改桌面框架。
