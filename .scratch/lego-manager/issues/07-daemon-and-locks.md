# 07: 后台按计划管理证书，并允许手动命令并行使用

Type: task
Status: resolved
Blocked by: 06

**What to build:** daemon 支持启动初始化、按计划续期检查及按需部署；运维人员可以同时运行手动命令，停止进程时能够有界地清理任务及资源。

**规格关联：** 用户故事 9–13、36、37、40–42、60。

**编码要求：** 编码时尽量优先采用 mattpocock-skills:codebase-design 的设计原则，方便后续代码维护。调度只选择并触发 Manager 的既有操作，不重新实现证书和部署流程；锁、任务所有权、取消及错误语义集中管理，时钟/等待仅在实际测试需要的 Seam 注入。

## Acceptance criteria

- [x] daemon 启动时申请缺失证书，已有证书是否立即检查遵循 run_on_start；先 issue 再 daemon 可以直接复用材料。
- [x] 使用 robfig/cron/v3 的严格五段表达式、选定时区和证书级覆盖，默认每日检查；不因 Cron 触发而强制签发，不逐条补跑停机期间错过的计划。
- [x] 任务受全局并发和超时限制，同证书重复触发互斥；单个证书或目标的临时失败不退出 daemon。
- [x] 全部命令遵循全局并发名额 → 单张证书锁 → 单个容器锁的顺序；一次最多持一个证书锁和一个容器锁，status 不反向加锁，Hook 不进入锁链。
- [x] 跨进程使用可靠本地 flock，异常退出由系统释放，不删除锁文件；原生数据、标准输出和状态均在正确锁所有权下更新。
- [x] status 报告实际计划、下次检查及已知部署状态，读取不破坏状态；说明保证范围仅为同一 Linux 主机的可靠本地文件系统。
- [x] SIGTERM/SIGINT 后停止新任务和 Cron，取消或有界等待现有任务、清理子进程、等待 Goroutine，再刷新日志并关闭资源；永久配置错误明确失败。
- [x] 使用高层操作、可控制时钟和跨进程测试验证启动策略、Cron、名称筛选、手动命令竞争、取消和锁顺序；Linux 真实 flock 检查留有可执行入口。

## 执行约束

当前 Windows 不执行 Docker 或 WSL；Windows 结果不代替 Linux flock 和 s6 信号验收，不承诺跨主机 NFS/SMB 高可用。

## Comments

