# 13: 完成操作文档及五类生产使用场景验收

Type: task
Status: resolved
Blocked by: 08, 09, 10, 12

**What to build:** 用户能够按完整中文文档完成初始化、长期运行、手动管理、故障恢复、备份与升级，并依据真实验收记录判断系统可用范围。

**规格关联：** 用户故事 63、69、70；最终核对全部 70 条用户故事及规格约定。

**编码要求：** 编码时尽量优先采用 mattpocock-skills:codebase-design 的设计原则，方便后续代码维护。示例和验收复用真实 CLI/Manager Interface，验证用户可见行为；不为通过验收新增透传层或另写一套业务流程，评审复杂性是否集中在其所属 Module。

## Acceptance criteria

- [x] 提供完整中文操作文档、完整配置及环境模板、Compose、Nginx/HAProxy/自定义命令和多证书多目标示例；示例与当前真实命令和配置一致，无真实秘密。
- [x] 文档覆盖默认 once、issue/renew/deploy、no-deploy、名称筛选、status、validate、daemon、Cron/时区、Provider 文件型凭据、force 范围、数据复用、日志、安全、排障及备份恢复升级。
- [ ] 验收 A：validate、issue --no-deploy 后启动 daemon，复用账户和证书，不重复签发，按计划检查并部署。
- [ ] 验收 B：直接 daemon 自动初始化缺失证书并长期运行，同时复用已有材料。
- [ ] 验收 C：daemon 与手动 once、renew、deploy --force、status 同时使用，不重复签发，不破坏文件和状态。
- [ ] 验收 D：新增匹配 Label 的业务容器取得已有证书及目标命令，不产生 ACME 签发。
- [ ] 验收 E：Cron 保留官方续期判断，有更新再导出和部署，单个部署失败只独立重试部署。
- [x] 安全说明包含 Docker Socket 等同宿主机高权限、只读挂载不限制 Docker API 写操作、配置和容器信任前提、Staging 隔离、日志访问及保留策略。
- [x] 明确固定目录和远端多文件非事务、单文件 bind mount、Exec 超时不保证杀死远端进程、网络文件系统锁不保证等限制；首次启动缺证书的业务应先预申请。
- [x] 提供 Linux flock、s6 信号/监督、挂载权限、真实 Docker 及三架构运行的可执行验收步骤；不能用 HTTP mock 或交叉编译代替实际通过。
- [x] 复核全部用户故事均有实现和测试归属，按已实现、实际执行通过、失败及未执行分别报告；发现问题归属到现有负责票据，不无故扩大范围。

## 执行约束

当前 Windows 不执行 Docker 或 WSL；无法完成的真实 Linux 验收保持未执行并明确交接，不假装完成。所有验收优先本地 mock/Pebble，真实 DNS 仅显式配置 Staging，不进行生产 ACME 压测或自动发布。

## Answer

按上述执行约束完成**文档/示例/公开接口回归/验收步骤与报告**范围。实现提交
`541f94a`，通过 `51840dc` 合入最新集成 `2f93a09`；合并仅新增原研究的
四行补充，无生产实现变化，不重复核心 228.458s race 或 39 APK 下载。
上方 A–E 真实运行验收继续未勾选，resolved 不表示这些步骤通过。
全规格保持 claimed，交由父任务最终规范/规格评审。

### 交付

- 根中文 README 覆盖全部 CLI、严格配置/优先级、Provider 文件型凭据、
  Cron/时区/启动策略/官方续期、持久数据/恢复/备份升级、日志重载、
  Docker Socket/TLS/信任、权限及已知非事务/锁/Exec 限制。
- 完整双证书多目标配置、最小无 Docker 配置、业务 overlay 对应配置、
  文件型凭据配置均使用 Staging，环境模板不含真实秘密。
- Nginx/HAProxy 固定三架构摘要，复用已有完整 research/examples.md，
  不重复研究；先预申请再 bootstrap 独立业务目录，HAProxy 首次与后续
  PEM 保持 0600/99:99；真实配置检查后才 reload。自定义脚本明确要求
  用户自己的镜像/应用支持，不虚构官方辅助程序。
- `docs/acceptance.md` 提供 A–E、Linux flock、s6/信号、权限/挂载、
  三架构及实际恢复操作，复用 11 的离线脚本；记录真实 ACME 订单审计
  的证据要求，不用日志缺失来证明零重复签发。
- `acceptance-matrix.md` 逐条对应 70 故事的负责票据、制品、测试和边界；
  `delivery-report.md` 与中央 validation 分开记录已实现、fixture/static
  已过、历史失败修复和未执行。修正三份旧文档中过时的后续票据说明。

### 实际检查

- 新 `TestPublishedExamplesUsePublicConfigurationAndCLI` 先因原示例生产
  Server/新示例缺失而红，修正后通过。复用公开 config.Load、cli.Execute，
  验证四 YAML、Staging、HAProxy 所有权、validate 无持久化副作用、
  text/json 按名称 status、合成秘密不进入输出。
- `TestPublishedServiceMountsMatchConfiguredDeployments` 检查固定 digest、
  Label、可写目录与应用证书路径匹配；不声称应用配置解析或运行通过。
- 最后 `go test -count=1 -timeout 60s ./tests/acceptance ./tests/image
  ./internal/config` 通过（0.481s / 0.296s / 0.669s）。
- `go test -race -count=1 -timeout 120s ./tests/acceptance` 通过（2.605s）。
  使用已核验的外部 LLVM-MinGW Clang，仅进程 CGO/CC/PATH，finally 恢复，
  不改 GORACE。验收包 vet、gofmt、diff 及本地文档链接检查通过。
- 矩阵恰含 1–70 各一次。root 图 generation 2026-11-30T12:00:15Z，
  29 个相关既有测试路径 coverage 无已记录缺口；分支新增制品用直接
  源文件及实际测试验证，不作图完整性声明。

### 未执行与交接

没有运行 Docker、WSL、Linux 二进制、Make POSIX recipes、真实 ACME、
DNS、远程 Workflow、发布、push 或 PR。真实 A–E、Linux flock/信号/s6、
挂载/应用权限/TLS/reload、三架构启动及真实备份恢复升级保持未执行；
Go fixture/HTTP SDK 测试和交叉编译不能代替它们。新制品与测试未增加生产
Go、模块依赖或新业务 Seam。完整细节及后续命令见根 README、
`docs/acceptance.md`、矩阵和交付报告。
