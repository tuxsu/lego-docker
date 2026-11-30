# 01: 具名 CA 选择与只读配置校验

**What to build:** 用户通过新配置声明有序 CA 列表，显式选择或使用当前第一项作为默认 CA，并通过公开 validate 命令获得安全、无副作用的校验结果。

Blocked by: None (can start immediately)

Type: task

Status: ready-for-agent

Spec: [具名多 CA 配置与共享 ACME 账户](../spec.md)

User stories: 1–6, 8–11, 19, 43, 53; cross-cutting: 56–58.

## Acceptance criteria

- [ ] 支持非空、有序的 defaults.cas，包含安全且唯一的名称、有效 ACME Directory URL、必填账户邮箱及 EAB 配置结构；证书通过 ca 引用整项配置。
- [ ] 未填写 ca 时每次加载选择当前第一项；调整顺序只影响隐式选择，不持久化首次默认绑定，不按域名自动路由。
- [ ] 空列表、重复名称、未知引用、无效地址或邮箱、未知字段及旧服务地址／邮箱配置形式均明确报错；不增加独立账户注册地址或证书级邮箱／EAB 覆盖。
- [ ] DNS Provider、DNS 凭据、密钥类型和续期阈值保留全局默认与证书级覆盖，显式零值有效；域名、Cron 和部署规则继续属于证书，其余配置优先级保持不变。
- [ ] 将 CA 名称、完整 Directory URL 和邮箱解析为统一账户身份；同主机不同路径以及同地址不同名称保持可区分，凭据值、凭据文件路径与证书密钥类型不进入账户身份。
- [ ] 公开 validate 命令可验证不需要 EAB 的完整多 CA 配置，输出安全信息且不联系 CA、不注册账户、不初始化 Docker、不修改受管数据。
- [ ] 解析保留 EAB 字段，完整凭据来源校验及签发接入由 03 交付；分阶段集成不得静默忽略启用的 EAB 而按非 EAB 方式发起操作。
- [ ] 通过公开配置／CLI 入口覆盖显式与默认选择、重排、SAN 集合、错误配置、继承、环境展开、只读性与安全退出码；同步更新本次改动影响的现有基础 fixture 和配置示例。

## Maintainability and review

- [ ] 按 codebase-design 将 CA 选择、继承及身份构造集中在深 Module 中，向调用方提供小且一致的 Interface，避免各命令自行组合字符串或重复合并配置。
- [ ] 复用既有配置解析、错误链、日志脱敏及公开 CLI Seam；不为静态配置引入通用注册器、工厂或新的全局依赖。
- [ ] 交付说明指出规则所属 Module、Interface 的只读与快照约定，以及可观察测试证据，供后续代码审查评估维护性。

## Verification

使用本地配置和临时目录验证，不进行 CA 注册或真实签发。记录实际命令、结果及环境；当前 Windows 禁止 Docker 和 WSL。此票的测试随行为交付，不留到 07 补齐。
