# 04: 已有账户恢复与中断保护

**What to build:** 已使用过的 ACME 账户发生材料损坏或任务中断时，在原身份上安全恢复；不能恢复则给出操作指引，保留已有证书并继续处理健康任务。

Blocked by: 02

Type: task

Status: resolved

Spec: [具名多 CA 配置与共享 ACME 账户](../spec.md)

User stories: 29–31, 50; cross-cutting: 35, 38, 42, 49, 51, 56–58.

## Acceptance criteria

- [x] 区分全新身份、有效账户、缺少注册信息但原密钥可用、损坏账户记录及缺失／损坏密钥，不将所有缺文件情况都视为首次使用。
- [x] 原身份及有效密钥允许恢复时调用官方 Lego 恢复能力，不重写 ACME；恢复不能生成替代账户密钥或默默切换身份。
- [x] 无法恢复时安全失败，明确提示恢复备份或显式建立新身份；保留可用原生材料、已有有效快照及诊断证据，不通过删除文件掩盖故障。
- [x] 账户故障只影响依赖该账户的相关签发任务，其他 CA 的任务继续；符合当前 CA 身份的已有有效证书仍可部署，部署不以账户注册成功为前提。
- [x] 恢复过程受到共享账户同步保护，不能与其他证书的首次注册或原生账户写入互相覆盖。
- [x] 任务取消、超时和进程被杀后正确释放所有权；后续进程可继续工作，不以删除持久锁文件或信任残留 PID／完成标记判断锁已释放。
- [x] 中断在注册、保存或 Hook 后发生时，重新检查实际可信材料，不把返回错误等同于签发一定未成功，不触发不必要的重复签发。
- [x] 状态缺失或损坏、未知模式版本和来源不确定时保留安全拒绝及只读诊断，不将当前配置补写为未经证明的历史身份。
- [x] 以真实 fixture 子进程检验恢复分支、注册／签发计数、进程死亡、取消后重试、健康 CA 隔离及匹配证书仍可部署；对照任务前后文件确认有效材料未丢失。

## Maintainability and review

- [x] 按 codebase-design 在现有账户生命周期 Interface 后集中处理首次使用、拒绝与恢复；复用 02 的身份和同步规则，不在每个业务命令复制恢复分支。
- [x] 保持证书读取／部署与账户修复职责独立，公开查询不通过隐式修复产生写入；依赖通过既有 Seam 注入。
- [x] 交付说明明确状态转换、恢复前提、不可恢复错误及锁释放证据，供代码审查判断规则 Locality 和 Interface 深度。

## Verification

仅依赖 02，以非 EAB fixture 验证账户恢复切片。与 03 的 EAB 来源组合在 07 集成验证，不能因此添加非必要阻塞。所有损坏与恢复测试使用临时数据；当前 Windows 禁止 Docker、WSL 和真实账户操作。

## Answer

2026-12-01 完成本机 Windows 切片。工作树 `E:/lego-ca-worktrees/04`，分支 `ca/04-account-recovery`；产品和测试提交 `27cf842ea6635ce551b951dcaa8079aa4928dfc7`。随后以 `ab20bbd07abb763b0a05ca41833c729380b8de38` 合并集成文档提交 `27435d2cfc3d778a659e5d3bd2f167ac1e333ba9`，没有产品冲突或产品内容变化。最终交接提交在 merger receipt 中记录。

实现集中在现有 `lego.Run`／`Renew` 拥有的账户锁内，公开 Interface、CA 身份、锁顺序和状态模式均不变。私有 `prepareAccount` 区分：

- 全新身份且无账户、证书或恢复目录证据：保留 02 的首次使用记录，再允许官方普通注册。
- 匹配的使用记录、账户身份、有效注册和有效密钥：复用账户。
- 匹配使用记录和有效原密钥，但缺 JSON、JSON 语法损坏或缺注册：调用官方 `accounts recover`，不生成密钥、不尝试普通替代注册。
- 身份冲突、无效注册、无有效原密钥、损坏／缺失使用证据、未知模式或来源不确定：拒绝并提示恢复原备份或显式选择新 CA 身份；不会用当前配置补写来源。

恢复使用一个有界 `<native-root>/.account-recovery/<account-id>/` 工作目录。官方先 `SavePrivateKey` 后 `Save(account)`，其部分写入始终落在此目录；原密钥从不作为恢复输出。Manager 验证实际 `id`、`email`、`server`、`registration.accountURL`／`status` 及相同公钥，保留一个 `account.json.recovery` 诊断副本，再用现有 `storage.WriteFile` 原子替换账户 JSON。原密钥 bytes、有效快照及其他材料不变；恢复目录含私钥，须按原生根同等保护。非零或中断后检查实际文件，完整有效工作目录可在重试时直接提升，不再调用恢复。

