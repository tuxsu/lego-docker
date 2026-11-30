# 06: 一次执行自动收敛，跳过无变化的部署

Type: task
Status: resolved
Blocked by: 04, 05

**What to build:** 无参数和 once 完成缺失申请、已有证书续期检查及按需部署；普通 deploy 在无变化时跳过重复复制和重载，选中对象的错误汇总为可靠退出结果。

**规格关联：** 用户故事 1、3、6、7、28、30、31。

**编码要求：** 编码时尽量优先采用 mattpocock-skills:codebase-design 的设计原则，方便后续代码维护。由 Manager Module 统一选择业务操作及汇总结果，部署 Module 集中判断幂等性；CLI 不复制签发和部署逻辑，判断尽量返回明确结果，并通过高层 Interface 测试完整行为。

## Acceptance criteria

- [x] 无参数运行等价于 once；复用前序申请、续期和部署行为，既有有效数据不被重复初始化。
- [x] 对全部选中证书尽力完成本轮操作，失败不阻断无关对象；聚合失败后返回非零，不等待 Manager 的长期重试。
- [x] 普通 deploy 使用已有有效快照，不发起 ACME；deploy --force 可处理全部受管证书，忽略成功记录而重新部署。
- [x] 幂等比较包含证书、私钥、实际输出内容、规则指纹、容器 ID、StartedAt 及上次结果；无变化且上次成功才跳过。
- [x] 容器重建、重启、规则或材料变化及上次失败均能引发下一轮部署；pending 不被标成成功。
- [x] 每个证书/目标/容器组合独立保存结果，JSON 状态有 schema 版本和不兼容处理；读改写遵循锁，记录不包含凭据或私钥。
- [x] once/issue/renew 的 no-deploy 以及禁用 Docker 时不初始化客户端，Docker 故障不取消无关的签发或续期检查。
- [x] 通过 CLI 和 HTTP/进程 mock 验证初次收敛、再次无变化、材料及规则变化、容器变化、force、部分失败、退出码和无长期重试；提供单次运行说明。

## 执行约束

当前 Windows 不执行 Docker 或 WSL；不新增长期重试逻辑，该行为由 08 提供。不把部署失败转为强制签发。

## Answer

实施提交 `1505cb9`，在独立 worktree `E:/lego-worktrees/06`、分支
`ticket/06-once-and-idempotency` 完成。通过 `8468e80` 合并集成 `1e1410b`，
再通过 `08de5e2` 合入最新 `05b0928`；保留 `status --output` 和 03 的正常
timeout 测试预算修正。最后一轮合并仅补 07 文档，已验证的 Go 源码没有变化。

### 行为和接口

- 新增 `(*manager.Manager).Once(ctx context.Context, name string) error`，在证书锁内
  复用申请/恢复或普通续期检查；每张选中证书至多调用一次 Lego，新申请不在同轮
  再次续期。空名称选择全部，失败聚合且不阻断独立证书。SAN、Key Type、Server
  变化复用既有隔离和材料验证规则，不隐式传 `--renew-force`。
- 默认入口与 `once` 共用处理函数，支持 `--name` 和 `--no-deploy`。CLI 在证书轮
  结束后调用现有 Deploy 并聚合两轮错误；renew 也接入同一部署行为。既有
  Manager Issue/Renew/Deploy/Snapshot 签名不变。
- issue、once、renew 沿用独立超时并先取共享并发槽、再取证书锁。锁内复用
  `renewLocked`，不递归获取 Snapshot 锁；部署仍保持 slot→证书→单容器的顺序，
  JSON 读改写全部处于证书锁内。
- 部署 Module 集中比较上次成功记录：target、container ID、StartedAt、
  包含私钥及全部五种实际输出字节的内容指纹，以及包含 Label、路径、权限、
  UID/GID、命令 argv、exec_user 的规则指纹。全部相同且 inspect 成功才跳过
  copy/exec，原样保留该成功记录、尝试次数及时间。
