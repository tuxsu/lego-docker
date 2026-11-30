# 05: CA 身份切换与安全部署闭环

**What to build:** 用户修改 CA 身份或默认选择后，证书任务按新策略申请，失败时保护旧材料并暂停不匹配部署，同时通过状态、日志和独立重试给出可排查的结果。

Blocked by: 02

Type: task

Status: resolved

Spec: [具名多 CA 配置与共享 ACME 账户](../spec.md)

User stories: 7, 25, 32–41; cross-cutting: 42–43, 51–52, 56–58.

## Acceptance criteria

- [x] CA 名称、完整服务地址、邮箱及默认首项造成的有效身份变化，均使 issue、once 和 daemon 下一次证书任务申请新配置的材料，不等待旧证书续期窗口，不自动更新旧账户联系人。
- [x] 所选 CA 出错时不尝试其他 CA；renew 只处理该身份已有材料，缺少时提示先执行 issue；renew --force 仍要求显式证书选择，不承担隐式跨身份初始化。
- [x] 普通任务继续使用官方续期、随机延迟与 ARI；renew_days 为零时省略官方阈值参数，不因 Cron 或身份比较错误而强制续期。
- [x] 新身份的签发、Hook 或导出失败时保留旧有效材料；共享账户后仍遵守固定标准文件、原子状态及受限恢复副本约定，不新增证书历史版本机制。
- [x] 部署匹配覆盖记录的完整非敏感 CA 身份而不只比较服务地址；来源未知时如实报告，不根据 issuer 文本或当前选择猜测来源。
- [x] 身份不匹配时普通部署与强制部署均不触达目标，不删除业务容器已有材料；已有应用可继续使用已部署证书，不宣称提供远端回滚。
- [x] 仅账户不可用而快照身份仍匹配时，已有有效证书部署继续可用；健康证书和目标不被其他任务失败阻断。
- [x] Docker 事件、周期协调和部署重试只处理已有匹配快照，不触发 ACME；旧身份的重试和缓存不能在切换后复活旧策略，状态中不保存敏感指纹。
- [x] status 文本和 JSON 均显示当前所选 CA、现有证书记录 CA、匹配状态和暂停原因；无材料、来源未知与配置不匹配明确区分，查询保持只读。
- [x] 任务边界日志包含证书、所选／已有 CA、失败阶段和处理建议；避免重复错误日志，保留原因链且不输出 EAB、DNS 凭据或私钥。
- [x] 通过公开 CLI／Manager、真实 fixture 子进程及 Docker HTTP fixture 验证正常切换、失败保护、force 拒绝、无目标写入、账户故障但可部署、独立重试及状态输出。

## Maintainability and review

- [x] 按 codebase-design 让签发、恢复、部署、状态与重试复用同一身份和材料匹配规则，集中维护策略变化，避免多个 if／switch 分别表达同一约定。
- [x] 保持账户故障、签发故障与部署故障的 Interface 契约清晰，复用现有日志和重试 Module，不引入并行任务框架。
- [x] 交付说明列出规则归属、关键调用方和可观察回归证据，供代码审查评估 Locality、职责划分与抽象是否必要。

## Verification

此票仅依赖 02，以有效账户及可控失败形成完整切换闭环；04 的实际账户恢复不是前置条件。每个行为在本票提供测试，07 只做组合验收。当前 Windows 禁止 Docker、WSL 和真实签发。

## Comments

2026-11-30：父线程静态阅读集成版本 `025c432` 的 `internal/manager/retry.go`，发现 `retryKey` 的 certificate 分支仍将整个证书策略与 `policy.Env` 一起序列化后生成持久化摘要。按本增量的敏感指纹约束，不能把 EAB 或 DNS 凭据带入这种摘要；请先通过公开重试／状态行为补充回归，再使用所需非敏感策略字段构造身份。完整 CA 身份也必须显式参与；不能因为 `AccountIdentity` 的内部字段不可导出而在 JSON 序列化时遗漏实际选择的 CA 名称。此条是待验证的实现观察，不是已经执行的 RED／GREEN 或新增需求。

## Answer

