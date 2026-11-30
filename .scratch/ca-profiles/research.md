# 多 CA 需求：Lego 官方事实

2026-11-30 核实固定 Lego v5.8.2 官方源码，2026-12-01 补充经校验的官方 Windows 二进制与本机合成 ACME 服务实验。没有联系真实 CA／DNS Provider 或签发证书。Context7 只提供相邻 v5.8.1 索引，因此不将其当作 v5.8.2 的行为证明。

## 已核实

- CLI 参数为 --server、--email、--eab、--eab.kid、--eab.hmac；不是裸 --kid 或 --hmac。
- --server 对应 ACME Directory URL。Lego 从 Directory 发现 newAccount 地址并向其注册；本次检查的 CLI 参数没有独立的账户注册地址设置。
- Email 用于账户联系。普通与 EAB 注册都会在邮箱非空时写入 mailto 联系信息；不能据此断言所有 CA 都允许无邮箱注册。
- 显式启用 EAB 注册需要同时提供 KID 和 HMAC。帮助文本要求 HMAC 使用不带 padding 的 base64url；解码实现也接受带 padding 的 base64url。
- EAB 用于账户注册绑定。已有 Registration 的账户跳过注册，不是在每次签发时重新提交 EAB；缺少 Registration 但已有账户密钥时可能走账户恢复路径。
- 官方注册分支还包含 ZeroSSL 的自动 EAB 特例。访谈 Q10 已选择由用户提供 EAB KID/HMAC，不增加 Manager 自动领取 EAB 的服务；不能将官方特例误写为本增量新增的通用获取能力。
- 域名、DNS challenge、密钥类型、续期阈值有独立 CLI 参数。CLI 的参数组织不直接规定 Manager YAML 中的字段归属；最终配置归属已在访谈 Q8 中确认，见 map.md。
- 同一 --path 下可以按不同 --cert.name 管理多张证书，同时选择同一个已注册账户；按证书分开的 --path 也会隔离账户文件。
- 官方原生账户目录以服务 URL 的 host（含端口）及有效账户 ID 划分，不含 Directory URL 的路径；Manager 不得据此假定同一 host 下的不同 Directory 属于同一账户空间。
- 显式账户标识参数为 --account-id，不是 --account.id。账户标识选择次序为显式 ID、邮箱、内置默认值；没有显式 ID 时，改变邮箱会改变本地账户目录。已有账户使用稳定显式 ID 时，仅更换 --email 不等于更新该账户的联系人。
- 固定 v5.8.2 的原生账户文件为 `<path>/accounts/<sanitized-host>/<effective-id>/account.json` 与同目录的 `<effective-id>.key`；没有额外 `keys/` 子目录。host 中的冒号、正斜线和反斜线替换为下划线。实现及 fixture 必须读取此固定标签的 `storage_accounts.go`，不能套用旧版 `accounts_storage.go` 的路径与参数。
- 改变传入 EAB 设置不会使已经注册的账户在普通签发时重新绑定。
- `AccountsStorage.getAccount` 在已有账户缺私钥时会生成替代密钥、清除注册信息并保存；`Get` 在缺账户 JSON 时也会走创建路径。因此 Manager 不能把已使用身份的缺文件直接交给普通 `run` 当作首次使用。
- 注册失败分支会调用 `AccountsStorage.Delete` 删除该原生账户目录。Manager 必须在官方调用前识别已有身份及恢复条件，保护有效密钥和诊断证据；不能仅根据子进程退出码推断原文件仍存在。
- 已有 JSON 和有效原密钥但缺注册信息时，官方普通注册流程通过 `ResolveAccountByKey` 恢复；独立 `accounts recover` 也支持以原密钥恢复账户，且不会自行生成新的账户密钥。
- `accounts recover` 的 `--private-key` 指向 PEM 密钥，参数还包含 path、server、email、account-id。该命令通过 stdin 交互确认，固定版本没有在此分支使用 accept-tos 跳过确认；调用者若采用此命令必须明确处理确认输入、取消和有界日志，不能让后台任务等待终端。
- 已实际离线执行经校验的官方 Windows `lego 5.8.2` 的 `accounts --help` 和 `accounts register --help`；注册命令没有 `--private-key` 参数，不能假定恢复命令的该参数也适用于注册。帮助命令未联系 CA，不能证明注册或恢复成功。
- 2026-12-01，04 再次离线运行该固定二进制的 `--version` 和 `accounts recover --help`：恢复命令不接受 `--accept-tos`，必须通过 stdin 回答确认；固定源码 `prompt.Confirm` 接受 `Y` 加换行。`Account` 的实际 JSON 字段是 `id`、`email`、`server`、`keyType`，`acme.ExtendedAccount` 的注册地址为 `accountURL` 且包含 `status`，不是 `accountID`／`uri`。恢复先保存传入的原私钥，再保存账户 JSON；因此 Manager 使用独立工作目录验证后发布，避免失败覆盖原文件。
- 另用该官方二进制连接本地 HTTPS Directory fixture，fixture 对所有请求只返回 503。在 10 秒取消边界内观察到 4 次 `/directory` 请求、零其他路径请求；此时已经落盘上述 `account.json` 与同目录的 ID 命名密钥。首次 HTTP fixture 被 CLI 的 HTTPS 要求拒绝；改用自签名 HTTPS fixture 并仅对此次命令设置已核实的 `--tls-skip-verify`。这验证了实际文件布局及“Directory 尚不可用也可能已有账户材料”，不代表注册、恢复或签发成功。
- 本机合成服务的成功恢复实验确认原生 JSON 使用 `id`、`email`、`keyType`、`server`、`origin`，注册 URL 为 `registration.accountURL`；不是 `accountID` 或 `registration.uri`。实现和 fixture 必须采用实际 v5 输出，不能让二者共享错误字段假设。
- 两个独立恢复实验均观察到恰好一次 `onlyReturnExisting=true` 请求，并用原密钥的公钥验证该请求的 JWS 签名，没有新账户注册请求。合成账户存在时官方命令返回 0，写出匹配身份与账户 URL 的 JSON；账户不存在时返回非零，未写 JSON 且原密钥未改动。
- 成功恢复会将本次 SEC1 EC PEM 编码改写为 PKCS#8，但解析后的密码学密钥相同；不能将 PEM 字节改变等同于替换账户密钥。这些实验不证明进程硬杀或断电期间的文件安全，Manager 仍须保护原密钥及已有证据。

