# 02: 共享 ACME 账户完成证书签发

**What to build:** 多项受管证书选择同一 CA 配置时复用一个 ACME 账户，同时保留独立证书私钥、快照和部署状态；使用不要求 EAB 的 CA 完成可验证的首次签发与再次复用。

Blocked by: 01

Type: task

Status: resolved

Spec: [具名多 CA 配置与共享 ACME 账户](../spec.md)

User stories: 20–24, 27–28, 49, 51–52; cross-cutting: 42, 56–58.

## Acceptance criteria

- [x] 通过 issue --no-deploy 为同一 CA 配置下的两项证书完成首次和再次执行，真实 fixture 子进程的持久化记录证明只注册一个账户，新增证书复用该账户。
- [x] 不同 CA 名称、完整 Directory URL 或邮箱隔离账户，包括同主机不同 Directory 路径；相同服务地址和邮箱但不同配置名称也不共用账户。
- [x] 各证书的私钥、原生证书资源、标准化快照和部署记录独立；证书密钥类型不同或改变，不因此重新注册共享账户。
- [x] 继续调用固定版本官方 Lego CLI，使用研究确认的命令层级和账户选择方式；不引入 Lego Library 或重写 ACME。
- [x] 记录新快照的非敏感 CA 身份并保留原子状态与未知模式保护；不能只根据证书 issuer 文本推断来源，也不能将未知旧材料冒认为当前身份。
- [x] 同身份的跨进程并发首次使用至多注册一次，无原生账户文件写入冲突；明确账户同步与现有全局并发位、证书锁、单容器锁的顺序，所有等待支持取消。
- [x] 真正新身份可自动注册；已有使用证据但账户材料异常时先安全拒绝，不删除记录或默默生成替代密钥。原身份恢复能力由 04 交付。
- [x] 共享原生数据后的 Hook 仍受身份和路径约束，不执行部署，不重复获取父进程的证书锁或账户锁；Hook 失败后仍能识别已成功保存的有效材料。
- [x] no-deploy 路径完全不初始化 Docker；共享仅限账户，不合并任务错误、证书重试或部署状态。
- [x] 使用公开 CLI／Manager、真实 fixture 子进程和临时持久化数据验证复用、隔离、独立私钥、并发注册、Hook 与失败保护，而非只比较生成的目录字符串。

## Maintainability and review

- [x] 按 codebase-design 将账户选择、存储协调及同步责任放在小 Interface 后，调用方不需要了解 Lego 原生布局或手工获取多种账户锁。
- [x] 账户身份复用 01 的统一规则；在现有 Lego、存储和 Manager Module 中集中维护实际变化，新增抽象须通过 deletion test。
- [x] 复用公开 CLI／Manager Seam 和既有进程 Adapter；交付说明明确账户共享不变量、锁责任及测试证据，供代码审查复核。

## Verification

此票不依赖 03 的 EAB 能力，以非 EAB fixture 形成完整可验收切片。每次调用记录账户注册和签发计数及实际文件效果；真实 CA、Linux 运行和镜像验证不冒充已执行。当前 Windows 禁止 Docker 和 WSL。

## Answer

工作树 `E:/lego-ca-worktrees/02`，分支 `ca/02-shared-account-issuance`。最终产品／测试提交 `567288a46c151d23dec520d74b3d34681c77f07f`；已合入 03 的 `51aeb82c2d6bff21a18f8eb8287a774b3587151d` 及最新集成文档 `14be3369dcebeb8aff7453f534a05be8c2b71012`，03 的 EAB 参数和 fixture 行为均保留。以下最终验证在该产品版本执行；之后仅补本 Answer／map。最终交接提交和实际工作树清洁结果由提交后回执记录，不在文档内猜测自身提交 SHA。