2026-12-01：05 worker 为 `E:/lego-ca-worktrees/05`、分支 `ca/05-ca-switch-deployment`，从 `e8154d4b235b2783e1a75a5bd75eb623010aa607` 开始。实现、回归和补充修复均已提交；最新独立 05 产品版本为 `c488b870c3abfc14610333910fe655ed795c4eb1`。已合并 `028120c`、后续 integration 文档及 06 的 `de970ba`，最终组合代码提交为 `bbe5c93cbc18502ebcbb024f50f0c2d3a36364bd`。关闭票据/map 是之后的文档提交，最终完整 SHA 和 clean/check-merge 结果由交付回执提供。

### 规则归属和调用方

- 继续复用 `certificate.SelectedCA`、`Metadata.MatchesCA`，新增 `Metadata.MatchesPolicy` 集中完整 CA 身份、密钥类型和域名匹配，供 Store 恢复、Manager 部署及 Status 使用。未增加第二套账户身份或配置比较平台。
- `Store.Inspect` 优先保留仍有效、但与当前所选 CA 不同或来源未知的已发布记录。成功的 Issue/Once 恢复和发布负责完成切换；只读 Status、失败签发后 CLI 继续调用的 Deploy，均不能将留在新原生目录中的材料悄悄提升为已发布的新身份。
- Deploy 在构建 Docker adapter 之前检查已验证材料与当前策略。普通和 force 共用拒绝路径，返回永久策略错误并保留原因链；不删除或写入业务容器文件。匹配快照不依赖账户可用性，账户失败仍允许部署，其他证书/目标继续处理。未承诺远端 Docker archive copy 回滚。
- `retryKey` 的 certificate 分支只序列化证书名、完整非敏感 CA 身份、域名、DNS provider、密钥类型、续期阈值和 Lego binary；不再序列化整个 policy、Env、EAB 值或来源路径。部署重试身份及成功缓存也包含完整 CA 身份；凭据轮换保留同身份重试，身份变更不会激活旧任务。
- `CertificateStatus` 新增 `selected_ca`、可空 `recorded_ca`、`ca_match` 及 `deployment.paused_reason`；文本输出对应展示。缺少材料、来源未知、身份不匹配各自区分，旧 issuer 文本不参与归因。查询只读，历史部署记录不冒充当前策略的可部署状态。
- 复用 `logging.Task` 的可选字段接口，Manager 在 issue/once/renew/deploy 任务边界提供所选/已记录 CA、失败阶段和处理建议；部署暂停另给出安全的具体原因。最终错误仍由调用方记录，原始 `errors.Is/As` 链保留；没有另建日志或并行任务框架。
- 合并 06 时保留 `Config.Snapshot`、`Manager.New` 不可变拷贝，以及 Issue/Once、Renew、Deploy、Snapshot、Daemon 的 `ownPolicy(ctx) → 传播 context → release` 所有权寿命。唯一冲突在重试测试：保留双方新建 Manager 模拟配置重启的做法，并采用 05 的凭据不改变重试身份断言；没有回退 06 的锁或所有权规则。

### 公开回归与先红后绿证据

新增 `internal/manager/ca_switch_test.go` 与 Windows 导出失败回归，复用既有公开 Manager/CLI、真实 fixture 子进程和 Docker SDK HTTP fixture：

