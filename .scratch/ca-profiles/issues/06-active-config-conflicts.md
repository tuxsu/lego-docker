# 06: 跨进程 CA 配置冲突保护

**What to build:** 同一受管数据目录被多个进程使用时，阻止旧配置 daemon 与新配置修改命令交替写入；允许一致配置正常协作和只读诊断。

Blocked by: 02

Type: task

Status: resolved

Spec: [具名多 CA 配置与共享 ACME 账户](../spec.md)

User stories: 44–48, 50; cross-cutting: 42–43, 49, 56–58.

## Acceptance criteria

- [x] daemon 的 CA 配置只在启动时加载，手动命令使用自身启动时配置；一次任务内配置快照不变，不增加 CA 热重载。
- [x] 复用统一账户身份和证书到 CA 的有效选择关系识别策略冲突，不以原始 YAML 文本、凭据值或凭据文件路径代替身份。
- [x] 同一数据目录存在活动 daemon 时，冲突的 issue、once、renew、deploy 等修改命令在注册、签发和目标部署前拒绝，提示先重启 daemon；另一个冲突配置 daemon 同样拒绝。
- [x] 检查与任务修改之间有有效所有权协调，不能仅先比较一个状态文件，再无保护地执行；原有文件锁仍用于防止数据竞争。
- [x] 相同身份配置下的 daemon 与手动命令可继续按既有锁协调，不因检测机制引入重复注册、死锁或全局永久阻塞。
- [x] status 和 validate 在身份配置冲突时仍允许只读执行，不创建账户、修复写入或触发签发。
- [x] daemon 正常停止、取消、崩溃或被杀后，残留记录不能被当作进程仍存活的证据；新的进程可正确获取所有权，无需删除持久锁文件。
- [x] 冲突诊断仅包含安全的证书／CA 身份与操作建议，不暴露 EAB、DNS 凭据和账户私钥。
- [x] 使用真实 CLI／daemon fixture 子进程覆盖冲突手动命令、冲突第二 daemon、相同配置成功路径、只读查询、进程死亡和随后恢复；断言拒绝路径无签发／目标写入。

## Maintainability and review

- [x] 按 codebase-design 集中所有权和冲突判断，向修改任务提供小且明确的 Interface，说明检查有效期、取消及释放责任。
- [x] 复用 02 的身份和同步约定，在任务入口统一执行，避免每个命令复制比较、重试和清理逻辑；不新增通用配置管理平台。
- [x] 交付说明给出一致锁顺序、所有权寿命及跨进程证据，供代码审查评估调用方所需知识和规则 Locality。

## Verification

此票仅依赖 02 的共享身份与同步约定，不依赖 05 的证书切换处理。可协调实现顺序以减少共享代码冲突，不为文件重叠添加功能阻塞。当前 Windows 禁止 Docker 和 WSL；mock／Windows 结果与真实 Linux 所有权证明分开记录。

## Answer

2026-12-01：06 实现提交为 `b9c6855de341ae20f0c2d556dc985176376d7f3a`，worker 为 `E:/lego-ca-worktrees/06`、分支 `ca/06-active-config-conflicts`。已先合并 `028120c`，再合并当前 integration `9ec87c4312b8286934f1eceef8cc1c546d7f7c0e`，合并结果 `43cdfb1b28f35ee25055dd44fa48d908427790d9`。后一次合并仅增加 research/validation 文档；`git diff --exit-code b9c6855 HEAD -- internal cmd tests tools go.mod go.sum` 通过，不把不同 Git 树声称为树相等。最终票据/map 关闭是后续文档提交，最终 SHA 由交付回执提供。

### Interface、有效期与锁顺序

