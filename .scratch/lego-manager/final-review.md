# 最终双轴评审

日期：2026-11-30。固定基线为 `099da2c8593de0ee94e5fd6ee2eb5d2b58d0b0a8`，评审集成为 `f578aefac7d646f25351ca6d385074dd2de4d4de`。两名全新上下文的只读代理并行评审；比较使用 `git diff <baseline>...HEAD`，并读取完整提交列表。下列两轴分别记录，不合并优先级。

## Standards

未确认违反仓库书面规范的情况。规范来源为 AGENTS、领域词汇表、代理说明及 ADR-0001；通用容器复制不承诺事务符合既有 ADR。

以下两项是维护性启发式判断，不是硬性违例：

- **P3，Duplicated Code / Shotgun Surgery：CLI 生命周期。** `internal/cli/cli.go:61`、`internal/cli/once.go:17` 和 `internal/cli/renew.go:23` 重复配置加载、Logger/Manager 创建、任务、可选部署、错误记录及 Sync。建议私有 runner 接收任务回调，各命令保留参数及 force 校验；必须保留部分证书失败后的健康部署和错误链。
- **P3，Duplicated Code：重试资格。** `internal/manager/scheduler_state.go:109` 与 `internal/manager/status.go:131` 重复 pending、配置身份和部署开关判断。建议共享资格判断，时间截断和状态展示分别保留。

## Spec

- **P2，启动续期检查被部署重试状态抑制。** 规格第 185 行要求：“daemon 启动时无证书则申请；已有证书是否检查续期遵循 run_on_start。” `internal/manager/retry.go:63` 在已签发成功但部署失败时仅选择部署，导致 `internal/manager/daemon.go:142` 即使 run_on_start 为 true 也跳过启动续期检查。`internal/manager/retry_test.go:249`、`:261` 的旧断言保留了这个偏差。应独立决定证书启动检查与部署退避，补充 true/false、证书退避和部署截止时间的公开行为回归。

未确认额外的范围扩张。已接受的逐文件发布、远端非事务复制、Exec 取消限制，以及真实 Linux 验收交接不属于缺陷。

## 修复与验证

上述三项交由同一名全新实施代理，在独立工作树进行最小修复与回归。当前修复尚未合入，规格保持 claimed。

图证据为 Tier 2、generation `2026-11-30T12:33:47Z`；相关路径逐项核对覆盖，排除的部署源码与入口脚本部分解析范围使用直接读取。覆盖信号不证明全局完整性。

评审没有执行测试、Docker、WSL、Linux 程序、ACME 或发布。真实 Linux、镜像和 A–E 验收仍未执行。
