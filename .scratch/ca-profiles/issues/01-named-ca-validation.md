# 01: 具名 CA 选择与只读配置校验

**What to build:** 用户通过新配置声明有序 CA 列表，显式选择或使用当前第一项作为默认 CA，并通过公开 validate 命令获得安全、无副作用的校验结果。

Blocked by: None (can start immediately)

Type: task

Status: resolved

Spec: [具名多 CA 配置与共享 ACME 账户](../spec.md)

User stories: 1–6, 8–11, 19, 43, 53; cross-cutting: 56–58.

## Acceptance criteria

- [x] 支持非空、有序的 defaults.cas，包含安全且唯一的名称、有效 ACME Directory URL、必填账户邮箱及 EAB 配置结构；证书通过 ca 引用整项配置。
- [x] 未填写 ca 时每次加载选择当前第一项；调整顺序只影响隐式选择，不持久化首次默认绑定，不按域名自动路由。
- [x] 空列表、重复名称、未知引用、无效地址或邮箱、未知字段及旧服务地址／邮箱配置形式均明确报错；不增加独立账户注册地址或证书级邮箱／EAB 覆盖。
- [x] DNS Provider、DNS 凭据、密钥类型和续期阈值保留全局默认与证书级覆盖，显式零值有效；域名、Cron 和部署规则继续属于证书，其余配置优先级保持不变。
- [x] 将 CA 名称、完整 Directory URL 和邮箱解析为统一账户身份；同主机不同路径以及同地址不同名称保持可区分，凭据值、凭据文件路径与证书密钥类型不进入账户身份。
- [x] 公开 validate 命令可验证不需要 EAB 的完整多 CA 配置，输出安全信息且不联系 CA、不注册账户、不初始化 Docker、不修改受管数据。
- [x] 解析保留 EAB 字段，完整凭据来源校验及签发接入由 03 交付；分阶段集成不得静默忽略启用的 EAB 而按非 EAB 方式发起操作。
- [x] 通过公开配置／CLI 入口覆盖显式与默认选择、重排、SAN 集合、错误配置、继承、环境展开、只读性与安全退出码；同步更新本次改动影响的现有基础 fixture 和配置示例。

## Maintainability and review

- [x] 按 codebase-design 将 CA 选择、继承及身份构造集中在深 Module 中，向调用方提供小且一致的 Interface，避免各命令自行组合字符串或重复合并配置。
- [x] 复用既有配置解析、错误链、日志脱敏及公开 CLI Seam；不为静态配置引入通用注册器、工厂或新的全局依赖。
- [x] 交付说明指出规则所属 Module、Interface 的只读与快照约定，以及可观察测试证据，供后续代码审查评估维护性。

## Verification

使用本地配置和临时目录验证，不进行 CA 注册或真实签发。记录实际命令、结果及环境；当前 Windows 禁止 Docker 和 WSL。此票的测试随行为交付，不留到 07 补齐。

## Answer

实现提交 `95d1f94`，工作分支 `ca/01-named-ca-validation`，工作树 `E:/lego-ca-worktrees/01`。已将当时最新集成分支 `276df0b` 合入，合并提交 `ba6a75d`；合并仅增加研究／验证文档，未改变已经通过普通全量测试的产品和测试代码。

随后按父线程要求合入更新的集成 tip `3ee4298`，合并提交 `c0aab6e`；仅新增一条研究记录，沿用以上相同产品／测试内容的既有验证，不重复运行已通过的测试。交接前 worker 无未提交内容；最终合并资格检查属于瞬时仓库状态证据，由指定 merger 在实际合并前再次确认。