- 新增 `(*config.Config).Snapshot() *config.Config`，复制所有 map、slice、嵌套部署命令及私有 secrets，值复制保留私有已解析账户身份和 EAB。`manager.New` 自动调用，调用方配置及凭据文件后续变化不能修改既有 Manager；未新增 CA 热重载。
- 唯一所有权入口是私有 `(*Manager).ownPolicy(ctx) (owned context.Context, release func() error, result error)`。Issue/Once 的共同批次入口、Renew、Deploy、可恢复写入的 Snapshot 及 Daemon 调用它；调用方仅传播返回的 context 并 defer release，不理解记录比较或 OS 锁协议。Status/Plan/validate 不加入所有权，不修复材料。
- 手动操作覆盖整个所选批次、等待原有业务锁、Lego、发布和结果落盘。Daemon 在任何 scheduler 写入、启动任务或部署协调之前获取，所有 worker 与 reconcile 清理后才释放。相同 Manager 的后代 context 继承所有权，无重复重锁；Hook 保持父任务已有所有权，不进入新的锁链。
- `<data>/locks/ca-policy-admission.lock` 仅串行化准入。持准入锁尝试 `<data>/locks/ca-policy.lock` 排他锁：成功说明当前没有 OS 所有者，可替换已知有效的旧记录；失败则比较活动身份。准入锁保护排他探测到共享持有之间的交接，取得共享锁后才释放准入锁，业务期间不持准入锁。
- 业务锁顺序为 **CA policy ownership → concurrency slot → certificate lock → account lock**；部署用 **CA policy ownership → slot → certificate lock → container lock**，账户锁在容器锁之前释放。锁文件不删除；最后一个进程正常结束、取消或硬杀后 OS 释放所有权，已知残留记录可直接被新进程接管，不用 PID、TTL 或文件存在性判断存活。
- `<data>/state/ca-policy.json` 模式 1 只记录 `certificate name → certificate.SelectedCA(policy)` 的 CA 名称、完整 Directory URL、邮箱。整个有效绑定表参与比较，包括 `--name` 未选中的配置项；新增/删除证书也要重启。全部显式绑定时重排 CA 列表不冲突；未使用 profile、EAB 值/来源路径、DNS 凭据、SAN、key type、renew days 均不参与身份。未知版本、无效记录及不安全锁文件在修改前拒绝并保留，不自动删除或猜测恢复。
- 冲突返回 `ErrPermanent`，现有 CLI 映射为 78 并提示 restart。Deploy 即使禁用或无目标也先做一致性检查；拒绝路径不进入 scheduler 写入或 Docker adapter。没有改动 05 的材料匹配、retry identity、Plan 或 CA 切换策略。

### 公开行为证据

先红后绿复现了两个问题：调用方修改 Config 导致既有 Manager 返回 `unknown managed certificate name`；活动 daemon 下冲突邮箱的真实 CLI `issue` 返回 0 并再次调用 Lego。新增回归通过既有公共 Manager/CLI 和真实 fixture 子进程验证，不以测试专用所有权 API 代替：

- `TestPolicyOwnershipCLIConflicts`：真实 daemon 存活时，冲突 issue/once/renew/deploy/第二 daemon 都以 78＋restart 拒绝；status/validate 成功；受管文件哈希和 Lego trace 不变；相同配置四种手动命令成功；正常取消 daemon 后新配置可复用残留记录。
- `TestPolicyOwnershipSurvivesOneOwnerAndReleasesAfterHardDeath`：两个同配置 daemon 同时持有；硬杀一个仍拒绝冲突命令，硬杀最后一个后持久记录/锁文件仍存在，新配置 daemon 能启动并完成任务。
- `TestPolicyOwnershipCoversManualTaskAndCancellation`：真实手动 CLI 在 Lego 首次账户操作 rendezvous 处持有所有权，冲突 CLI 无写入；原任务正常完成或通过 context 取消后，另一身份立即获得所有权。取消不能靠超时强杀来通过断言。
- `TestPolicyOwnershipUsesEffectiveIdentityOnly`：有效相同的 EAB 值/文件来源、DNS 密钥、SAN、key type、renew days、未使用 profile、显式选择后重排全部放行；隐式选择后重排、Directory 路径、CA 名称、邮箱、额外证书绑定变化拒绝。无 Lego 调用、无材料写入、无凭据诊断泄露。
- `TestPolicyOwnershipRefusesTargetAccess`：现有 Docker HTTP fixture 的配置在冲突 issue/once/renew/deploy/强制 deploy/daemon 下均拒绝，HTTP 请求数为零，受管材料不变；不是用真实 Docker 验证。
- `TestPolicyOwnershipPreservesUnknownOrInvalidRecord`：未来/损坏/不完整记录拒绝修改但保留字节，status 可继续读取，Lego trace 不变。
- `TestManagerRetainsStartupConfiguration` 与 `TestSnapshotOwnsMutableConfiguration`：公共操作保留原 CA、EAB 解析值、DNS env、存储路径及全部可变嵌套配置。旧测试通过新建 Manager 模拟配置重启，而非继续依赖原指针热变更；保留原业务断言。预先取消的 Daemon 仍正常退出且不启动任务。

