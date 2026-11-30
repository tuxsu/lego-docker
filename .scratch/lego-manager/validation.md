# 实施验证记录

日期：2026-11-30。Windows，Go 1.27.1 windows/amd64，默认 CGO_ENABLED=0；下述便携编译器检查仅在测试进程启用 cgo。本文件只记录实际执行，不把预期行为或后续 CI 当成已通过。

## 当前执行结果

| 检查 | 结果 | 范围 |
| --- | --- | --- |
| gofmt -w internal/storage | 已执行 | 共享存储代码与测试 |
| go test -count=1 -timeout 30s ./internal/storage | 通过 | 编码失败保留旧 JSON、锁竞争及取消、重复释锁、进程异常退出后释锁、文件权限/链接检查 |
| go vet ./internal/storage | 通过 | 当时的共享存储实现 |
| GOOS=linux GOARCH=amd64 go test -c ./internal/storage | 编译通过 | 仅生成 Linux 测试二进制，没有执行 |
| 早期 go test -race ./internal/storage | 未进入测试 | 当时 Go 报错：`go: -race requires cgo; enable cgo by setting CGO_ENABLED=1`；尚未准备 C 编译器 |
| 官方 Lego Windows zip 校验 | 通过 | 下载的 zip 与固定 v5.8.2 官方 checksum 一致 |
| 官方 Lego --version、run --help | 通过 | 仅版本及 CLI 表面，没有 ACME/DNS 请求 |

Windows 的打开文件替换不满足本项目 Linux 原子 rename 契约，`TestReadersNeverSeePartialJSON` 在 Windows 明确跳过，保留给 Linux CI 实际执行。Windows 目录 fsync 为开发兼容空操作，不声称具有生产断电持久性。

## 已合入票据的验证

- 01 在合并集成后的 `713a434` 通过全项目测试、vet、模块校验、diff 检查、Windows 构建及 Linux amd64/arm64/arm/v7 交叉编译。原始配置示例经公开 Load 接口回归。详细证据见对应票据 Answer。
- 03 在合并集成后的 `c3448d4` 通过全项目测试、vet、模块校验、diff 检查及 Linux 三架构交叉编译。测试进程验证签发、恢复、Hook、隔离、超时/后代清理、凭据保护及损坏处理；详细证据见对应票据 Answer。
- 03 显式启用 cgo 尝试 race 检查后，Go 报错 `cgo: C compiler "gcc" not found: exec: "gcc": executable file not found in %PATH%`。这不是 race 通过。
- 04 的 `5414c66` 通过全项目测试、vet、模块校验、完整 race 及 Linux 三架构交叉编译，覆盖已有证书续期、配置漂移、资源恢复和只读状态查询。后续补齐要求的 `status --output text|json`，合入 05 和 CI 研究后在 `2a01825` 再通过全项目测试、vet、diff 检查及定向 status race；非法输出值也有回归。
- 05 的 `40c0470` 通过全项目测试、vet、完整 race 及 Linux 三架构交叉编译。与 04 合并到 `c05f8fe` 时只处理 CLI 注册和 map 冲突，合并后完整测试与完整 race 通过。协议测试使用 Docker SDK 的 HTTP 测试服务，没有访问真实 Docker daemon；当时普通部署缓存跳过仍属于 06 的待实现范围。
- 06 在 `3a478d9` 合入最新集成后，通过全项目测试、vet、模块校验、格式/diff 检查和 Linux 三架构交叉编译。默认 GORACE 设置下完整 race 通过，Manager 包 167.823 秒；使用工作区外 Clang，未关闭 race 的默认进程退出延迟。公开 CLI/Manager、真实 fixture 子进程和 SDK HTTP 服务覆盖默认/显式 once、无变化缓存、续期后部署、名称筛选、no-deploy、文件与规则变化矩阵、容器重建/重启、失败隔离及只重试失败部署。`3a478d9` 快进合入，未重复执行已经通过的同一组检查。实际远端文件漂移检测属于 09，当前不能以缓存比较代替该检查。

## 07 分支验证

`ticket/07-daemon-and-locks` 代码提交 `afb2ad0`，先快进合入集成 `ca22046`。验证完成后通过 `21364c5` 合入最新集成 `5b702b8`，仅更新 10 的信号说明、示例研究及 map；双方 map 记录均保留，`git diff --exit-code afb2ad0 HEAD -- cmd internal go.mod go.sum` 确认代码和模块输入完全相同，因此没有重复已经通过的检查。本轮实际执行：