## 官方来源

- 参数名称：https://github.com/go-acme/lego/blob/v5.8.2/cmd/internal/flags/names.go
- 参数定义：https://github.com/go-acme/lego/blob/v5.8.2/cmd/internal/flags/flags.go
- Directory 读取：https://github.com/go-acme/lego/blob/v5.8.2/acme/api/api.go
- newAccount 请求及 HMAC 解码：https://github.com/go-acme/lego/blob/v5.8.2/acme/api/account.go
- CLI 注册与恢复分支：https://github.com/go-acme/lego/blob/v5.8.2/cmd/cmd_accounts_register.go
- 注册联系信息及 ZeroSSL 特例：https://github.com/go-acme/lego/blob/v5.8.2/registration/registar.go
- 原生存储根：https://github.com/go-acme/lego/blob/v5.8.2/cmd/internal/storage/storage.go
- 原生账户身份：https://github.com/go-acme/lego/blob/v5.8.2/cmd/internal/storage/account.go
- 原生账户目录：https://github.com/go-acme/lego/blob/v5.8.2/cmd/internal/storage/storage_accounts.go
- run 账户与证书选择：https://github.com/go-acme/lego/blob/v5.8.2/cmd/cmd_run.go
- 原生证书读取：https://github.com/go-acme/lego/blob/v5.8.2/cmd/internal/storage/storage_certificates_reader.go
- 独立账户恢复命令：https://github.com/go-acme/lego/blob/v5.8.2/cmd/cmd_accounts_recover.go
- 恢复交互确认：https://github.com/go-acme/lego/blob/v5.8.2/cmd/internal/prompt/prompt.go
- 原生注册信息字段：https://github.com/go-acme/lego/blob/v5.8.2/acme/commons.go

## 官方 CLI 的本地 EAB 注册与复用

2026-12-01 运行仓库外 `E:/lego-cli-verification/account-eab-probe/main.go`，使用同一个已校验的官方 Windows Lego 5.8.2，连接本机自签名 HTTPS fixture。fixture 验证 EAB 内层 JWS 的 HS256、KID、账户端点 URL、HMAC 签名及其公钥与外层 JWK 相同；仅实验命令使用 `--tls-skip-verify`，所有原始子进程输出直接持续丢弃。

- 第一次 `accounts register` 成功，真实原生 JSON 使用 `id`、`email`、`server`、`registration.accountURL`。
- 保持同一 path／account-id，再次调用并换用另一份有效 HMAC 与 `RSA2048` 参数，注册请求总数仍为 1，原账户密钥逐字节不变；已有账户没有重新绑定 EAB 或按本次 key-type 替换账户密钥。
- 另一独立 path／account-id 在相同 Directory、email 和初始 EAB 下注册独立账户，密钥不同。三次命令成功，合计 2 次已验证 EAB 注册、零非预期端点请求。

这是实际官方 CLI 对合成服务的账户行为证据，不是 Manager 双证书签发组合或真实机构的 EAB 政策验证。官方实现依据仍为固定版本 `acme/api/account.go` 的 `NewEAB`、`cmd/cmd_accounts_register.go` 和原生账户存储源码。

## 边界

以上包括固定版本源码、离线帮助和本机合成服务实验，不是真实 CA 集成验证。各 CA 的当前账户政策、EAB 签发和复用限制不能由通用 CLI 参数推断；确定需要支持的 CA 后，应另查对应机构官方资料。
