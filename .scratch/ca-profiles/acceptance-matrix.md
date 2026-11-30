# CA profiles：58 条故事验收归属

2026-12-01，07 工作树；各票局部命令、版本与环境见对应 Answer，最终组合命令及结果见 [07](issues/07-examples-and-acceptance.md#answer)。下表列出可执行回归归属，不将源码存在当作测试通过。Windows 结果不代表 Linux、真实 CA、Docker、s6 或断电验收；这些仍按 [Linux 手册](../../docs/acceptance.md) 待执行。

测试名使用精确 Go 标识；配置测试在 `internal/config/`，业务测试在 `internal/manager/`，例外标注路径。

| 故事 | 行为 | 负责票 | 实现／测试证据 |
| --- | --- | --- | --- |
| 1 | 有序具名 CA | [01](issues/01-named-ca-validation.md) | `TestNamedCASelectionFollowsCurrentOrder` |
| 2 | 显式选择 | 01 | `TestNamedCASelectionFollowsCurrentOrder` |
| 3 | 整张证书及 SAN 使用同一 CA | 01、02 | `TestNamedCASelectionFollowsCurrentOrder`、`TestSharedAccountIssueReusesRegistrationAcrossCertificates` |
| 4 | 缺省取首项 | 01 | `TestNamedCASelectionFollowsCurrentOrder` |
| 5 | 重排改变缺省 | 01、05 | `TestNamedCASelectionFollowsCurrentOrder`、`TestCASwitchIssuesWithoutWaitingForRenewal` |
| 6 | 空列表／重复／未知引用拒绝 | 01 | `TestNamedCAConfigurationRejectsInvalidProfilesAndRemovedForms` |
| 7 | 失败不切换 CA | 02、05 | `TestAccountFaultDoesNotBlockHealthyCA`、`TestCASwitchFailurePreservesOutputsAndRenewDoesNotInitialize` |
| 8 | 地址及必填邮箱 | 01 | `TestNamedCAConfigurationRejectsInvalidProfilesAndRemovedForms` |
| 9 | 拒绝证书邮箱／EAB 覆盖 | 01 | `TestNamedCAConfigurationRejectsInvalidProfilesAndRemovedForms` |
| 10 | DNS／凭据／密钥／阈值独立 | 01、02、07 | `TestNamedCAEnvironmentExpansionIsDataAndPoliciesRemainIndependent`、`TestSharedEABAccountAcrossCertificatesRotationAndRecovery` |
| 11 | 域名／Cron／目标保持证书所有 | 01、07 | `TestOriginalExampleContract`、`TestSharedEABSnapshotsDeployDespiteAccountFaultAndRefuseChangedCA` |
| 12 | 自供 EAB | [03](issues/03-eab-credentials.md) | `TestEABIssueNoDeployUsesOfficialFlagsAndProtectsAllOutput` |
| 13 | 环境变量值 | 03、07 | `TestEABSourcesAreResolvedIntoCertificateSnapshot`、`TestSharedEABAccountAcrossCertificatesRotationAndRecovery/values` |
| 14 | 文件来源 | 03、07 | 同上 `/files` |
| 15 | 每项唯一来源 | 03 | `TestEABRejectsInvalidSourcesEvenForUnusedProfiles` |
| 16 | 启用完整／禁用无残留 | 03 | `TestEABRejectsInvalidSourcesEvenForUnusedProfiles` |
| 17 | 缺失／不可读／空安全失败 | 01、03 | `TestEABRejectsInvalidSourcesEvenForUnusedProfiles` |
| 18 | 未使用 CA 同样校验 | 01、03 | `TestEnabledEABResolvesEvenForUnusedCA`、`TestEABRejectsInvalidSourcesEvenForUnusedProfiles` |
| 19 | 旧格式／未知字段拒绝 | 01 | `TestNamedCAConfigurationRejectsInvalidProfilesAndRemovedForms` |
| 20 | 多证书共享账户 | [02](issues/02-shared-account-issuance.md)、07 | `TestSharedAccountIssueReusesRegistrationAcrossCertificates`、`TestSharedEABAccountAcrossCertificatesRotationAndRecovery` |
| 21 | 不同名称隔离 | 02 | `TestAccountIdentityChangesIsolateRegistration` |
| 22 | 私钥／快照／部署独立 | 02、07 | `TestSharedEABAccountAcrossCertificatesRotationAndRecovery`、`TestSharedEABSnapshotsDeployDespiteAccountFaultAndRefuseChangedCA` |
| 23 | 名称／完整 URL／邮箱决定身份 | 01、02 | `TestAccountIdentityIsAnImmutableConfigurationSnapshot`、`TestAccountIdentityChangesIsolateRegistration` |
| 24 | 同主机不同路径隔离 | 02 | `TestAccountIdentityChangesIsolateRegistration` |
| 25 | 新身份独立申请 | 02、05 | `TestAccountIdentityChangesIsolateRegistration`、`TestCASwitchIssuesWithoutWaitingForRenewal` |
| 26 | EAB 轮换复用账户／证书 | 03、07 | `TestEABRotationReusesCertificateAndErrorsRetainCause`、`TestSharedEABAccountAcrossCertificatesRotationAndRecovery` |
| 27 | DNS／密钥类型／阈值不换账户 | 01、02、07 | `TestAccountIdentityIsAnImmutableConfigurationSnapshot`、`TestSharedAccountIssueReusesRegistrationAcrossCertificates` |
| 28 | 真正首次使用自动注册 | 02、07 | `TestAccountFirstUseSerializesAcrossRealCLIProcesses`、共享 EAB 注册计数 |
| 29 | 原身份／密钥恢复 | [04](issues/04-account-recovery.md)、07 | `TestSharedAccountRecoveryPreservesOriginalIdentityAndKey`、共享 EAB 四种来源恢复 |
| 30 | 故障拒绝替代注册 | 02、04 | `TestUsedAccountFaultNeverSilentlyRegistersAgain`、`TestAccountNativeDirectoryLossNeverRegistersReplacement`、`TestFailedAccountRecoveryPreservesNativeAndPublishedMaterial` |
| 31 | 健康 CA 继续 | 04、05 | `TestAccountFaultDoesNotBlockHealthyCA`、`TestCAAccountFaultDoesNotBlockMatchingDeployOrHealthyCA` |
| 32 | issue／once／daemon 立即用新身份 | [05](issues/05-ca-switch-deployment.md) | `TestCASwitchIssuesWithoutWaitingForRenewal`、`TestCASwitchDaemonUsesNewIdentityAndOfficialRenewal` |
| 33 | renew 不初始化其他身份 | 05 | `TestCASwitchFailurePreservesOutputsAndRenewDoesNotInitialize` |
| 34 | 官方普通续期／ARI | 05 | `TestCASwitchDaemonUsesNewIdentityAndOfficialRenewal`；真实 CA 时间行为未执行 |
| 35 | 切换失败保留旧材料 | 05 | `TestCASwitchFailurePreservesOutputsAndRenewDoesNotInitialize`、`TestCASwitchCLIFailureCannotPublishThroughDeployment` |
| 36 | force 不绕过来源不匹配 | 05、07 | `TestCAStatusAndDeploymentRefusal`、`TestSharedEABSnapshotsDeployDespiteAccountFaultAndRefuseChangedCA` |
| 37 | 已部署材料保留 | 05 | `TestCAStatusAndDeploymentRefusal`、`TestCASwitchCLIFailureCannotPublishThroughDeployment` |
| 38 | 账户故障允许匹配快照部署 | 04、05、07 | `TestAccountFaultAllowsMatchingDeployment`、`TestSharedEABSnapshotsDeployDespiteAccountFaultAndRefuseChangedCA` |
| 39 | 事件／部署重试不复活旧策略 | 05、07 | `TestCADeploymentRetryAndReconcileCannotReviveOldPolicy`、`TestSharedEABIdentityInvalidatesRetriesAndConflictingProcesses` |
| 40 | 文本／JSON CA 来源及匹配 | 05 | `TestCAStatusAndDeploymentRefusal` |
| 41 | 日志指明身份／阶段／处理 | 05 | `TestCASwitchFailureLogsIdentitiesStageAndRemedy` |
| 42 | 输出／状态凭据脱敏 | 03、07 | `TestEABIssueNoDeployUsesOfficialFlagsAndProtectsAllOutput`、`internal/cli.TestPublishedCAExamplesValidateWithoutSideEffects` |
| 43 | status／validate 只读 | 01、05、06、07 | `internal/cli.TestValidateNamedCAsIsReadOnlyAndRejectsUnsafeConfigurations`、`TestSharedEABIdentityInvalidatesRetriesAndConflictingProcesses` |
| 44 | daemon 配置重启生效 | [06](issues/06-active-config-conflicts.md) | `TestManagerRetainsStartupConfiguration` |
| 45 | 单任务固定快照 | 06 | `TestSnapshotOwnsMutableConfiguration`、`TestManagerRetainsStartupConfiguration` |
| 46 | 活动 daemon 拒绝冲突写命令 | 06、07 | `TestPolicyOwnershipCLIConflicts`、`TestSharedEABIdentityInvalidatesRetriesAndConflictingProcesses` |
| 47 | 拒绝冲突第二 daemon | 06、07 | 同上，含 daemon 子命令退出 78 |
| 48 | 冲突下只读放行 | 06、07 | 同上，status／validate 通过且业务状态不变 |
| 49 | 同账户并发至多注册一次 | 02、04 | `TestAccountFirstUseSerializesAcrossRealCLIProcesses`、`TestSharedAccountRecoverySerializesAcrossCLIProcesses` |
| 50 | 取消／死亡释放所有权 | 04、06 | `TestRecoveryCancellationTimeoutAndProcessDeathReleaseOwnership`、`TestPolicyOwnershipSurvivesOneOwnerAndReleasesAfterHardDeath` |
| 51 | Hook／发布锁及路径 | 02 | `TestHookCompletesWhileParentOwnsCertificateLock`、`TestHookRejectsForeignIdentityAndPathsWithoutRawErrors`、`TestPublicationFailureDoesNotInvokeLegoAgain` |
| 52 | no-deploy 不初始化 Docker | 02、03 | `TestLifecycleNoDeployAndDisabledDockerNeverInitializeClient`、`TestEABIssueNoDeployUsesOfficialFlagsAndProtectsAllOutput` |
| 53 | 全配置本地校验 | 01、03、07 | `internal/cli.TestValidateNamedCAsIsReadOnlyAndRejectsUnsafeConfigurations`、`internal/cli.TestPublishedCAExamplesValidateWithoutSideEffects` |
| 54 | 完整新示例及 EAB 四来源 | [07](issues/07-examples-and-acceptance.md) | `config.example.yaml`、`examples/eab.yaml`、`docs/ca-profiles.md`；公开 CLI 示例验证 |
| 55 | 共享账户备份／排查 | 07 | `docs/ca-profiles.md`、README 数据表；真实 Linux 恢复演练待执行 |
| 56 | 公开入口／真实子进程 | 01–07 | 上述 CLI／Manager 测试及 `tests/image/fixture.TestOfflineFixtureManagerAccountReuse` 的独立 fixture RED→GREEN |
| 57 | 集中规则／深模块／小接口 | 01–07 | `docs/adr/0002-ca-account-identity.md`、各票 Module 说明及[独立双轴评审](final-review.md)；Standards 无实质发现，Spec 两项 P2 已修复并独立合并核对 |
| 58 | 依赖／运行约束／三架构 | 07 | 未增加依赖／新框架；最终普通、默认 race、vet 与三架构测试编译见[最终验证](reconcile-readiness.md)，产品构建按内容适用性复用；Linux 产物未运行 |

## 保留的既有保证

全量测试继续覆盖默认 once、无 Docker 初始化、官方续期、Hook 恢复、部署幂等与独立重试、日志级别刷新／脱敏及未知状态 schema 拒绝。07 扩展现有真实子进程标记 `FIXTURE_*` 和 Docker HTTP adapter，没有引入新 Mock 框架。独立镜像 fixture 单独构建并经 Manager 三轮调用，避免仅让主业务 fixture 自证账户布局。

## 证据边界

04 的本机官方 v5.8.2 HTTPS 恢复、03 的本机 EAB 协议探测及各票局部结果在[中央验证](validation.md)分别记录；它们不等于 Manager 产品组合或真实机构。07 的原生 Windows 子进程组合也不证明 Linux flock、s6、Docker Engine、真实挂载、真实机构签发／恢复或硬件断电。独立双轴审查、发现修复和最终完整检查已完成，07 与整体规格为 resolved；此状态不将上述未执行项提升为通过。
