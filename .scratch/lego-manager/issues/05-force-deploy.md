# 05: 将已有证书强制部署到全部匹配容器

Type: task
Status: resolved
Blocked by: 03

**What to build:** deploy --force 使用已有有效证书快照，向全部匹配的运行容器复制文件并依次执行可信配置的命令；单个目标失败不阻断其他目标。

**规格关联：** 用户故事 6、24–29、52–54、58。

**编码要求：** 编码时尽量优先采用 mattpocock-skills:codebase-design 的设计原则，方便后续代码维护。部署 Module 的小 Interface 隐藏发现、复制、Exec、部分失败和记录提交；优先复用 02 中已有 Docker Adapter 和 HTTP 测试 Seam，接入真实依赖后重新验证，避免并列再建一套替身。

## Acceptance criteria

- [x] 接入真实项目模块和共享日志，复用 02 已完成研究及 Adapter 制品；仓库外 fixture 的既有通过结果不视为本次项目集成通过。
- [x] 使用官方 Docker Go SDK，保留 API 协商；Unix Socket、显式 host 和环境设置按配置规则使用，远程 TCP 必须验证 TLS，不盲目继承禁用协商的设置。
- [x] 每张证书支持多个部署目标；每个目标查询全部满足 AND Label 的运行容器，inspect ID 和 StartedAt，空匹配记录 pending，签发仍独立。
- [x] TAR 支持每文件路径、mode、uid、gid 及受限目录创建，避免复制选项覆盖文件所有者；检查祖先和最终目标类型，拒绝危险路径、符号链接及非普通目标，准确报告只读等失败。
- [x] 取得证书锁后获取同一持久化命名空间中的单个容器锁；不同证书和进程向同一容器更新文件及重载时保持串行，遵循统一锁顺序。
- [x] 全部文件复制成功才按 argv 顺序执行命令，支持 exec_user，不假设 Shell；前一命令失败立即停止本目标后续命令，继续处理其他目标和容器。
- [x] Exec 正确解复用非 TTY 输出，持续排空、有界记录并检查最终退出码；超时标记结果不确定，不声称远端进程已终止。
- [x] 只有复制和全部命令成功才提交该目标/容器的成功记录；其他结果独立保存尝试次数和脱敏错误，命令不调用 ACME。
- [x] HTTP/TLS/Exec mock 测试覆盖多目标多容器、空匹配、权限、非法路径、局部失败、命令停止、输出上限和取消；说明遵循 ADR-0001 的非事务复制及可信容器限制。

## 执行约束

当前 Windows 只用 HTTP 等 mock，不执行 Docker 命令、Docker daemon 操作或 WSL；真实容器复制与权限验证在 Linux 执行。

## Answer

实现位于 `internal/deploy`、`internal/manager/deploy.go`、
`internal/cli/deploy.go`，只对既有 CLI 注册、Manager 并发槽和 Docker List
做必要接入。复用真实 Docker SDK、Archive/Exec Adapter、共享日志和存储原语，
未新增依赖。已合并最新集成 `c6a9560`，保留 03 的测试预算修正。

公开入口为 `(*Manager).Deploy(ctx context.Context, name string, force bool) error`
和 CLI `deploy [--name NAME] [--force]`。空名称选择全部，未知名称先报错；
Docker 禁用或选中证书无部署目标时不初始化客户端。`issue` 完成申请轮后部署
已有有效快照，即使其他证书申请失败也继续，最后汇总失败；
`issue --no-deploy` 完全跳过 Docker。Deploy 自身不运行 Lego 或 ACME。

部署 Module 的 `Apply` 隐藏发现、逐容器锁、复制、Exec、局部失败和记录提交。
锁顺序为 Manager 并发槽 → 证书锁 → 单个容器锁；证书锁覆盖 Recover 到
部署状态提交，不递归调用自持锁的 Snapshot。跨进程共享数据目录时，同一容器
的复制与命令保持串行。全部文件复制成功后才按 argv 和 exec_user 执行命令，
非零退出立即停止本目标后续命令，其他目标和容器继续。