`lego.NativePath(dataDirectory, policy)` 使用 01 的不可变 `AccountIdentity()`，将 CA 名称、完整 Directory URL、邮箱组成的 JSON 取 SHA-256，得到 `<data>/lego/<account-id>`；`lego.AccountID(CAIdentity)` 是 Hook 共用的确定性身份计算。所有证书向固定官方 Lego v5.8.2 传同一 `--path` 和显式 `--account-id`。原生叶证书名称统一为 `certificate.NativeName(name, keyType)`，即 `<managed-name>.<key_type>`，因此不同证书及密钥类型有独立资源和证书私钥，账户身份不含 DNS、EAB、叶证书密钥类型或续期阈值。标准输出、重试和部署状态仍按受管证书名称保存。

账户文件遵循已核对的 v5.8.2 布局：`accounts/<sanitized-server-host>/<account-id>/account.json` 与同目录 `<account-id>.key`；没有额外 `keys/` 子目录。`internal/lego` 在唯一进程入口内持有账户锁，负责首次使用记录、账户检查、子进程和成功后的复核；业务调用方没有增加账户布局或取锁步骤。锁序是全局并发位、证书锁、账户锁，账户锁在部署前释放，部署才使用容器锁。等待复用可取消的 `storage.Lock`；Hook 不重新获取父进程的证书锁或账户锁。

首次使用在子进程前原子写 `<data>/state/accounts/<account-id>.json`，模式 1，只含非敏感 CA 身份。此记录放在原生目录外，整个 `<data>/lego/<account-id>` 丢失时仍能证明账户曾使用；记录缺失但仍有账户目录或原生证书资源，也安全拒绝。已有记录校验模式和完整身份；复用账户前校验 JSON、邮箱、显式 ID、非空绝对 HTTP(S) 注册 URI，以及可解析的原始 RSA／EC／PKCS8 私钥。缺失、损坏、未知模式或无法证明身份时不启动 Lego，不删除或替换原始账户材料，提示恢复原备份。04 负责在此集中入口后增加原身份恢复，本票不声称已经实现恢复。

新证书快照／Hook 元数据采用模式 2，记录非敏感 `CAIdentity{Name,Server,Email}`。`SelectedCA(policy)` 和 `Metadata.MatchesCA(policy)` 为后续策略任务提供统一比较；后者要求模式 2 和精确身份匹配。模式 1 发布材料及恢复包仍可读取，历史来源保持未知，不以当前配置补写；未知模式仍拒绝。发布和恢复复用既有原子写及完整元数据比较。Hook 重新核对账户哈希、原生复合名称、域名、密钥类型及所有材料路径后保存元数据，仍无部署职责。

公开 CLI／Manager 与真实 fixture 子进程在临时持久目录验证：

- 两张不同叶密钥类型的证书两轮 `issue --no-deploy`，注册记录恰为 `r`，签发调用恰为 `xx`，私钥不同、各自快照含 CA；再次执行复用材料。名称、邮箱、完整 URL 和同 host 不同路径变化隔离注册；只改叶密钥类型仍只有一次注册。
- 两个真实 CLI 进程使用明确 rendezvous 重叠首次使用，第二进程等待账户锁，最终只注册一次；取消等待者不启动子进程。已有全局并发、证书锁和无 Docker 初始化测试继续通过。
- 账户 JSON／密钥缺失或损坏、注册缺失或非法、错误身份、记录缺失及未来模式均保留故障材料，注册和签发计数不增加。整个原生共享目录丢失后，另一张新证书也拒绝替代注册，前一张有效标准输出保留。
- Hook 在父进程持锁时完成；外国账户哈希、CA 名称、路径及身份均拒绝。拒绝测试先放置有效材料，避免用“文件缺失”掩盖身份检查失效。旧模式来源保持未知；已有资源恢复、非零子进程后有效材料恢复、未知状态模式和发布失败保护测试继续通过。
- 与 03 合并后，在共享账户进程入口下实际执行既有 EAB 用例，同时运行非 EAB 双证书共享测试；EAB 参数检查、轮换不重签、恶意环境过滤、分片日志脱敏、输出限制、错误链和 no-deploy 零 Docker HTTP 请求均通过。这是合并后的进程 fixture 证据，不是真实 CA 的 EAB 注册，也没有把两个独立测试说成双证书 EAB 实验。

