# 07: 使用示例、恢复指引与整体验收

**What to build:** 用户能够根据完整示例配置多 CA 和 EAB，理解共享账户的备份、切换与恢复方式，并获得整个功能的可复核验收记录。

Blocked by: 03, 04, 05, 06

Type: task

Status: resolved

Spec: [具名多 CA 配置与共享 ACME 账户](../spec.md)

User stories: 54–58; integration coverage: 1–53.

## Acceptance criteria

- [x] 提供完整新配置和环境变量／Secret 文件示例，展示显式 CA、未指定时使用第一项、多证书共享账户、独立 DNS 凭据及 key_type／renew_days 覆盖；不把真实凭据写入仓库或镜像。
- [x] 文档明确名称、完整地址和邮箱的身份作用，顺序调整、EAB 更新、重启生效及旧配置不兼容的行为；不把固定邮箱当作所有 CA 接受注册的保证。
- [x] 提供共享账户与证书材料的备份恢复指引，以及账户损坏、配置冲突和 CA 切换失败时的排查操作，不建议删除有效材料来绕过问题。
- [x] 示例通过公开配置／CLI 验证，现有示例、可执行 fixture 及验收入口均与新模型一致；不为文档另造一套业务逻辑或测试框架。
- [x] 对完整规格 58 条用户故事建立实现与测试归属记录，能够追溯各票的局部证据；此票不替代 01–06 随行为交付的测试。
- [x] 验证 EAB 与共享账户共同使用、EAB 更新后复用、账户恢复与 EAB 来源组合、身份切换后旧任务失效，以及跨进程冲突保护下的部署／只读行为。
- [x] 保留默认 once、no-deploy 无 Docker 初始化、官方续期、Hook 恢复、部署幂等与独立重试、日志刷新／脱敏和未知状态模式的既有保证。
- [x] 按变更执行格式检查、vet、普通与 race 测试、构建及 linux/amd64、linux/arm64、linux/arm/v7 交叉编译；记录命令、代码版本、环境与实际结果，复用旧验证时说明适用依据。
- [x] 真实 Linux、本地文件系统、官方 Lego 与测试 CA、镜像和 s6 验证分别记录通过、失败、编译检查或未执行；当前 Windows 不运行任何 Docker 命令／Docker daemon 操作、WSL 或真实签发，不自动触发生产 CA、发布或工作流。
- [x] 对同一基线与集成提交完成独立 Standards／Spec 代码审查并处理发现；Standards 显式评估 codebase-design 维护性，Spec 逐项检查需求、遗漏与越界，分别保存结论和验证证据。

## Maintainability and review

- [x] 以实际调用和修改成本检查小 Interface 是否隐藏账户、凭据、来源匹配及锁的复杂度；规则应集中维护，调用方不应重复推断账户身份。
- [x] 复用现有公开 CLI／Manager Seam 和真实进程／HTTP Adapter；新增抽象通过 deletion test，必要抽象不以代码行数或 Module 数量作为替代证明。
- [x] 审查遵循仓库编码标准与协作流程，记录具体 Module／Interface、影响的调用方、问题或无实质发现；代码格式和机械验收由工具检查，设计判断与 Spec 结论保持可归因。

## Verification

直接依赖 03、04、05、06；01 和 02 已被这些依赖覆盖，不增加冗余直接阻塞。验收可复用各票已验证且内容／环境仍适用的证据，组合行为必须单独证明。报告中的未执行项保持未执行，不能因文档完成而标为通过。

## Comments

2026-12-01：07 implementer 在 `E:/lego-ca-worktrees/07`／`ca/07-examples-and-acceptance` 认领；HEAD 为集成基线 `8c68c88d8888fc38ccba3c3362ea48499a31eea2`，工作树干净，祖先检查通过。按已授权的公开 CLI／Manager、真实子进程和 Docker HTTP fixture Seam 验收；不运行 Docker、WSL、Linux 产物或真实 CA。实现完成后仍保留 claimed，最终独立 Standards／Spec 审查由 parent 完成。

2026-12-01：整体验收前发现独立镜像 fixture 的账户格式尚未跟进共享账户。`tests/image/fixture/main.go` 的 `issueOffline` 只写 `accounts/offline.json`，内容为 `{"offline":true}`，没有原生账户身份、注册信息或账户私钥。现有测试直接调用该 helper 并检查占位文件保留，没有经过 Manager 的账户预检，因此不能证明首次运行后的账户复用。此为源码核对发现，尚未运行 Linux 验收。

本票需要先通过同一独立 fixture 和公开 CLI／Manager 入口复现首次运行后再次检查的失败，再更新 fixture 的固定 Lego v5 原生账户结构并验证复用。保留镜像 fixture 与主 Manager fixture 的独立性，不以仅更新占位 JSON 或重复私有路径计算代替行为证明；Windows 可执行的回归与尚未执行的 Linux／s6 验收分别记录。

## Answer

