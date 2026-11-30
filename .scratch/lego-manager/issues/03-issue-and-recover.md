# 03: 单次申请证书并安全导出，支持已有数据恢复

Type: task
Status: resolved
Blocked by: 01

**What to build:** issue --no-deploy 能为缺失的受管证书申请并导出标准证书文件；已有符合配置的有效材料直接复用，缺少 Hook 元数据或标准输出时自动恢复。

**规格关联：** 用户故事 2、8、11、16–18、20、40–51。

**编码要求：** 编码时尽量优先采用 mattpocock-skills:codebase-design 的设计原则，方便后续代码维护。证书 Module 和 Lego Module 分别隐藏材料验证恢复与官方进程交互，提供小 Interface；接受依赖、复用真实子进程与测试进程 Seam，通过 CLI/Manager 验证结果，不为每个文件增加透传 Interface。

## Acceptance criteria

- [x] 支持名称筛选、多受管证书、多域名和泛域名，按各证书的 Provider、Server、Key Type、邮箱及凭据构造独立任务环境。
- [x] 核实所选官方 Lego 版本，以 exec.CommandContext 和 argv 调用；显式设置证书名称，普通 run 保留官方判断，不 Fork、引入签发 Library 或根据日志猜测签发结果。
- [x] 按受管证书及 ACME Server 身份隔离原生账户和证书数据；符合配置的已有材料不会重复申请，数据可跨进程及容器实例复用。
- [x] Hook 使用已核实的官方环境变量，验证输入路径属于当前合法原生目录；仅原子生成元数据和变化提示，不部署、不重新获取父进程证书锁。
- [x] 验证 SAN、有效期、Key Type、链顺序、链去重和私钥匹配，输出叶证书、签发者链、完整链、私钥及完整链加私钥组合，记录内容指纹。
- [x] 使用固定标准目录，不引入历史版本目录或链接切换；临时位置完整生成后，在证书锁内逐文件原子替换。私钥及组合默认 0600，普通证书默认 0644。
- [x] 使用跨进程 flock 和安全 JSON 写入，处理 fsync、原子替换、权限及临时文件清理；锁文件不删除。仅保留一份有效恢复备份，不构成历史版本功能。
- [x] 元数据缺失或损坏时先检查原生材料与恢复副本；发布失败、签发失败或 Hook 异常不得删除原有有效材料，也不得直接强制重新签发。
- [x] stdout/stderr 实时并发消费、输出有界且继续排空；进程退出码、超时、取消和子进程清理可验证，不将 stderr 一律视为错误。
- [x] no-deploy 和 docker.enabled=false 均完全跳过 Docker 初始化与访问；错误在选中证书间隔离。
- [x] 通过测试进程、证书 fixture 和临时文件验证申请、重复调用、已有数据复用、Hook 缺失、损坏恢复、发布中断、取消及凭据保护；提供初始化和父目录挂载说明，明确跨文件非事务限制。

## 执行约束

当前 Windows 不执行 Docker 或 WSL；使用本地测试进程与材料 fixture，不自动向生产 ACME 签发。Linux flock 行为提供后续真实验证步骤。

## Answer

2026-11-30，实施提交 `1240291`；worker 已通过 `368545a` 合并集成分支至
`851d786`，保留其他票据及构建研究内容。仅实施 03，没有续期/status、部署、
daemon 或最终退出码策略。

实现位于 `internal/lego`、`internal/certificate`、`internal/manager` 及
`internal/cli/cli.go`。Lego 使用 `exec.CommandContext`、独立 argv 和已核实的
v5.8.2 参数。Server URL 的 SHA-256 与 Key Type 构成原生隔离身份；继承和
配置中的 `LEGO_*`、`MANAGER_*` 控制变量均被过滤，再注入 Manager 身份。
Provider 配置覆盖环境值，包括 Windows 环境变量名大小写不同的情况。

材料验证覆盖精确 SAN、额外非 DNS SAN、时间、ECDSA/RSA Key Type、私钥匹配、
链签名、顺序及去重。只有完成结构与私钥验证后才会返回 `ErrPolicy`，防止
配置变化掩盖原生材料损坏。标准五文件逐文件原子发布，版本化元数据最后写入；
一份 0600 恢复 PEM 在发布失败时保留有效材料并尝试回滚。

