# Nginx / HAProxy 示例的固定输入与启动边界

核验日期：2026-11-30。仅读取官方源码和 Registry HTTP 元数据；未调用 Docker、daemon、WSL，也没有运行镜像或 Linux 二进制。

## 镜像版本与摘要

官方镜像清单当天将 Nginx `1.30.8-alpine3.24` 列为 stable，将 HAProxy `3.4.8-alpine3.24` 列为 lts。示例采用具体版本与 index digest，不采用这些浮动别名。

| 用途 | 固定镜像 |
| --- | --- |
| Nginx | `nginx:1.30.8-alpine3.24@sha256:8eb04fe3b385090e9aa02961f77398ad09b6bf33ab07f6669a5bb7acce22c0d3` |
| HAProxy | `haproxy:3.4.8-alpine3.24@sha256:8aa6458a9d22a8364a2d2ee9ce93de0cc4a2789e3cf63f0b44adc972863724d7` |

| 镜像 | 平台 | 子 manifest SHA256 |
| --- | --- | --- |
| Nginx | linux/amd64 | `0616b208d25086f7a903e993626c56193787307fec4423bf7d3ce77194d2b1c5` |
| Nginx | linux/arm64/v8 | `4bd7abff67b3541b9f2ff905196b1f29d204c167c238af6f05f49f2fb061788f` |
| Nginx | linux/arm/v7 | `a9db89254c34c51b42fd82d3551acc28e1a4f7e8932e65e182f096d6381abcad` |
| HAProxy | linux/amd64 | `58706d9d772602f369bac3604be2303dce0ebc795d1178ac496eb1d0d2528a91` |
| HAProxy | linux/arm64/v8 | `ad1bb9e0745430a6126befde0e5d01b779a6eb28545d7f97074f4e4d9986772a` |
| HAProxy | linux/arm/v7 | `6c7701c8bcb14b3cb1cd4773f433d7d31b0bbfad1e8bad41f0e2788cfc897f4d` |

实际响应原始 bytes 的 SHA256 与 Registry 的 Docker-Content-Digest 相同。随后按每个子 manifest 的 config digest 读取并校验配置 blob；六份配置均与各自镜像的下列运行方式一致。

## 实际镜像配置与重载

| 项目 | Nginx | HAProxy |
| --- | --- | --- |
| Config.User | 未设置，镜像默认 root | `haproxy` |
| Entrypoint | `/docker-entrypoint.sh` | `docker-entrypoint.sh` |
| Cmd | `nginx -g "daemon off;"` | `haproxy -f /usr/local/etc/haproxy/haproxy.cfg` |
| StopSignal | SIGQUIT | SIGUSR1 |

HAProxy 的固定 Dockerfile 创建 UID/GID 99 的 haproxy 用户。其固定 entrypoint 在 haproxy 前加 `-W -db`，随后 exec：master-worker 以前台方式运行，源码注释明确 SIGUSR2 用于重载。不能把默认用户能够读取 root:root 0600 私钥当作已成立条件。

Nginx 官方文档提供 `nginx -t` 配置检查和 `nginx -s reload`；ssl_certificate 使用叶证书在前、中间链在后的 PEM。HAProxy 官方文档说明 master-worker 收到 SIGUSR2 后重新执行，并支持 crt 文件包含证书、链和匹配私钥。Context7 未索引所选精确版本，返回当前官方文档；重载的镜像入口行为另由固定源码核实，真实配置检查和重载仍需 Linux 执行。

## 给 13 的示例实现约束

- 先申请证书，再启动必须加载 TLS 材料的业务容器；运行中容器部署机制不能给启动失败的容器补首次证书。
- 可以一次性把标准输出复制到独立的业务证书目录或卷，然后以可写目录挂载供 Docker Archive API 更新；业务容器配置文件仍只读挂载。目录准备、首次复制及权限步骤须写完整。
- 不要把 Manager 标准输出目录直接当成用户可任意修改的部署目录；不要给需要 API 复制的目标路径配置只读挂载。
- HAProxy 示例若保留官方非 root 用户，组合 PEM 和目录应可供 UID/GID 99 读取，文件默认 0600，后续部署配置也设置相同 UID/GID；仅对首次文件 chown、随后让 Manager 把新文件恢复为 root:root 0600，不是可持续方案。
- 单个文件的 bind mount 可能保留原 inode；使用父目录挂载，适配 Manager 的临时文件 rename。多个远端文件的复制仍遵循 ADR-0001，不宣称事务更新。
- 重载命令来自可信配置，先检查再发重载信号；示例若显式使用 Shell，应说明是已知镜像的选择，不能把该条件推广到通用部署模块。

## 官方来源

- https://raw.githubusercontent.com/docker-library/official-images/master/library/nginx
- https://raw.githubusercontent.com/docker-library/official-images/master/library/haproxy
- https://raw.githubusercontent.com/nginx/docker-nginx/d6e8ee84e5fa87b7279a3a25b0b6de7d55c24f3e/stable/alpine/Dockerfile
- https://raw.githubusercontent.com/docker-library/haproxy/accae4b18c7955bedec6b1894ca040cea4ea2832/3.4/alpine/Dockerfile
- https://raw.githubusercontent.com/docker-library/haproxy/accae4b18c7955bedec6b1894ca040cea4ea2832/3.4/alpine/docker-entrypoint.sh
- https://nginx.org/en/docs/control.html
- https://nginx.org/en/docs/http/ngx_http_ssl_module.html
- https://github.com/haproxy/haproxy/blob/master/doc/management.txt
- https://github.com/haproxy/haproxy/blob/master/doc/configuration.txt
- Registry index / manifest：`https://registry-1.docker.io/v2/library/{nginx|haproxy}/manifests/<digest>`
- Registry config：`https://registry-1.docker.io/v2/library/{nginx|haproxy}/blobs/<config-digest>`

上述元数据不是运行验收。未实际验证 TLS 握手、配置文件、卷权限、信号、重载后证书变化、端口绑定或三架构容器启动。

## 补充核对

父代理另行读取 Nginx `stable-alpine`、`1.30.8-alpine` 和 HAProxy `3.4.8-alpine` 的 index 原始字节并核对响应摘要，与上表固定输入一致；读取的 amd64 配置也与上文记录一致。此补充没有替换既有三架构、UID/GID 与重载源码证据，也不增加运行验收结论。
