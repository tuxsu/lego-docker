# 10: 提供完整、可调整且统一脱敏的运行日志

Type: task
Status: resolved
Blocked by: 07

**What to build:** 运维人员可以在 CLI、Lego、Docker 和 Cron 中使用一致的安全日志，选择展示格式并在长期运行时调整级别，得到完整且有界的故障证据。

**规格关联：** 用户故事 55–60。

**编码要求：** 编码时尽量优先采用 mattpocock-skills:codebase-design 的设计原则，方便后续代码维护。统一日志 Module 向调用者提供共享 Logger 和少量必要操作，内部隐藏 Encoder、Core、脱敏及流处理；复用现有注入点，不要求业务重复执行日志安全规则，不新增透传日志框架。

## Acceptance criteria

- [x] 所有业务通过注入的 *zap.Logger 使用统一行为；根 Logger 包含 service/version，Named/With 形成任务和 Module 上下文，任务、证书、目标、容器、流、退出码和重试字段统一。
- [x] Console、JSON 及 text 别名符合规格；支持 RFC3339、RFC3339Nano、自定义 Go Layout、级别大小写、Caller、名称和 Stack Trace。
- [x] auto/always/never 颜色可选择，auto 在非 TTY 禁色，JSON 始终不含 ANSI；关键日志默认不采样。
- [x] 共享 AtomicLevel 作用于派生 Logger，SIGHUP 重新读取并验证日志级别后原子更新；其余配置要求重启，不提供默认开放的控制 HTTP 接口。
- [x] 脱敏 Core 正确覆盖 With、Check、Write、Sync，处理字段、消息、error、子 Logger、已知凭据值及外部输出；不记录完整配置、私钥或完整 argv。
- [x] Lego stdout/stderr 并发持续消费，Docker Exec 输出正确解复用，行长和缓冲有界、截断后继续排空并刷新尾行；可禁用命令原始输出，不将 stderr 一律判为错误。
- [x] Cron Logger 适配正确处理键值；业务输出到 stdout、Zap 内部错误到 stderr，不创建持久日志文件。
- [x] 退出先停止任务并等待 Goroutine，再执行 Sync；仅精确忽略已知标准流的无害错误，不吞掉其他写入和刷新错误，业务不使用 Fatal/Panic/DPanic/os.Exit。
- [x] zaptest/observer 及真实编码输出测试覆盖级别、动态更新、格式、时间、颜色、上下文、Caller、Stack Trace、脱敏、截断、默认不采样、并发及 Sync；不宣称识别所有未知形式秘密。

## 执行约束

不等待后续事件或重试票据才建立可复用日志契约；后续行为继续沿用该契约。当前 Windows 不执行 Docker 或 WSL，不把 s6 系统日志宣称为全部经过 Zap。

## Comments

2026-11-30：10 已由 `ticket/10-observability`（`E:/lego-worktrees/10`，基线 `9830f55b42b908eb6519ddf05984411a7d5af432`）领取。按已授权公开 Seam（logging、CLI、Lego fixture process、Docker SDK HTTP）逐项 red→green；保留 08/09/11 的业务所有权，仅最小接入共享日志。

2026-11-30 集成期间的源码核查，待本票据用公开日志接口建立回归并修复：

- 现有逐行输出适配器在换行时才调用脱敏 Core；完整 PEM 的正则不能保护下一行单独出现的私钥正文。覆盖跨 Write 分片的 BEGIN/正文/END、未闭合私钥块和随后正常日志，确认不会输出私钥正文且仍持续排空。
- 当前先截断行再交给 Core；若已知凭据跨越截断边界，完整值替换可能无法识别保留下来的片段。用合成凭据覆盖边界和超长凭据，保持内存及日志上限，避免先截断破坏脱敏。
- 配置加载和凭据文件读取的一些错误为保护敏感内容只返回新消息，丢失原始错误链。补充安全的 Error/Unwrap 行为与 errors.Is/errors.As 回归，公开消息仍不能带出未脱敏配置或凭据。
- 当前 Logger 初始化仅在 always 模式选择彩色 Encoder，auto 尚未检测实际输出终端。补充真实终端判断，保持非终端及 JSON 无颜色，并通过可控制的输出流验证。

