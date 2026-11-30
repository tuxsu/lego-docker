# 70 条用户故事验收矩阵

日期：2026-11-30。来源：[spec.md](spec.md)。这张表给出实现归属与可定位的测试，不替代测试结果。

结果定义：**W** = 当前交付组合中已有 Windows Go/进程 fixture/SDK HTTP(TLS) 协议测试执行通过记录；**F** = 本票据新增示例加载/公开 CLI 回归实际通过；**S** = 静态契约通过，目标运行未执行；**U** = Linux/真实 Docker/官方 ACME/远程 CI 等未执行。W 的普通/race 组合基线及历史失败见 [validation.md](validation.md)，不声称本票据重复执行整套测试。生产运行相关故事即使标 W，也保留 U；交叉编译不算 Linux 通过。

所有 70 条均有实现或交付制品归属。设计/文档故事以可审阅制品为证据，不杜撰覆盖其全部语义的单元测试。测试路径下面采用仓库相对路径。

| # | 用户行为/要求 | 负责票据；实现 | 可定位测试或制品 | 结果与边界 |
| --- | --- | --- | --- | --- |
| 1 | 默认 once | 06/11；CLI、entrypoint | internal/manager/once_test.go `TestDefaultAndOnceChooseOneCertificateOperation`；tests/image/contracts_test.go | W/S；镜像 U |
| 2 | issue 不重复签发 | 03；Manager/材料恢复 | internal/manager/manager_test.go `TestIssueExportsAndReusesNativeMaterialsWithoutResourceOrHookMetadata` | W；真实 ACME U |
| 3 | once 收敛 | 06；Manager+CLI | internal/manager/once_test.go `TestDefaultAndOnceConvergeThenSkipDeployment` | W；真实服务 U |
| 4 | renew 仅已有 | 04；Manager/Lego | internal/manager/renew_test.go `TestRenewMissingAndForceConstraintsNeverInitialize` | W |
| 5 | 强制续期须名称 | 04；CLI/Manager | internal/manager/renew_test.go `TestNamedCLIForceAndStatusDoNotAccessDocker` | W |
| 6 | deploy/force 不签发 | 05/06；Deploy | internal/manager/deploy_test.go `TestDeployForceCopiesEveryTargetAndContainerWithoutLego` | W/HTTP；真实 Docker U |
| 7 | 单轮失败汇总 | 03/06；Manager | internal/manager/once_test.go `TestOnceFailureIsolationAndIndependentDeploymentRecovery` | W |
| 8 | no-deploy 零 Docker | 03/05/06；CLI | internal/manager/once_test.go `TestLifecycleNoDeployAndDisabledDockerNeverInitializeClient` | W |
| 9 | daemon 初始化 | 07；Daemon | internal/manager/daemon_test.go `TestDaemonStartupAndScheduledChecksReuseMaterialsWithoutCatchup` | W；长期 Linux U |
| 10 | 预申请后 daemon 复用 | 07；Daemon/Store | internal/manager/daemon_test.go `TestDaemonExistingStartupPolicyAndNoCatchup` | W；场景 A 真实运行 U |
| 11 | 重建/升级保留 | 03/08/11/13；持久卷/状态 | internal/manager/manager_test.go `TestIssueIsolatesSelectedFailuresAndReusesAcrossProcesses`；tests/image/linux-acceptance.sh；README 数据章节 | W；真实重建升级 U |
| 12 | daemon 并行手动管理 | 07；共享锁 | internal/manager/daemon_test.go `TestDaemonCancellationStopsChildrenAndBlocksManualCommandsAcrossProcesses`；docs/acceptance.md C | W；真实 Linux C U |
| 13 | 名称及 text/json status | 04/07；CLI/Status | internal/manager/renew_test.go `TestStatusMissingSelectionTextAndDrift`；tests/acceptance/examples_test.go | W/F |
| 14 | validate 无数据变更 | 01/13；Config/CLI | internal/cli/cli_test.go `TestValidateReportsEffectiveSettingsWithoutSideEffects`；tests/acceptance/examples_test.go | W/F |
| 15 | 版本可追溯 | 01/11；version/构建参数 | internal/cli/cli_test.go `TestHelpAndVersionDoNotRequireConfiguration`；tests/image/contracts_test.go | W/S；实际镜像 U |
| 16 | 多证书多 SAN | 01/03；Config/Manager | internal/config/config_test.go `TestOriginalExampleContract`；internal/manager/manager_test.go `TestIssueIsolatesSelectedFailuresAndReusesAcrossProcesses` | W/F |
| 17 | 独立 Provider/Server/Key/Cron | 01/03/04/07 | internal/manager/manager_test.go `TestPolicyChangesPreservePreviousSnapshotAndIsolateNativeData`；internal/manager/daemon_test.go `TestPlanUsesEffectiveFiveFieldCronAndTimezone` | W |
| 18 | 全局默认与局部覆盖 | 01；Config.Load | internal/config/config_test.go `TestLoadEffectiveConfiguration` | W/F |
| 19 | 精确 SAN 移除 | 03/04；Lego/Store | internal/manager/renew_test.go `TestRenewAndIssueApplyConfigurationDrift` | W；官方运行 U |
| 20 | 展开及文件凭据 | 01/10/13；Config | internal/config/config_test.go `TestFileCredentialsAreBoundedAndInventoriedWithoutReplacingPaths`、`TestEnvironmentExpansionCannotInjectYAMLAndPreservesLiteralDollar`；examples/provider-file.yaml | W/F |
| 21 | 启动前严格拒绝 | 01；Config | internal/config/config_test.go `TestLoadRejectsInvalidConfigurationWithoutSecrets` | W |
| 22 | 潜在目标路径冲突 | 01；Config | internal/config/config_test.go `TestDeploymentSafetyAndPotentialLabelOverlap` | W |
| 23 | CLI/env/YAML 优先级 | 01/10；Config/CLI | internal/config/config_test.go `TestExplicitDockerHostAndTimezonePrecedence`；internal/cli/cli_test.go `TestExplicitEmptyFlagCannotFallBackToEnvironment` | W/F |
| 24 | AND Labels 全部运行中目标 | 02/05；Docker/Deploy | internal/docker/client_test.go `TestListLabelsAndStartedAt`；internal/manager/deploy_test.go `TestDeployForceCopiesEveryTargetAndContainerWithoutLego` | W/HTTP；真实 U |
| 25 | 文件路径/权限/UID/GID | 01/02/13；Config/TAR | internal/docker/archive_test.go `TestPutArchiveAndPreflight`；tests/acceptance/examples_test.go HAProxy 99/99 | W/F；真实挂载 U |
| 26 | argv、顺序、用户 | 02/05；Exec | internal/docker/exec_test.go `TestExecArgvAndStopAfterNonzero`、`TestExecSuccessfulSequence` | W/HTTP；真实用户信号 U |
| 27 | 前置失败停止后续 | 02/05；Exec/Deploy | internal/manager/deploy_test.go `TestDeployCommandsStopOnlyFailedTargetAndDrainBoundedSharedLogs` | W/HTTP |
| 28 | 单目标故障隔离 | 05/06；Deploy | internal/manager/deploy_test.go `TestDeployContinuesAfterInspectAndCopyFailures` | W/HTTP |
| 29 | 无匹配 pending | 05；Deploy | internal/manager/deploy_test.go `TestDeployPendingAndAttemptCounts` | W/HTTP |
| 30 | 无变化跳过复制重载 | 06；Deploy | internal/manager/idempotency_test.go `TestDeploySkipsSuccessfulUnchangedMaterialAndForceRepeats` | W/HTTP |
| 31 | 内容/规则/身份/漂移变化 | 06/09；Deploy/Docker.Read | internal/manager/idempotency_test.go `TestDeployReconcilesEachChangedInputIndependently`；internal/manager/drift_test.go `TestDeployRepairsRemoteDriftWithoutLego` | W/HTTP；真实文件 U |
| 32 | 容器新建/重启/重建 | 09；Reconcile | internal/manager/reconcile_test.go `TestDaemonEventsReconcileNewRestartedRebuiltAndMissedContainers` | W/HTTP；真实 D U |
| 33 | Docker 故障不阻止签发 | 05/06/08；Manager | internal/manager/once_test.go `TestOnceDockerInitializationFailureKeepsIssuedMaterial`；internal/manager/retry_test.go `TestDaemonDockerFailureKeepsOtherCertificateIndependent` | W/HTTP；真实断线 U |
| 34 | 丢事件周期恢复 | 09；Reconcile | internal/manager/reconcile_test.go `TestDaemonPeriodicallyRepairsDriftWithoutRenewalOrEvents` | W/HTTP |
| 35 | 风暴合并/有界排队 | 09；Watch/Reconcile | internal/manager/reconcile_test.go `TestDaemonCoalescesEventStormAndCancelsQueuedReconcile`；internal/docker/events_test.go `TestWatchDeduplicatesRepeatedEvents` | W/HTTP |
| 36 | 时区/五段 Cron | 01/07；Config/Scheduler | internal/manager/daemon_test.go `TestPlanUsesEffectiveFiveFieldCronAndTimezone` | W；真实时区镜像 U |
| 37 | 普通续期/ARI/随机延迟 | 04/07；官方 Lego Adapter | internal/manager/renew_test.go `TestRenewChecksExistingWithoutChangingMaterial`；internal/manager/daemon_test.go `TestDaemonExistingStartupPolicyAndNoCatchup` | W/argv fixture；官方服务 U |
| 38 | renew_days 0 省略参数 | 01/03/04 | internal/config/config_test.go `TestExplicitZeroRenewalAndDifferentProviderDoNotInheritIncompatibleDefaults`；internal/manager/renew_test.go `TestRenewChecksExistingWithoutChangingMaterial` | W/argv fixture |
| 39 | 签发/部署独立持久退避 | 08；Scheduler/Deploy | internal/manager/retry_test.go `TestDaemonDeploymentRetrySurvivesRestartWithoutCertificateAttempt`、`TestDaemonDeploymentHintsRespectSavedRetryPolicy` | W；真实 E U |
| 40 | 并发/timeout/同证书互斥 | 03/05/07；Manager slots/locks | internal/manager/daemon_test.go `TestDaemonTimeoutDoesNotExitAndReleasesGlobalSlot`、`TestDaemonGlobalSlotPrecedesCertificateAndContainerLocks` | W；Linux U |
| 41 | 多进程 flock | 00/05/07；Storage | internal/storage/storage_test.go `TestLockContentionCancellationAndReuse`；internal/manager/deploy_test.go `TestDeployContainerLockSerializesDifferentCertificatesAcrossProcesses` | W 平台锁；真实 flock U |
| 42 | 异常退出内核释锁 | 00；Storage | internal/storage/storage_test.go `TestLockReleasedAfterProcessDeath` | W 平台锁；Linux U |
| 43 | ACME Server 身份隔离 | 03/04；NativePath | internal/manager/manager_test.go `TestPolicyChangesPreservePreviousSnapshotAndIsolateNativeData` | W |
| 44 | 失败保留有效材料 | 03/04；Store | internal/manager/renew_test.go `TestRenewUpdatesAndPreservesPreviousMaterialOnFailure` | W |
| 45 | 原生无 Hook 自动导出 | 03；Store/Manager | internal/manager/manager_test.go `TestIssueExportsAndReusesNativeMaterialsWithoutResourceOrHookMetadata` | W |
| 46 | Hook 元数据/不重锁不部署 | 03；Hook | internal/manager/manager_test.go `TestHookCompletesWhileParentOwnsCertificateLock`、`TestHookRejectsForeignIdentityAndPathsWithoutRawErrors` | W |
| 47 | 五种标准文件 | 03；Certificate | internal/manager/manager_test.go `TestSnapshotValidatesNativeMaterialsAndNormalizesOutputs` | W |
| 48 | PEM/链/SAN/有效期/密钥验证 | 03/04；Certificate | internal/manager/manager_test.go `TestSnapshotRejectsInvalidMaterials`；internal/manager/renew_test.go `TestExpiredMaterialCanBeInspectedAndRenewed` | W |
| 49 | 固定目录无版本管理 | 03；Store | docs/issuance.md；internal/manager/manager_test.go 导出/恢复测试 | W/设计审阅 |
| 50 | JSON/文件恢复及 schema | 00/03/04/08 | internal/storage/storage_test.go `TestAtomicJSONPreservesPreviousOnEncodingFailure`；internal/manager/retry_test.go `TestDaemonInterruptedAttemptRecoversWithoutRepeatingACME`；internal/manager/renew_test.go `TestFutureSchemaWithIncompatibleFieldsIsPreserved` | W；Linux atomic-reader/断电 U |
| 51 | 诚实说明非事务 | 03/05/13；ADR/文档 | docs/adr/0001-container-copy-guarantees.md；README、docs/deployment.md | 已提供；无跨文件事务承诺 |
| 52 | readonly/symlink/目录错误 | 00/02/03/05 | internal/storage/storage_test.go `TestRejectLinksAndApplyPrivatePermissions`；internal/docker/archive_test.go `TestSymlinkAtEveryPathRejected`、`TestRejectsNonRegularTargetsAndNonDirectoryAncestors` | W/HTTP；真实 mount U |
| 53 | Docker verified TLS | 02；Docker.New | internal/docker/client_test.go `TestVerifiedTLSFromEnvironment` | W/本地 TLS 服务；真实远端 U |
| 54 | Exec 退出码/uncertain | 02/05；Exec | internal/docker/exec_test.go `TestExecDeadlineClosesHijackedConnection`；internal/manager/deploy_test.go `TestDeployTimeoutRecordsUncertainWithoutClaimingRemoteKill` | W/HTTP；真实远端进程 U |
| 55 | 一致 Zap/字段/格式 | 01/10；Logging | internal/logging/encoding_test.go `TestEncodingSettingsAndCoreCheckScrubAllContext`；internal/manager/task_logging_test.go | W |
| 56 | 共享级别安全 HUP | 10/11；Level/Signal/helper | internal/logging/control_test.go；internal/config/level_test.go；internal/manager/observability_linux_test.go；tests/image/linux-acceptance.sh | W 控制通道；Linux HUP U |
| 57 | 秘密/PEM/URL/Error 保护 | 10；Logging/Config/CLI | internal/logging/privacy_test.go；internal/config/errors_test.go；internal/cli/privacy_test.go；internal/manager/observability_test.go | W；不承诺任意未知秘密 |
| 58 | 有界实时流/排空 | 03/10；Logging/Lego/Exec | internal/logging/privacy_test.go `TestStreamTotalBudgetCapsEvenOneHugeLineAndStillDrains`；internal/docker/logging_test.go | W/子进程与 HTTP |
| 59 | 不采样/颜色/时间 | 01/10；Logging | internal/logging/encoding_test.go `TestDynamicDescendantsConcurrentLoggingIsNotSampled`、`TestAutoColorUsesOutputTerminalAndJSONNeverHasANSI` | W |
| 60 | TERM/INT/清理/刷新 | 07/10/11；Main/CLI/s6 | internal/cli/shutdown_test.go；internal/manager/observability_linux_test.go；tests/image/linux-acceptance.sh | W 取消/预算；真实信号 U |
| 61 | s6 daemon/once/永久78 | 11；rootfs bundles | tests/image/contracts_test.go `TestRuntimeBundlesSelectExactlyOneForegroundOwner`；tests/image/linux-acceptance.sh | S；真实 s6 U |
| 62 | 固定版本/下载校验/三架构 | 11；Dockerfile/lock/Make | tests/image/contracts_test.go；build/runtime-apks.lock；validation.md 39 APK 字节/SHA | W 下载/S 构建定义；真实镜像 U |
| 63 | 完整中文及应用示例 | 13 | README.md、examples/、.env.example、config*.yaml、tests/acceptance/examples_test.go | F；真实应用/备份升级 U |
| 64 | 深模块设计 | 00–13；领域 Interface | GLOSSARY.md、docs/issuance.md、docs/deployment.md、docs/daemon.md；模块职责审阅 | 已按职责实现；最终设计审阅由父任务 |
| 65 | DI/少量高层 Seam | 02–10/13 | Manager/CLI 测试、SDK HTTP fixture、真实子进程；tests/acceptance/examples_test.go 仅调用公开接口 | W/F；最终规范审阅由父任务 |
| 66 | CI fmt/vet/test/race/build | 12；ci.yml/Make | tests/image/ci_test.go `TestCIValidatesGoAndOfflineLinuxImagesWithoutPublication`、`TestMakeChecksDiscoverAllPackagesWithoutFormattingSources` | S/宿主已有检查；远程 CI U |
| 67 | 三架构 GHCR/tag/SBOM/provenance | 12；release.yml | tests/image/ci_test.go `TestReleaseRequiresValidatedManualTagAndKeepsCredentialsOutOfBuilds`；docs/ci.md | S/actionlint；真实发布 U |
| 68 | Windows 适用检查/交接 Linux | 00–13 | validation.md、docs/acceptance.md、tests/image/linux-multiarch.sh | W/已交接；未运行 Docker/WSL |
| 69 | 真实/mock/失败/未执行区分 | 13/父任务 | 本矩阵、validation.md、delivery-report.md、docs/acceptance.md | 已提供；真实 A–E 全部 U |
| 70 | Socket/信任/Staging/日志安全 | 13 | README 日志与安全、docs/acceptance.md、示例 :ro 注释 | 已提供；不能降低 Socket API 权限 |

## A–E 汇总

| 场景 | 已有实际执行的替代层证据 | 真实环境结果 |
| --- | --- | --- |
| A | daemon_test.go 已有材料启动策略/普通检查；once/部署 fixture | 未执行：账户/订单审计、真实 Cron/部署 |
| B | daemon_test.go 缺失材料初始化、已有材料复用 | 未执行：长期容器及真实签发 |
| C | daemon/storage/deploy 跨进程锁、取消与 slot 回归 | 未执行：真实 Linux 四命令并发/挂载 |
| D | reconcile/drift SDK HTTP fixture，新建/重启/重建/丢事件 | 未执行：真实 Docker Events/内容/信号 |
| E | renew/retry fixture，新材料部署及独立持久 gate | 未执行：官方 ARI/真实续期、真实失败恢复 |

当前没有已知仍失败的必需 Windows 检查；历史失败及修复保留在 validation.md。未执行项不标“通过”，也不以本票据解决代替最终规格验收。
