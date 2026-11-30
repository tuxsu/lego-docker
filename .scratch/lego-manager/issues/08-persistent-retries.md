# 08: 分别重试签发和部署，并在重启后恢复任务

Type: task
Status: resolved
Blocked by: 07

**What to build:** daemon 对签发和部署的可恢复失败分别持久化退避重试；Docker 不可用时继续管理证书，恢复后无需重新签发即可补部署。

**规格关联：** 用户故事 33、39、40、44、50。

**编码要求：** 编码时尽量优先采用 mattpocock-skills:codebase-design 的设计原则，方便后续代码维护。重试 Module 通过小 Interface 隐藏退避、恢复和任务合并；复用 Manager 操作及原子状态写入，尽量把时间计算做成返回结果的计算，避免建立独立重复业务流程。

## Acceptance criteria

- [x] ACME 任务与部署任务的尝试次数、结果和下次时间独立持久化；部署失败只能重试部署，不直接触发重新签发。
- [x] 实现 enabled、initial_interval、max_interval、multiplier、max_attempts 和 jitter；max_attempts 为零在 daemon 表示持续重试，间隔、队列、内存和同时运行数量保持有界。
- [x] 相同任务的 Cron、手动操作和重试不会造成并发重复执行或无界重复排队；遵循既有锁顺序，退避期间不长期持有业务锁。
- [x] 重启恢复仍有关联的待重试任务，正确处理损坏、缺失及不兼容状态，不将未知结果标成成功或直接重新签发。
- [x] 永久配置错误与临时运行失败区别处理；能可靠取得 Retry-After 时尊重它，不能从不可靠 CLI 日志臆造协议字段。
- [x] Docker 失联不阻止无关证书申请和续期，恢复后使用现有材料部署；证书已保存但导出失败时先恢复，不直接请求新证书。
- [x] 单次命令仍只执行一轮；status 显示真实尝试和下次重试信息。
- [x] 可控制时钟的高层测试覆盖退避边界、抖动、尝试上限、重启恢复、队列合并、Docker 故障与恢复及关闭期间取消；提供故障排查说明。

## 执行约束

当前 Windows 使用进程和 HTTP mock，不执行 Docker 或 WSL；不进行生产 ACME 压测，不以盲目无限重试掩盖永久错误。

## Answer

