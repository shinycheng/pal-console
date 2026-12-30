# 接口、认证与权限

## 浏览器入口

浏览器与管理 API 同源。路径以 `PUBLIC_BASE_URL` 为根，包括反代前缀。修改操作使用 JSON POST，验证 Origin、会话、CSRF 和业务权限。HTTP 使用 15 分钟的浏览器会话，HTTPS 及受信 HTTPS 反代使用 60 分钟的 Secure 会话。Cookie 均为 HttpOnly、SameSite Strict、无持久化过期字段。切换协议、重启和权限调整会使相关旧会话失效。

管理接口供面板内置网页使用。本机扩展只允许登记世界的服主经专用套接字读取指定日志、写入白名单内的插件文件和使用受控 RCON 表单。未提供任意主机地址、脚本或文件路径。

| 接口 | 用途 |
|---|---|
| GET `app/bootstrap` | 认领状态、面板版本以及当前已登录会话 |
| POST `app/setup`、`app/setup/finish` | 主机端认领码、邀请或重绑凭证与 TOTP 登记 |
| POST `app/login`、`app/logout` | 登录及退出 |
| GET `app/servers`、POST `app/servers` | 查询获准站点、服主保存连接与额度 |
| POST `app/servers/{id}/test`、`app/servers/{id}/bind` | 只读测试与人工绑定 |
| GET `app/servers/{id}/status`、`app/servers/{id}/events` | 标准快照与 SSE 刷新通知 |
| GET `app/players?site={id}`、`app/catalog` | 按站点访问名单或搜索中文目录 |
| POST `app/grants/preview`、`app/grants/{id}/confirm` | 确认前冻结角色和内容，核对业务编号、摘要、世界和操作人 |
| GET `app/grants`、`app/grants/{id}` | 记录与逐笔回执 |
| POST `app/grants/{id}/control` | 暂停、继续、取消及服主核实 |
| GET / POST `app/servers/{id}/library` | 当前世界的礼包和模板，写入绑定站点修订号及世界 |
| GET / POST `app/servers/{id}/plans` | 仅服主的有期限每日公告及保存计划 |
| GET / POST `app/servers/{id}/tokens` | 仅服主的限权访问凭据 |
| POST `app/servers/{id}/manage` | 服主查询守护状态、允许的文件和日志，以及已验证的只读 RCON 命令 |
| POST `app/servers/{id}/ban-history` | 服主按有效状态、类型、账号、IP、签发方和原因检索封禁，结果隐藏原始地址和账号 |

新增写操作与原版共享 `app/grants/preview` 和 `confirm`。IP、配置正文和 RCON 参数使用 `private` 输入，服务端加密后入账。高风险操作除身份验证外还要求复核。成员按站点、世界和角色单独授权。本机守护状态、RCON、文件编辑和日志仅供服主使用，不能授权给成员。

## 第三方接口

默认关闭。设置 `ENABLE_READ_API=true` 后，在“成员与令牌”签发仅限指定站点、世界和范围的令牌，有效期 1 至 365 天，只显示一次。程序凭据与网页 Cookie、上游令牌互相独立。HTTP 传输可能泄露令牌。优先使用 HTTPS，在请求头中传递凭据，避免 URL 查询参数和访问日志。

- `GET /v1/servers/{id}/status` 需要 status，提供别名、在线、容量、帧率、采集时间和过期标记。
- `GET /v1/servers/{id}/metrics?minutes=60` 需要 metrics，提供过去 1 至 1440 分钟内的平均在线、平均帧率、峰值人数、样本数与过期状态。无数据时省略统计值。
- 状态码 401 表示凭据无效，403 表示范围或站点不符，404 可能是功能未开启，429 表示超出每枚令牌每分钟 60 次的限制。缺失或过期数据应显示未知。没有玩家、位置或写入接口。每枚令牌每个接口的成功轮询每分钟记录首条审计，范围拒绝单独记录。
- `status?site={id}` 是可选的匿名页面，仅在站点开启公开状态后可见。数据由 `public/{id}` 提供。关闭后不再返回汇总。站点 ID 不能充当密码。
- 应用入口的 `CLIENT_CIDRS` 同时约束页面、匿名状态和外部 API。若访问策略不同，请在已有反代中分路径限制并保留客户端真实来源。

