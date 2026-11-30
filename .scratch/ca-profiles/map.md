# 多 CA 配置决策与实施记录

## Notes

2026-12-01：已按 Q1–Q20 和七票任务图在 `integration/ca-profiles` 完成[实施规格](spec.md)，七票及规格均为 resolved。58 条故事有逐项证据；独立双审、两项修复、最终全量普通／race 与合并检查完成，八个临时实现工作树已安全清理，分支和提交保留。实际验证与尚未执行的 Linux 项目分别记录，不将模拟测试视为真实 CA 验收。

## Decisions-so-far

各票条目保留切片交付时的检查边界；最终组合、评审与关闭状态以 07 和[中央验证](validation.md)为准。

- [独立最终评审与修复](final-review.md) 已完成：Standards 无实质发现；Spec 两项 P2 由同一名全新实现代理修复并由全新合并代理核对。完整 race 随后暴露的既有事件测试顺序假设已通过真实前基线受控对照定位，仅修正测试就绪条件；原风暴、串行和取消断言保留。最终默认全量 race 通过（Manager 527.449s），证据见[就绪条件修正](reconcile-readiness.md)。

- [07 示例、恢复指引与整体验收](issues/07-examples-and-acceptance.md#answer) 已完成：独立 image fixture 经公开 Manager 入口实际 RED→GREEN，四种 EAB 来源的双证书共享／轮换／恢复及冲突、旧重试失效、匹配部署组合通过；完整配置、Secret 挂载、备份排查与 58 条故事矩阵已落库。修复后的全量普通、默认全量 race、vet、格式／模块校验及合并后定向回归通过；原生和三架构产品构建按内容适用性复用，变更后的测试程序另行三架构编译通过。07 和规格均关闭；Windows 证据不代表 Linux／真实 CA／镜像／s6。

- [05 CA 身份切换与安全部署闭环](issues/05-ca-switch-deployment.md#answer) 已完成并合入 06：共享材料匹配规则、完整非敏感重试/缓存身份、只读 CA 来源状态和安全日志；失败切换不能经 CLI 后续部署悄悄发布，普通/force 在 Docker HTTP 前拒绝不匹配，账户故障不阻断匹配快照或健康 CA。公开 CLI/Manager、真实子进程及 Docker HTTP fixture 覆盖切换、Hook/导出失败保护、daemon 下一任务、事件/协调/独立重试。独立 05 普通全量及合并 06 后相关普通/race、vet、三架构编译通过；保留 Snapshot/ownPolicy 契约。最终组合全量/race、独立双审和真实 Linux/CA 验收边界见 Answer，整体规格仍 claimed。

- [06 跨进程 CA 配置冲突保护](issues/06-active-config-conflicts.md#answer) 已完成 Windows fixture 验证：Manager 深拷贝启动配置；共享 OS 所有权贯穿修改批次及 daemon 清理，以有效证书→完整 CA 身份绑定判断冲突，凭据／未使用 profile／显式绑定后的列表重排不误报。冲突修改命令与第二 daemon 返回 78＋restart，只读诊断仍可用；真实进程覆盖同配置协作、取消、硬杀最后所有者后残留记录接管及无 Lego/目标访问。普通全量、两组定向 race、vet、三架构 Linux 编译及合并最新 integration 后回归通过；Linux 运行和默认完整 race 未执行，精确版本与锁协议见 Answer。

- [04 已有账户恢复与中断保护](issues/04-account-recovery.md#answer) 已完成 Windows 切片：在既有账户锁和 Lego 入口内使用官方恢复命令及确认 stdin；独立工作目录保护原密钥，验证同一公钥后仅原子替换账户 JSON，拒绝不明来源和无有效原密钥。修正实际 v5 `id`／`registration.accountURL` 不兼容并以独立字面量回归 RED→GREEN。真实子进程覆盖部分保存、中断／重试、双 CLI 同账户、健康 CA 和匹配部署；普通全量、最终定向普通／race、vet 与三架构 Linux 编译通过。Linux 父进程硬死清理、真实 CA、默认全量 race 和 EAB 组合未验收，见 Answer；整体规格仍 claimed。

- [01 具名 CA 选择与只读配置校验](issues/01-named-ca-validation.md#answer) 已完成：`config.Load` 统一选择／继承，`Certificate.AccountIdentity()` 提供不可变完整身份；公开 validate 无 CA／Docker 请求及受管写入，启用 EAB 在 03 交付前明确拒绝。普通／race 全量测试、定向配置／CLI 校验及 vet 通过，提交与环境证据见该票 Answer。

- [03 EAB 凭据接入与安全保护](issues/03-eab-credentials.md#answer) 已完成本地来源解析、固定官方参数调用及统一日志保护：全部 CA 均校验，凭据为任务快照且不进入账户身份；KID／HMAC／来源轮换不增加有效证书的 Lego 调用。公开 CLI＋真实子进程覆盖 no-deploy、恶意环境、分片与长行脱敏及错误链。普通全量、EAB 定向 race、vet 通过；实际 CA、Linux 与共享账户组合未执行，Windows symlink 用例因权限不足未执行。

- [02 共享 ACME 账户完成证书签发](issues/02-shared-account-issuance.md#answer) 已完成并合入 03 验证：完整 CA 身份选共享原生根和官方 `--account-id`，证书名／密钥类型隔离叶资源，模式 2 快照记录非敏感 CA，账户锁在 Lego 入口集中拥有。首次使用证据位于 `<data>/state/accounts/<account-id>.json`，整个原生目录丢失仍拒绝替代注册；04 在此入口后交付原身份恢复。真实进程 fixture 覆盖复用、隔离、并发、取消、故障及 Hook；最终普通全量、相关 race、vet 和三架构 Linux 编译通过。真实 CA／Linux 运行和最终默认全量 race 未执行；精确版本及证据见 Answer。

- 每项受管证书选择一个 CA；例如 example.com 与 *.example.com 作为同一项需求时，全部 SAN 使用同一个指定 CA。
- 在 defaults 中集中定义多个 CA，证书显式选择具名 CA；未指定时使用配置中第一个 CA，不增加自动域名匹配规则。
- 不保留旧版 defaults.server 或证书级 server 的配置兼容要求；项目仍处于开发阶段，尚未生产使用。
- 用户要求根据 Lego 官方文档核实服务地址、邮箱、账户注册认证、EAB，以及 DNS 凭据、域名、密钥类型、续期阈值的配置边界。
- 每次加载配置按当前列表解析默认 CA，不持久化首次默认选择；重排列表会改变未显式选择 CA 的证书策略。
- 已选 CA 失败时不自动切换到其他 CA；空列表、重复名称或显式引用未知 CA 应在配置校验时报错。
- 更换 CA 是签发策略变化：issue、once 或 daemon 下一次证书任务申请新 CA 的证书，不等待旧证书续期窗口；renew 只处理当前所选 CA 已有材料，缺少时提示先执行 issue，不以强制续期实现切换。
- 固定 Lego v5.8.2 的账户参数和注册行为已核对官方源码，见 [官方事实记录](research.md)；产品边界已按 Q1–Q20 确认，官方事实与产品取舍分别记录。
- 切换 CA 失败时保留旧有效材料，已部署业务可继续使用；Manager 不再向目标部署与当前 CA 配置不匹配的旧证书，force 也不绕过检查。必须在日志中明确解释暂停部署的原因，便于排查和处理；不能泄露认证凭据。
- EAB KID/HMAC 由用户提供，不增加 Manager 自动领取 EAB 的服务。
- Q8 完整候选配置已获确认：defaults.cas 为有序具名列表，每项包含 name、server（ACME Directory URL）、email、eab.enabled/kid/hmac；不增加独立账户注册地址。证书通过 ca 引用整项配置，不另行覆盖其中的邮箱和 EAB。
- DNS Provider、DNS 凭据 env、key_type 和 renew_days 保留在 defaults，并允许证书级覆盖；域名、Cron、部署目标属于证书。缺省 Cron 继承 scheduler.cron。
- 展示的环境变量引用方式获接受。CA 列表只集中管理服务与账户配置，不将 DNS 凭据混入 CA 项。
- Q11 已确认：EAB 支持 kid/hmac 值（含环境变量引用）或 kid_file/hmac_file 文件引用。每项值与文件互斥；启用时两项都必须有效，禁用时不允许残留凭据字段；文件读取失败或内容为空应报错且不得输出凭据。
- Q12 已确认：不增加 CA 配置热重载，daemon 重启生效；手动业务命令在自身启动时读取配置，一次任务使用固定配置。
- Q13 已确认：整份配置严格校验，未使用 CA 也不忽略缺失环境变量、不可读或空凭据文件等问题；不通过实际账户注册或签发来完成配置校验。
- Q14 已经解释并获确认：同一具名 CA 配置下的受管证书共用一个 ACME 账户，新增证书复用账户；每项证书仍独立保存证书材料、证书私钥和部署状态，可使用不同 DNS 凭据。不同名称的 CA 配置默认隔离账户。
- Q15 已确认：更新 EAB 不自动重建或重新绑定已有账户，也不因此重新签发证书；新凭据用于后续需要注册账户的操作。
- Q16 已确认：同一数据目录存在运行中 daemon 时，CA／账户身份配置冲突的签发、续期、部署命令应拒绝执行并提示重启 daemon；status、validate 仍允许；冲突配置的另一个 daemon 也不能同时启动。
- Q17 已确认：每个 CA 配置必须填写有效账户邮箱，包括启用 EAB 的项；不从 DNS Provider 凭据推断，也不允许证书级覆盖。
- Q18 已确认：CA 配置名称、完整 ACME Directory URL、账户邮箱共同确定账户身份；其中任一变化都使用独立账户，并将相关证书视为需要按新配置申请。不同 Directory URL 路径不能因主机名相同而混用账户。旧有效材料仍保留供恢复；更新 EAB、DNS 凭据、证书密钥类型或续期阈值不会仅因此更换账户。
- Q19 已确认：首次使用可自动注册；已有账户材料损坏或丢失时，先尝试保留原身份的恢复，不能恢复则明确报错并提示恢复备份或明确建立新账户，不悄悄注册替代账户。保留已有有效证书；符合当前 CA 配置的证书仍可部署，其他 CA 配置的任务继续。
- Q20 已确认：status 文本和 JSON 均展示当前所选 CA、现有证书记录的 CA，以及是否匹配当前配置；因 CA 不匹配暂停部署时给出明确原因。日志使用相同 CA 名称解释问题和处理建议，不输出 EAB/DNS 凭据。状态查询保持只读，无账户注册和签发。

## Fog

无尚待用户选择的产品边界。账户共享、EAB、恢复、身份切换及配置冲突已有 Windows 公开入口、真实子进程和 HTTP fixture 证据，固定官方 CLI 的本机合成 HTTPS 探测另列；真实 CA、Linux 文件系统／硬死／断电、镜像、挂载部署和 s6 运行仍未执行，不扩大已验证保证。

## Scope boundary

- 本次已按确认规格完成 Go 配置、账户和来源匹配、跨进程策略所有权、配套示例及验证；没有借此升级依赖或更换运行技术栈。
- 实现继续保留证书与部署解耦、跨进程锁、有效材料保护、只读查询和脱敏要求；共享账户没有取消各证书自身的隔离。
- 不增加 CA 自动故障切换、自动领取 EAB、CA 配置热重载、旧配置兼容、账户管理后台或证书历史版本管理。
- CA 名称、地址、邮箱是身份因素，EAB 值或凭据文件路径不是；不得把凭据内容写入状态和日志。
- Q9 的暂停部署只针对证书与所选 CA 身份不匹配；Q19 的账户故障不能被泛化为禁止部署符合当前配置的已有证书。
- 手动命令和 daemon 共享数据时，既要以锁防止同时写入，也要检查 CA／账户身份配置冲突，不能仅靠任务串行化。