2026-11-30 在集成 `c3448d4` 以临时 Go 程序调用公开 `logging.New`、`NewLineWriter` 和 `config.Load`，仅使用合成数据实际复现：

- 分行 PEM 私钥正文会被输出；同一输入后续普通输出仍被保留。
- 4096 字节行边界保留了跨边界已知凭据的前 16 字节。
- 8192 字节已知凭据被截断后仍输出其前缀。
- 不存在的配置路径返回错误，但 `errors.Is(err, os.ErrNotExist)` 为 false。

临时程序执行后已删除，未遗留新的测试或改变生产实现。上述结果是待修复缺陷的复现证据，不是日志验收通过；本票据仍须建立正式 red-green 回归。auto 颜色项目前仍为静态核查结论。

2026-11-30 运行入口核查补充：镜像 PID 1 为 s6，不能把给 PID 1 发 HUP 等同于 Go daemon 已收到 HUP。固定 s6 版本的 CMD 信号转发也不包含 HUP，见 `research/build.md` 及仓库外完整构建研究。10/11 的运行说明和 Linux 测试须给出实际到达被监督 Manager 的重载途径，不能只测试裸 Go 进程后宣称容器重载已通过。日志级别仍遵循 CLI > env > YAML，已有 LOG_LEVEL 或命令行覆盖不会被文件值反向覆盖；如建议原子替换配置文件进行重载，应使用父目录挂载，避免单文件 bind mount 仍指向旧 inode。

## Answer

实现于 `E:/lego-worktrees/10`、`ticket/10-observability`，初始提交 `763bc42`，补强提交 `ba7784b`。`4bb45f062a9865ad5914dc8d6e891c525fdc3065` 合入最新集成 `4b30bdf5ddde64d646c323fdf218cc9c62a5831f`，保留 08 的持久重试、自动部署门控和 `ErrPermanent`→CLI 78，保留 09 的 listener/worker 取消等待顺序。新日志不解析 Lego 错误判断重试，不改变签发、部署和重试策略。

统一日志 Module 内部处理 Encoder、共享 AtomicLevel、Core 脱敏、增量流过滤和内部写入错误。根字段为 service/version；任务使用 task_id/certificate/operation，daemon 的证书、部署和 panic 恢复沿用同一 ID。部署/Exec 保留 target、container、command、stream、exit_code；持久重试日志包含 phase、attempts、result、classification、next_retry、state_saved，计划日志报告实际 next_wake。Console/JSON/text、TTY auto、时间格式、大小写、Caller/名称/Stack Trace 均由真实 Encoder 回归覆盖，默认不采样、不落盘、不开控制 HTTP。

保留与新增的公开接口如下；调用方继续注入 `*zap.Logger`，不重复实现安全规则：

```go
logging.New(options config.Logging, output, errorOutput io.Writer, secrets []string) (*zap.Logger, zap.AtomicLevel, error)
logging.NewLineWriter(logger *zap.Logger, stream string) io.WriteCloser
logging.CronLogger(logger *zap.Logger) cron.Logger
logging.Task(ctx context.Context, logger *zap.Logger, operation, certificate string) (context.Context, *zap.Logger, func(*error))
logging.FromContext(ctx context.Context, fallback *zap.Logger) *zap.Logger
logging.WatchLevel(ctx context.Context, logger *zap.Logger, level zap.AtomicLevel, load func() (string, error), requests <-chan os.Signal) func()
config.LoadLogLevel(filename, override string) (string, error)
```

关键正式 red→green 证据：

