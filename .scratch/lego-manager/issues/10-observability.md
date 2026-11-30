# 10: 提供完整、可调整且统一脱敏的运行日志

Type: task
Status: ready-for-agent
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