- 在 `ticket/08-persistent-retries`、`E:/lego-worktrees/08` 实施，仅处理 08 及用户补充的 08/11 永久错误分类交界。复用 Manager 操作、07 的 `Clock` 和 slot→证书→容器锁；不另建业务队列、签发流程或依赖。
- `internal/manager/retry.go` 集中 phase 选择、配置/材料身份、封顶指数退避、持久化 jitter、合并与尝试生命周期；每证书只保留签发和部署两个记录。`scheduler.json` 保持 schema 1，新增可选 `certificate_retry` / `deployment_retry`，兼容旧记录。先原子保存 unknown/interrupted，再执行并保存结果；等待期间释放锁和 slot。
- 部署到期只执行 `Deploy`；重启优先恢复相关记录并保留原到期时间和尝试上限。Cron 与 retry 同时到期只执行一次；手动完成会清除同任务的 pending due。连续重试的间隔和计数饱和，状态大小和工作线程数量不随失败次数增长。
- 配置身份包含 YAML/JSON 隐去的解析后 provider Env、argv 和 Lego 路径，但状态只保存 SHA-256，不保存凭据。部署身份还关联实际可用材料指纹；失效配置的旧记录只作为历史可见，不重新排队。
- 证书输出发布失败先从 native 恢复；中断结果有有效 native 时本地恢复，无材料则永久失败并要求人工调查，不能将未知结果推断为成功或直接重发 ACME。已知材料、schema、部署状态、可执行文件和 Docker client 配置错误停止自动退避；不透明外部失败不靠文本猜分类。
- 新增最小公开 sentinel `manager.ErrPermanent`，支持 `errors.Is`，通过现有 safe `reportedError.Unwrap` 保留。未知 scheduler schema、损坏 JSON/非法 retry 记录在初始化时失败且保留原文件；CLI 返回 78，打印仍为 `daemon failed`，供 11 的监督器识别；普通不透明失败仍为 1。不引入错误框架。
- `CertificateStatus.Schedule.NextRetry` 为当前适用的最早 pending due；`Schedule.Last` 返回真实保存的 phase 记录。text/JSON status 均只读；禁用/过期配置的历史 due 不误报为当前活动任务。
- 当前 Lego CLI 没有可靠的结构化 Retry-After；本地核对固定 Moby client v0.6.3 的 `request.go:checkResponseErr`，其错误仅保留状态分类/消息，不暴露该响应头。因此当前两个边界只能使用配置退避，不声称遵守不可获取的协议期限。配置示例、永久错误修复和中断结果处理见 `docs/daemon.md`。
- TDD：高层 `TestDaemonRetryBackoffBoundariesAndAttemptLimit` 先观察首个 due 错误地为次日 Cron（预期 10 秒）失败，再实现通过。15 个新增 Manager 测试（含子场景）通过公开 Daemon/Status/CLI、受控时钟、独立 CLI 进程和真实 SDK HTTP fixture 验证边界、抖动/封顶/持续模式、关闭、重启、未知结果、导出恢复、故障隔离与队列合并。永久 scheduler 错误另有 CLI safe chain / 78 / 原文件未变断言。
- 合入 `39c11e4`（含 09 的 `bafa704` 和 runtime 研究 `6062212`）时保留 Daemon 生命周期 hook/取消等待、Watch 可选 reconnectInterval、普通 Deploy 远端 bytes 核验及全部 09 新模块。交界 TDD 先观察 event/reconnect/periodic hint 绕过退避（discoveries=4，attempts=2）及 exhausted（discoveries=6），再通过 hook 携带自动部署上下文让 08 的统一 gate 生效；未编辑 `reconcile.go` 或 SDK Watch 实现，09 独立真实计时不受注入证书时钟影响。只测受控证书时钟的测试显式关闭事件源，另有集成交界测试同时开启事件/周期扫描。
- 材料交接 TDD 先观察证书重试本地恢复成功但部署失败：`recovered material was not deployed without more ACME: before="xx" after="xx" copies=0`，再使成功证书 phase 接续正常 Deploy，让新材料身份可及时部署；同身份的已有 backoff/永久错误仍由统一 gate 约束。部署单独到期仍完全不调用证书 phase。修正后材料交接、事件 gate 和部署重启恢复定向测试通过，随后重新执行最终全量验证。
- 最终代码验证：`go test ./... -count=1 -timeout 600s` 全部通过（Manager 48.745 秒）；完整默认 `go test -race ./... -count=1 -timeout 600s` 全部通过（Manager 221.107 秒）；`go vet ./...`、`go mod verify`、全部跟踪 Go 文件的 `gofmt -l` 和 `git diff --check` 通过。race 仅在调用进程内设置 CGO=1、CC 为 `E:/lego-native-tools/extracted/llvm-mingw-20261117-ucrt-x86_64/bin/x86_64-w64-mingw32-clang.exe` 并补 PATH，finally 恢复；未修改 GORACE 或关闭 exit delay。
- 保留之前完整默认 race 的真实通过记录：初版实施 Manager 219.270 秒；合入 `39c11e4`、事件 gate 修正后 Manager 218.230 秒。材料交接新增生产逻辑后才重新运行上述最终 221.107 秒的全量 race，没有以旧结果冒充最终代码验证。
- 最终生产代码以 CGO=0 完成 Linux amd64、arm64、arm/v7 交叉编译，制品位于仓库外 `E:/lego-native-tools/ticket08-verified-cross-35511aaa7b2e42579f66f02e41a089d4`，环境变量在 finally 恢复。较早的编译制品仍保留在 `E:/lego-native-tools/ticket08-cross-7b0cea99d4dd4fcdbd6058cb88582bda` 和 `E:/lego-native-tools/ticket08-final-cross-888393a22403400fa176d15c84ef790f`；这些均只是编译证明。
- Windows 验证不等同于 Linux 运行：未执行 Docker/daemon、WSL、生产 ACME、Linux flock/信号/s6/PID 1 或容器生命周期验收；无 push、无 PR。不修改 09 的事件/漂移模块或 10 的日志实现；最终合并保留 09 的 Daemon 生命周期 hook 与取消等待。