- `gofmt -w` 本票据全部 Go 文件、`go vet ./...`、`go mod verify`、`git diff --check` 通过，没有新增依赖。
- 全项目 `go test ./... -count=1 -timeout 240s` 最终通过，Manager 35.785 秒。新增 Manager/CLI/Clock/子进程/SDK HTTP 服务回归覆盖启动策略、严格 Cron/时区与无补跑、phase 独立结果、只读状态、schema 拒绝、跨进程手动竞争、取消及后代清理、超时/全局 slot、panic 后继续、生产 main 的配置 exit 78。
- `go test -race -count=1 -timeout 600s ./...` 全部通过，Manager 190.554 秒、storage 1.958 秒。临时 `CGO_ENABLED=1`、既有工作区外 LLVM-MinGW CC/PATH，finally 恢复环境；未修改 GORACE、默认退出延迟或测试逻辑绕过 race。
- 初次普通测试遇到既有 `TestWatchEventsAndReconnect` 的一次 `watch context canceled, hints 6, connections 1`。保持 09 代码不动，该用例随后 `-count=5` 通过，后续全量普通及 race 也通过。
- `CGO_ENABLED=0` 的 Linux amd64/arm64/arm/v7 Manager 交叉编译通过；Linux amd64 Manager/storage 测试二进制编译通过。制品位于 `E:/lego-native-tools/ticket07-builds`，没有执行 Linux 二进制。
- 当前图索引对应 `E:/lego-docker` 集成树，已做路径 coverage 检查；07 新文件在该图缺失，工作树变更以直接源码核对和实际测试为准。

未执行 Docker、WSL、生产 ACME 或 Linux 运行验收。Windows 明确跳过真实 Linux main SIGTERM/SIGINT 和 Linux 原子读取保证；可靠本地 flock/rename/fsync、s6/PID 1、挂载及容器停止仍需 Linux 验证。可执行入口和接口交接见 `docs/daemon.md`、07 Answer。

## Windows race 补充验证