- `TestStreamPrivateBlocksAcrossWrites`：此前分行/分片及未闭合 PEM 输出 private-body；修复后保护完整块并保留其后普通输出。随后 `TestCorePrivateBlocksRequireMatchingEnd` 还复现不匹配 END 后 Core message/error/With/name 泄漏，统一使用匹配类型的状态解析器后通过。
- `TestStreamProtectsKnownSecretsBeforeTruncating`：4096 边界、8192 及跨行凭据的前缀先实际泄漏，再改为先增量保护、后截断。SDK HTTP 回归另复现旧外层 64 KiB 截断丢尾行，删除重复截断后持续排空、解复用和尾行刷新通过。单个超长行和大量短行都有总量回归。
- `TestMissingConfigurationHasSafeErrorAndOriginalCause`：先证实缺失配置丢失 `os.ErrNotExist`，安全 Error/Unwrap 修复后 `errors.Is`/`errors.As` 保留原始文件原因；凭据文件同样覆盖。CLI writer/未知参数错误先泄漏原文，再改为只打印批准的安全消息。08 的 `TestPermanentSchedulerFailurePreservesSafeClassification` 合并后通过。
- fixture Lego 真实子进程并发输出 stdout/stderr，包含跨 Write PEM、长已知值和大行；此前丢失 `*exec.ExitError`，现保留退出 37 原因并记录 exit_code。SDK HTTP 测试验证退出 7、两流、不打印 argv、关闭原始输出仍排空；stderr 记录保持 Info。
- official `zaptest/observer` 覆盖 Cron 非法/奇数键值、动态派生 Logger、任务/daemon panic 上下文、持久重试次数与下次时间；真实 Encoder 覆盖 With namespace、Check、错误链、子 Logger、URL/字段名和值、并发 1600 条不采样、业务和内部 sink 的 Write/Sync 错误。
- SIGHUP 只读取、验证并更新有效 level，保持 CLI > env > YAML，拒绝非法值且保留旧级别；其余配置不展开、不应用。Windows 控制通道回归通过。Linux 的 `TestProductionSIGHUPReloadsOnlyLevelWithPrecedence` 已编写并交叉编译，覆盖真实 main、原子替换、优先级、非法值及 TERM；未在 Linux 运行。
- CLI 的阻塞 stdout/同时阻塞 stderr 回归先证实无界等待，修复后取消最多等待 30 秒，再最多用 100 ms 尝试安全诊断并返回 1；未停止的工作不并发 Sync。正常路径等待任务、09 后台 worker/listener 和 level worker 后刷新，再由 main 清理 signal registration 并退出。Linux 的 `TestProductionShutdownDeadlineWithBlockedOutput` 使用真实 main/满管道，已交叉编译但未执行。

验证与限制：