实际环境为 Go `go1.27.1 windows/amd64`，全部 shell 经 `rtk proxy pwsh.exe -NoProfile -Command`；普通测试 `CGO_ENABLED=0`：

- 最初共享账户用例 RED：`two certificates must share one registration: "rr" <nil>`；实现后 GREEN。
- 最终新增整目录丢失用例 RED：`lost native directory silently registered a replacement shared account`。将原有首次使用记录移至上述独立 state 路径后 GREEN，没有新增扫描框架或账户接口。
- 合并后的第一次普通全量发现旧过期证书 fixture 只有原生材料、没有已注册账户，触发安全拒绝。测试改为先通过公开 `lego.Run` 的真实 fixture 建立账户，再替换过期材料并确认查询不增加调用；不削弱产品故障保护。针对性普通及 race 均通过。
- 最终 `go test ./internal/manager -run "TestEAB|TestSharedAccount|TestUsedAccount|TestAccount|TestWaitingForShared|TestHook|TestExpiredMaterial|TestLegacySnapshot" -count=1`：PASS，7.544s。
- 最终 `go test ./... -count=1`：PASS；CLI 62.165s、Manager 62.719s，全部其余包、acceptance、image 静态检查和 agentops 通过。随后 `go vet ./...`：PASS；`git diff --check`：PASS。
- 最终 `go test -race ./internal/manager -run "TestEAB|TestSharedAccount|TestUsedAccount|TestAccount|TestWaitingForShared|TestHook|TestExpiredMaterial|TestLegacySnapshot" -count=1`：PASS，48.113s。进程级设置 `CGO_ENABLED=1`、`CC=E:/lego-native-tools/extracted/llvm-mingw-20261117-ucrt-x86_64/bin/x86_64-w64-mingw32-clang.exe`，并将其 bin 加入该进程 PATH；未修改持久环境。首次遗漏 CGO 的调用仅报 `go: -race requires cgo; enable cgo by setting CGO_ENABLED=1`，没有启动测试，不能算作通过。
- 先前 `go test -race ./...` 在 `95933f3060047807dce8d653d779ff5dd7dbc684` 全部通过，Manager 279.252s、CLI 62.507s；该结果早于最终账户故障补强和 03 合并，只适用于当时版本。最终版本执行上述相关 race，没有重复默认全量 race；07 负责最终组合默认全量 race。
- 最终以 `CGO_ENABLED=0 GOOS=linux`，分别 `GOARCH=amd64/arm64/arm`（arm 为 `GOARM=7`）执行 `go build ./cmd/manager` 和 `go test -c ./internal/manager`，全部 PASS；输出位于忽略目录 `build-output/ca-02/`，只编译没有执行。

图证据为 Tier 2，项目 `E-lego-docker` 指向集成主工作树而非本 worker；刷新及逐路径 coverage 已检查，最新记录 generation `2026-11-30T16:06:46Z`。新增账户源码／测试在主树尚未合入，freshness 为 missing；已直接检查实际 worker 源码，不能把主树图结果当作本工作树完整证明。

产品验证后，实际集成／worker 的 `agentops check-merge` 检查通过：集成 `14be3369dcebeb8aff7453f534a05be8c2b71012`、源 `567288a46c151d23dec520d74b3d34681c77f07f`，双方干净、HEAD 一致、可快进，源树与该验证版本相同。补本 Answer／map 后须再次检查，最终合并由指定 merger 完成。

未执行 Docker、WSL、Linux 可执行程序／脚本、真实 CA／DNS 请求或官方注册／签发；Linux flock、镜像与真实 ACME 仍待后续验收。账户原身份恢复属于 04；独立 Standards／Spec 审查及最终完整组合验收属于指定 reviewer／07，本票自检不替代它们。
