# 验收手册：A–E 与真实 Linux

本手册是**待执行步骤**。2026-11-30 当前开发主机为 Windows，未执行 Docker、WSL、Linux 二进制、s6、真实挂载、真实 ACME 或远程 Workflow。已有 Go/HTTP/进程 fixture 结果见[中央验证](../.scratch/lego-manager/validation.md)，各故事归属见[矩阵](../.scratch/lego-manager/acceptance-matrix.md)。不能把本手册命令或 CI 定义本身记为通过。

## 结果记录要求

CA profiles 的 Windows 原生进程组合、独立镜像 fixture 的公开入口 RED→GREEN，以及 58 条故事归属，另见 [CA 验收矩阵](../.scratch/ca-profiles/acceptance-matrix.md) 与 [07 票据](../.scratch/ca-profiles/issues/07-examples-and-acceptance.md#answer)。先在授权主机运行以下无 Docker／无真实 CA 的定向回归：

```text
go test -count=1 -timeout=180s -run TestSharedEAB ./internal/manager
go test -count=1 -run TestOfflineFixtureManagerAccountReuse ./tests/image/fixture
go test -count=1 -run TestPublishedCAExamplesValidateWithoutSideEffects ./internal/cli
```

随后在真实 Linux 上补做：同一共享 EAB 账户的两张证书首次申请及普通检查、EAB 轮换后原账户／证书保持、原密钥恢复、目录丢失拒绝替代注册、身份切换及 force 部署拒绝、活动 daemon 下冲突命令 78／只读命令放行。分别记录原账户公钥、账户 URL、证书指纹及 ACME 请求审计；不要公开原始密钥。镜像脚本现在核对真实布局的账户 JSON／密钥及 `state/accounts` 保护记录，第二次 once 允许普通原生续期检查且要求材料校验和不变。脚本修改与交叉编译不代表已执行 Linux／s6／真实机构验收。

在独立 Linux 测试主机、可靠本地文件系统执行。保留 Manager `version`、提交 SHA、镜像 digest、`docker version`、Compose 版本、`uname -m`、文件系统类型、开始/结束时间、命令/退出码、脱敏日志、证书指纹与对应状态。结果分别写“通过 / 失败 / 未执行”，失败保留现场并分配到负责票据：调度锁 07、退避 08、Docker 协调 09、日志/关闭 10、镜像 11、CI 12、文档示例 13。代码最终评审和修复见[双轴记录](../.scratch/lego-manager/final-review.md)；规格关闭不代替本手册的动态验收。

默认先用已有离线 fixture，不增加另一套 Manager 业务流程；真实 DNS 只允许显式 Staging 配置与独立测试域名、账户、数据。**没有可观察的 ACME 请求记录时，不能仅凭日志没有 run/renew 就宣称真实服务“零重复签发”。** 可使用受控 ACME/Pebble 的订单审计或 Staging 账户/订单审计；否则该项保持未证实。普通 renew 请求检查不等于产生新订单。

## 先运行已有公开接口回归

下列命令不需要 Docker 或真实 DNS；需要安装项目 go.mod 对应 Go 和 race 所需 C 编译器。这些测试在 Linux 执行时才补足 Linux flock、信号等平台专有断言；Windows 历史结果不能代替。

```sh
go test -count=1 -timeout 60s ./tests/acceptance
go test -count=1 -timeout 120s ./internal/storage ./internal/docker
go test -count=1 -timeout 300s ./internal/manager -run 'TestDaemonStartupAndScheduledChecksReuseMaterialsWithoutCatchup|TestDaemonExistingStartupPolicyAndNoCatchup|TestDaemonCancellationStopsChildrenAndBlocksManualCommandsAcrossProcesses|TestDeployContainerLockSerializesDifferentCertificatesAcrossProcesses|TestDaemonEventsReconcileNewRestartedRebuiltAndMissedContainers|TestDaemonPeriodicallyRepairsDriftWithoutRenewalOrEvents|TestDaemonDeploymentRetrySurvivesRestartWithoutCertificateAttempt|TestRenewDeploysNewMaterialAndSkipsUnchangedMaterial'
go test -count=1 -timeout 180s ./internal/manager -run 'TestProductionManagerLifecycle|TestProductionSIGHUPReloadsOnlyLevelWithPrecedence|TestProductionShutdownDeadlineWithBlockedOutput'
go test -race -count=1 -timeout 600s ./...
```

`internal/storage` 的进程竞争/异常退出用例检查取消、重新获取及内核释锁；Manager 的跨进程用例检查证书锁和容器锁。必须在同一实际本地挂载目录上补测人工命令；NFS/SMB 不属于保证范围。`TestReadersNeverSeePartialJSON` 需在 Linux 真正执行而非 skip。突然断电的硬件持久性没有由正常进程测试证明。

## 镜像、s6 与三架构

项目根目录下现有入口已覆盖一次性 0/7/78、daemon 常驻与异常恢复、永久错误停止、精确 argv、HUP、TERM/INT、子进程回收、35s 预算及离线持久复用：

```sh
sh tests/image/linux-multiarch.sh
```

脚本内部通过 buildx 分别构建并加载 linux/amd64、linux/arm64、linux/arm/v7，再调用 `tests/image/linux-acceptance.sh`。检查本机原生架构和另外两种是否使用 QEMU/binfmt；仿真通过与原生硬件通过分别记录。不要把交叉构建成功算运行成功。离线 ACME fixture 验证 Manager 生命周期，不验证官方 Lego 对真实服务的签发。

还需在实际部署文件系统上执行 README 的 Compose 启动、停止与材料检查，验证 read-only 根文件系统和 `/run`、`/tmp` tmpfs。不要为了让检查通过增加 privileged、Docker CLI、BusyBox 或 crond。

## 真实服务准备

按 [README 首次业务启动](../README.md#nginx-与-haproxy-首次启动)使用单独目录设置真实测试域名、邮箱和 Staging DNS Token。文件与 Socket 信任边界、UID 99、bootstrap 及目录挂载均遵循该示例。先构建镜像，不自动拉取不受控 Manager 标签；业务镜像已固定多架构摘要。

以下定义只供本测试 Shell 使用：

```sh
dc() { docker compose -f compose.yaml -f examples/compose.services.yaml "$@"; }
mkdir -p acceptance-output
chmod 700 acceptance-output
dc run --rm lego-manager version > acceptance-output/version.txt
dc run --rm lego-manager validate
```

所有场景的日志及状态都可能含域名、容器 ID、内部路径；原始资料只留受限本地目录，分享前检查脱敏。测试不要改为生产 ACME。证书/账户文件含秘密，不把原始备份附到报告中。

## A：先申请，再启动 daemon

1. 暂不启动业务与 daemon，执行 `dc run --rm lego-manager issue --no-deploy`，记录退出码和 ACME 审计，确认没有 Docker 初始化依赖。
2. 依 README 将标准材料复制到独立业务目录。保存基线：

```sh
sha256sum data/certificates/example-com/*.pem > acceptance-output/a-before.sha256
dc run --rm lego-manager status --output json > acceptance-output/a-before.json
dc up -d nginx haproxy
dc up -d lego-manager
dc logs --no-color --tail 200 lego-manager > acceptance-output/a-start.log
sha256sum -c acceptance-output/a-before.sha256
dc run --rm lego-manager status --output json > acceptance-output/a-after.json
dc exec -T nginx nginx -t
dc exec -T haproxy haproxy -c -f /usr/local/etc/haproxy/haproxy.cfg
```

3. 检查实际账户数据复用，证书指纹不变，无新的 ACME 订单；允许官方普通续期检查。`scheduler.run_on_start: false` 下已有证书不立即做续期检查，仍需部署已有快照。将测试 Cron 设为每分钟并重启 Manager，等待实际未来 tick，确认 `next_check` 前进且不补跑历史 tick。
4. 检查 deployments.json 含两个真实容器 ID 的成功记录，目标内容与标准文件一致，TLS 请求可达。这里只证明 Staging 链，客户端 `-k` 不证明生产信任链。

## B：直接 daemon 初始化

使用另一个独立测试配置和数据目录，不删除 A 的材料；将第二张真实测试证书加入配置，先仅预申请第一张，再启动 daemon。`run_on_start: false` 也必须初始化缺失的第二张，第一张复用原账户/指纹。daemon 保持运行并按计划检查；确认一次证书失败不使其他证书或整个进程退出。

对“无任何材料直接 daemon”再使用第三个独立空目录重复，先不要启动依赖 TLS 文件的应用。获得材料后 bootstrap 应用，随后普通 deploy 即可恢复，不需要 renew。记录两种启动方式的真实 ACME 订单数与每张证书状态。

## C：后台与手动并发

在 A 的已运行 daemon 上、共享同一个 data 目录执行：

```sh
dc run --rm lego-manager once --name example-com > acceptance-output/c-once.log 2>&1 &
once_pid=$!
dc run --rm lego-manager renew --name example-com > acceptance-output/c-renew.log 2>&1 &
renew_pid=$!
dc run --rm lego-manager deploy --force --name example-com > acceptance-output/c-deploy.log 2>&1 &
deploy_pid=$!
dc run --rm lego-manager status --name example-com --output json > acceptance-output/c-status.json
wait "$once_pid"
wait "$renew_pid"
wait "$deploy_pid"
dc run --rm lego-manager status --output json > acceptance-output/c-after.json
```

分别记录 wait 的退出码，不能只检查最后一个命令。检查所有 JSON 可解码、密钥匹配、PEM 完整、账户保持一致；非到期证书没有新订单。force deploy 允许重复复制/重载，不改变证书材料。另在隔离测试中终止正在持锁的 Manager 进程，再启动命令确认锁由内核释放；不要删锁文件。真实 Linux 进程回归先在 fixture 上做此项，避免以取消真实 ACME 制造无必要订单。

## D：新容器获得现有材料

先在宿主创建 `example-runtime/nginx-extra`，用 A 的有效材料预置 fullchain.pem 0644、privkey.pem 0600、root 所有，目录 0750。这是让 Nginx 能先启动的 bootstrap；不能因此省略检查 Manager 是否记录和重载**新容器 ID**。

```sh
docker run -d --name lego-acceptance-nginx-extra \
  --label lego.deploy=nginx \
  --mount type=bind,src="$(pwd)/examples/nginx.conf",dst=/etc/nginx/conf.d/default.conf,readonly \
  --mount type=bind,src="$(pwd)/example-runtime/nginx-extra",dst=/etc/nginx/ssl \
  nginx:1.30.8-alpine3.24@sha256:8eb04fe3b385090e9aa02961f77398ad09b6bf33ab07f6669a5bb7acce22c0d3
dc run --rm lego-manager status --output json > acceptance-output/d-after.json
docker exec lego-acceptance-nginx-extra nginx -t
dc logs --no-color --tail 200 lego-manager > acceptance-output/d-events.log
```

等待事件协调；确认新容器成功记录、配置检查及 reload、材料正确且 ACME 订单计数不变。对目标容器 restart/recreate 再检查 StartedAt/ID 引发部署。测试错过事件时，使用独立 Docker 故障环境中断 Manager 连接，恢复后等待 reconnect scan/周期协调并验证；只关 Event 配置不是 Docker 断线证明。不要中断生产 daemon。

## E：普通续期与独立部署重试

1. 保留 `renew_days: 0` 和不带 force 的 Cron。未到期时记录一次普通检查、材料不变且成功目标不重复 reload；Lego 的 ARI/随机等待不由 Manager 替换。
2. 使用受控 ACME/Pebble 的短有效期证书测试实际到期更新，或等待 Staging 的真实续期窗口。没有可控服务就保持“真实续期未执行”，不要用 `renew --force` 冒充 Cron 普通续期。fixture 回归可验证材料更新后的控制流，但不证明官方服务续期判断。
3. 在隔离目标加入必定非零的第一条检查 argv，后续 reload 设置为可观察动作；其他目标保持健康。触发一次新材料部署，确认失败目标后续命令不执行、健康目标成功、证书与部署结果分开保存。
4. 修复该目标配置并重启 Manager；检查 deployments/scheduler 中 retry 次数、时间与退避。提前事件不能绕过保存的 gate，daemon 重启不能提前 retry；到期后只复制已有材料、执行目标命令，不产生新 ACME 订单。可用 `deploy` 人工立即恢复，之后 daemon 不重复无变化的成功部署。
5. 如 Exec 超时，状态必须 uncertain，报告不能声称远端进程已被终止。用实际目标进程观测补充其生命周期。

## 挂载、权限与关闭

使用实际根目录挂载，分别测试可写目录成功、只读目录失败、目标/祖先符号链接拒绝、缺失目录及执行用户无权限。错误应保留此前有效业务材料并给出安全诊断，不能宣称整个多文件部署回滚。不要在真实业务目录做破坏性测试。

```sh
dc exec -T nginx stat -c '%a %u %g %n' /etc/nginx/ssl/fullchain.pem /etc/nginx/ssl/privkey.pem
dc exec -T haproxy stat -c '%a %u %g %n' /usr/local/etc/haproxy/certs/example.pem
dc exec -T haproxy id
dc exec -T lego-manager /usr/local/bin/manager-log-reload
time dc stop -t 45 lego-manager
dc ps -a
```

预期 Nginx fullchain 644/0/0、key 600/0/0，HAProxy PEM 600/99/99；读取及信号权限需真实应用验证。人工检查配置父目录原子替换后的 HUP 只改变级别、无效级别保留旧值、原 PID 保持；完整监督/INT/异常退出步骤由镜像脚本执行。记录关闭耗时、退出码、无残留任务，检查未在工作尚未清理时错误报告成功。

最后在独立恢复目录演练 README 的停止备份/恢复/升级流程：完整数据与权限保留，validate/status 后复用账户，重新启动无需重复签发。没有真实运行这些步骤前，备份与升级只算已提供操作说明。
