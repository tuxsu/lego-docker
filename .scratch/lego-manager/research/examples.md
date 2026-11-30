# 示例业务镜像输入核验

日期：2026-11-30。只读取官方 Docker Registry 的 HTTPS 元数据，没有运行 Docker、拉取或执行镜像，也没有请求 ACME。

| 用途 | 固定输入 | 已核对的平台 |
| --- | --- | --- |
| Nginx | `nginx:1.30.8-alpine@sha256:8eb04fe3b385090e9aa02961f77398ad09b6bf33ab07f6669a5bb7acce22c0d3` | linux/amd64、linux/arm64/v8、linux/arm/v7 |
| HAProxy | `haproxy:3.4.8-alpine@sha256:8aa6458a9d22a8364a2d2ee9ce93de0cc4a2789e3cf63f0b44adc972863724d7` | linux/amd64、linux/arm64/v8、linux/arm/v7 |

两个 index 均读取原始字节计算 SHA256，并与响应的 Docker-Content-Digest 对比，一致。Nginx 的 stable-alpine index 与精确 1.30.8-alpine tag 另外核对为同一摘要；示例使用精确版本 tag 和摘要，不依赖 stable 标签。HAProxy 核对精确 3.4.8-alpine tag，不据此推断其他版本的支持期限。

各自 amd64 manifest 指向的配置记录如下：

- Nginx：`NGINX_VERSION=1.30.8`；没有显式 Config.User；Entrypoint 为 `/docker-entrypoint.sh`，CMD 为 `nginx -g 'daemon off;'`。
- HAProxy：`HAPROXY_VERSION=3.4.8`；Config.User 为 `haproxy`；Entrypoint 为 `docker-entrypoint.sh`，CMD 为 `haproxy -f /usr/local/etc/haproxy/haproxy.cfg`。这里只确认用户名，没有核对数值 UID/GID；示例不能未经核对就假定 0600、UID 0 的文件可由该用户读取。

原始来源：

- https://registry-1.docker.io/v2/library/nginx/manifests/stable-alpine
- https://registry-1.docker.io/v2/library/nginx/manifests/1.30.8-alpine
- https://registry-1.docker.io/v2/library/haproxy/manifests/3.4.8-alpine
- 上述 index 的 amd64 子 manifest 及其 config blob，均由对应内容寻址引用读取。匿名 pull token 只用于内存中的只读请求，没有记录或进入仓库。

这些是构建输入和镜像配置的核对，不是 Nginx/HAProxy 启动、重载、证书权限、文件挂载或三架构运行结果。实际验证仍由 Linux 示例与验收入口完成。
