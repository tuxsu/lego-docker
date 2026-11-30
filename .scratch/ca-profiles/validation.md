# CA profiles 验证记录

本记录区分实际执行、编译检查与待执行的真实环境验证。当前 Windows 不执行 Docker 命令、daemon 操作、WSL、真实 CA 注册或签发，不触发远程工作流或发布。

## 开始实施前的基线

- 分支：`integration/ca-profiles`；产品代码基线：`1d20a61ae8fcc0abf8ec33383e28bb7171a779d7`。
- 已确认规格和任务图提交：`9ca6c70`，尚不包含 CA 功能实现。
- 环境：Go `go1.27.1 windows/amd64`，普通测试使用现有环境配置。
- 实际执行 `go test -count=1 -timeout=600s ./...`，退出码 0；CLI 62.183s，Manager 54.296s，配置、证书、日志、Docker HTTP fixture、存储、示例验收和 agentops 等包通过。
- 上述测试是已有代码基线验证，不是新 CA 配置、账户共享或恢复能力已经通过的证据。

## 实施期证据

各 ticket 的 Answer 记录该票实际执行的命令、代码版本和环境。合并后的组合验证及独立 Standards／Spec 审查在完成后补充。

### 01：具名配置与只读校验

- 已快进合入 `aa6e6bc53c9b863a2cac0d5c9d88517b025fe4c3`。独立 merger 确认集成树与源树相同，树哈希为 `68c22897f932c79e9d44c6caa518c62261a107ec`，合并前后资格检查通过且双方工作树干净。
- [01 的 Answer](issues/01-named-ca-validation.md#answer) 记录公开配置／CLI 的 RED→GREEN、全量普通测试、全量 race、vet 和差异检查。全量 race 中 CLI 64.765s、Manager 233.285s；missing-list fixture 的覆盖修正也有针对性普通与 race 回归通过，且不改变产品代码。
- 后续合入的研究／交接文档未改变产品和测试内容；merger 复用上述验证，没有因快进合并重复运行同一组耗时测试。树相等仅用于确认内容，不代替命令结果及环境适用性判断。
- 此时共享账户和 EAB 尚未交付；启用 EAB 明确拒绝，避免按非 EAB 方式静默运行。本阶段通过不代表整份 CA 规格通过。

### 03：EAB 来源与安全边界

- 已快进合入 `51aeb82c2d6bff21a18f8eb8287a774b3587151d`，集成树与已验证源树均为 `145c9c5f4c58301845746f22f88d55d008734ce9`；独立 merger 的前后资格检查通过，双方工作树干净，票据 resolved、整体规格 claimed。
- [03 的 Answer](issues/03-eab-credentials.md#answer) 记录全量普通测试、配置／Manager／CLI／日志的 EAB 定向 race 和 vet 通过。merger 另执行相同范围的定向普通测试与 vet，通过后复用源树的全量普通及定向 race 证据；未把树相等代替实际命令结果。
- Windows 符号链接来源用例因创建权限不足未执行；默认全量 race、与 02 的共享账户组合、Linux 和真实 CA 验收也不在本阶段通过范围。当前实现选择用官方 argv 参数传入 EAB，主机上有进程检查权限的操作者可能看到其值；受控环境变量也是官方支持的输入，不能称 argv 为 CLI 强制要求。

### 02：共享账户与原生材料隔离

- 已快进合入 `e8154d4b235b2783e1a75a5bd75eb623010aa607`，集成／源树均为 `a8a0ad12c90f1db622c9aa265b341d8e64b0129d`。独立 merger 确认前后资格检查通过、双方干净、01／03 保留，02 resolved、整体规格 claimed。
- [02 的 Answer](issues/02-shared-account-issuance.md#answer) 的最终产品版本为 `567288a46c151d23dec520d74b3d34681c77f07f`：全量普通测试通过（CLI 62.165s、Manager 62.719s），vet／差异检查通过；共享账户、EAB、故障保护、Hook、过期与旧来源材料的相关 race 通过（48.113s）。merger 另执行合并后的相关普通测试，通过（9.007s）；最终交接仅补 Answer／map。
- 三种 Linux 架构的 Manager 与 Manager 测试程序交叉编译通过；没有执行产物。原先 `95933f3` 的默认全量 race 早于最终故障补强及 03 合并，不能算作当前版本的全量 race；最终组合仍由 07 验证。
- 原生共享根整体丢失曾被公开 CLI 回归复现为错误替代注册；将首次使用记录移至 `<data>/state/accounts/<account-id>.json` 后 RED→GREEN。两张证书的非 EAB 共享测试与合并后的单证书 EAB 测试均通过；尚未将它们等同于专门的双证书 EAB 实验。原账户恢复、切换闭环及活动配置冲突仍由 04／05／06 交付。

### 04：原账户恢复与中断保护

- 已快进合入 `e2500a7e0300cd41bd3f83865eb9284bd33a2295`，集成／源树均为 `e2d73b82903f3c9ca6a4eb3a1c7cc773768e98e8`。独立 merger 的前后资格检查通过，双方干净；最终产品与测试来自 `27cf842ea6635ce551b951dcaa8079aa4928dfc7`，后续仅合并研究及交接文档。
- [04 的 Answer](issues/04-account-recovery.md#answer) 记录原密钥恢复、损坏材料拒绝、失败／取消／恢复目录复用及实际 v5 字段的回归。merger 另执行最终恢复／字面量 v5 普通测试，通过（12.650s）；该范围包含最后新增的未知恢复证据分支。已有全量普通测试、定向 race、vet 和三架构交叉编译按其版本边界复用，不把此前全量测试当作最后新增分支的执行证据。
- 恢复在隔离工作目录进行，原密钥文件字节不变；账户 JSON 的真实字段缺口已有独立字面量回归关闭。本机官方 CLI 实验与产品 fixture 的证据分别记录，不能互相替代。
- 默认全量组合 race、双证书 EAB 组合及 05／06 的交互仍待 07。Windows 硬杀清理用例通过；Linux 父进程硬死后的后代清理未验证，对应子用例在非 Windows 明确跳过，交叉编译不能证明这项运行行为。

### 05：身份切换、暂停部署与非敏感重试

- 已快进合入 `8c68c88d8888fc38ccba3c3362ea48499a31eea2`，集成／源树均为 `01aacfb01c9923d9fa7df560a6416ba706550937`。独立 merger 的前后资格检查、干净状态、祖先关系及格式／差异检查通过；01–06 已 resolved，07 负责最终组合与文档，整体规格仍 claimed。
- [05 的 Answer](issues/05-ca-switch-deployment.md#answer) 的独立产品 `c488b870c3abfc14610333910fe655ed795c4eb1` 全量普通测试通过（Manager 84.136s、CLI 61.463s），CA 定向 race 通过（54.285s），日志 race 通过（3.245s）。合并 06 的产品 `bbe5c93cbc18502ebcbb024f50f0c2d3a36364bd` 另有组合定向普通测试（21.587s）、race（74.271s）、vet 及三架构 Manager／Manager 测试／镜像 fixture 交叉编译通过；不能将前一版本的全量结果算作组合全量。
- merger 在精确集成树上重跑 `TestCASwitchCLIFailureCannotPublishThroughDeployment` 与 `TestPolicyOwnershipCLIConflicts`，通过（2.577s）。最终产品源码与组合验证提交相同，交接仅改文档；各 Git 整树不同，不声称整树验证相等。
- 公开回归曾复现失败切换借 CLI 后续 Deploy 悄悄发布新材料，以及 DNS 凭据轮换清除保存重试；对应修复均已 RED→GREEN。身份不匹配／来源未知在普通和 force 部署前拒绝、匹配证书不依赖账户健康、状态及暂停原因日志已有行为证据。双证书 EAB、独立镜像 fixture 的实际账户复用及默认全量组合 race 仍待 07。

### 06：不可变配置与活动身份所有权

- 已快进合入 `de970ba53c72a48d6e4021b1898bd8e8c88fc2f3`，集成／源树均为 `1729a1706eeaa59f5902b435002fd95aef9aebe5`。独立 merger 核对前后资格、干净状态、祖先关系和树相等；01–04／06 resolved，05／07 及整体收尾仍未完成。
- [06 的 Answer](issues/06-active-config-conflicts.md#answer) 记录公开 CLI 的冲突退出码 78、只读与同身份放行、零 Docker HTTP 访问、手动任务覆盖、多个真实所有者及硬杀最后一个所有者后的接管。配置复制保留私有身份与 EAB，账户／容器锁仍位于策略所有权之后；不以 PID、TTL 或残留文件推断存活。
- worker 全量普通测试通过（Manager 81.610s）；最后收紧取消断言后另执行相关普通回归，通过。两组定向 race 分别通过（63.375s、31.892s）；vet、三架构 Manager 交叉编译通过。最终源码与 `b9c6855de341ae20f0c2d556dc985176376d7f3a` 相同，后续合并及交接仅改文档。
- merger 在精确集成树上另跑 CLI 冲突、配置复制及 Manager 启动快照的相关普通回归，格式／差异检查通过。上述 Windows OS 锁证据不代表 Linux 运行通过；默认全量 race、05 的切换行为与最终组合仍由 07 验证。

## 官方 CLI 的本地失败实验

2026-11-30 执行 `go run E:/lego-cli-verification/account-layout-probe/main.go`，使用已校验的官方 Windows Lego 5.8.2；源程序及合成材料仅在仓库外。最终自检通过：本地 HTTPS fixture 返回 503，10 秒后取消官方进程，观察 4 次 Directory 请求、零其他请求路径，两个原生文件的实际位置与固定版本源码一致。二进制本身返回 1，且 `deadline_reached=true`；这不是业务命令成功。

实验最初使用 HTTP，CLI 在请求前拒绝；更换 HTTPS 后又发现预期“恰好一次请求”的假设不成立，因为官方客户端会重试 503。修正实验断言为至少一次且仅 Directory 路径后通过。两类初始自检失败均不能计为通过。没有联系真实 CA 或 DNS Provider，没有进行账户注册／恢复或证书签发，没有改变产品 TLS 策略。注册、恢复、Linux 文件系统及镜像验收仍未执行。

## 官方 CLI 的本地恢复实验

2026-12-01 执行 `go run E:/lego-cli-verification/account-recovery-probe/main.go`，源程序及合成密钥保存在仓库外，使用同一个已校验的官方 Windows Lego 5.8.2。两个独立自签名 HTTPS fixture 仅提供 Directory、Nonce 和账户查询端点；只对这些本机命令启用 `--tls-skip-verify`，没有改变产品策略。

- 合成账户存在：官方命令返回 0；恰好一次 `onlyReturnExisting=true` 请求、零非预期请求，JWS 签名由原账户公钥验证通过。原密码学密钥保留，SEC1 PEM 被改写为 PKCS#8，因此原始字节不相同；账户 JSON 的 `id`、`email`、`server` 与 `registration.accountURL` 符合预期。
- 合成账户不存在：官方命令按预期返回非零；恰好一次相同类型的查询、零非预期请求，没有改成注册；原密钥字节不变，没有账户 JSON。两个用例全部通过时实验程序返回 0。
- 初始自检曾假定输出仍为 SEC1，报 `x509: failed to parse private key (use ParsePKCS8PrivateKey instead for this key format)`；修正解析后又因假定 `registration.uri` 报 `unexpected recovered account identity`。两次均是实验断言错误，不能算通过；检查真实文件并改用 PKCS#8／实际 v5 字段后，最终自检通过。

实验同时暴露集成版本 `fdc46b3` 的真实兼容性缺口：账户解析器期待 `accountID` 与 `registration.uri`，02 的合成 fixture 也采用相同假设。04 的产品提交 `27cf842ea6635ce551b951dcaa8079aa4928dfc7` 已修复为实际 `id`／`registration.accountURL` 字段并校验 `server` 和注册状态；fixture 同步使用实际 v5 形状，另有独立字面量 JSON 回归防止二者共享错误字段假设。临时恢复旧字段时该回归实际失败，恢复正确解析后通过；精确命令和恢复／中断证据见 [04 的 Answer](issues/04-account-recovery.md#answer)。02 原先的 Mock 通过仍不能当作官方账户数据兼容性的证明，本机官方实验也不证明真实 CA 恢复、硬杀／断电安全或证书签发。

## 官方 CLI 的本地 EAB 注册与复用实验

2026-12-01 实际执行 `go run E:/lego-cli-verification/account-eab-probe/main.go`，退出码 0。本机合成 HTTPS fixture 验证了 EAB 的 HS256 签名、KID、端点及内外层公钥一致；三次官方 `accounts register` 均成功，合计 2 次 EAB 注册、零非预期端点请求。相同 path／account-id 在 HMAC 轮换及 key-type 参数变化后没有增加注册请求，原密钥字节不变；独立目录／ID 使用不同密钥，真实 v5 元数据字段通过断言。

源程序、合成密钥及原生材料仅在仓库外 `E:/lego-cli-verification/account-eab-probe-data/run-1165757784`。只对本机实验启用 TLS 跳过，原始 CLI 输出持续丢弃，没有真实 CA、DNS 或证书签发。该证据不代替 Manager 的双证书 EAB 组合、恢复与活动配置冲突测试，也不能证明真实机构的注册政策；这些产品组合仍由 07 验证。

## 待 Linux 验证

- 官方 Lego CLI 对真实测试 CA 的注册、EAB、原账户恢复和账户复用。
- Linux 本地文件系统上的 flock、进程死亡恢复及原子发布运行效果。
- 三种目标架构的镜像构建、s6 生命周期和 Docker Engine 实际部署；交叉编译及 HTTP fixture 不代替这些验证。

## 07 Manager 组合与独立 image fixture

2026-12-01，Windows amd64、Go 1.27.1；完整命令、失败记录、版本和边界见 [07 Answer](issues/07-examples-and-acceptance.md#answer)，58 条故事逐项归属见[矩阵](acceptance-matrix.md)。实现提交 `736fc83` 已合入最新 integration `b28b104`，形成 `767b51e12646fed3d7db419f99e5c9b517d27658`（tree `c11eda6b0a91f1d62d756727d1ebeb558fa2ebad`）；合并仅增加此前 05 的文档证据。

- 独立 image fixture 的公开 Manager RED→GREEN 已实际执行：旧占位账户导致首次 Issue 后下一次 Once 因缺原账户密钥失败；修正为真实 v5 `id`／`email`／`server`／`registration.accountURL` 和独立账户私钥后，原生构建真实 child，Issue 加两次 Once 均通过且账户 JSON／密钥字节不变。Linux checksum 入口同步修改但未运行。
- 真实 CLI／Manager 子进程组合覆盖 EAB 值、文件、混合和反向混合四种来源下的双证书共享账户、凭据轮换、原账户恢复、原叶密钥保持；补齐新身份旧重试失效、活动 daemon 下冲突命令／第二 daemon 的退出 78 和只读放行、账户故障下匹配快照部署及切换后的 force 拒绝。复用既有 fixture／HTTP adapter，没有新 Mock 框架。
- 全量普通测试通过（Manager 107.163s），vet、格式／差异检查、原生 Manager 构建通过；CGO 关闭时 linux/amd64、linux/arm64、linux/arm/v7 的 Manager、独立 fixture 和 Manager 测试程序全部交叉编译成功。合并后另跑公开入口定向回归通过（Manager 10.431s）。
- 默认配置全量 `go test -race -count=1 -timeout=600s ./...` 通过，退出 0（Manager 517.142s、CLI 64.019s）；使用指定 llvm-mingw CC、CGO_ENABLED=1、未设置 GORACE，没有调整退出等待。没有运行 Docker、WSL、Linux 产物或真实 CA；官方 CLI 的独立 HTTPS 探测继续归属前述原票，不作为本票组合成功的替代证据。最终独立 Standards／Spec 评审由 parent 另行完成，07 和整体规格保持 claimed。

## 第一次评审修复交付：完整 race 未通过（历史记录）

同一冻结点 `ec7fe5552ee4a32ae690e6e39fb72d41cf2fcd10` 的独立 Standards／Spec 报告分别保存在[最终评审](final-review.md)。Standards 无实质发现；Spec 两项 P2 已由同一名全新实现代理修复，公开回归分别实际 RED→GREEN，既有使用记录与已启动子进程的保守保护仍有独立控制用例。

产品提交 `f08774c27177befc15f3ed51178cb0d54d4088ce` 与合并归档文档后的 `a830c7beae41122809b491d06df74c9d8aafe759` 具有相同产品／测试内容。后者全量普通通过（Manager 104.670s、CLI 61.754s），vet、定向账户 race（102.543s）、Windows 原生构建及 linux/amd64、linux/arm64、linux/arm/v7 的 Manager／Manager 测试程序交叉编译通过。交付 `965e7fcab7cf2c4df948aa2b165a13646c1b550c` 仅再新增修复证据 Markdown；新合并代理检查内容适用性后合入，集成根的 P2 与保护用例另行通过（4.703s）。完整命令见[修复记录](review-fixes.md)。

同一修复版本的默认全量 `go test -race -count=1 -timeout=900s ./...` 实际失败，Manager 533.238s，唯一报告为 `reconcile_test.go:71: deployment did not converge`。定向 race 在修复分支及未改动的冻结评审点 `ec7fe555` 均复现；没有数据竞争诊断，也没有跳过用例、延长其十秒等待或修改协调产品逻辑。该阶段只证明失败先于两项账户修复，原因当时仍在诊断，因此保持 07／规格 claimed；后续定位和最终通过见下节。

## 最终关闭与验证适用性

前基线 `1d20a61` 与 `965e7fc` 的受控对照证明失败来自既有测试要求两轮启动部署的假设，而不是部署缺失。小范围修正仅更新 HTTP listener／成功部署就绪等待，保留原事件风暴、串行和取消断言；详细过程见[就绪修正记录](reconcile-readiness.md)，不将受控副本的诊断插桩冒充产品或已提交测试机制。

最终验证源码为 `8d749a647784398ea0ad137dbedf19cd6c77ae2b`，Go 1.27.1 Windows/amd64；普通及交叉编译使用 CGO=0，race 使用既有校验过的 llvm-mingw、CGO=1、未设置 GORACE：

| 检查 | 最终实际结果 |
| --- | --- |
| 修正后事件用例五次普通／五次 race | 全部通过；Manager 2.345s／11.299s |
| 外部受控 Watch-first／startup-first，普通和 race 各三次 | 十二个独立进程全部通过；每次关闭后 inflight=0、maximum=1 |
| `go test -count=1 -timeout=600s ./...` | 全量通过，退出 0；Manager 99.346s、CLI 61.452s |
| `go vet ./...` | 通过 |
| `go test -race -count=1 -timeout=900s ./...` | 全量通过，退出 0；Manager 527.449s、CLI 64.762s，未报告数据竞争 |
| CGO=0，Linux amd64／arm64／arm GOARM=7 的 Manager 测试程序 | 编译通过，未执行 |
| Windows 原生及三架构产品构建 | 复用同一 P2 产品源码的既有通过证据；之后唯一可执行代码变更为事件测试，没有重复产品构建 |
| 最终集成根的事件回归 | 新合并代理另行通过，0.634s，CGO=0 |
| 全部受管 Go 文件的 gofmt、`go mod verify`、diff 校验 | 集成根通过 |

交付 `296b228b43fe35a529a4cc88c67a0fd0da215734` 已由全新合并代理独立核对并快进合入，验证点之后仅证据 Markdown 变化；整棵 tree 不相同，不以 tree 相同作为复用理由。最后关闭文档也不改可执行源码或测试。

七票与整体规格已 resolved，58 条故事逐项覆盖；八个实现工作树逐一通过注册路径、干净状态、HEAD 已集成和 Windows 绝对路径边界检查后，使用 Git 无 force 清理，分支与提交保留。交接收据八份、线程账本 57 个条目且零警告；账本不冒充实时线程状态。原始十六份诊断日志和最终完整 race 输出已复制到集成工作区忽略目录并逐文件 SHA256 校验，清理工作树没有删除这些本地记录。

真实 Linux 本地文件系统／flock／硬死／断电、Linux 官方 CLI 对真实测试 CA 的签发／恢复、三架构镜像、Docker Engine／挂载部署和 s6 生命周期仍未执行；没有 Docker／WSL、真实签发、远程 Git、发布或工作流操作。本次关闭只涵盖已授权的代码、文档、模拟／原生 Windows 验证和独立评审。