固定 5.8.2 的 `accounts recover --help` 不提供 `--accept-tos`；调用使用原密钥和精确身份参数，并在有界 stdin 输入 `Y\n`。沿用现有子进程 Seam、环境过滤、日志、取消和进程树清理，不新增配置、依赖、公开修复接口或每命令分支。读取快照和部署不调用账户修复；现有保存证书后失败的恢复测试 `TestIssueRecoversSavedCertificateAfterLegoFailure`、发布／Hook 测试继续通过。

实际 RED→GREEN：

- 严格官方参数 fixture 在临时恢复 `--accept-tos` 且不输入确认时，`go test ./internal/manager -run '^TestSharedAccountRecoveryPreservesOriginalIdentityAndKey/missing_record$' -count=1` 实际失败，子进程退出 51；修正为官方参数和确认 stdin 后通过。
- `TestExistingAccountAcceptsLiteralOfficialV5Record` 使用独立字面量 v5 JSON，包含实际 `id`、`keyType: EC256`、`server`、`origin: command` 和 `registration.accountURL`，不经共享 record 构造器。临时恢复错误的 `accountID`／`uri` 解析标签，执行 `go test ./internal/manager -run '^TestExistingAccountAcceptsLiteralOfficialV5Record$' -count=1` 实际失败；恢复正确字段后通过。明确关闭原 02 parser／fixture 共享错误假设导致的真实 CLI 不兼容，无错误合成模式兼容回退。

本机 Go `go1.27.1 windows/amd64`，全部 shell 经 `rtk proxy pwsh.exe -NoProfile -Command`。实际验证：

- `go test ./...`：PASS，最后普通全量 Manager 65.814s、CLI 61.142s；先前两次全量也通过。最后增加未知恢复目录拒绝后，用下述定向测试和 vet 验证，不将此前全量声称为该新增分支的执行证据。
- `go test ./internal/manager -run 'Test(UnknownRecoveryEvidence|ExistingAccountAcceptsLiteralOfficialV5Record|SharedAccountRecovery|FailedAccountRecovery|CompletedRecovery|AccountFault|RecoveryCancellation|UsedAccountFault)' -count=1`：最终 PASS，11.526s。
- `go test -race ./internal/manager -run 'Test(ExistingAccountAcceptsLiteralOfficialV5Record|SharedAccountRecovery|FailedAccountRecovery|CompletedRecovery|AccountFault|RecoveryCancellation|UsedAccountFault|AccountFirstUse|WaitingForSharedAccount)' -count=1`：最终 PASS，70.591s；较早版本同范围（未含新增字面量测试）PASS 64.510s。设置进程级 `CGO_ENABLED=1`、`CC=E:/lego-native-tools/extracted/llvm-mingw-20261117-ucrt-x86_64/bin/x86_64-w64-mingw32-clang.exe`，并将其 bin 加入该进程 PATH，未修改持久环境。首次遗漏 CGO 的尝试只报 `go: -race requires cgo; enable cgo by setting CGO_ENABLED=1`，未执行测试，不计通过。
- 最终 `go vet ./...`、`git diff --check`：PASS。
- 以 `CGO_ENABLED=0 GOOS=linux`，分别 `GOARCH=amd64/arm64/arm`（arm 使用 `GOARM=7`）执行 `go build -o build-output/ca-04/manager-linux-<arch> ./cmd/manager` 和 `go test -c -o build-output/ca-04/manager-test-linux-<arch> ./internal/manager`：全部 PASS；只编译，未运行产物。

真实 fixture 子进程覆盖缺失／语法损坏账户 JSON、缺注册、原 SEC1 密钥被恢复工作目录规范化为 PKCS#8 但原文件逐字节不变、早期失败、只保存密钥后失败、保存完整恢复记录后非零、完整记录保存后取消并无重复恢复、错误替代密钥、非普通诊断文件目标、未知恢复证据、双 CLI 同账户恢复串行、健康 CA 批处理继续及符合当前 CA 的已有证书仍可通过 Docker HTTP fixture 部署。取消／超时／Windows 父进程硬杀后断言心跳后代停止、持久锁文件保留、后续 CLI 可继续，注册计数无替代注册。

未执行 Docker、WSL、Linux 运行、真实 CA、远程工作流或发布；本票没有执行根线程的官方本机 HTTPS 恢复 probe，其独立证据见中央 validation。默认全量 race、EAB 与多 CA 组合及独立 Standards／Spec 最终审查由 07／merger 承担。Windows Job Object 硬杀用例通过；既有 Linux 进程组清理不能证明父进程硬死后清理整个后代树，该子用例在非 Windows 明确跳过，Linux 运行／进程死亡验收仍是已告知的限制，不能由交叉编译替代。
