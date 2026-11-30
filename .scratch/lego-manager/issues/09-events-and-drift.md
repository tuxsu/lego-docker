# 09: 容器变化和远端文件漂移后自动重新部署

Type: task
Status: resolved
Blocked by: 07

**What to build:** 新建、重启或重建的目标容器自动取得现有证书；事件遗漏或远端证书文件被修改时，周期部署协调可以恢复正确内容。

**规格关联：** 用户故事 31、32、34、35。

**编码要求：** 编码时尽量优先采用 mattpocock-skills:codebase-design 的设计原则，方便后续代码维护。Events 和周期任务只产生部署协调提示，复用部署 Module 同一 Interface；事件去重、队列和连接生命周期保持 Locality，不在 Adapter 内引入 ACME 业务。

## Acceptance criteria

- [x] 接入已有 Docker Events Adapter，处理 start/restart/die/destroy 提示；事件只触发部署协调，不触发签发或强制续期。
- [x] 对提示去重和有界合并，事件风暴不造成无界内存、Goroutine 或重复任务；受既有并发及锁约束。
- [x] 连接断开后采用可取消、有界退避重连，并在恢复后提示重新协调，不能假定断线期间事件能够完整重放。
- [x] 周期全量部署协调补偿事件遗漏，检查实际运行容器、远端文件缺失和内容漂移，按需复制和重载。
- [x] 容器 ID 和 StartedAt 变化触发已有证书重部署；无变化仍保持幂等，失败不会误记成功。
- [x] 过期容器记录有界清理，不删除仍有关联或需要重试的当前记录；状态更新遵循证书锁。
- [x] 关闭时取消事件流、周期任务和排队处理；不残留后台任务。
- [x] HTTP 流和高层测试覆盖新容器、重启、重建、漂移、重复事件、风暴、断线及重连扫描，并断言 ACME 调用数不因部署事件增加。

## 执行约束

当前 Windows 不执行 Docker 或 WSL；本票无需等待 08，因为事件补偿和周期协调不依赖失败重试的完整退避策略。

## Answer

实现限于 09。基线 `9830f55b42b908eb6519ddf05984411a7d5af432`，
独立工作树 `E:/lego-worktrees/09`，分支 `ticket/09-events-and-drift`。
已执行本地 `git merge --no-edit integration/lego-manager`；当时集成仍为该基线，
结果 Already up to date。最终提交和集成前的新鲜检查由交付记录给出。

### 实现与接口

- `internal/manager/reconcile.go` 复用 `Manager.Deploy(ctx, name, false)`：
  一个周期/提示协调 worker，以及可选的一个 listener。`daemon.go` 仅增加
  `defer manager.startDeploymentReconcile(ctx, name)()` 一个生命周期接入点；
  不改 08 的 certificateLoop/retry/scheduler_state，不增加 ACME 调用。
  Docker 禁用、no-deploy 和无所选部署目标时不初始化 listener/worker。
- `docker.reconcile_interval` 使用真实可取消 timer，独立于 ACME Cron/注入 Clock；
  容量 1 的提示通道、50 ms 合并窗口、单协调 worker 限制事件风暴。
  取消时停止 intake/timer/排队扫描，等待协调 worker、listener 和 SDK 流退出，
  再由既有 CLI 生命周期执行 logger Sync。
- `(*docker.Client).Watch(ctx context.Context, onEvent func(), reconnectInterval ...time.Duration) error`
  保留旧的两参数调用；Manager 传有效配置的 reconnect_interval。
  保留 start/restart/die/destroy、running AND 全 Labels 匹配；每次连接也提示全扫描，
  不依赖事件重放。256 个 container/action/timeNano 身份去重，退避从配置值开始，
  翻倍至 max(配置值, 30s)，使用半值至全值 jitter，事件到达后重置。
- 普通 `deploy.Apply` 在既有容器锁下实际读取配置文件，复用安全的 SDK Read：
  每文件最多 16 MiB、每目标最多五种文件、每次读受 API timeout 约束。
  内容相同才保留原成功记录、attempts 和时间；缺失/变更/验证失败重走
  Put + Exec，复制保留每个文件 UID/GID/mode。force 行为不变。
- 权威发现结果清理旧容器；全量发现失败时保留同 target/rule 的相关容器记录，
  每目标仅加一个失败发现记录，多轮中断不累积历史。证书锁覆盖状态读写；
  保留 slot→证书→单容器顺序、服务器隔离和未来 schema 拒绝覆盖。
- 不改 10 日志/控制或 11 镜像。新增日志使用既有 `operation=deploy`、
  `status=failed|disconnected` 和实际 `retry_delay` 字段，避免加入原始 HTTP 错误；
  完整流脱敏仍属于 10。无新依赖或配置字段。

### 行为验证

采用实际 TDD/codebase-design 技能，公共 Manager 行为、真实 SDK + 本机 HTTP
fixture 和 mock Lego 子进程。先红后绿的关键切片包括：缺失/损坏远端仍被成功缓存
跳过、无事件时周期不收敛、200 个重复事件产生 202 次提示而非 3 次、
发现失败丢失仍相关的部署记录。实现后均转绿。

新增回归覆盖新建/重启/重建容器、断线期间漏事件后的重连扫描、缺失与损坏内容修复
及 reload、未变内容跳过、3000 事件风暴下单扫描与取消排队任务、
多个周期独立失败后恢复、旧记录清理和配置退避。事件、周期和漂移回归明确比较
Lego trace 调用数不变。既有强制部署、幂等、无 Docker、锁及 schema 回归保留。

2026-11-30 Windows 验证：

- 最终 `go test -count=1 -timeout 600s ./...` 全通过，Manager 64.148 秒；
  `go vet ./...`、`go mod verify`、所有修改 Go 文件的 gofmt 检查、
  `git diff --check` 通过。
- 完整 `go test -race -count=1 -timeout 600s ./...` 全通过，
  Manager 202.022 秒。随后仅加强漂移测试的字节相等断言，又执行该测试的
  定向 race，通过（7.500 秒）；最终普通全量测试包含该加强断言。
- 使用已存在的
  `E:/lego-native-tools/extracted/llvm-mingw-20261117-ucrt-x86_64/bin/x86_64-w64-mingw32-clang.exe`，
  核对实际 clang 23.1.6 / x86_64-w64-windows-gnu。仅验证子进程设置
  CGO_ENABLED=1、CC 和 PATH，finally 恢复；未修改 GORACE（空值，保留默认延迟）。
- CGO_ENABLED=0 编译 Linux amd64、arm64、arm/GOARM=7 全通过；
  产物在仓库外 `E:/lego-native-tools/ticket09/manager-linux-{amd64,arm64,arm}`，
  构建环境变量 finally 恢复。
- 图证据使用 E-lego-docker Tier 2 / generation 2026-11-30T10:16:27Z；
  针对所依赖路径核对 coverage。图定位在主工作树，排除了 internal/deploy，
  也没有本分支新增 reconcile/drift 文件；这些范围直接读取实际工作树源码，
  不将主树 metadata_match 视为本分支实现的完整索引证明。

### 限制

只验证远端文件内容，未承诺检测远端 chmod/chown 单独漂移；
真正复制始终保留配置元数据。复制非事务，预检与提取存在 TOCTOU，
仅适用于受信任目标。取消 API/Exec 不证明远端进程已结束。
未运行 Docker 命令/daemon、WSL、生产 ACME、push 或 PR；
未把 HTTP fixture/交叉编译当作 Linux flock/fsync、UID/GID、s6/PID 1 或真实容器验收。
