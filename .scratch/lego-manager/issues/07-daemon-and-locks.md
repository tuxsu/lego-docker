# 07: 后台按计划管理证书，并允许手动命令并行使用

Type: task
Status: ready-for-agent
Blocked by: 06

**What to build:** daemon 支持启动初始化、按计划续期检查及按需部署；运维人员可以同时运行手动命令，停止进程时能够有界地清理任务及资源。

**规格关联：** 用户故事 9–13、36、37、40–42、60。

**编码要求：** 编码时尽量优先采用 mattpocock-skills:codebase-design 的设计原则，方便后续代码维护。调度只选择并触发 Manager 的既有操作，不重新实现证书和部署流程；锁、任务所有权、取消及错误语义集中管理，时钟/等待仅在实际测试需要的 Seam 注入。

## Acceptance criteria

- [ ] daemon 启动时申请缺失证书，已有证书是否立即检查遵循 run_on_start；先 issue 再 daemon 可以直接复用材料。
- [ ] 使用 robfig/cron/v3 的严格五段表达式、选定时区和证书级覆盖，默认每日检查；不因 Cron 触发而强制签发，不逐条补跑停机期间错过的计划。
- [ ] 任务受全局并发和超时限制，同证书重复触发互斥；单个证书或目标的临时失败不退出 daemon。
- [ ] 全部命令遵循全局并发名额 → 单张证书锁 → 单个容器锁的顺序；一次最多持一个证书锁和一个容器锁，status 不反向加锁，Hook 不进入锁链。
- [ ] 跨进程使用可靠本地 flock，异常退出由系统释放，不删除锁文件；原生数据、标准输出和状态均在正确锁所有权下更新。
- [ ] status 报告实际计划、下次检查及已知部署状态，读取不破坏状态；说明保证范围仅为同一 Linux 主机的可靠本地文件系统。
- [ ] SIGTERM/SIGINT 后停止新任务和 Cron，取消或有界等待现有任务、清理子进程、等待 Goroutine，再刷新日志并关闭资源；永久配置错误明确失败。
- [ ] 使用高层操作、可控制时钟和跨进程测试验证启动策略、Cron、名称筛选、手动命令竞争、取消和锁顺序；Linux 真实 flock 检查留有可执行入口。

## 执行约束

当前 Windows 不执行 Docker 或 WSL；Windows 结果不代替 Linux flock 和 s6 信号验收，不承诺跨主机 NFS/SMB 高可用。

## Comments

- 2026-11-30：已核对固定 v3.0.1 源码。`Cron.Stop() context.Context` 停止接收计划后，只用 jobWaiter 等待已有任务，**不会取消任务**；关闭时仍需 Manager 取消任务 Context，不能先无界等待 Stop 返回的 Done。见 [cron.go](https://github.com/robfig/cron/blob/v3.0.1/cron.go) 的 Stop 与 startJob。
- `SkipIfStillRunning` 的令牌在 `j.Run()` 正常返回后归还，不是 defer。若选择同时使用官方 Recover 和 Skip wrapper，需核对 Chain 顺序，确保内部工作发生 Panic 后令牌仍能归还；例如 Skip 包住 Recover 后的任务。回归应验证恢复一次 Panic 后后续任务仍可运行，而不只验证日志。该 wrapper 只限制其单个 job，不替代全局并发限制或跨进程证书锁。见 [chain.go](https://github.com/robfig/cron/blob/v3.0.1/chain.go)；Context7 的 v3.0.1 README 也确认默认不自动恢复 Panic。
