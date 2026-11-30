# 13: 完成操作文档及五类生产使用场景验收

Type: task
Status: ready-for-agent
Blocked by: 08, 09, 10, 12

**What to build:** 用户能够按完整中文文档完成初始化、长期运行、手动管理、故障恢复、备份与升级，并依据真实验收记录判断系统可用范围。

**规格关联：** 用户故事 63、69、70；最终核对全部 70 条用户故事及规格约定。

**编码要求：** 编码时尽量优先采用 mattpocock-skills:codebase-design 的设计原则，方便后续代码维护。示例和验收复用真实 CLI/Manager Interface，验证用户可见行为；不为通过验收新增透传层或另写一套业务流程，评审复杂性是否集中在其所属 Module。

## Acceptance criteria

- [ ] 提供完整中文操作文档、完整配置及环境模板、Compose、Nginx/HAProxy/自定义命令和多证书多目标示例；示例与当前真实命令和配置一致，无真实秘密。
- [ ] 文档覆盖默认 once、issue/renew/deploy、no-deploy、名称筛选、status、validate、daemon、Cron/时区、Provider 文件型凭据、force 范围、数据复用、日志、安全、排障及备份恢复升级。
- [ ] 验收 A：validate、issue --no-deploy 后启动 daemon，复用账户和证书，不重复签发，按计划检查并部署。
- [ ] 验收 B：直接 daemon 自动初始化缺失证书并长期运行，同时复用已有材料。
- [ ] 验收 C：daemon 与手动 once、renew、deploy --force、status 同时使用，不重复签发，不破坏文件和状态。
- [ ] 验收 D：新增匹配 Label 的业务容器取得已有证书及目标命令，不产生 ACME 签发。
- [ ] 验收 E：Cron 保留官方续期判断，有更新再导出和部署，单个部署失败只独立重试部署。
- [ ] 安全说明包含 Docker Socket 等同宿主机高权限、只读挂载不限制 Docker API 写操作、配置和容器信任前提、Staging 隔离、日志访问及保留策略。
- [ ] 明确固定目录和远端多文件非事务、单文件 bind mount、Exec 超时不保证杀死远端进程、网络文件系统锁不保证等限制；首次启动缺证书的业务应先预申请。
- [ ] 提供 Linux flock、s6 信号/监督、挂载权限、真实 Docker 及三架构运行的可执行验收步骤；不能用 HTTP mock 或交叉编译代替实际通过。
- [ ] 复核全部用户故事均有实现和测试归属，按已实现、实际执行通过、失败及未执行分别报告；发现问题归属到现有负责票据，不无故扩大范围。

## 执行约束

当前 Windows 不执行 Docker 或 WSL；无法完成的真实 Linux 验收保持未执行并明确交接，不假装完成。所有验收优先本地 mock/Pebble，真实 DNS 仅显式配置 Staging，不进行生产 ACME 压测或自动发布。