以下保留 2026-12-01 implementer 交付时的证据；当时本票为 `claimed`，独立 Standards／Spec 审查和 maintainability 判断留给 parent，不把实现者自检计作独立评审。最终关闭记录附后。

### 版本与范围

- 工作树 `E:/lego-ca-worktrees/07`，分支 `ca/07-examples-and-acceptance`；起点 `8c68c88d8888fc38ccba3c3362ea48499a31eea2`，tree `01aacfb01c9923d9fa7df560a6416ba706550937`。
- 代码／示例／文档实现提交 `736fc83`；已合入最新 integration `b28b104`，合并提交 `767b51e12646fed3d7db419f99e5c9b517d27658`，tree `c11eda6b0a91f1d62d756727d1ebeb558fa2ebad`。这次合并只新增中央验证文档的 05 证据，Go、fixture、示例和 Linux 脚本与完成全量检查的内容相同；合并后另跑公开入口定向回归。其后交付记录只改 Markdown。
- 修改仅涉及示例、文档、测试及独立 image fixture；没有产品实现、依赖、协议或新的 Mock 框架。Manager 组合复用现有 `FIXTURE_*` 自进程模式、CLI 子进程、fake clock 和 Docker HTTP adapter。

### 独立 image fixture：实际 RED → GREEN

先将旧 helper 测试改为 `TestOfflineFixtureManagerAccountReuse`：原生编译 `tests/image/fixture` 为真正的 `fixture-lego.exe`，以 `config.Load`／`manager.New`／`Issue`／两次 `Once` 公开入口执行，账户文件从真实子进程生成。不调用主 Manager fixture，也不复制产品的私有身份计算。

实际执行 `go test -count=1 -run '^TestOfflineFixtureManagerAccountReuse$' ./tests/image/fixture`：

- RED：2.613s，首次 Issue 发布后第一次 Once 被账户预检拒绝，错误包含 `shared account private key is unavailable; restore its original backup or explicitly select a new CA identity` 和缺少原生 `<account-id>.key`。旧占位 JSON 测试无法发现这个问题。
- 修正：独立 fixture 按收到的 `--account-id`／`--server`／`--email` 写入固定 Lego v5 的 `accounts/<server-host>/<id>/account.json` 与 `<id>.key`，JSON 使用 `id`、`email`、`server`、`registration.accountURL`；账户与叶密钥分别生成。已有账户保留，普通再次检查不重签叶证书；Windows 分派仅去掉 `.exe` 扩展名。
- GREEN：同一命令 2.767s 通过；公开回归断言实际 v5 身份、原账户 JSON／密钥字节不变，以及三轮真实 child 调用。Linux checksum 脚本同步到共享账户和保护记录路径，期望两次原生检查；该 shell 脚本只修改和审阅，没有执行。

### 组合与文档证据

- `TestSharedEABAccountAcrossCertificatesRotationAndRecovery` 对值、文件、混合和反向混合四种来源分别执行两证书签发、正常检查、EAB 轮换和原账户 JSON 丢失后的官方恢复入口。断言恰好一次注册、一次恢复、共享原账户密钥、证书私钥彼此独立且轮换／恢复不变；检查各证书自己的 DNS Token、EC256／EC384、Cron 和续期阈值。
- `TestSharedEABIdentityInvalidatesRetriesAndConflictingProcesses` 先生成旧身份的 transient retry，再以新邮箱查看状态，断言旧重试不再适用且只读不写业务状态；真实 daemon 运行时，冲突 issue／once／renew／force deploy／第二 daemon 全部返回 78，status／validate 成功且无新增 Lego 调用。
- `TestSharedEABSnapshotsDeployDespiteAccountFaultAndRefuseChangedCA` 在共享 EAB 原密钥丢失后，Once 安全失败、两证书匹配快照仍能经真实 HTTP adapter 部署；切换身份后的 force deploy 在任何目标请求前拒绝。
- 定向首次运行曾因主 fixture 固定期望同一个 DNS Token 而退出 23；随后 daemon readiness 曾因测试配置只开 error 日志而等待超时。均为测试接线问题，分别扩展现有 `FIXTURE_EXPECT_*` 参数和开启该用例 info 日志后，组合通过；没有绕过生产客户端或放宽产品校验。
- `TestPublishedCAExamplesValidateWithoutSideEffects` 经公开 CLI 校验完整配置、既有业务配置和 EAB 配置，证明无需 Lego／Docker、不创建受管数据、不输出合成凭据；配置断言保留原示例部署契约并验证显式／隐式共享账户与独立策略。
- `docs/ca-profiles.md`、README 数据表、`.env.example`、两个完整配置及 `docs/acceptance.md` 覆盖身份三要素、重排、轮换、重启、迁移不兼容、Secret 只读挂载、完整备份、故障恢复和切换排查；不保证机构接受示例邮箱。完整 58 条故事归属见 [验收矩阵](../acceptance-matrix.md)。

### 命令、环境与结果

所有 shell 均经 `rtk proxy pwsh.exe -NoProfile -Command`。环境为 Windows amd64、Go `go1.27.1 windows/amd64`。原生测试使用 Windows 文件系统、真实本机子进程和本机 HTTP fixture；没有运行 Linux 产物。