规则归属 `internal/config` Module：`Load` 统一校验全部 CA、按当前顺序选择并合并证书策略，`Certificate.AccountIdentity()` 返回可比较的不可变值，提供 `Name()`、`Server()`、`Email()` 三个只读 accessor，包含完整 Directory URL。调用方为一次任务保留加载结果并按快照使用；修改公开 CA／证书字符串不会改变已构造身份。证书 `Email`／`Server` 仅保留派生值，YAML 输入已经拒绝。凭据与证书策略不参与身份，未新增注册器、工厂或依赖。后续 02 可直接消费该身份，03 可接入已声明的 EAB 字段；本票明确拒绝启用 EAB，不会降级为普通签发。

公开配置测试覆盖显式／隐式选择和重排、SAN、独立身份因素、非身份策略、加载快照、全部配置校验、旧字段拒绝、环境展开及凭据隔离、显式零续期阈值。公开 CLI `Execute(validate)` 测试配置两个 CA、两个证书及不存在的 Lego 程序，确认成功／失败退出码分别为 0／78；本地 HTTP fixture 对 CA 和 Docker 的请求计数始终为零，临时受管目录原内容保持不变且未增加文件，错误不输出敏感值。

实际环境为 Go `go1.27.1 windows/amd64`，普通测试 `CGO_ENABLED=0`。全部 shell 使用 `rtk proxy pwsh.exe -NoProfile -Command`：

- TDD RED：`go test ./internal/config -run TestNamedCASelectionFollowsCurrentOrder -count=1` 原实现报 `invalid configuration: unknown field or invalid value type`；实现后 GREEN。
- TDD RED：`go test ./internal/config -run TestEnabledEABFailsClosedEvenForUnusedCA -count=1` 原错误未包含明确 EAB 失败；结构和 fail-closed 校验后 GREEN。
- TDD RED：`go test ./internal/config -run TestAccountIdentityIsAnImmutableConfigurationSnapshot -count=1` 原编译错误 `certificate.AccountIdentity undefined`；只读值接口实现后 GREEN。
- `go test ./internal/config ./internal/cli -run 'TestNamedCA|TestAccountIdentity|TestEnabledEAB|TestValidateNamed' -count=1`：PASS。
- `go test ./internal/config ./internal/cli -count=1`：PASS，CLI 60.995s。
- `go test ./... -count=1`：PASS；CLI 61.527s，Manager 49.181s，所有已有包及验收／image 静态 fixture／agentops 通过。
- `go vet ./...`：PASS，已合入 `276df0b` 后执行。
- `go test ./internal/config -run TestNamedCAConfigurationRejectsInvalidProfilesAndRemovedForms -count=1` 和 `go test -race ./internal/config -run TestNamedCAConfigurationRejectsInvalidProfilesAndRemovedForms -count=1`：最后将 missing-list fixture 改为真正缺失列表后两者 PASS；这是测试覆盖修正，产品代码不变。
- `go test -race ./... -count=1`：PASS；CLI 64.765s、配置 2.847s、Manager 233.285s，其余所有包通过。使用进程级 `CGO_ENABLED=1`、`CC=E:/lego-native-tools/extracted/llvm-mingw-20261117-ucrt-x86_64/bin/x86_64-w64-mingw32-clang.exe`，并将该 bin 目录加入进程 PATH；未修改持久环境。首次包装命令因外层 PowerShell 展开变量而未启动 race，修正引用后重新执行，不能把首次失败计为通过。
- `git diff --check`：PASS。

图证据使用 Tier 2，项目 `E-lego-docker` 根为主工作树，generation `2026-11-30T14:58:11Z`；它不是此 worker 的源码快照。对依赖路径完成 coverage 检查并直接阅读 worker 源码，新增 `internal/config/ca_test.go` 的 missing 状态通过直接读取覆盖；未声称图完整性。

配置示例、README、config Module 文档、CLI／Manager 基础 YAML fixture 和 Linux 验收脚本内 YAML 已迁移。未执行 Docker 命令、Docker daemon、WSL、Linux 脚本、实际 CA 注册／签发或发布；HTTP fixture 和 image 静态测试不代替这些验收。完整 EAB 来源／文件校验、共享账户存储与恢复属于后续票。