- `TestCASwitchIssuesWithoutWaitingForRenewal`：CA 名称、完整 Directory 路径、邮箱、默认首项重排经 Issue/Once 立即选择新身份；失败不转投备用 CA。`TestCASwitchDaemonUsesNewIdentityAndOfficialRenewal` 覆盖重启配置后的 daemon 下一次证书任务，以及保留官方 renew、无隐式 force、renew_days=0 不传阈值。
- `TestCAStatusAndDeploymentRefusal`：文本/JSON、普通/force、无材料/未知来源/完整身份不匹配；目标 HTTP 请求数为零，查询前后文件不变。状态不以 issuer 或当前配置补写旧来源。
- `TestCASwitchFailurePreservesOutputsAndRenewDoesNotInitialize` 与 `TestCASwitchExportFailureRetainsPreviousSnapshot`：签发、Hook、Windows 受限替换导致的导出失败均保留五个固定输出和唯一恢复副本；显式 renew 缺少当前身份材料提示 issue，force 缺少证书名拒绝。导出失败后显式 Issue 可复用已验证的新原生材料，不重复申请。
- `TestCASwitchCLIFailureCannotPublishThroughDeployment` 先复现 `CLI deployment silently published failed CA switch`，修复后 CLI once 的 Hook 失败不能借后续部署改写旧快照或业务文件。暂停日志缺少具体原因也通过该公共 CLI 回归先失败，再补充安全原因日志通过。
- `TestCAAccountFaultDoesNotBlockMatchingDeployOrHealthyCA`：真实删除一个账户原密钥，失败账户的证书任务报错，另一具名 CA 仍完成任务；两个匹配快照都部署到健康目标，部署不触发账户恢复/ACME，Status 仍报告 match。
- `TestCADeploymentRetryAndReconcileCannotReviveOldPolicy`：保存的旧部署重试在身份变化后失去资格；Docker 事件和周期协调仅尝试部署，永久身份不匹配不再重复重试，也不调用 ACME/写入旧材料。`TestCADeploymentCacheIncludesIdentityEvenForSameCertificate` 覆盖同证书字节、不同 CA 身份时成功缓存不能误命中。
- 扩充 `TestDaemonRetryStatusAndConfigurationIdentity`，先复现 `credential rotation changed non-sensitive retry identity`，再将 key 改为非敏感白名单；DNS/EAB 轮换保持保存的重试时刻，名称/完整地址/邮箱变化不显示旧重试，Status 不写状态或暴露凭据。
- `TestCASwitchFailureLogsIdentitiesStageAndRemedy` 检查安全身份、失败阶段、建议、错误链及无重复最终 Error 日志。未把 fixture 对官方命令形状的断言当作真实 CA 或 ARI 服务验收。

### 已执行检查与版本

原生 Windows/amd64、Go `go1.27.1`；所有 shell 通过 `rtk proxy pwsh.exe`。普通检查和交叉编译为 `CGO_ENABLED=0`；race 为 `CGO_ENABLED=1`，`CC=E:/lego-native-tools/extracted/llvm-mingw-20261117-ucrt-x86_64/bin/x86_64-w64-mingw32-clang.exe`，仅在检查进程 PATH 添加对应 bin。

- 在最终独立 05 产品提交 `c488b870c3abfc14610333910fe655ed795c4eb1`：`go test ./...`、`go vet ./...`、`git diff --check` 全部通过；manager 84.136s、CLI 61.463s。
- 同提交 `go test -race ./internal/manager -run "Test(CA|DaemonRetryStatusAndConfigurationIdentity)" -count=1` 通过，54.285s；`go test -race ./internal/logging -count=1` 通过，3.245s。
- 合并 06 的代码提交 `bbe5c93cbc18502ebcbb024f50f0c2d3a36364bd`：`go test ./internal/config ./internal/manager -run "Test(CA|PolicyOwnership|ManagerRetainsStartupConfiguration|SnapshotOwnsMutableConfiguration|DaemonRetryStatusAndConfigurationIdentity)" -count=1 -timeout=180s` 通过，config 0.984s、manager 21.587s；随后 `go vet ./...`、`git diff --check` 通过。
- 同一组合版本：`go test -race ./internal/config ./internal/manager -run "Test(CA|PolicyOwnershipCLIConflicts|PolicyOwnershipRefusesTargetAccess|ManagerRetainsStartupConfiguration|SnapshotOwnsMutableConfiguration|DaemonRetryStatusAndConfigurationIdentity)" -count=1 -timeout=180s` 通过，config 2.030s、manager 74.271s。完整公共 CA 切换测试与所有修改入口的所有权拒绝共同验证；不将前一产品版本的全量结果冒充组合全量结果。
- 三架构检查使用 `GOOS=linux`、`GOARCH=amd64/arm64/arm`，arm 为 `GOARM=7`，编译 `./cmd/manager`、`go test -c ./internal/manager`（包含真实子进程 fixture）及 `./tests/image/fixture`。独立 05 产品提交和最终组合版本全部通过；仅编译，未运行 Linux 产物。产物仅在忽略目录 `build-output/ca-05/`。

未执行 Docker 命令/daemon、WSL、Linux 二进制或脚本、APK 安装、真实 CA/DNS/ACME、远程 Git、workflow 或发布。Windows 文件共享拒绝替换的运行证明不代替 Linux 运行证明。未新增自动故障转移、热重载、历史版本或账户管理功能。最终全组合普通/默认全量 race、EAB 多证书组合、镜像 fixture 账户兼容和独立 Standards/Spec 审查留给 07/父线程，不以本票定向检查替代。
