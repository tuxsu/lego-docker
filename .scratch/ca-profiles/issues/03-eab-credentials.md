# 03: EAB 凭据接入与安全保护

**What to build:** 用户提供 EAB KID/HMAC 后，通过环境或凭据文件配置完成所选 CA 的单张证书签发；配置、子进程和错误输出全程保护敏感值。

Blocked by: 01

Type: task

Status: resolved

Spec: [具名多 CA 配置与共享 ACME 账户](../spec.md)

User stories: 12–18, 26, 42; cross-cutting: 43, 52–54, 56–58.

## Acceptance criteria

- [x] 支持 eab.enabled、kid、hmac、kid_file、hmac_file；每项凭据在值和文件之间互斥，允许 KID 与 HMAC 使用不同来源，值支持既有环境引用。
- [x] 启用 EAB 时两项均完整、非空且符合固定 Lego 版本所需格式；禁用时拒绝残留凭据字段；缺项、同项冲突、空白／非法值、缺失环境引用、不可读或空文件均明确失败。
- [x] 所有 CA 配置一视同仁地完成本地校验，包括未被证书选择的项；读取有界并复用既有安全文件与环境展开机制，不通过注册或探测请求验证凭据可用性。
- [x] 通过 issue --no-deploy 使用固定官方参数 --eab、--eab.kid、--eab.hmac 或该版本经核实的等效受控环境输入，完成单张证书的 EAB 注册与签发。
- [x] 可信 CA 参数与 DNS Provider 环境分开处理，继承环境不能覆盖 CA、账户、EAB 或强制续期行为；不静默降级为非 EAB 签发，不增加 Manager 自动领取 EAB 的服务。
- [x] 已注册账户更新 KID/HMAC、来源值或来源文件后仍复用账户，不因更新重建、重新绑定或强制签发；明确新凭据仅供后续需要注册的操作使用。
- [x] KID/HMAC、DNS 凭据及其嵌入错误、子 Logger、子进程 stdout/stderr 的值均不泄露到日志、CLI 输出或 Manager 状态，不记录完整 argv、环境和配置。
- [x] 保留错误链、任务边界日志、有界持续输出消费、超时取消与 no-deploy 无 Docker 初始化保证。
- [x] 用公开配置／CLI、真实 fixture 子进程覆盖来源组合、未使用 CA 校验、参数传递、账户再次使用及脱敏；同步提供可验证的 EAB 示例。

## Maintainability and review

- [x] 按 codebase-design 复用凭据读取、官方进程调用及统一脱敏 Module，集中维护 EAB 来源选择和校验，避免独立的 EAB 日志或凭据框架。
- [x] 复用既有进程 Seam，不为本票另建 ACME Adapter 或仅供测试的生产入口；Interface 隐藏文件读取与敏感值处理细节。
- [x] 交付说明明确敏感值生命周期、错误契约及脱敏测试证据，供代码审查检查职责归属和维护成本。

## Verification

此票功能上仅依赖 01，可在未完成 02 的共享账户能力时验证单张证书。两者可能修改相同 Module，应协调实际写入范围，不为了并行制造额外抽象。EAB 与共享账户的组合场景在 07 验证，局部行为测试在本票完成。当前 Windows 禁止 Docker、WSL 和真实签发。

## Answer

工作分支 `ca/03-eab-credentials`，工作树 `E:/lego-ca-worktrees/03`。已合入集成提交 `3693c41eb5eeb924d944b683e8de8f641c1c8745`；它只新增研究／验证记录。交接前再次确认实际集成 tip 与 worker HEAD 均为该提交，且 `git merge-base --is-ancestor integration/ca-profiles HEAD` 成功。实现、示例、测试及本 Answer／map 一并提交，完整提交 SHA 与提交后干净工作树结果见交接回执。最终集成及实际合并前的资格复核由指定 merger 承担；本 worker 不合并 root，也不删除工作树。

`internal/config` 负责全部 CA 的 EAB 本地解析。`resolveEAB` 按 YAML 字段是否出现校验互斥和禁用残留，避免将显式空值误当作缺省；启用项必须恰有一项 KID 来源与一项 HMAC 来源。复用已有环境展开及抽取后的 `readSecretFile`，普通文件读取限制为 64 KiB，拒绝符号链接／非普通文件并复核打开前后身份。文件内容去除周围空白后解析；凭据必须非空、有效 UTF-8 且无空白／控制字符，HMAC 必须是非空 base64url 编码（接受有／无 padding）。未选择的 CA 同样校验，不发 CA 请求。错误文本固定且安全，保留原始 filesystem cause 供 `errors.Is`／`errors.As` 使用。