| 检查 | 实际结果 |
| --- | --- |
| `gofmt -l` 本票 Go 文件、`git diff --check` | 通过，无未格式化文件或差异空白错误 |
| 矩阵测试名与四个包的 `go test -list .` 逐项比较 | 43 个精确测试名全部存在，退出 0 |
| `go vet ./...` | 通过，另单独确认退出码 0 |
| `go test -count=1 -timeout=300s ./...` | 全量通过；CLI 61.680s、Manager 107.163s、独立 fixture 3.758s，其他包通过／无测试 |
| `go test -race -count=1 -timeout=600s ./...` | 全量通过，退出 0；Manager 517.142s、CLI 64.019s、独立 fixture 4.490s，其他包通过／无测试 |
| 原生 `go build -o build-output/ca07/manager-windows-amd64.exe ./cmd/manager` | 通过；初次将入口误写为不存在的 `./cmd/lego-manager`，构建失败，纠正到实际入口后通过；不把初次命令组的退出 1 计为成功 |
| `CGO_ENABLED=0`，`GOOS=linux`，`GOARCH=amd64/arm64/arm`（arm 的 `GOARM=7`），分别 `go build` Manager、独立 fixture 和 `go test -c ./internal/manager` | 三种架构全部编译成功，产物位于忽略的 `build-output/ca07/`；没有执行 |
| 合并后 `go test -count=1 -timeout=180s -run 'TestSharedEAB\|TestPublishedCAExamples\|TestEABExample\|TestOriginalExample\|TestOfflineFixture\|TestPolicyOwnershipCLIConflicts' ./internal/manager ./internal/config ./internal/cli ./tests/image/fixture` | 通过：Manager 10.431s、config 0.505s、CLI 0.231s、独立 fixture 3.104s |

Race 使用 `CGO_ENABLED=1`，`CC=E:/lego-native-tools/extracted/llvm-mingw-20261117-ucrt-x86_64/bin/x86_64-w64-mingw32-clang.exe`，将其 `bin` 加入 PATH，并移除 `GORACE`，使用默认配置，没有缩短退出等待或掩盖报告。

全量普通测试保留默认 once、no-deploy、官方参数／ARI、Hook 恢复、部署幂等、独立重试、日志刷新／脱敏和未知 schema 拒绝的既有回归。图证据使用 `E-lego-docker` generation `2026-11-30T17:40:54Z`、Tier 2，并对证据路径检查覆盖；图根为 integration，不将它冒充 worker 新代码索引，新文件和 worker 差异直接读源核对。

### 尚未执行

真实 Linux 本地文件系统与 flock／硬死／断电演练、Linux 官方 Lego 与真实测试 CA 的注册／EAB／恢复／签发、三架构镜像构建、s6 生命周期、Docker Engine／真实挂载部署均未执行；本票没有任何 Docker 命令／daemon 操作、WSL、真实签发、远程 Git、发布或工作流触发。中央验证已有本机官方 CLI 合成 HTTPS 探测归属原票，不当作本票真实 CA 通过。独立审查在上述 implementer 交付时尚未进行，完成情况见下节。

### Parent 最终关闭

2026-12-01：07 与整体规格关闭。独立 Standards／Spec 使用相同基线 `1d20a61ae8fcc0abf8ec33383e28bb7171a779d7` 和冻结点 `ec7fe5552ee4a32ae690e6e39fb72d41cf2fcd10`，分别保存[原始结论及处理](../final-review.md)。Standards 明确检查深 Module、小 Interface、集中身份／来源规则、真实 Seam 和调用成本，无实质发现；Spec 两项 P2 由同一名全新实现代理实际 RED→GREEN，两个修复均独立合并核对。

后续完整 race 的启动等待失败经真实前基线受控对照定位为既有测试的重复部署计数假设；修正只涉及测试就绪条件，保留 3,000 事件风暴、单任务并发和 active／queued 取消断言。五次普通、五次 race、十二次外部受控顺序证明均通过。最终可执行源码 `8d749a647784398ea0ad137dbedf19cd6c77ae2b` 的全量普通（Manager 99.346s、CLI 61.452s）、vet 和默认全量 race（Manager 527.449s、CLI 64.762s）通过；变更的测试程序完成三架构交叉编译。具体命令、此前失败与适用范围见[就绪修正证据](../reconcile-readiness.md)和[中央验证](../validation.md)。

全新合并代理 Popper 将交付 `296b228b43fe35a529a4cc88c67a0fd0da215734` 快进合入，证明验证点之后仅证据 Markdown 变化；集成根另跑事件回归通过（0.634s），格式、模块和 diff 校验通过。八个临时实现工作树在干净状态、注册路径、已合并祖先和 Windows 绝对路径边界检查后由 Git 无 force 清理，分支与提交保留。以上关闭不改变本节列出的真实 CA／Linux／Docker／s6 未执行边界。