- 材料、规则、容器身份/启动时间变化，以及 failed/uncertain/pending/缺失记录
  均不复用成功缓存；容器不存在时仍为 pending。目标/容器结果独立保存，旧容器
  记录随本轮发现结果淘汰。沿用部署 schema 1 和损坏/未来格式拒绝覆盖行为，
  不新增状态格式、凭据或私钥内容。
- 保留 `deploy.Apply` 签名，新增同参数的 `deploy.ApplyForced`，仅绕过成功比较；
  Manager.Deploy 的 force 传递至该入口，可处理全部证书，始终只使用已有快照。
  Docker 初始化或部署失败不会取消已经完成的签发，也不会启动额外 ACME。
- 单次说明、幂等比较及接口边界见 [issuance.md](../../../docs/issuance.md) 和
  [deployment.md](../../../docs/deployment.md)。

### 验证

- TDD 先观察默认入口缺失导致 CLI 非零、重复部署导致 copy/exec 次数翻倍，
  以及 renew 在 Docker 启用时拒绝运行；最小实现后对应公开接口回归通过。
- CLI、真实 fixture 子进程与 SDK HTTP 服务验证默认/显式 once 初次收敛、再次
  无变化、正常续期后部署、命名筛选、禁用 Docker 和所有 no-deploy 入口。
  断言 Lego 次数/argv、最终材料字节、copy/reload 次数及独立状态，而非日志文本。
- 变化矩阵验证实际材料与同一私钥不同 PEM 编码、路径、mode、UID、GID、Label、
  exec_user、命令、目标名称、容器 restart/rebuild、旧 failed/uncertain/pending/
  缺失记录及 inspect 失败；检查未受影响组合仍跳过，远端复制字节符合当前快照。
- 验证部分证书失败不阻断已有证书检查和缺失证书申请，部分容器失败不阻断健康
  容器；CLI 汇总非零且每张证书仅尝试一次。后续纯部署恢复失败组合，不重复制
  健康组合，不改变本地有效证书，也不增加 Lego 调用。Docker 客户端初始化失败
  同样保留已经签发的材料。
- 合并后 `go test ./... -count=1 -timeout=180s`、`go vet ./...`、
  `go mod verify`、gofmt 检查与 `git diff --check` 全部通过；普通 manager 包
  30.024 秒。
- 使用既有工作区外 LLVM-MinGW Clang，仅对子进程临时设置 CGO_ENABLED、CC、
  PATH，finally 恢复。默认 GORACE（保留默认 1 秒退出延迟）的
  `go test -race ./... -count=1 -timeout=180s` 全部通过，manager 包 167.823 秒。
- `CGO_ENABLED=0` 的 Linux amd64、arm64、arm/v7 CLI 交叉编译全部通过；
  构建产物写入临时目录，未加入仓库。
- 图验证采用 Tier 2，根项目 generation `2026-11-30T09:28:03Z`。图仅覆盖根目录
  基线；新 once 路径缺失、deploy 子树 excluded，已直接读取 worktree 实际源码
  并测试，不宣称图对新实现或全仓完整覆盖。

### 限制与交接

未执行 Docker 命令、daemon、WSL、真实 ACME 或 Linux 运行验收；未 push、
创建 PR、删除分支或 worktree。Windows HTTP/进程 fixture 与交叉编译不能证明
真实 Linux 权限、flock/rename/fsync 和容器行为。ADR-0001 的非事务 copy、
Exec 远端终止不确定性及状态提交失败后可能重放的限制保持不变。

07/08 可复用 Manager.Once 的证书选择和已有 Deploy；调度方应在证书轮后独立
处理部署错误，不能将部署失败转为签发。远端文件漂移/事件仍属 09；本票缓存
不会发现身份和 StartedAt 均未变化的容器内人工改写。10 的广泛日志流脱敏工作
仍由其票据负责，不扩大本票范围。