- 2026-11-30：已核对固定 v3.0.1 源码。`Cron.Stop() context.Context` 停止接收计划后，只用 jobWaiter 等待已有任务，**不会取消任务**；关闭时仍需 Manager 取消任务 Context，不能先无界等待 Stop 返回的 Done。见 [cron.go](https://github.com/robfig/cron/blob/v3.0.1/cron.go) 的 Stop 与 startJob。
- `SkipIfStillRunning` 的令牌在 `j.Run()` 正常返回后归还，不是 defer。若选择同时使用官方 Recover 和 Skip wrapper，需核对 Chain 顺序，确保内部工作发生 Panic 后令牌仍能归还；例如 Skip 包住 Recover 后的任务。回归应验证恢复一次 Panic 后后续任务仍可运行，而不只验证日志。该 wrapper 只限制其单个 job，不替代全局并发限制或跨进程证书锁。见 [chain.go](https://github.com/robfig/cron/blob/v3.0.1/chain.go)；Context7 的 v3.0.1 README 也确认默认不自动恢复 Panic。

## Answer

2026-11-30，在独立 `ticket/07-daemon-and-locks` / `E:/lego-worktrees/07` 实施，代码提交 `afb2ad0`。先快进合入 `ca22046`，验证完成后通过 `21364c5` 合入最新集成 `5b702b8`；后者仅更新 10 的信号说明、示例输入研究和 map，自动合并且保留双方 map 记录，`cmd/internal/go.mod/go.sum` 与已测代码完全相同，因此未重复同一组检查。只实现 07；没有实现 08 的持久重试、09 的事件/漂移、10 的 SIGHUP/扩展脱敏或 11 的镜像。

### 行为与所有权

- `daemon --name ... --no-deploy` 支持名称筛选和完全绕过 Docker 初始化。启动缺失申请；已有材料按 `run_on_start` 选择普通检查或恢复复用，随后独立尝试部署。证书/部署错误分别记录，部署失败不请求签发。
- 使用固定 robfig/cron/v3 的严格五字段 parser 和 `SpecSchedule.Next`，全局/证书 Cron 覆盖及 IANA 时区。每张证书仅一个 worker，完成后从当前时间计算下一次；不建立错过 tick 队列，也不隐含 force 或 renew-days。没有启动 Cron engine，因此不依赖其 Stop 等待或 Skip wrapper；任务自己 defer 释放资源并恢复 panic，实测 panic 后下次检查仍运行。
- `lockCertificate` 集中全局 slot → 证书锁顺序，Issue/Once/Renew/Deploy/Snapshot/Status 和 scheduler state 共用。daemon 不持外层锁调用这些公开操作；容器锁仍由部署模块取得，Hook 不进入锁链。任务 Context 的总超时覆盖两个 phase 及等待锁/名额。
- schema 1 的 `scheduler.json` 在证书锁下原子写入，保留下一计划、最近检查和独立 phase 状态，不保存原始错误/凭据。先读 schema envelope，损坏或未来版本拒绝覆盖及启动。Status 只读实际材料、当前计划及已知部署记录，不访问 Docker、不改写状态；计划不表示 daemon 存活，过去部署成功不表示远端现状。
- 复用 main 的 SIGTERM/SIGINT Context；取消 intake/等待/子进程树，等待 workers 和 Docker Close，再由 CLI Sync 日志。配置加载/校验失败保留错误链且 Execute 返回 78；其他启动失败非零，运行时单任务失败留待下一计划。

### 08/09 接口交接

```go
func (manager *Manager) Daemon(ctx context.Context, name string, clock Clock) error
func (manager *Manager) Plan(name string, after time.Time) ([]Schedule, error)
type Clock interface {
    Now() time.Time
    WaitUntil(context.Context, time.Time) error
}
func (manager *Manager) daemonTask(ctx context.Context, name string, checkRenewal bool) (result taskResult)
type taskResult struct {
    checked time.Time
    certificate error
    deployment error
}
```

`Daemon`、`Plan`、`Clock` 公开；`daemonTask` 和 `taskResult` 保持 Manager 内部。`Schedule` 包含 `Name/Cron/Timezone/NextCheck`；`SchedulerState` 包含 `SchemaVersion/Cron/Timezone/NextCheck/LastCheck/Certificate/Deployment`。Once 仍只做证书阶段；Deploy 是独立阶段。

建议 08 持有 `internal/manager/daemon.go`、`internal/manager/scheduler_state.go` 及重试文件；09 持有事件/漂移相关文件，通过现有 Deploy 收敛，避免并行编辑 daemon 主循环或添加反向锁。可靠单机本地文件系统约束及不可逆远端 Exec 的不确定性继续成立。

### 验证及限制

- 公开 Manager/CLI、可控 Clock、真实 fixture 子进程和 SDK HTTP 服务覆盖启动策略、先 issue 复用、普通 Cron 参数、无 catchup、筛选、no-deploy、phase 失败隔离、未来/损坏状态保留、只读 status、超时、panic 后继续、手动进程竞争、后代清理和 slot/锁顺序。生产 main 实际构建并验证配置错误 exit 78。
- 全项目普通测试、gofmt、vet、模块校验、diff 检查通过。完整默认 race 使用 `go test -race -count=1 -timeout 600s ./...` 通过，Manager 190.554 秒；只在测试进程临时启用既有工作区外 LLVM-MinGW cgo，finally 恢复环境，未修改 GORACE 或关闭默认退出延迟。
- 初次普通全量检查中的既有 Docker `TestWatchEventsAndReconnect` 出现一次 `watch context canceled, hints 6, connections 1`；该测试随后连续 5 次及全量普通/race 均通过，没有改写 09 的代码或测试。
- Linux amd64/arm64/arm/v7 的 Manager 交叉编译通过；Linux amd64 Manager/storage 测试二进制编译通过，制品均在仓库外。未把这些编译结果记为 Linux 运行验收。
- 未运行 Docker、WSL、真实 ACME。Windows 跳过 Linux 真实 main SIGTERM/SIGINT 和原子并发读取；可靠本地 Linux flock/rename/fsync、s6/PID 1、挂载权限及真实容器停止仍待 Linux 验收。`docs/daemon.md` 给出可执行测试入口；不承诺 NFS/SMB 或跨主机协调。