详见 [OpenAPI 3.1](openapi.yaml)。

## 上游能力

原版读取 `GET /info`、`GET /metrics`、`GET /players`，写入 `POST /announce` 与 `POST /save`。路径前缀为 `/v1/api`。使用管理员 Basic 认证。业务响应只摘取白名单字段，保留版本与世界，不回传玩家原始 IP、原始平台标识、身份密钥或插件原始响应。

PalDefender 的路径前缀为 `/v1/pdapi`，后端设置 Bearer 令牌和可选 Origin。插件读取、奖励发放和运营处置分别使用 `read`、`grant`、`mod` 三枚不同的令牌，按需填写。公会、角色与封禁查询权限都归到 `read`。凭据只能由服主录入和替换。新站点默认按已填凭据为服主选择对应操作，插件仍逐项验证。使用精简令牌时关闭自动选择并仅勾选实际授予的操作。

| 类别 | 端点 | 至少需要 |
|---|---|---|
| 基础读取 | version、players | REST.Version.Read、REST.Players.Read |
| 玩家详情 | player、items、pals、techs、progression | REST.Player.Read、REST.Items.Read、REST.Pals.Read、REST.Techs.Read、REST.Progression.Read |
| 公会 | guilds、guild | REST.Guilds.Read、REST.Guild.Read |
| 封禁读取 | banlist | REST.Banlist.Read |
| 物品 | give/items/{id} | REST.Items.Give |
| 普通帕鲁 | give/pals/{id} | REST.Pals.Give |
| 核准模板 | give/paltemplate/{id} | REST.PalTemplates.Give |
| 帕鲁蛋 | give/paleggs/{id} | REST.PalEggs.Give |
| 经验、两种科技点和遗物点 | give/progression/{id} | REST.Progression.Give |
| 账号治理 | kick/{id}、ban/{id}、unban/{id} | REST.Punishments.Kick、REST.Punishments.Ban、REST.Punishments.Unban |
| 科技 | learntech、forgettech | REST.Techs.Learn、REST.Techs.Forget |
| 地图召唤 | summon/pal、summon/npc | REST.Summon.Pal、REST.Summon.NPC |
| 据点删除 | deletebase | REST.Base.Delete |
| 封禁地址 | banip、unbanip | REST.Punishments.BanIP、REST.Punishments.UnbanIP |
| 私信与通知 | SendPlayerMessage | REST.Messages.Send 下的玩家、全局、公会聊天及三种日志权限 |
| 广播与警报 | Broadcast、Alert | REST.Messages.Broadcast、REST.Messages.Alert |
| 重载配置 | ReloadConfig | REST.Reload.Config |

对应 PalDefender 1.10.2 的 10 个 GET 和 19 个未弃用 POST 接口。旧版单一 `/give` 不在使用范围。旧接口不作为重试或降级路径。详情和示例见 [服主指南](host.md)。

物品回执核对总单位数，普通帕鲁、模板和蛋核对个数，经验和两种科技点分别核对 `Granted` 中对应项的增量。遗物点按类型核对 `Granted.Relics` 中同名字段的增量。插件返回 500、超时、异常数量或无法解释的响应，面板保持待核实。没有自动 RCON 降级、原版替代惩罚或重试写入。写令牌实际是否具备所选权限只能通过获准测试验证。

来源可查阅 [原版玩家](https://docs.palworldgame.com/api/rest-api/players/)、[世界](https://docs.palworldgame.com/api/rest-api/info/)、[指标](https://docs.palworldgame.com/api/rest-api/metrics/)、[公告](https://docs.palworldgame.com/api/rest-api/announce/)、[保存](https://docs.palworldgame.com/api/rest-api/save/) 以及 [PalDefender 1.10.2 端点表](https://github.com/Zvendson/PalDefender/blob/v1.10.2/docs/en/RESTAPI/Endpoints/index.md) 和 [物品回执字段](https://github.com/Zvendson/PalDefender/blob/v1.10.2/docs/_snippets/restapi/schemas/give-items.md)。
