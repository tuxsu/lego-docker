# 具名多 CA 配置与共享 ACME 账户

Status: resolved

## Problem Statement

目前用户需要重复填写服务地址，才能让不同受管证书使用不同 CA；配置缺少一个集中管理 CA 地址、账户邮箱和 EAB 的具名模型。用户希望明确选择签发机构，或者使用有序列表中的默认 CA，同时让同一 CA 配置下的多项受管证书复用一个 ACME 账户。

仅增加地址列表不足以满足需求：默认项重排、账户邮箱变化、共享账户损坏，以及旧配置 daemon 与新配置手动命令并存，都可能造成错误的账户复用、重复注册、反复签发或部署不符合当前策略的旧证书。用户需要可预测的数据隔离、失败保护、只读状态查询和明确的排查信息。

本规格是现有 Lego Manager 的增量功能，需求来源为已完成的 Q1–Q20 访谈。原有证书管理、部署解耦、安全和生命周期保证继续适用。

## Solution

在 defaults 中引入有序的具名 CA 配置列表。每项配置包含名称、ACME Directory URL、必填账户邮箱及可选 EAB；受管证书通过名称选择整项 CA 配置，未指定时使用当前列表第一项。列表顺序每次加载时重新解析，不保存首次默认选择，不在失败时自动切换 CA。

同一 CA 配置下的受管证书共享一个 ACME 账户，各项证书的证书私钥、证书快照和部署记录保持独立。CA 名称、完整 Directory URL 和邮箱共同确定账户身份；任一项变化均使用独立账户，并使相关受管证书需要按新配置申请。EAB 更新不重建已有账户。

CA 切换失败时保留旧有效材料，但暂停向目标部署与当前 CA 身份不匹配的证书，并在日志和状态中说明原因。账户故障本身不阻止部署仍符合当前配置的已有有效证书。配置变更通过重启 daemon 生效；不同进程使用冲突 CA／账户身份配置时，拒绝修改操作。

## User Stories

