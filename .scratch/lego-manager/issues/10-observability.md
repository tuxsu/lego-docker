# 10: 提供完整、可调整且统一脱敏的运行日志

Type: task
Status: claimed
Blocked by: 07

**What to build:** 运维人员可以在 CLI、Lego、Docker 和 Cron 中使用一致的安全日志，选择展示格式并在长期运行时调整级别，得到完整且有界的故障证据。

**规格关联：** 用户故事 55–60。

**编码要求：** 编码时尽量优先采用 mattpocock-skills:codebase-design 的设计原则，方便后续代码维护。统一日志 Module 向调用者提供共享 Logger 和少量必要操作，内部隐藏 Encoder、Core、脱敏及流处理；复用现有注入点，不要求业务重复执行日志安全规则，不新增透传日志框架。

## Acceptance criteria

- [ ] 所有业务通过注入的 *zap.Logger 使用统一行为；根 Logger 包含 service/version，Named/With 形成任务和 Module 上下文，任务、证书、目标、容器、流、退出码和重试字段统一。
- [ ] Console、JSON 及 text 别名符合规格；支持 RFC3339、RFC3339Nano、自定义 Go Layout、级别大小写、Caller、名称和 Stack Trace。
- [ ] auto/always/never 颜色可选择，auto 在非 TTY 禁色，JSON 始终不含 ANSI；关键日志默认不采样。
- [ ] 共享 AtomicLevel 作用于派生 Logger，SIGHUP 重新读取并验证日志级别后原子更新；其余配置要求重启，不提供默认开放的控制 HTTP 接口。
- [ ] 脱敏 Core 正确覆盖 With、Check、Write、Sync，处理字段、消息、error、子 Logger、已知凭据值及外部输出；不记录完整配置、私钥或完整 argv。
- [ ] Lego stdout/stderr 并发持续消费，Docker Exec 输出正确解复用，行长和缓冲有界、截断后继续排空并刷新尾行；可禁用命令原始输出，不将 stderr 一律判为错误。
- [ ] Cron Logger 适配正确处理键值；业务输出到 stdout、Zap 内部错误到 stderr，不创建持久日志文件。
- [ ] 退出先停止任务并等待 Goroutine，再执行 Sync；仅精确忽略已知标准流的无害错误，不吞掉其他写入和刷新错误，业务不使用 Fatal/Panic/DPanic/os.Exit。
- [ ] zaptest/observer 及真实编码输出测试覆盖级别、动态更新、格式、时间、颜色、上下文、Caller、Stack Trace、脱敏、截断、默认不采样、并发及 Sync；不宣称识别所有未知形式秘密。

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