Hook 在父进程持锁期间也能完成，仅校验官方变量和当前原生路径并原子写入
带内容指纹的 `hook.json`。issue 业务错误只在 CLI 任务边界经注入的 Zap 记录；
返回的安全错误保留 `Unwrap`，Execute 的通用打印不会暴露原始凭据路径。
Hook 的返回错误也使用相同安全包装。既有 LineWriter 保持不变，尊重
`logging.command_output`；更广泛流式 PEM/截断脱敏仍由 10 处理。

### 验证证据

- `go test ./... -count=1`、`go vet ./...`、`go mod verify` 和
  `git diff --check` 在合并集成后通过。
- 真实独立测试进程验证参数和环境、无资源 JSON/Hook 的有效材料复用、跨进程
  重用、Hook 回调不重锁、非零退出后恢复、标准目录损坏后恢复、失败证书隔离、
  名称筛选及 Server/Key Type/SAN 变化不误用旧快照。
- 测试覆盖双流大量输出继续排空且有界、stderr 不等于失败、关闭命令输出、
  Docker 启用但 no-deploy、取消/超时杀死后代后释锁、原始错误脱敏且 cause
  可用、未知状态 schema 拒绝覆盖、EC256/EC384/RSA2048 及无效材料拒绝。
- 观察到并修复三个 red-green 回归：原生文件不完整时重复申请；SAN 不符先于
  私钥验证而绕过损坏检查；Windows 大小写不同的环境凭据覆盖配置。
  CLI 原始错误路径泄露也经 red-green 回归验证。
- Linux amd64、arm64、arm/v7 的 `CGO_ENABLED=0 go build ./...` 通过。
  默认 `go test -race ./...` 因 cgo 禁用不能运行；显式启用 cgo 后准确失败为
  `cgo: C compiler "gcc" not found: exec: "gcc": executable file not found in %PATH%`。
- 图项目为根工作区 `E-lego-docker`，generation `2026-11-30T08:15:04Z`；
  共享配置/日志/存储路径覆盖无已记录缺口。worker 新路径尚未进入该索引，
  已直接读取实现并以测试/编译验证，不宣称图已覆盖新实现。

### 04/05 可复用接口

- `manager.New(*config.Config, *zap.Logger) *Manager` 接受有效配置与注入日志。
  `Issue(ctx, name) error` 自持证书锁、空名称选择全部、汇总失败。
- `(*Manager).Snapshot(ctx, name) (*certificate.Snapshot, error)` 自持证书锁恢复
  当前配置的有效快照，返回独立字节缓冲，可释放锁后用于部署。
- `lego.NativePath(dataDirectory, policy)` 是统一原生身份；`lego.Run(ctx,
  binary, dataDirectory, policy, logger)` 只负责官方进程、环境、流与清理，
  不自行获取证书锁或发布材料。
- `certificate.NewStore(root, policy)`、`Store.Recover(nativeDirectory, now)`、
  `Store.Publish(snapshot, now)` 由调用者持有同一证书锁。Publish 只接收已验证
  Snapshot；`certificate.ReadNative`/`Parse` 负责材料验证。
- Snapshot 的 `Metadata` 含 schema/name/server/domains/key_type/时间、
  `Fingerprint` 与逐文件 SHA-256；`Files` 为五个标准文件的字节。
  `ErrPolicy` 与 `ErrSchema` 保留 `errors.Is` 语义。

初始化、持久化、父目录挂载、跨文件非事务限制及上述 API 契约见
[issuance.md](../../../docs/issuance.md)。未执行 Docker、WSL、生产 ACME、
Linux 运行或 Linux 权限/flock/fsync 验收；交叉编译不代表这些验收。
Lego Hook 的空白分词使 Manager 可执行文件路径暂不支持空白字符。

### 后续集成验证

2026-11-30 使用校验过的工作区外便携 Clang 补齐 Windows race 条件。
修正取消/超时测试将一秒测试预算带入后续正常签发的问题后，定向回归与
全项目 `go test -race -count=1 -timeout 180s ./...` 通过。
编译器来源、校验及仍未执行的 Linux 验收见 [validation.md](../validation.md)。