1. As an operator, I want an ordered list of named CA profiles, so that I can centrally manage multiple issuance services.
2. As an operator, I want a managed certificate to explicitly select a CA profile, so that its issuing service is predictable.
3. As an operator, I want all domains and wildcard SANs in one managed certificate to use its selected CA, so that one certificate has one issuance policy.
4. As an operator, I want an omitted CA selection to resolve to the first configured profile on every load, so that the current list defines the default.
5. As an operator, I want reordering the list to change the default for certificates without explicit selections, so that no hidden first-use choice overrides my configuration.
6. As an operator, I want an empty list, duplicate profile names and unknown references to fail validation, so that invalid CA selection cannot reach issuance.
7. As an operator, I want failures to remain associated with the selected CA, so that the manager never silently switches issuers.
8. As an operator, I want each CA profile to contain its Directory URL and required account email, so that service and account settings stay together.
9. As an operator, I want certificate-level account email and EAB overrides to be rejected, so that a CA profile has one unambiguous account configuration.
10. As an operator, I want DNS provider, DNS credentials, key type and renewal threshold to retain defaults and certificate-level overrides, so that CA selection does not couple unrelated certificate settings.
11. As an operator, I want domains, Cron and deployment targets to remain certificate settings, so that existing certificate workflows remain understandable.
12. As an operator, I want to supply EAB KID and HMAC myself, so that the manager does not require CA-specific credential acquisition services.
13. As an operator, I want EAB values to support environment references, so that credentials do not need to be committed in configuration.
14. As an operator, I want EAB credentials to support mounted files, so that I can use secret-file delivery.
15. As an operator, I want each EAB value to have exactly one source, so that conflicting inline and file settings fail explicitly.
16. As an operator, I want enabled EAB to require both valid credential sources and disabled EAB to reject leftover credential fields, so that configuration intent is clear.
17. As an operator, I want missing environment references and unreadable or empty credential files to fail safely, so that broken credentials are not silently replaced with empty values.
18. As an operator, I want unused CA profiles to undergo the same local configuration validation, so that a later default change does not reveal hidden configuration errors.
19. As an operator, I want unknown fields and removed legacy configuration forms to be rejected, so that only the new configuration contract is accepted.
20. As an operator, I want multiple managed certificates selecting the same CA profile to share one ACME account, so that adding a certificate does not require another registration.
21. As an operator, I want different profile names to isolate accounts even when their URLs and emails match, so that separate configured identities cannot accidentally share account material.
22. As an operator, I want each certificate to retain its own private key, snapshot and deployment records, so that sharing an account does not merge certificate ownership.
23. As an operator, I want profile name, full Directory URL and email to determine account identity, so that identity changes cannot overwrite or reuse the wrong account.
24. As an operator, I want different Directory paths on the same host to remain isolated, so that host-only native account names do not mix services.
25. As an operator, I want an identity change to use an independent account and obtain matching certificate material, so that the configuration change actually takes effect.
26. As an operator, I want EAB rotation to preserve registered accounts and existing certificates, so that credential updates do not trigger unnecessary registration or issuance.
27. As an operator, I want DNS credential, certificate key-type and renewal-threshold changes not to replace the shared account merely because those settings changed, so that account identity remains stable.
28. As an operator, I want a genuinely new identity to register automatically, so that normal first use remains unattended.
29. As an operator, I want a damaged existing account to recover using its original identity where possible, so that account continuity is preserved.
30. As an operator, I want unrecoverable existing accounts to fail with backup or explicit-new-account guidance, so that the manager never silently substitutes another account.
31. As an operator, I want one account failure not to stop unrelated CA profiles, so that healthy certificates continue to be managed.
32. As an operator, I want issue, once and daemon certificate tasks to obtain material for a newly selected identity without waiting for the old certificate's renewal window, so that CA changes take effect promptly.
33. As an operator, I want renew to operate only on existing material for the selected identity, so that it cannot silently initialize another CA.
34. As an operator, I want normal renewal checks to retain official Lego timing and ARI behavior, so that Cron and CA configuration do not imply forced renewal.
35. As an operator, I want old valid material preserved when replacement issuance fails, so that a failed CA change does not destroy the working certificate.
36. As an operator, I want deployment of identity-mismatched material to be refused even with force, so that a selected CA cannot be bypassed by deployment flags.
37. As an operator, I want already deployed applications to keep their existing material during a failed switch, so that the manager does not remove their working certificates.
38. As an operator, I want a shared-account fault not to block deployment of an otherwise valid and matching snapshot, so that issuance and deployment stay independent.
39. As an operator, I want Docker events and deployment retries to use existing matching snapshots without ACME calls, so that deployment recovery does not create new issuance requests.
40. As an operator, I want status in text and JSON to show the selected CA, recorded certificate CA and configuration match, so that I can understand pending CA changes.
41. As an operator, I want paused deployment logs to explain the certificate, selected CA, recorded CA, failure stage and corrective action, so that I can diagnose failures.
42. As an operator, I want EAB and DNS credentials redacted from all output and manager state, so that diagnostics do not disclose secrets.
43. As an operator, I want status and validate to remain read-only without registration or issuance, so that inspection is safe.
44. As an operator, I want daemon CA configuration changes to require restart, so that the effective configuration has a clear lifetime.
45. As an operator, I want each task to retain one configuration snapshot, so that its CA cannot change midway through execution.
46. As an operator, I want conflicting manual mutation commands to fail while a daemon owns the same data directory, so that old and new policies cannot alternate writes.
47. As an operator, I want a second daemon with conflicting identity configuration to be refused, so that process locks cannot hide policy conflicts.
48. As an operator, I want read-only commands to remain available during configuration conflicts, so that I can inspect and correct them.
49. As an operator, I want same-configuration concurrent tasks to register a shared account at most once and preserve consistent files, so that manual and scheduled work remain safe.
50. As an operator, I want cancellation and process death to release ownership correctly, so that stale process metadata cannot permanently block future work.
51. As an operator, I want hooks and certificate publication to retain their lock and path guarantees after account sharing changes, so that recovery cannot deadlock or read another profile's material.
52. As an operator, I want no-deploy commands to avoid Docker initialization, so that certificate and account operations can work without a socket.
53. As an operator, I want full configuration validation without contacting the CA, so that checking credentials' local presence does not create accounts.
54. As an operator, I want updated complete examples for explicit CA selection, first-profile defaults and EAB sources, so that I can configure the feature without guessing.
55. As an operator, I want backup and troubleshooting documentation to cover shared accounts and identity changes, so that I can recover without deleting valid certificates.
56. As a maintainer, I want public CLI and Manager behavior tests with real fixture processes, so that shared-account and cross-process guarantees are executable.
57. As a maintainer, I want deep modules with small interfaces and centralized identity rules, so that future changes do not require coordinated edits across unrelated callers.
58. As a maintainer, I want the change to preserve existing dependencies, runtime constraints and supported release architectures, so that this feature does not become an infrastructure rewrite.