- 最终源代码基线为 `4bb45f062a9865ad5914dc8d6e891c525fdc3065`。全量普通 `go test ./... -count=1 -timeout 600s` 通过（CLI 70.479 秒、Manager 77.604 秒）；完整默认 `go test -race ./... -count=1 -timeout 600s` 通过（CLI 65.091 秒、Manager 244.847 秒）；`go vet ./...`、`go mod verify`、gofmt 和 diff 检查通过。race 使用已实际核验的 `E:/lego-native-tools/extracted/llvm-mingw-20261117-ucrt-x86_64/bin/x86_64-w64-mingw32-clang.exe`（23.1.6），仅在子进程内设置 CGO=1/CC/PATH 并在 finally 恢复；未改 GORACE 或缩短默认 race 退出延迟。检查后仅补本文、map 和运维文档，不改源代码。
- CGO=0 的 Linux amd64、arm64、arm/v7 主程序以及 Manager/logging 测试二进制均编译成功，制品位于仓库外 `C:/Users/shenyuxing/AppData/Local/Temp/lego-observability-10-final-33f32bcb806f4cd89d9019ac3b1d5d66`。不把编译说成 Linux 信号、s6、容器或文件系统运行验收。
- 每流最多 64 KiB 脱敏载荷，每条至少按 256 字节计费以限制元数据放大，另有最多 1 MiB 的行限制；到达上限仍排空。内存依赖配置中的已知值、最长待匹配前缀及有界行/PEM 状态，不随总输出增长。PEM 头超过 128 字节或无效时保守屏蔽该流余下内容。
- 不保证识别未加载、变形/编码或无标签的未知秘密，也不保证完整识别实际 EOF 的不完整已知值片段。可以禁用原始命令输出。超时强制退出不声称已完成清理、刷新或终止远端 Exec。仅精确标准 stdout/stderr 的 EINVAL/ENOTTY Sync 被忽略。
- 运维说明见 `docs/logging.md` 与 `docs/daemon.md`：父目录挂载、30 秒应用预算、35 秒监督终止/5 秒 finish/至少 45 秒容器宽限契约均已记录。给 s6 PID 1 发 HUP 不代表 Manager 收到；11 持有实际监督进程控制及其 Linux 运行验收，本文不冒充其结果。
- 图项目 E-lego-docker 的 Tier 2 generation `2026-11-30T11:07:07Z` 已核查调用关系和相关文件覆盖；图跟踪 integration，10 新文件显示 missing，使用实际 worktree 源码补证；不据此宣称全图完整。

未执行任何 Docker 命令、Docker daemon、WSL、生产 ACME、push 或 PR；未修改 11 的镜像/监督配置。

### 10/11 集成合并验证（2026-11-30）

- 在干净的 `E:/lego-docker` / `integration/lego-manager`，将 `ticket/10-observability` 的 `ea97a9a2403824a9a3ba2cdb1ad3f72d153c9597` 合入已含 11 的 `f5a79c0b953b209848a5c3f9a5be8183ebf3bc7a`；两侧均包含 08 基线 `4b30bdf5ddde64d646c323fdf218cc9c62a5831f`。唯一冲突为 map 同一插入位置，保留 10、11 两条完整记录；`docs/daemon.md` 自动合并并保留日志/退出说明及容器运行章节。
- 合并后的 `internal/`、`cmd/`、`go.mod`、`go.sum` 与 10 来源逐字相同；11 的镜像、运行包、s6、Makefile、镜像静态及 Linux 验收制品、规范 Compose 均与合并前逐字相同。没有业务代码冲突或新增修改，保留 08 永久错误/重试门控、09 停止等待和 10 日志/30 秒退出契约；Compose 重启策略保持原值。
- 补本节前实际验证的 Git tree 为 `94babd03a39d3bbc08bf9da64060621d932e1e72`。全量普通 `go test ./... -count=1 -timeout 600s` 通过（CLI 61.373 秒、Manager 56.929 秒、镜像静态契约 0.508 秒）；仅运行一次完整默认 `go test -race ./... -count=1 -timeout 600s`，全部通过（CLI 63.911 秒、Manager 228.458 秒、镜像静态契约 3.402 秒）。`go vet ./...`、`go mod verify`、全部已跟踪 Go 文件的 gofmt 检查及 staged/unstaged diff 检查通过。
- race 仅在检查子进程内设置 `CGO_ENABLED=1`、上述 Clang 23.1.6 的 `CC` 和匹配 `PATH`，并在 `finally` 恢复三者；`GORACE` 为空，使用默认设置。测试后只补本节，不再修改源码或重复全量检查。
- 总规格仍为 claimed，10/11 保持 resolved；11 动态 Linux checklist 保持未勾。本次没有执行 Docker/daemon、WSL、APK 安装、Linux 二进制、ACME、push 或 PR，也未重跑交叉编译。Windows fixture、静态契约及 race 通过仍不能证明真实 APK/s6/PID 1、HUP、挂载或容器停止时序；这些继续由 Linux 验收入口验证。