List 保留 AND Label 筛选、API 协商、运行状态及 ID/StartedAt 检查；
列表与每次 inspect 各有 API 超时，单个 inspect 失败返回带 InspectError
的部分结果及汇总错误，健康容器继续。复制保留逐文件 mode/uid/gid 和
祖先/最终路径预检；状态和顶层错误只保存安全类别，不保存原始 daemon 响应。
命令双流复用共享日志，每流每命令最多转发 64 KiB；超时/取消记录 uncertain，
不承诺远端进程终止。

证书锁下原子写入 0600 的 `state/<name>/deployments.json`，schema 为 1；
记录目标、容器 ID/StartedAt、内容/规则 SHA-256、结果、次数和时间。
规则指纹包含 labels、路径、mode/owner、完整 argv 和 exec_user，
内容指纹复用全部五个输出实际字节的聚合摘要。未知 schema、损坏或多余 JSON
在远端写入前拒绝；不静默重置。全部复制和命令成功后才记录 success。

### 验证证据

- TDD 经公开 Manager/CLI 与真实 SDK HTTP Seam 验证；先观察失败再修复：
  缺少 Deploy/CLI、旧 issue 拒绝、单容器 inspect 阻断健康容器、
  schema 0 被接受、缺少并发槽、inspect ID 不符及共享 API 超时误伤健康容器。
- 覆盖多目标多容器、pending、每文件权限所有者、TLS/API 协商、非法路径、
  只读及局部失败、无证书不申请、命令顺序/停止/exec_user、双流上限、
  输出开关、取消/超时、证书锁持续时间和跨进程容器串行。
- `go test ./... -count=1`、`go vet ./...` 和 `git diff --check` 通过。
  合并 `c6a9560` 后，使用已校验的便携 Clang、默认 GORACE，
  `go test -race -count=1 -timeout 180s ./...` 全部通过。
- `CGO_ENABLED=0` 的 Linux amd64、arm64、arm/v7 CLI 交叉编译通过。
- 根图项目 `E-lego-docker` generation `2026-11-30T08:58:14Z` 的共享路径
  覆盖无已记录缺口；worker 新路径未入根索引，已直接读取源码并测试，
  不宣称图已覆盖 worker 新实现。

### 限制与后续接口

本票仅做一轮部署；普通/force 当前均复制全部选中目标。06 可复用内容/规则
指纹和容器 StartedAt 实现强幂等与缓存；未实现 once、远端漂移或缓存跳过。
07 的 daemon/退避重试未实施。广泛命令流 PEM/截断脱敏仍由 10 负责。
遵循 ADR-0001：远端复制非事务，预检不能消除可信容器内路径变化的 TOCTOU；
状态提交失败后重试可能重复远端操作。

未执行 Docker 命令、daemon、WSL、生产 ACME 或 Linux 运行验收。
Linux UID/GID、权限、只读挂载及 flock/rename/fsync 需真实运行补验；
HTTP fixture 与交叉编译不替代这些证据。完整契约见
[deployment.md](../../../docs/deployment.md)。

### 04/05 集成验证

将已完成的 05 提交 `40c04707c2cf8500bc2e29dac26d736da2af911f`
合入根目录 `integration/lego-manager`，起点为已含 04 的
`5414c662f9b9e03bec9a8fb466cdc35d2d8b1218`。仅有 CLI 注册和 map
内容冲突：保留 renew/status/deploy 全部入口及 04/05 两条决策链接。
自动合并保留 04 的签发/恢复逻辑和 05 的部署并发槽、issue 后部署。
03 的取消/超时测试恢复正常预算修正原样保留；未合入或修改 04 独立的
`status --output` 后续工作。04/05 均为 resolved 且保留 Answer，规格仍为 claimed。

合并结果执行 `go test ./... -count=1` 全部通过，manager 包 20.784 秒；
使用已校验便携 Clang，仅在子进程设置 CGO_ENABLED、CC、PATH，
`go test -race -count=1 -timeout 180s ./...` 全部通过，manager 包 95.479 秒。
gofmt 检查无输出，`git diff --check` 通过。未重复 worker 已通过的 vet、
模块校验和三架构交叉编译。根图验证采用 Tier 2；新部署目录覆盖曾报告
excluded，已直接读取该目录源码并通过上述集成测试验证，不宣称图完整。

本次未执行 Docker 命令、daemon、WSL 或真实 ACME；未 push、创建 PR、
删除分支或 worktree。Linux 运行验收及非事务复制、Exec 终止不确定性限制不变。