## Implementation Decisions

- **Configuration contract:** 保留现有 YAML 顶层结构和版本字段，引入必填且非空的 `defaults.cas` 有序列表。每项包含唯一、安全的 `name`、`server`、必填有效 `email` 以及可选 `eab`。`server` 表示 ACME Directory URL，不提供独立的账户注册地址。URL 沿用安全校验，不允许以嵌入认证信息的 URL 代替凭据设置。
- **Selection:** 证书级 `ca` 是对完整 CA 配置的引用。省略时取当前第一项；解析结果属于本次配置快照。禁止重复 CA 名称、未知引用和静默回退。调整顺序只影响未显式选择的证书，不保存首次默认绑定。
- **Removed forms:** 不兼容旧的默认服务地址／邮箱写法及证书级服务地址／邮箱覆盖，不提供将旧字段与新引用混用的优先级。保留未知字段严格校验，以明确错误拒绝旧配置。
- **Existing inheritance:** DNS Provider、凭据 `env`、`key_type`、`renew_days` 继续支持 defaults 与证书级覆盖。域名、Cron 和部署目标仍属于证书，默认 Cron 继承调度器。现有 CLI、环境变量、YAML 与内建默认值的其他优先级不因本功能改变。
- **EAB sources:** 支持 `eab.enabled`、`kid`、`hmac`、`kid_file`、`hmac_file`。KID 和 HMAC 分别在值与文件之间互斥选择，允许两项使用不同来源；环境引用复用现有展开机制。启用时两项都必须完整、非空且符合固定 Lego 版本所需格式；禁用时拒绝残留凭据字段。未声明 EAB 表示禁用，不自动领取凭据。
- **Validation and secrets:** 对列表中所有 CA 执行本地校验，包括未使用项。缺失引用、不可读文件、空凭据、无效类型及未知字段必须失败，不发起探测注册或签发。复用有界、安全的凭据文件读取和统一脱敏；错误保留可判断的原因链，但不包含原始敏感内容。凭据及文件路径不成为账户身份。
- **Account identity:** CA 配置名称、完整 Directory URL 和账户邮箱共同确定身份。不能只按 URL host、邮箱或证书名称隔离；同 host 不同 Directory 路径必须独立。不同名称即使服务和邮箱相同也默认使用独立账户。身份应以统一、不可变的值传递，不能在多个命令中分别拼接或重算不同规则。
- **Sharing and isolation:** 一个身份的受管证书共享同一个官方 Lego ACME 账户。证书名称、证书密钥类型与各自材料仍独立，不能因原生存储布局而意外按证书或证书密钥类型重新注册账户。共享仅限账户，不合并证书私钥、元数据、重试任务或部署记录。
- **Official CLI:** 继续调用固定版本官方 Lego CLI，不引入其 Library。复用研究确认的命令层级和参数，EAB 参数为 `--eab`、`--eab.kid`、`--eab.hmac`；需要显式账户标识时使用 `--account-id`，不是相似的猜测拼写。账户注册与恢复由官方 CLI 执行，Manager 负责选择、隔离、锁、校验及结果处理，不重写 ACME。
- **Process environment:** 可信 CA 设置与 DNS Provider 凭据应分别解析后传入。沿用对继承环境中 Manager 所有行为参数的过滤，确保外部环境不能改写账户选择、CA 或强制续期。不要记录完整 argv 或环境；凭据必须经过已有统一脱敏和有界输出消费机制。
- **First use and recovery:** 需要区分从未初始化的新身份与已有账户材料损坏。新身份可自动注册；已有账户应在原身份和有效密钥基础上使用官方恢复能力。密钥缺失、损坏或无法恢复时安全失败，不因文件缺失而默认为全新身份。不得以删除损坏记录、生成替代密钥或重复注册掩盖故障；提供备份恢复或显式建立新身份的指引。
- **Identity changes:** 名称、完整服务地址或邮箱变化均选择独立账户，并使关联证书需要新配置的材料，不自动更新旧账户联系人。重排默认列表造成有效身份变化时按相同规则处理。EAB 更新仅影响未来需要注册的操作，不触发已注册账户重建、重新绑定或证书强制签发。
- **Certificate provenance:** 证书元数据应记录获得快照时使用的非敏感 CA 身份，匹配须覆盖已确认的身份因素，不能只比较服务地址或从 X.509 issuer 文本猜测 CA 配置名称。已有材料来源未知时明确报告，不能把当前选择补写成未经证明的历史来源。
- **Lifecycle semantics:** `issue`、`once` 和 daemon 的证书任务发现 CA 身份变化时申请新配置的证书，不等待旧证书的续期窗口。`renew` 缺少所选身份已有材料时提示先执行 `issue`；`renew --force` 仍必须显式指定证书，不承担隐式跨身份初始化。普通检查保留 Lego 官方续期、抖动与 ARI，`renew_days: 0` 仍映射为省略阈值参数。
- **Snapshot protection:** 签发、Hook 或导出失败时保留上一份有效材料，延续固定标准文件和受限恢复副本约定，不增加版本历史或多版本切换。共享账户后的原生目录调整必须仍能约束 Hook 输入路径；Hook 不执行 Docker 操作，也不重复获取父进程已持有的锁。
- **Deployment policy:** 部署仅使用通过证书校验且 CA 身份匹配当前配置的快照；`deploy --force` 只绕过部署缓存，不能绕过来源或有效性校验。切换失败不删除业务容器已有文件，不宣称自动远端回滚。账户不可用但快照仍匹配时，部署不依赖账户注册和可用性。事件、周期协调及部署重试继续只处理已有材料。
- **Failure isolation and retries:** 同一账户损坏可以使依赖它的签发任务失败，但不能终止其他 CA 的任务或健康证书部署。签发与部署错误、重试状态继续区分；过期的旧身份任务不能在配置更换后恢复旧策略。身份应进入相关状态、缓存和任务匹配判断，EAB 等敏感值不能进入持久化指纹。
- **Concurrency and ownership:** 在进程内并发限制、证书锁和容器锁之外，将共享账户的初始化、恢复及原生账户写入纳入跨进程同步；并发首次申请不得注册多个账户。给出一致锁顺序，将账户同步加入现有全局并发位、证书锁、单容器锁约定，避免持有容器锁等待账户操作。所有等待支持取消；锁的正确性不能依赖删除锁文件，Hook 也不得重新获取账户锁。
- **Configuration conflicts:** daemon 使用启动时快照，手动命令使用各自启动时快照，一次任务内不重新选择 CA。依据有效 CA／账户身份和证书选择关系检查同一数据目录的活动配置冲突；不同策略不能仅靠串行文件锁轮流写入。冲突时拒绝签发、续期、部署及另一个冲突 daemon，提示重启；只读查询仍可使用。检查必须与修改操作正确协调，进程退出或被杀后不能因残留标记永久拒绝操作。
- **Status and diagnostics:** 文本与 JSON 都展示当前选择 CA、现有证书记录 CA、匹配状态以及不匹配时的暂停部署原因。无材料或未知来源要如实区分，不能伪造来源。日志在任务边界说明证书、所选／已有 CA、失败阶段及处理建议，保留原错误链和错误隔离，不重复刷同一错误，也不泄露 KID、HMAC、DNS 凭据或账户私钥。
- **Read-only behavior:** `validate` 可以读取配置、环境及明确引用的本地凭据文件，但不注册账户、不联系 CA、不初始化 Docker、不修改证书和状态。`status` 不因缺失状态而注册、恢复写入或签发。帮助、版本及 no-deploy 的既有无 Docker 初始化约定继续适用。
- **State and upgrades:** 新增非敏感身份与来源状态必须有清晰模式版本、原子写入及未知版本拒绝策略。不能用 JSON 状态文件保存账户或证书私钥、EAB 或 DNS 凭据；官方持久化账户私钥使用受保护的原生账户存储。已有开发版数据不承诺自动迁移，但不得被静默删除、冒认来源或与新身份混用。
- **Codebase-design:** 优先深化现有配置、Lego 调用、证书与存储、Manager 调度／部署、日志和 CLI Module，而非为每个字段建立新 Module。账户身份、CA 解析和材料匹配规则集中维护，使调用方通过小 Interface 获得完整行为；Interface 明确错误、只读性、锁责任和配置快照寿命。
- **Seam discipline and dependency injection:** 复用公开 CLI／Manager 作为主要 Seam，沿用外部进程和 Docker HTTP 的已有 Adapter。接受实际外部依赖，不在每个调用方创建新的全局依赖；不为唯一实现或测试便利增加通用注册器、仓库层、工厂或逐方法接口。新增抽象必须通过 deletion test，证明删除后复杂度会重新散落到多个调用方，而不是仅减少一层转发。
- **Maintainability and scope:** 保持身份与凭据规则的 Locality，为 issue、once、renew、daemon、deploy 和 status 提供一致解析结果；改动应使既有 Interface 保持简单，避免重复分支和并行日志／重试框架。复用现有依赖，继续遵循仓库标准、KISS、DRY、Context 优先和最小必要依赖。

