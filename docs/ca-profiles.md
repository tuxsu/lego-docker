# CA 配置与共享账户

`defaults.cas` 是有序列表，每项必须有唯一 `name`、完整 ACME Directory `server` 和有效 `email`。证书的 `ca` 按名称选择；省略时，每次加载都选择当前列表第一项。重排会改变隐式选择，固定选择应显式填写。没有自动故障切换。域名、通配符 SAN、Cron、部署目标仍属于证书，DNS Provider、DNS 凭据、`key_type` 和 `renew_days` 仍支持默认值及证书覆盖。

[完整配置](../config.example.yaml) 展示两个 CA，以及默认和显式选择同一 Staging CA 的两张证书；它们有独立 DNS Token、密钥类型、续期阈值和部署目标。[业务启动配置](../examples/config.yaml) 继续使用 Staging。[EAB 完整配置](../examples/eab.yaml) 展示共享 EAB 账户的两张证书。示例邮箱、域名和凭据需由操作者替换；某个邮箱格式有效不保证任何机构接受注册，EAB 也须自行向所选机构获取。

旧 `defaults.email`、`defaults.server`、旧 CA 结构和证书级邮箱／EAB 覆盖不兼容；不要把旧配置直接交给新版本。先备份，再按新模板迁移并执行 `validate`。未知字段、空 CA 列表、重复名称和未知引用均拒绝。

## EAB 来源与 Secret 挂载

KID 和 HMAC 各自只能选择值或文件之一，两项可独立组合：

```yaml
# 值；环境变量引用在加载时解析
eab: {enabled: true, kid: "${EAB_KID}", hmac: "${EAB_HMAC}"}
# 两个文件
eab: {enabled: true, kid_file: "${EAB_KID_FILE}", hmac_file: "${EAB_HMAC_FILE}"}
# 混合，完整示例采用此形式
eab: {enabled: true, kid: "${EAB_KID}", hmac_file: "${EAB_HMAC_FILE}"}
# 反向混合
eab: {enabled: true, kid_file: "${EAB_KID_FILE}", hmac: "${EAB_HMAC}"}
```

这四行是替代形式，不应放进同一个映射。关闭时只写 `eab: {enabled: false}` 或省略，不保留凭据字段。缺失环境变量、不可读／空文件或值与文件同时存在都会失败；未使用 CA 也接受相同校验。文件中的前后空白被去除，Secret 应只含对应值。

参考 [.env.example](../.env.example) 设置 `EAB_DIRECTORY`、`EAB_EMAIL`、`EAB_KID`、`EAB_HMAC_FILE` 和两项 `CF_TOKEN_*`；`EAB_DIRECTORY` 应先选择机构提供的测试端点。Compose 的 `env_file` 将变量传入 Manager，但**不会挂载文件**。使用文件来源时，在自有 Compose override 中增加只读挂载，例如：

```yaml
services:
  lego-manager:
    volumes:
      - ./secrets/eab_hmac:/run/secrets/eab_hmac:ro
```

两文件形式再挂载 KID 文件并设置容器内路径。宿主 Secret、`.env` 和备份不入 Git／镜像；文件应只允许所需身份读取。Manager 的日志和状态会脱敏已知凭据；当前官方 Lego 调用通过 argv 接收 EAB，有权查看宿主进程参数的人可能读到凭据，需限制主机访问。

在已有 Go 环境可先构建原生 Manager，再执行：

```text
manager --config config/config.yaml validate
manager --config config/config.yaml status --output json
```

`validate` 只检查本地配置和凭据，不联系 CA／Docker、不注册、不签发。`status` 同样只读；文本和 JSON 展示 `selected_ca`、`recorded_ca`、`ca_match`（文本有相应标签）。未知来源保持未知，不从证书 Issuer 或当前配置补认来源。验证通过不代表远端账户获准注册。

## 身份、轮换与切换

CA 名称、**完整** Directory URL、邮箱共同决定账户身份，同主机不同路径也隔离。相同三项共享一个账户，账户密钥和各张证书私钥分开；不同名称即使地址和邮箱相同也隔离。EAB 更新、DNS 凭据、证书密钥类型及续期阈值不改变账户身份。更新 EAB 不重建已有账户或重新签发，新的 EAB 用于后续需要注册的操作；密钥类型改变仍可能需要新的证书材料。

daemon 保留启动快照，CA、EAB 和其他业务配置变更需停止旧 daemon、等待任务退出、验证新配置后重启；日志级别刷新不能使 CA 变更生效。共享数据目录存在活动身份所有者时，冲突的 `issue`／默认 `once`／`renew`／`deploy`（含 force）及第二个 daemon 返回 78 并提示重启；`status` 和 `validate` 仍可用。不能删锁文件解除冲突。

显式更换身份后，`issue`、`once`、daemon 的证书任务会申请匹配材料，不等待旧证书续期窗口；`renew` 只处理所选身份的已有材料，不能用来初始化新 CA。普通续期保留官方 Lego 的 ARI／时间判断，`renew_days: 0` 不覆盖官方默认。切换失败保留旧快照及业务容器中已有文件，但禁止把来源不匹配的快照再次部署，`--force` 也不绕过。修复新 CA 的配置／凭据后用 `issue --no-deploy`，确认状态匹配再部署；也可恢复原配置并重启，先确认旧快照匹配。

## 备份、恢复与排查

停止 daemon 并等所有手动任务结束后，备份完整数据目录、配置及单独保存的凭据，保留 mode／UID／GID。账户原生材料在 `lego/<account-id>/accounts/…`；证书原生资源也在该共享根下。标准证书在 `certificates/<name>/`，来源、调度、部署和恢复材料在 `state/`，账户使用保护在 `state/accounts/`，活动策略记录在 `state/ca-policy.json`，锁在 `locks/`。只备份 PEM 或只备份 `lego/` 不足以完整恢复。

备份含账户私钥与证书私钥，应加密、限制访问。恢复到独立目录，确认没有旧任务写入，再还原全部数据、权限及相同三项身份。先 `validate`、只读 `status`，必要时 `issue --no-deploy` 恢复可用原生输出，匹配后 `deploy`，最后启动 daemon。此处操作步骤仍需在实际 Linux 文件系统演练，Windows fixture 不能证明断电持久性。

| 现象 | 处理 |
| --- | --- |
| 账户 JSON 缺失／损坏，原密钥仍可用 | Manager 尝试在隔离目录向原服务查询原账户；成功后复用原密钥，不注册替代账户。保留失败现场并检查服务／凭据。 |
| 原账户私钥缺失、损坏或原生根整体丢失 | 停止写入并从完整备份恢复；若决定建立独立账户，显式改变身份并评估机构注册政策，不删除保护记录冒充首次使用。 |
| 恢复失败但快照仍有效且匹配 | 可以单独 `deploy`；账户故障不阻止匹配快照，其他健康 CA 继续处理。 |
| 状态显示不匹配／来源未知 | 核对当前三项身份及历史配置；不要编辑元数据或强制部署来伪造来源。 |
| 退出 78、提示配置冲突 | 对齐配置，停止活动 daemon／手动所有者，等待退出后按新配置重启；不要按 PID／文件年龄自行判定失效。 |
| CA 切换失败 | 保留已有有效文件；检查所选 CA、原记录 CA、失败阶段和日志指引，修复后申请或恢复原配置。 |

Linux、本地锁、真实机构、镜像和 s6 的待执行步骤见[验收手册](acceptance.md)，当前证据及 58 条故事追踪见[CA 验收矩阵](../.scratch/ca-profiles/acceptance-matrix.md)。
