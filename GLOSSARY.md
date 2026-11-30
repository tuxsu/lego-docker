# Lego Manager

Lego Manager 管理证书的生命周期，并将可用证书分发给受管的 Docker 容器。

## Language

**受管证书（Managed Certificate）**：
用户以唯一名称标识的一项证书需求，包含域名集合及签发策略；同一项需求可以关联多个**部署目标**。
_Avoid_: 将单个 PEM 文件称作受管证书

**CA 配置（CA Profile）**：
用户以唯一名称标识的一组 ACME 签发服务及账户配置，供**受管证书**选择使用。
_Avoid_: 将 CA 配置与 DNS Provider 混称

**ACME 账户（ACME Account）**：
向 ACME 签发服务注册的申请者身份；同一**CA 配置**下的多项**受管证书**共用该账户。
_Avoid_: 将 ACME 账户与 DNS Provider 账户、单张证书或证书私钥混称

**账户身份（Account Identity）**：
由 CA 配置名称、完整 Directory URL 和邮箱组成的隔离与匹配依据；改变任一项选择独立的 **ACME 账户**。
_Avoid_: 将 EAB 凭据、DNS 凭据或证书密钥类型当作账户身份

**证书快照（Certificate Snapshot）**：
某次签发所得、彼此匹配的叶证书、证书链和私钥的完整版本。
_Avoid_: 将部署成功状态称作证书快照

**签发（Issuance）**：
通过 ACME 获取满足**受管证书**需求的新**证书快照**，包括首次申请和续期。
_Avoid_: 将文件分发或重载称作签发

**续期检查（Renewal Check）**：
判断已有证书是否应续期的操作；一次检查可以不产生新的**证书快照**。
_Avoid_: 将定时检查等同于强制签发

**部署目标（Deployment Target）**：
一项可信的分发规则，定义容器选择条件、待分发内容及部署后的命令；可以匹配多个**目标容器**。
_Avoid_: 将部署目标等同于单个容器

**目标容器（Target Container）**：
实际接收证书文件的某个运行中 Docker 容器。
_Avoid_: 将容器名称等同于容器身份

**部署协调（Deployment Reconcile）**：
比较已有**证书快照**、**部署目标**和**目标容器**当前状态，并尝试使实际部署符合期望的操作。
_Avoid_: 将部署重试称作续期重试

**部署记录（Deployment Record）**：
某张**受管证书**通过某个**部署目标**向某个**目标容器**部署的结果。
_Avoid_: 用单一的证书成功标记代表全部容器部署成功