## Testing Decisions

- **主要 Seam:** 在现有公开 CLI／Manager Interface 上验证可观察行为，复用既有真实 fixture 子进程、临时持久化目录与 Docker HTTP fixture。此次无需为了测试另建生产入口或新的 ACME Adapter；局部配置、身份比较与凭据读取适合小型表驱动测试。
- **Prior art:** `internal/manager/manager_test.go` 的 `TestMain` 已能以同一测试程序启动 Lego、Hook 和手动 CLI fixture；`internal/manager/daemon_test.go` 的跨进程取消／锁测试提供真实进程竞争先例；`internal/manager/deploy_test.go` 的 no-deploy 测试通过 HTTP fixture 检查无 Docker 请求；`internal/cli/cli_test.go` 的 validate 测试检查退出码、输出、目录不变和凭据不泄露。实现时扩展这些既有验证方式，避免再造一套测试基础设施。
- **测试质量:** 断言最终文件、状态、命令退出码、账户注册／签发调用次数、可观察日志及未发生的副作用；不要只断言私有函数被调用或复制实现计算结果。账户共享测试必须观察实际持久化复用和注册次数，不能只比较构造的目录字符串。
- **配置矩阵:** 覆盖多个 CA、显式／默认选择、顺序调整、同证书多个 SAN、重复名称、未知引用、空列表、旧字段拒绝、必填邮箱、DNS 及显式零阈值继承、未知 YAML、环境展开不可注入 YAML。所有未使用 CA 也覆盖缺失引用和凭据文件错误。
- **EAB 矩阵:** 覆盖值、环境引用、文件、两项混合来源、同项冲突、禁用时残留、启用时缺项、空白／非法凭据和文件错误；检查有界读取、安全路径、敏感值进入消息／错误／子进程输出时的脱敏。不得把通用 DNS `_FILE` 机制误当成新 EAB 字段已被官方 CLI 直接支持。
- **账户复用与隔离:** 同配置两张证书首次与再次执行只注册一个账户；不同 profile 名称、邮箱、完整 URL 及同 host 不同路径分别隔离。各证书私钥独立；EAB 更新和证书密钥类型变化不重建已有账户。区分真正首次初始化、有效账户、缺注册信息但密钥可恢复、损坏 JSON、缺失／损坏私钥和恢复失败。
- **真实进程并发:** 以可协调的 fixture 触发同身份并发首次使用、不同证书共享账户、daemon 与手动命令竞争、冲突策略命令及第二个 daemon。验证至多一次注册、无账户写入冲突、无策略轮流覆盖、无死锁，取消或进程死亡后可继续使用。不要仅以 goroutine 竞争代替跨进程证明。
- **CA 切换:** 名称、地址、邮箱及默认首项变化分别触发新身份；正常 `issue`／`once`／daemon 路径不靠隐式强制续期完成切换。验证 `renew` 的缺材料错误及强制参数约束，官方默认阈值省略语义不退化。
- **失败与部署:** 新身份申请失败时旧有效快照仍完整，匹配失败的部署包括 force 均不触达目标；现有业务材料不被删除。相反，只有账户损坏而身份仍匹配时，已有有效快照可继续部署。Docker 失败、事件、部署重试不得引发 ACME；健康 CA、证书及目标继续处理。
- **Hook 与恢复:** 共享原生数据后继续检验 Hook 身份和路径限制、父进程持锁时不死锁、原生保存成功但 Hook 失败的材料恢复，以及固定输出与原子状态保护。不以缺 Hook 元数据直接判定需要再次签发。
- **只读与可观测性:** 对 status 文本／JSON、validate、配置冲突提示和暂停部署日志做行为测试。对比运行前后的受管数据内容，验证只读查询无状态写入、注册、签发或 Docker 初始化；断言 KID/HMAC、DNS 凭据及其错误中的值均不外泄。
- **回归与文档:** 更新实际完整配置、环境变量及凭据文件示例，并通过公开配置／CLI 入口验证。覆盖现有默认 once、no-deploy、部署幂等、独立重试、shutdown、日志 Sync 与未知状态模式保护；不为了本增量更改其他功能的契约。
- **执行与证据:** 实现阶段运行相关格式、vet、普通与 race 测试、构建和三种 Linux 目标的交叉编译，按风险先局部后全量。实际命令、代码版本、环境与结果分别记录，编译不冒充运行、mock 不冒充真实 CA。当前任务只生成规格，不宣称上述新测试已经执行。
- **环境限制:** 当前 Windows 禁止 Docker 命令、daemon 操作及 WSL。真实 Linux 文件锁／原子发布、官方 Lego 与真实测试 CA、镜像和 s6 验收应留为明确的 Linux 验证项，不自动调用生产 CA，不伪造通过结果。

