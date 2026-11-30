# CA profiles 验证记录

本记录区分实际执行、编译检查与待执行的真实环境验证。当前 Windows 不执行 Docker 命令、daemon 操作、WSL、真实 CA 注册或签发，不触发远程工作流或发布。

## 开始实施前的基线

- 分支：`integration/ca-profiles`；产品代码基线：`1d20a61ae8fcc0abf8ec33383e28bb7171a779d7`。
- 已确认规格和任务图提交：`9ca6c70`，尚不包含 CA 功能实现。
- 环境：Go `go1.27.1 windows/amd64`，普通测试使用现有环境配置。
- 实际执行 `go test -count=1 -timeout=600s ./...`，退出码 0；CLI 62.183s，Manager 54.296s，配置、证书、日志、Docker HTTP fixture、存储、示例验收和 agentops 等包通过。
- 上述测试是已有代码基线验证，不是新 CA 配置、账户共享或恢复能力已经通过的证据。

## 实施期证据

各 ticket 的 Answer 记录该票实际执行的命令、代码版本和环境。合并后的组合验证及独立 Standards／Spec 审查在完成后补充。

## 待 Linux 验证

- 官方 Lego CLI 对真实测试 CA 的注册、EAB、原账户恢复和账户复用。
- Linux 本地文件系统上的 flock、进程死亡恢复及原子发布运行效果。
- 三种目标架构的镜像构建、s6 生命周期和 Docker Engine 实际部署；交叉编译及 HTTP fixture 不代替这些验证。