`Certificate.EAB()` 返回加载时的独立值快照，不暴露来源文件，也不参与 `AccountIdentity()`；任务启动后修改配置对象或凭据文件不改变已加载快照。配置秘密集合包含全部 CA 的 KID／HMAC、原始文件内容与路径，并复用统一日志／流式脱敏；JSON 不序列化 EAB。`internal/lego` 仅在共享 run／renew 入口追加固定 Lego v5.8.2 的 `--eab --eab.kid <kid> --eab.hmac <hmac>`，继续过滤继承及 DNS 配置中的全部 `LEGO_*`／`MANAGER_*`，不新建 ACME Adapter、环境入口或凭据框架。原进程取消、输出限制和错误链保持由既有 Adapter 承担。

统一字段脱敏补充有边界的 `eab`／`kid`／`hmac` 名称保护，子 Logger 和嵌套字段也覆盖；不误判普通 `skid` 字段。README、config Module 文档与可由公开 `Load` 验证的 `examples/eab.yaml` 同步更新。秘密的内存生命周期为一次加载／进程任务；不写入 Manager 状态、快照或完整参数日志。当前实现通过官方参数把 EAB 值传入 argv，因此具有主机进程检查权限的操作者可能查看；这是本实现的选择，不是官方 CLI 的唯一输入方式，v5.8.2 也支持 `LEGO_EAB_KID`／`LEGO_EAB_HMAC`。文档明确当前实现的可见性边界。

公开配置测试覆盖 inline／环境／文件／混合来源、有 padding 的 HMAC、不可变快照、不同 CA 隔离、未使用项的 18 类失败及错误链。公开 `cli.Execute(issue --no-deploy)` 使用真实 fixture 子进程核对官方 EAB 参数，拒绝继承／配置的恶意 `LEGO_EAB*` 覆盖，确认 Docker HTTP 请求数为零。fixture 在 stdout／stderr 将秘密拆成三字节片段，并跨行限制边界持续输出十万字节；CLI 输出有界且 KID／HMAC／DNS 值及凭据路径均被隐藏。扫描受管数据确认未持久化秘密。续期失败保留 `exec.ExitError` 的 exit code 45。

轮换测试先完成单张 fixture 证书签发，随后分别更新 KID 与文件内容、凭据文件路径、文件到 inline 来源；每次重新公开加载后账户身份相同，`Manager.Issue` 复用有效证书，Lego 调用计数仍为一次，没有强制签发。随后原加载快照仍以原凭据执行续期，证明任务内文件修改不改变凭据。这里证明单张证书与命令调用边界；02 的共享账户实物与 EAB 组合验证归 07，不声称已经完成真实 ACME 注册或已通过尚未合入的 02 组合验收。

实际环境：Go `go1.27.1 windows/amd64`，全部 shell 经 `rtk proxy pwsh.exe -NoProfile -Command`。验证结果：

- TDD RED：先改公开 `TestEnabledEABResolvesEvenForUnusedCA`，旧实现报 `enabled EAB is unavailable until credential validation and issuance support are installed`；完成来源解析后 GREEN。
- 第一轮普通全量测试发现现有 fixture 将禁用 EAB 序列化成显式空来源，触发 `disabled EAB must not contain credential fields`。根因修复为 EAB 来源字段的 YAML `omitempty`，保留对用户显式空来源的严格拒绝；新增公开 `Load` 往返测试覆盖禁用和启用来源，不放宽校验。
- `go test ./... -count=1 -timeout=600s`：修复后 PASS，CLI 62.150s、Manager 53.524s；全部其余包、acceptance、image 静态测试和 agentops 通过。
- `go test -race ./internal/config ./internal/manager ./internal/cli ./internal/logging -run "TestEAB|TestEnabledEAB|TestValidateNamedCAs" -count=1 -timeout=180s`：PASS，分别 2.318s／6.683s／2.881s／1.488s。使用进程级 `CGO_ENABLED=1`、`CC=E:/lego-native-tools/extracted/llvm-mingw-20261117-ucrt-x86_64/bin/x86_64-w64-mingw32-clang.exe`，该 bin 加入当前进程 PATH，未修改持久环境。
- `go vet ./...`、`git diff --check`：PASS。
- `go test ./internal/config -run TestEABRejectsInvalidSourcesEvenForUnusedProfiles -count=1 -v`：PASS；明确输出 `symlink creation unavailable on this host; EAB symlink case not executed`，不将该分支算作已执行证据。

图证据为 Tier 2，项目 `E-lego-docker` 指向主工作树而非 worker；已对依赖源码逐项检查 coverage 并直接检查实际 worker 源码。补充检查 generation `2026-11-30T15:53:23Z`，新增 EAB 源码／测试显示 freshness `missing`，通过直接阅读／编写源码补足，不声称图完整。

未执行 Docker、WSL、Linux 脚本、实际 CA 注册／签发或完整默认 race 全量；此次是普通全量加 EAB 相关 race。Windows 无创建符号链接权限，相关用例未执行。独立 Standards／Spec 最终审查和合并后共享账户组合验证由指定 merger／07 承担，不能由以上自检替代。