### 已执行检查

环境：原生 Windows/amd64，Go `go1.27.1`。普通测试/构建/vet 为 `CGO_ENABLED=0`；race 为 `CGO_ENABLED=1`，`CC=E:/lego-native-tools/extracted/llvm-mingw-20261117-ucrt-x86_64/bin/x86_64-w64-mingw32-clang.exe`，其 bin 放入当前检查进程 PATH。

- `go test ./... -count=1 -timeout=180s`：通过，manager 81.610s；早先暴露的旧测试依赖已全部按 startup snapshot 语义修正，未削弱业务断言。
- `go vet ./...`：通过；合并最新 integration 后再次通过。
- `go test -race ./internal/config ./internal/manager -run "TestSnapshotOwnsMutableConfiguration|TestPolicyOwnership|TestManagerRetainsStartupConfiguration|TestHookCompletesWhileParentOwnsCertificateLock|TestAccountFirstUseSerializesAcrossRealCLIProcesses" -count=1 -timeout=180s`：通过，manager 63.375s。
- `go test -race ./internal/manager -run "^Test(DaemonCanceledContextStartsNoTasks|DeployReconcilesEachChangedInputIndependently|DaemonStartupPreservesCertificateBackoff|DaemonRetryStatusAndConfigurationIdentity|DaemonInterruptedAttemptRecoversWithoutRepeatingACME)$" -count=1 -timeout=180s`：通过，31.892s。
- 完整普通测试后进一步收紧取消断言，`go test ./internal/manager -run "^Test(PolicyOwnershipCoversManualTaskAndCancellation|RenewUpdatesAndPreservesPreviousMaterialOnFailure)$" -count=1 -timeout=60s`：通过。未改变生产源码。
- 合并最新 integration 后 `go test ./internal/config ./internal/manager -run "TestSnapshotOwnsMutableConfiguration|TestPolicyOwnership|TestManagerRetainsStartupConfiguration" -count=1 -timeout=120s`：通过，manager 8.574s。
- `GOOS=linux` 下 `go build ./cmd/manager` 的 linux/amd64、linux/arm64、linux/arm（GOARM=7）交叉编译：通过，仅编译，产物在忽略目录 `build-output/ca06-linux-*`。
- 在真实 root/worker worktree 运行 `go run ./tools/agentops check-merge -repo E:/lego-docker -worktree E:/lego-ca-worktrees/06 -integration integration/ca-profiles -source ca/06-active-config-conflicts -validated b9c6855de341ae20f0c2d556dc985176376d7f3a`：`ready=true`，双侧 clean、at_head、可 fast-forward。此快照 source 为 `43cdfb1b28f35ee25055dd44fa48d908427790d9`；树比较 false 正确反映后续文档合并。关闭文档提交后再检查，并在最终交付提供结果。
- 恢复会话时生成本地 `build-output/ca06-ledger.json`；它只描述日志证据，不将最后任务事件当作实时 agent 状态。

未执行：Docker/WSL/真实 Linux 运行、真实 ACME/DNS、远程 Git、发布及默认完整全量 race；最终组合及默认全量 race 留给 07/父线程。OS 共享锁的运行证据只来自 Windows fixture，不能替代受支持 Linux 本地文件系统上的运行验收。06 不包含 05 的策略匹配交付或最终独立 Standards/Spec 审查。