## Out of Scope

- 兼容或自动迁移旧配置、自动合并原先按证书隔离的开发版账户数据。
- 同一项受管证书同时维护多个 CA 的证书、自动域名路由及失败自动切换 CA。
- Manager 自动登录 CA、调用 CA 私有接口领取 EAB、添加独立账户注册地址。
- 证书级覆盖 CA 邮箱／EAB、账户联系人在线修改、账户管理后台或新增账户管理命令。
- CA 配置热重载、未经认证的控制接口、持久化首次默认 CA 选择。
- 证书历史版本管理、生成目录／符号链接发布，以及新的远端多文件原子切换保证。
- Fork Lego、引入 Lego Library 重写 ACME，或为了此功能更换 Docker SDK、基础镜像、进程管理、运行时、日志和调度技术栈。
- NFS／SMB 或多宿主机高可用保证；生产支持仍以同一 Linux 主机可靠本地文件锁和原子文件操作为前提。
- 在当前 Windows 环境执行 Docker、WSL、真实签发、镜像发布或远程工作流。

## Further Notes

- 确认来源：[Q1–Q20 访谈结论](map.md)、[固定版本官方研究](research.md)、[领域术语](../../GLOSSARY.md)及[仓库编码标准](../../CODING_STANDARDS.md)。已交付的配置示例、账户备份和恢复指引见[使用指南](../../docs/ca-profiles.md)。
- 本增量不替换原项目规格。除明确替换的 CA 选择、账户共享和身份匹配契约外，原有默认 once、官方 CLI、部署解耦、可靠本地文件系统、锁、有效材料保护、日志脱敏及三架构要求继续有效。
- 保留[通用容器复制非事务保证](../../docs/adr/0001-container-copy-guarantees.md)的取舍；CA 切换不能被解读为提供远端回滚或任意业务读取方的多文件事务。
- 研究依据为固定 Lego v5.8.2 官方源码；Context7 的相邻版本索引没有被当作该版本的证明。规格不要求更新依赖版本，具体 CA 的账户政策和 EAB 使用限制仍须在实际接入时核对对应官方资料。
- 本文件的 `resolved` 表示七张票据、实现与文档、Windows 可执行验证及独立双轴评审已在 `integration/ca-profiles` 完成闭环；58 条故事的证据见[验收矩阵](acceptance-matrix.md)，实际命令和验证适用范围见[中央验证](validation.md)。此状态不表示已通过真实 CA、Linux、Docker 镜像或 s6 运行验收。