从 [LLVM-MinGW 官方固定发布](https://github.com/mstorsjo/llvm-mingw/releases/tag/20261117) 下载
`llvm-mingw-20261117-ucrt-x86_64.zip`，实际 SHA256 与官方发布值
`4d002e330a0f703625aa5ccbc37e96f8f824413e163bfc7336774aabd2c3a412` 一致。
检查 ZIP 路径和链接类型后解压到工作区外，编译器报告 Clang 23.1.6。
没有安装到系统或修改持久化环境，也没有加入项目依赖或镜像。

测试进程设置 `CGO_ENABLED=1`，
`CC=E:/lego-native-tools/extracted/llvm-mingw-20261117-ucrt-x86_64/bin/x86_64-w64-mingw32-clang.exe`，
并将同一 `bin` 目录放到该进程 PATH 前端。

首次全项目 race 检查在 `TestIssueCancellationAndTimeoutStopDescendantsAndReleaseLock/timeout=true`
失败：验证超时清理后，测试仍将一秒预算用于新的成功签发，而 race 测试进程退出本身有额外延迟。
现仅在第二次正常签发前恢复原本的配置时限；第一次超时与后代清理断言保持原要求。
定向 race 回归通过，随后 `go test -race -count=1 -timeout 180s ./...` 全部通过。
此结果适用于 03 已集成代码加上述测试修正，不代表尚未合入票据或 Linux 运行验收。

## 日志缺陷的历史复现与修复

在 `c3448d4` 使用临时 Go 程序和公开接口，只传入合成数据，观察到分行私钥 PEM 正文、跨 4096 字节截断边界的已知凭据前缀及超长已知凭据前缀仍可进入日志；缺失配置的错误链也未保留 os.ErrNotExist。普通输出仍正常保留。程序运行后已删除，结果已写入 10 的 Comments，必须由正式回归修复，不能算日志验收通过。

这些历史缺陷已由 10 的正式 red→green 回归修复：分片和跨行 PEM、错误 END、截断前保护已知值、安全 Error/Unwrap，以及 SDK 输出排空和尾行刷新。实际证据、适用边界及测试名称见 [10 Answer](issues/10-observability.md#answer)。SIGHUP 的 Windows 控制通道通过；真实 Linux main 信号与满管道关闭回归只完成交叉编译，没有运行。

## 08–11 组合验证

截至集成 `ee9f680ca5eb96db2bc26dcf9ec4896979349a5c`：

- 08 已验证签发和部署独立持久退避、重启恢复、事件/周期提示遵守 retry gate，以及本地恢复新材料后及时部署；最终普通测试和完整默认 race 通过，Manager 分别为 48.745 秒和 221.107 秒。部署单独重试不调用 ACME。
- 09 的事件重连、合并及远端内容漂移通过真实 SDK 的 HTTP fixture 验证；这些是协议 mock，不是真实 Docker daemon 验收。
- 11 的宿主普通测试、vet、模块校验、格式检查、六个 Linux Manager/fixture 交叉构建，以及三架构共 39 个官方 APK 的实际下载字节数和 SHA256 核对通过。没有执行 APK 安装、镜像构建或 s6。
- 10 合入 08 后，完整普通测试及默认 race 通过，Manager race 为 244.847 秒。新增的日志、错误链、上下文和有界关闭回归真实执行；Linux 特有 main 回归仅编译。
- 10 与 11 最终组合后，全部普通测试及一轮完整默认 race 再次通过，Manager race 为 228.458 秒；vet、模块校验、gofmt 和 diff 检查通过。合并仅解决 map 文档冲突，保留两张票据的实现。

race 使用前述已核验的便携 Clang，仅修改调用进程的 CGO/CC/PATH，没有修改 GORACE。组件通过和组合通过都不能替代真实 Linux、镜像或发布工作流运行。

## 12 CI 制品与本地验证

12 在合入 `484f5eb` 后，全项目普通测试通过（CLI 61.748s、Manager
47.326s），image 包默认 race 通过（2.468s）；vet、gofmt、diff 及固定
actionlint v1.7.11 通过。新增 CI/发布/Make 契约回归有先红后绿记录，
补充默认 goal 后 image 普通回归再次通过（0.681s）。生产 Go 与先前完整
组合 race 相同，没有重复 228.458s 核心 race。未运行 Make/Linux、
Docker/WSL、远程 Workflow、缓存或真实发布；环境保护规则和附件仍需
维护者实际验证。详见 [12 Answer](issues/12-ci-and-release.md#answer)。

## 13 文档、示例与验收矩阵

13 新增四份公开配置加载/CLI validate/status 回归，以及应用 Compose
的 Label、固定镜像摘要、可写目标目录和配置引用路径关联校验。原生产
Server 和缺失示例先导致失败，修正后通过。最后执行：

- `go test -count=1 -timeout 60s ./tests/acceptance ./tests/image ./internal/config`
  通过：0.481s / 0.296s / 0.669s。
- `go vet ./tests/acceptance`、gofmt、`git diff --check` 通过。
- `go test -race -count=1 -timeout 120s ./tests/acceptance` 通过，2.605s；
  仅调用进程启用既有便携 Clang/cgo，finally 恢复环境，不改 GORACE。

未改生产 Go 或构建/运行定义，不重复核心完整 race 和 39 APK 下载。
四份配置安全使用 Staging；静态挂载关联不证明 Compose 或应用实际运行。
完整故事归属、A–E 和未执行项见 [acceptance-matrix.md](acceptance-matrix.md)、
[delivery-report.md](delivery-report.md) 与 `docs/acceptance.md`。

## 最终双轴评审与修复验证

所有票据合入 `f578aef` 后，两名新代理并行完成规范和规格评审。
规范轴无硬性违例，提出 CLI 生命周期和重试资格重复两项维护性建议；
规格轴发现部署 pending 会错误抑制 run_on_start 启动续期检查。
三项均由同一名新实施代理修复，提交 `3cc2dab`；新合并代理将最终代码
快进合入 `2d4b44edd27f039e21bffbde34f4852d611ab5e6`，树内容一致。

- 新启动行为回归先红：trace `"x"`，期望 `"xx"`；修复后普通检查通过。
- 定向 race 通过：CLI 2.481s、Manager 29.930s。
- `go test ./... -count=1 -timeout 600s` 通过：CLI 61.595s、
  Manager 50.570s。
- `go test -race ./... -count=1 -timeout 600s` 通过：CLI 63.700s、
  Manager 234.994s。仅调用进程使用已核验 Clang/cgo，恢复环境，不改 GORACE。
- vet、gofmt、模块校验、diff 与干净工作树检查通过。
- 父任务在同一最终代码执行 CGO_ENABLED=0、trimpath/buildvcs=false 的
  linux/amd64、linux/arm64、linux/arm/v7 Manager 交叉编译及
  `go mod verify`，全部通过；未执行这些 Linux 产物。

完整分轴发现和处理记录见 [final-review.md](final-review.md)。13 张票据
与规格按本地代码/制品交付范围关闭，全部实施工作树已在干净且完全合入后
移除。真实 A–E、Linux/容器/发布动态检查仍未执行，不因关闭状态变成通过。

## 当前环境禁止或不可替代的验收

未执行任何 Docker 命令、Docker daemon 操作或 WSL。镜像构建、真实 Linux flock/断电持久性、s6 PID 1 和信号、真实挂载权限、三架构启动及真实 ACME 流程仍须 Linux 环境验证。后续提供可执行入口和准确交接，不自动访问生产 ACME。
