# lego-docker

项目地址：[github.com/tuxsu/lego-docker](https://github.com/tuxsu/lego-docker)。

Lego Manager 用官方 Lego CLI 管理多张证书，通过 Docker SDK 按 Label 分发已有证书并执行重载命令。支持 Linux amd64、arm64、arm/v7；镜像用 s6-overlay 监督，续期调度在 Go 进程内完成，不使用 crond。

**当前交付边界：** Windows Go 测试、进程 fixture、SDK HTTP/TLS 协议测试及交叉编译已有通过记录；真实 Linux、Docker、s6、业务 TLS 和发布工作流尚未执行。请先看[验收步骤与 A–E 场景](docs/acceptance.md)、[70 条故事矩阵](.scratch/lego-manager/acceptance-matrix.md)、[交付报告](.scratch/lego-manager/delivery-report.md)，不要将“已实现”理解为生产验收通过。

## 首次使用

以下命令供 Linux Docker 主机执行；本次 Windows 开发没有执行它们。需要 Docker Compose 支持可选 `env_file`、本地可靠文件系统及访问 DNS Provider 的网络。镜像本身不需要 Docker CLI。示例默认 Let’s Encrypt **Staging**，必须替换域名、邮箱和凭据；占位域名不能完成签发。

```sh
cp .env.example .env
chmod 600 .env
mkdir -p config data
chmod 700 config data
cp config.container.example.yaml config/config.yaml
# 编辑 .env 的 CF_DNS_API_TOKEN，以及 config/config.yaml 的真实域名/邮箱。
docker compose build lego-manager
docker compose run --rm lego-manager validate
docker compose run --rm lego-manager issue --no-deploy
docker compose run --rm lego-manager status --output json
docker compose up -d lego-manager
docker compose logs --tail 100 lego-manager
```

此最小配置禁用 Docker 分发，不挂 Socket。`issue --no-deploy` 和 daemon 必须使用相同的配置、Server 和 `./data`；后续启动复用原生账户及证书。`scheduler.run_on_start: false` 只禁止对已有证书立即做续期检查，**缺失证书仍自动初始化**。需要业务部署时采用下面的完整示例。

无参数二进制和镜像执行一次 `once` 后退出；根 `compose.yaml` 显式执行 daemon。Compose 使用 `restart: "no"`：s6 会恢复 daemon 的异常退出，永久配置错误退出 78 会终止容器。Engine/主机重启后需要运维重新启动容器；若另配宿主监督策略，应保留永久错误不循环重启的语义。

## 命令与返回值

二进制形式为 `lego-manager [全局选项] <命令> [选项]`。容器中用 `docker compose run --rm lego-manager ...` 执行独立进程，与 daemon 共享数据和锁；不会顺带启动第二个后台 daemon。

| 命令 | 行为 |
| --- | --- |
| 无子命令 / `once` | 缺失或策略不符时申请，已有证书做普通续期检查，再按需部署 |
| `issue` | 初始化缺失或不符配置的证书；符合配置的已有证书只恢复/复用 |
| `renew` | 只检查已有证书；不初始化缺失证书 |
| `renew --force --name example-com` | 只对明确选择的证书强制续期，可能触发 ACME 限流 |
| `deploy` / `deploy --force` | 只分发现有有效快照；force 重复复制和重载，可不指定名称，不调用 ACME |
| `daemon` | 启动初始化、Cron 检查、独立持久退避、Docker Events 与周期部署协调 |
| `status --output text` / `status --output json` | 查看材料、有效期、配置匹配、部署及计划；JSON 是数组 |
| `validate` | 严格加载配置和凭据文件，报告有效设置；不创建数据目录，不访问 Docker/ACME |
| `version` / `help` | 无需有效配置；version 显示 Manager、Lego、Go 及构建信息 |

`once/issue/renew/deploy/daemon/status` 支持 `--name`；不指定表示全部。未知名称失败。`once/issue/renew/daemon --no-deploy` 完全跳过 Docker 初始化；`docker.enabled: false` 也可使签发独立运行。不要将隐藏的内部 `hook` 当作运维命令。

```sh
docker compose run --rm lego-manager once --name example-com
docker compose run --rm lego-manager renew --name example-com --no-deploy
docker compose run --rm lego-manager deploy --force --name example-com
docker compose run --rm lego-manager status --name example-com --output json
```

单次业务命令执行一轮，尽力处理其余健康证书及容器，汇总失败后返回非零；不会等待 daemon 的长期退避。成功为 0，永久配置/不兼容持久状态等错误为 78，其余失败为非零。daemon 中单张证书或单个目标失败保留结果并独立重试，不使整体退出。`status` 诊断写 stderr，结果写 stdout；它可能创建锁文件，但不签发、不部署、不改写业务状态。

## 配置与凭据

[完整配置](config.example.yaml)展示两张证书、不同 Cron/凭据、多目标、逐文件权限及自定义 argv；[最小容器配置](config.container.example.yaml)用于仅签发；[可组合的 Nginx/HAProxy 配置](examples/config.yaml)对应下面的业务示例。

配置采用严格 version 1 YAML：拒绝未知字段、重复键/名称、别名/merge、空值、多文档、非法域名/路径/权限及非五段 Cron。配置上限 1 MiB。`defaults.cas` 必须是非空有序列表，每项设置唯一安全的 name、完整 ACME Directory server 和必填 email；证书通过 `ca` 选择整项配置，省略时每次加载使用当前第一项。旧 defaults 或证书级 email/server 写法不再接受。`defaults` 仍可设 dns、key_type、renew_days、env，证书级覆盖这些值及 cron，只有 DNS Provider 相同才继承全局凭据环境；显式 `renew_days: 0` 保持有效。域名集合是权威集合，删除的 SAN 不会被默默保留。

**升级提示**　省略 `key_type` 时，默认值已从 `ec256` 改为 `ec384`。已有证书若依赖旧默认值，下次签发任务会按新密钥类型申请匹配的证书。如需沿用原类型，请在升级前显式设置 `defaults.key_type: ec256` 或对应证书的 `key_type: ec256`。证书级配置优先。

| 设置 | 从高到低的选择顺序 |
| --- | --- |
| 配置文件 | `--config`、`CONFIG_FILE`、`/config/config.yaml` |
| 数据目录 | `--data-dir`、`DATA_DIR`、`storage.path`、`/data` |
| 日志级别/格式 | `--log-level`/`--log-format`、`LOG_LEVEL`/`LOG_FORMAT`、`logging`、内置默认 |
| 时区 | `TZ`、`timezone`、UTC |
| Docker 地址 | YAML `docker.host`、`DOCKER_HOST`、`unix:///var/run/docker.sock` |

仅对应的显式覆盖生效；环境变量不会自动覆盖任意 YAML 字段。`${NAME}` 在 YAML 字符串解析后展开，缺失时报错；值不能注入新 YAML 字段。配置有引用时，validate 也必须能读到该变量/文件。

文件型 Provider 凭据示例见 [provider-file.yaml](examples/provider-file.yaml)。在 `secrets/cloudflare_token` 放入真实 Token，限制目录与文件权限，将目录只读挂入容器并将该示例复制到 `config/config.yaml`：

```sh
chmod 700 secrets
chmod 600 secrets/cloudflare_token
# .env 中 CF_TOKEN_FILE=/run/secrets/cloudflare_token
docker compose run --rm -v ./secrets:/run/secrets:ro lego-manager validate
docker compose run --rm -v ./secrets:/run/secrets:ro lego-manager issue --no-deploy
```

长期使用时也要给 daemon 配置同一只读挂载；可在本地 Compose override 添加该目录。Loader 保留官方 DNS `*_FILE` 路径给 Lego，同时读取内容用于脱敏；文件必须是非符号链接的非空普通文件，最多 64 KiB。不同 Provider 使用其官方变量名，不能假设所有 Provider 都接受 Cloudflare 名称。凭据不应进入 git、构建参数、镜像或状态；DNS 凭据通过环境提供。

EAB 示例见 [eab.yaml](examples/eab.yaml)。在 CA 项设置 `eab.enabled: true`，KID 通过 `kid` 或 `kid_file` 二选一，HMAC 通过 `hmac` 或 `hmac_file` 二选一；可混用来源，值和文件路径均支持 `${NAME}`。KID 不得为空或包含空白／控制字符；HMAC 必须为 base64url，支持有／无 padding。文件遵循上述安全读取规则，读取后移除首尾空白。禁用 EAB 时不得保留凭据字段；未选中的 CA 也会校验。`validate` 只验证本地格式与可读性，不证明凭据能在 CA 注册。

先设置示例引用的 `EAB_DIRECTORY`、`EAB_EMAIL`、`EAB_KID`、`EAB_HMAC_FILE` 和 `CF_DNS_API_TOKEN`，将 HMAC 文件只读挂载到容器，再执行 `lego-manager validate --config /config/eab.yaml` 和 `lego-manager issue --config /config/eab.yaml --no-deploy`。Directory、邮箱和 EAB 凭据由用户从 CA 获取；Manager 不提供自动领取服务。

EAB 值在加载时固定，手动命令下次启动或 daemon 重启后读取变更；轮换不改变账户身份，不强制签发或重新绑定已有账户，新值仅用于后续需要注册的操作。当前 Manager 实现通过镜像内固定版本的 Lego 官方参数 `--eab --eab.kid <值> --eab.hmac <值>` 将凭据传入 argv，因此宿主特权进程检查可能看到参数，应限制宿主进程访问。Manager 不输出完整参数、环境或配置；EAB 值及来源路径进入统一脱敏集合，覆盖错误、子 Logger 与有界 stdout/stderr。

## Nginx 与 HAProxy 首次启动

固定镜像、三平台摘要、用户和信号的原有核验记录见[示例研究](.scratch/lego-manager/research/examples.md)。本示例没有隐含 reload 辅助程序。Nginx 先 `nginx -t` 再 `nginx -s reload`；HAProxy 先配置检查再向 PID 1 发 SIGUSR2，使用固定镜像入口的 master-worker 模式。HAProxy 命令中的 `/bin/sh` 是对此已知镜像的显式选择。

1. 将 `examples/config.yaml` 复制到 `config/config.yaml`；修改真实域名、邮箱、`.env` 的 `CF_TOKEN_COM`。修改 Nginx 的 server_name。两个服务可共用同一张证书。
2. 先预申请。必须加载 TLS 材料才能启动的应用无法靠“给运行中容器分发”解决首次缺证书：

```sh
docker compose run --rm lego-manager validate
docker compose run --rm lego-manager issue --no-deploy
sudo install -d -m 0750 -o 0 -g 0 example-runtime/nginx
sudo install -m 0644 -o 0 -g 0 data/certificates/example-com/fullchain.pem example-runtime/nginx/fullchain.pem
sudo install -m 0600 -o 0 -g 0 data/certificates/example-com/privkey.pem example-runtime/nginx/privkey.pem
sudo install -d -m 0750 -o 99 -g 99 example-runtime/haproxy
sudo install -m 0600 -o 99 -g 99 data/certificates/example-com/combined.pem example-runtime/haproxy/example.pem
```

3. 启动业务、验证，再启动 Manager：

```sh
docker compose -f compose.yaml -f examples/compose.services.yaml up -d nginx haproxy
docker compose -f compose.yaml -f examples/compose.services.yaml exec -T nginx nginx -t
docker compose -f compose.yaml -f examples/compose.services.yaml exec -T haproxy haproxy -c -f /usr/local/etc/haproxy/haproxy.cfg
docker compose -f compose.yaml -f examples/compose.services.yaml up -d lego-manager
docker compose -f compose.yaml -f examples/compose.services.yaml run --rm lego-manager deploy
docker compose -f compose.yaml -f examples/compose.services.yaml run --rm lego-manager status --output json
curl -k --resolve example.com:8443:127.0.0.1 https://example.com:8443/
curl -k --resolve example.com:9443:127.0.0.1 https://example.com:9443/
```

`-k` 只用于此 Staging 验证，生产应移除并使用可信链。示例端口仅绑定本机回环。HAProxy 官方用户是 UID/GID 99，首次复制和**每次后续部署**都用 99:99、PEM 0600。启用 user namespace/rootless Docker 时，先按实际映射调整宿主所有权并完成权限验收。

挂载的是独立、可写的业务证书**目录**。应用配置可只读，API 写入的证书路径不能只读；单文件 bind mount 也不能适配 inode 替换。不要把 Manager 私有的 `/data` 原生/恢复目录当作业务可写目录。Socket 的 `:ro` 仅作用于挂载，不禁止 API 写操作。

## 多证书、多目标与自定义命令

`config.example.yaml` 包含 example-com 与 example-net，分别引用 `CF_TOKEN_COM`、`CF_TOKEN_NET`，并给 example-com 配置 Nginx、HAProxy、自定义应用三个目标。使用前配置相应应用和 Label；该完整模板不是上面的两服务示例的直接替代品。多个 Label 是 AND，匹配全部运行中容器；空值表示该 Label 必须存在。无匹配记录 pending，已有证书仍保留。

`files` 支持 cert、chain、fullchain、key、pem；对应标准文件见下面目录表。路径必须为干净的 Linux 绝对路径，mode 为八进制数或带引号的八进制字符串；key/pem 默认 0600，其余 0644。UID/GID 默认 0。潜在匹配同一容器的目标不能写相同或祖先冲突路径；用互斥 Label 或不同路径消除冲突。

自定义示例的契约是：**由你自己的可信镜像**预装 `/app/server`（支持 `--check-config`）及 `/app/reload.sh`，PID 1 是支持 HUP 的该应用，二者 UID/GID 1000，证书目录可写。示例脚本在 [examples/reload.sh](examples/reload.sh)，构建自己的镜像时将它复制为 `/app/reload.sh` 并设为可执行。它不是任何官方镜像自带功能；不满足这些条件应直接改为应用真实的 argv。`exec_user: "1000:1000"` 需同时具有读密钥与发信号的权限。

命令是 argv 数组，无隐式 Shell。只信任配置中预先写明的命令，不能从 Label 拼出命令。全部文件复制成功后才依次执行命令；前一条失败停止该目标的后续命令，其他目标和容器继续。

## 调度、部署恢复与并发

Cron 严格为五段，在指定 IANA 时区解释，证书 cron 覆盖全局 cron；错过的 tick 不补跑。启动复用及日常检查仍由官方 Lego 决定是否续期、ARI 和随机延迟。`renew_days: 0` **不传** `--renew-days`，只有正数才覆盖官方默认；日常 Cron 不传 `--renew-force`。

daemon 为签发与部署分别保存退避结果、次数及下次时间，部署失败只部署已有材料，不重签。事件、重连扫描、周期协调复用 Deploy，并遵守保存的重试 gate；事件不触发 ACME。没有变化的成功目标跳过复制与命令，比较证书/私钥内容、规则、容器 ID/StartedAt，并读取远端内容核对漂移。Exec 超时记录 uncertain，不能据此断言容器内进程已终止。

并发上限和单任务 timeout 由 scheduler 设置。同一证书串行，跨证书写同一容器也有锁；daemon 和手动进程需共享同一数据目录。保证范围是**同一 Linux 主机、具备可靠 flock/rename/fsync 的本地文件系统**，不承诺跨主机 NFS/SMB 高可用。锁文件保留，进程退出由操作系统释放锁；不要删除锁文件“解锁”。详见[调度与重试](docs/daemon.md)、[部署契约](docs/deployment.md)。

## 数据、备份、升级

具名多 CA、四种 EAB 来源、账户切换及恢复步骤见[CA 配置与共享账户](docs/ca-profiles.md)。完整模板中 example-com 省略 `ca`，使用列表第一项；example-net 显式选择同一 Staging CA，共享账户但使用独立 DNS 凭据、证书密钥和续期阈值。未使用的生产项只展示第二种选择，切换需显式修改配置。

| `/data` 内容 | 用途 |
| --- | --- |
| `lego/<account-id>/…` | 按 CA 名称、完整 Directory URL 和邮箱共享或隔离账户；证书资源按名称和 Key Type 独立 |
| `certificates/<name>/cert.pem`、`chain.pem`、`fullchain.pem` | 叶证书、链、完整链 |
| `certificates/<name>/privkey.pem`、`combined.pem` | 私钥、完整链加私钥，默认 0600 |
| `state/<name>/…` | 证书元数据、deployments.json、scheduler.json、单份恢复材料等内部状态 |
| `state/accounts/<account-id>.json` | 已使用账户的保护记录；原生目录丢失后仍阻止替代注册 |
| `state/ca-policy.json` | 活动配置身份记录；存活所有者由操作系统锁判定 |
| `locks/…` | 证书锁、账户锁与容器锁；必须随共享目录保持一致 |

完整稳定目录约定及恢复语义见[签发文档](docs/issuance.md)。更换容器或镜像时保留整个 `/data`，不要只复制标准证书。Staging 与生产应使用独立配置、凭据与数据目录；实现也会按 Server 隔离原生身份。显式切换为生产 ACME URL 前验证域名、权限和频率；不要自动生产压测。

备份前停止 daemon，等待所有手动任务退出，再在宿主打包**完整** `data`、配置和所需凭据，保留 mode/UID/GID；备份含账户和私钥，应加密、限制访问并离线验证可读性。不要把备份提交到 git。恢复到独立受限目录并恢复所有权，先 validate、status，必要时 `issue --no-deploy` 恢复原生输出，再 deploy；检查配置身份符合预期后才启动 daemon。不要盲目删除损坏 JSON 或恢复副本以触发新签发。

升级前记录 `version`、镜像 digest、配置和备份，验证新版本兼容 schema；在独立 Staging 数据目录演练，再停止任务、更换镜像并复用原目录。发生不兼容 schema 时程序拒绝覆盖，先保留现场。回退程序必须与其备份数据格式兼容；工具不提供用户历史版本目录或证书回滚命令。不要在仍运行任务时复制旧备份覆盖文件。

本地标准目录逐文件替换，远端 TAR 复制也**不提供跨文件事务或失败回滚**。外部进程不遵守 Manager 锁，可能在更新窗口读到混合轮次；需要严格原子切换的应用应另行设计应用配合，不能把一次 TAR 当成事务。路径保护仍存在目标容器并发改路径的 TOCTOU，只支持可信容器。详见 [ADR-0001](docs/adr/0001-container-copy-guarantees.md)。

## 日志与安全

默认业务日志 stdout，Zap 内部诊断 stderr；使用 `docker compose logs` 和宿主日志采集。Console/JSON、颜色 auto/always/never、时间布局、大小写、caller/name、stacktrace 及行长均可配置。默认不采样；Manager 不创建持久日志文件。示例关闭 command_output，避免不必要的外部输出；开启后也会有界消费并对已知凭据、认证头、敏感 URL 和私钥模式统一脱敏，不能保证识别未知、变换后的全部秘密。

daemon 仅支持热更新**日志级别**：在挂载的 config 父目录中原子替换配置文件后执行：

```sh
docker compose exec -T lego-manager /usr/local/bin/manager-log-reload
```

该辅助命令给受监督 Manager 发 HUP；给 s6 PID 1 发 HUP 不能替代它。CLI/LOG_LEVEL 优先级仍有效，无效更新保留原级别。其余配置与凭据变更要重启。SIGTERM/SIGINT 停止新任务并清理，Manager 预算 30s、s6 kill/finish 35s/5s、Compose 45s；具体 Linux 时序尚待运行验证。

Docker Socket 访问等同宿主机高权限：`:ro` **不限制 Docker API 写操作**，容器可借 API 执行命令和修改文件。只给可信 Manager、配置和目标容器此能力。远程 Docker 必须配置受验证 TLS（`DOCKER_TLS_VERIFY`、`DOCKER_CERT_PATH`）及受信任 CA；不开放明文远程 API、不跳过验证。配置文件中命令本身就是执行权限，禁止不可信人员修改。

不要记录完整配置或 argv，不将私钥/Token 打入日志。Docker/集中日志也要限制读取权限、设置保留周期、容量和删除策略。业务示例提供 json-file 10m×3；根 Manager 日志默认由宿主驱动，部署者应为其配置相应轮转策略。脱敏不能替代访问控制和凭据轮换。

## 常见故障

| 现象 | 处理 |
| --- | --- |
| validate 退出 78 | 检查变量是否传入容器、`*_FILE` 挂载/权限、未知字段、五段 Cron、目标路径冲突；不要输出 Token |
| 业务容器启动即退出 | 先预申请并按示例复制首份材料，检查 UID/GID、目录挂载及配置检查结果 |
| 证书成功，deployment failed/pending | 确认运行中 Label、Socket/TLS、目标可写性和 argv；用 deploy 重试，不用 renew --force |
| 重复 reload 或 uncertain | 检查远端漂移、容器重启、规则改变与超时；先确认上次远端命令是否仍在运行 |
| 没有立即续期或重试 | 查看 status 的 next_check/next_retry、Cron/时区及保存的 backoff；普通检查可合法不签发 |
| 修改级别无效 | 检查 CLI/LOG_LEVEL 覆盖，挂父目录，使用 manager-log-reload，查看安全诊断 |
| 容器停止/重建后未自动恢复 | 根 Compose 不设置 Engine 自动重启；手动启动，保留整个 data |
| JSON 损坏/未来 schema | 备份现场，检查版本和恢复材料，不清空 state/lego，不直接强制重签 |

更深入的[日志保证](docs/logging.md)、[镜像与 s6](docs/images.md)、[CI/受控发布](docs/ci.md)以及[真实验证记录](.scratch/lego-manager/validation.md)是对应操作的依据。Linux 验收入口在 [docs/acceptance.md](docs/acceptance.md)，本次未运行 Docker 或 WSL。
