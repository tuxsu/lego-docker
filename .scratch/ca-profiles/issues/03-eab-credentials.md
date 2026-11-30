# 03: EAB 凭据接入与安全保护

**What to build:** 用户提供 EAB KID/HMAC 后，通过环境或凭据文件配置完成所选 CA 的单张证书签发；配置、子进程和错误输出全程保护敏感值。

Blocked by: 01

Type: task

Status: ready-for-agent

Spec: [具名多 CA 配置与共享 ACME 账户](../spec.md)

User stories: 12–18, 26, 42; cross-cutting: 43, 52–54, 56–58.

## Acceptance criteria

- [ ] 支持 eab.enabled、kid、hmac、kid_file、hmac_file；每项凭据在值和文件之间互斥，允许 KID 与 HMAC 使用不同来源，值支持既有环境引用。
- [ ] 启用 EAB 时两项均完整、非空且符合固定 Lego 版本所需格式；禁用时拒绝残留凭据字段；缺项、同项冲突、空白／非法值、缺失环境引用、不可读或空文件均明确失败。
- [ ] 所有 CA 配置一视同仁地完成本地校验，包括未被证书选择的项；读取有界并复用既有安全文件与环境展开机制，不通过注册或探测请求验证凭据可用性。
- [ ] 通过 issue --no-deploy 使用固定官方参数 --eab、--eab.kid、--eab.hmac 或该版本经核实的等效受控环境输入，完成单张证书的 EAB 注册与签发。
- [ ] 可信 CA 参数与 DNS Provider 环境分开处理，继承环境不能覆盖 CA、账户、EAB 或强制续期行为；不静默降级为非 EAB 签发，不增加 Manager 自动领取 EAB 的服务。
- [ ] 已注册账户更新 KID/HMAC、来源值或来源文件后仍复用账户，不因更新重建、重新绑定或强制签发；明确新凭据仅供后续需要注册的操作使用。
- [ ] KID/HMAC、DNS 凭据及其嵌入错误、子 Logger、子进程 stdout/stderr 的值均不泄露到日志、CLI 输出或 Manager 状态，不记录完整 argv、环境和配置。
- [ ] 保留错误链、任务边界日志、有界持续输出消费、超时取消与 no-deploy 无 Docker 初始化保证。
- [ ] 用公开配置／CLI、真实 fixture 子进程覆盖来源组合、未使用 CA 校验、参数传递、账户再次使用及脱敏；同步提供可验证的 EAB 示例。

## Maintainability and review

- [ ] 按 codebase-design 复用凭据读取、官方进程调用及统一脱敏 Module，集中维护 EAB 来源选择和校验，避免独立的 EAB 日志或凭据框架。
- [ ] 复用既有进程 Seam，不为本票另建 ACME Adapter 或仅供测试的生产入口；Interface 隐藏文件读取与敏感值处理细节。
- [ ] 交付说明明确敏感值生命周期、错误契约及脱敏测试证据，供代码审查检查职责归属和维护成本。

## Verification

此票功能上仅依赖 01，可在未完成 02 的共享账户能力时验证单张证书。两者可能修改相同 Module，应协调实际写入范围，不为了并行制造额外抽象。EAB 与共享账户的组合场景在 07 验证，局部行为测试在本票完成。当前 Windows 禁止 Docker、WSL 和真实签发。
