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

### 01：具名配置与只读校验

- 已快进合入 `aa6e6bc53c9b863a2cac0d5c9d88517b025fe4c3`。独立 merger 确认集成树与源树相同，树哈希为 `68c22897f932c79e9d44c6caa518c62261a107ec`，合并前后资格检查通过且双方工作树干净。
- [01 的 Answer](issues/01-named-ca-validation.md#answer) 记录公开配置／CLI 的 RED→GREEN、全量普通测试、全量 race、vet 和差异检查。全量 race 中 CLI 64.765s、Manager 233.285s；missing-list fixture 的覆盖修正也有针对性普通与 race 回归通过，且不改变产品代码。
- 后续合入的研究／交接文档未改变产品和测试内容；merger 复用上述验证，没有因快进合并重复运行同一组耗时测试。树相等仅用于确认内容，不代替命令结果及环境适用性判断。
- 此时共享账户和 EAB 尚未交付；启用 EAB 明确拒绝，避免按非 EAB 方式静默运行。本阶段通过不代表整份 CA 规格通过。

## 待 Linux 验证

- 官方 Lego CLI 对真实测试 CA 的注册、EAB、原账户恢复和账户复用。
- Linux 本地文件系统上的 flock、进程死亡恢复及原子发布运行效果。
- 三种目标架构的镜像构建、s6 生命周期和 Docker Engine 实际部署；交叉编译及 HTTP fixture 不代替这些验证。
