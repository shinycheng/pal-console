# 游戏服接口与 PalDefender 令牌

如果已有两个可用接口和读取令牌，可以直接[回到网页连接服务器](../README.md#binding)。以下操作都在**游戏服主机**进行。面板无需挂载游戏目录，也无需开启 RCON。还没有专服可看[游戏端准备](game-server.md)。

## 游戏管理员密码在哪里

在游戏服正在使用的 `PalWorldSettings.ini` 中查找 `AdminPassword`。官方 Linux Docker 部署通常在 `Saved/Config/LinuxServer/PalWorldSettings.ini`。原版 REST 使用 `admin` 作为用户名，面板会自动填写。请保护好这个密码，原版接口也可能允许写入。

若原版接口未开启，等无人在线并正常保存、停服后，在现有 `OptionSettings=(...)` 中更新下列字段，保留其余设置。

| 字段 | 建议填写 |
|---|---|
| `RESTAPIEnabled` | `True` |
| `RESTAPIPort` | `8212`，可按实际环境修改 |
| `AdminPassword` | 生成独立随机密码，供面板访问原版 REST |
| `ServerPassword` | 玩家进服使用的另一份密码，有现值可保留 |

<a id="listen"></a>
## 插件只监听 127.0.0.1 怎么办

游戏首次加载插件后，查看游戏侧 `PalDefender/RESTAPI/RESTConfig.json`。Linux 原生安装通常位于 `Pal/Binaries/Linux/PalDefender/`，Windows 位于 `Pal/Binaries/Win64/PalDefender/`。使用 Docker 时请找到**持久化的宿主机目录**。完整路径取决于你的游戏安装方式。

- 保留插件生成的完整 JSON，确认 `Enabled` 为 `true`，按需调整 `Address` 和 `Port`。保持 `DefaultPermissions` 为空数组。
- 同机不同容器各有自己的 `127.0.0.1`。若插件只监听游戏容器回环，面板无法通过服务名连入。可以绑定稳定私网地址，或在仅限受信服务的隔离容器网络内将 REST 的 `Address` 设为 `0.0.0.0`，端口设为 `17993`，不要发布这个端口。
- `0.0.0.0` 表示监听当前网络环境中的所有 IPv4 接口。面板目标仍填实际服务名或网关。裸机及 host 网络不能直接照搬容器中的全地址监听。
- 查看插件的 `Cors.Allowed-Origins`。若已允许 `http://127.0.0.1:17993`，面板的“插件 Origin”可照填该值，哪怕目标地址使用游戏服务名。保留来源限制，不要设为通配符，也不要把 Docker 网关加入游戏管理员自动登录白名单。
- 跨主机时，填写面板容器能到达的私网 URL 或受保护的 HTTPS 网关 URL。Docker 服务名不能直接跨主机使用。面板支持在两个标准 API 前加网关路径，不跟随重定向。

<a id="read"></a>
## 插件读取令牌在哪里

在游戏主机打开 `PalDefender/RESTAPI/Tokens/`，找到给面板使用的只读 JSON 文件，例如 `PalConsole-Read.json`。文件名可以不同。把其中 `Token` 的值填到网页的 **插件读取令牌**，不要复制引号、`Bearer` 或整个文件。若已存在专用令牌，补齐缺失的权限即可。

**没有令牌时，以下两种方法任选一种。** 令牌由 PalDefender 验证。面板「成员与令牌」里签发的第三方查询令牌不能用在这里。

### 用脚本创建

在 Linux 游戏主机上下载 [create-pd-token.py](../scripts/create-pd-token.py)，进入脚本所在目录。请把路径改成游戏实际使用的 `RESTAPI/Tokens` 目录。脚本使用 Python 3 标准库，不联网、不覆盖已有文件、不打印令牌。

```sh
TOKENS=/srv/palworld/PalDefender/RESTAPI/Tokens
python3 create-pd-token.py read --dir "$TOKENS"
```

脚本生成 `PalConsole-Read.json`。建议用游戏服务账号执行，确保游戏进程可以读取该文件。创建后请[让配置生效](#reload)。

### 手动创建

无法运行脚本时，按以下结构在游戏侧令牌目录新建 `PalConsole-Read.json`。先在可信主机生成随机值，例如执行 `openssl rand -hex 32`，再将下方占位文字替换为该值。不要使用示例令牌，不要把文件命名为插件忽略的 `TokenExample.json`。

```json
{
  "Name": "PalConsole-Read",
  "Token": "REPLACE_WITH_A_NEW_RANDOM_TOKEN",
  "Permissions": [
    "REST.Version.Read",
    "REST.Players.Read",
    "REST.Player.Read",
    "REST.Pals.Read",
    "REST.Items.Read",
    "REST.Techs.Read",
    "REST.Progression.Read",
    "REST.Guilds.Read",
    "REST.Guild.Read",
    "REST.Banlist.Read"
  ]
}
```

这 10 项覆盖 PalDefender 1.10.2 的只读端点。单数 `Player` 与复数 `Players` 含义不同，`Guild` 和 `Guilds` 同理。不要用 `REST.*` 代替。令牌目录内不要保留以 `.json` 结尾的旧凭据副本。

### 连接成功后，为什么还读不到部分数据

| 网页位置 | 对应读取权限 |
| --- | --- |
| 测试连接中的插件版本、角色名单 | `REST.Version.Read`、`REST.Players.Read` |
| 角色概况、背包、帕鲁 | `REST.Player.Read`、`REST.Items.Read`、`REST.Pals.Read` |
| 科技、进度 | `REST.Techs.Read`、`REST.Progression.Read` |
| 公会列表、公会详情 | `REST.Guilds.Read`、`REST.Guild.Read` |
| 管理命令中的账号封禁 | `REST.Banlist.Read` |

测试连接只读取插件版本和名单，以及原版三项状态。角色在线且站点已配对时，逐个点开[详情标签页](../README.md#readcheck)再刷新。角色离线时，插件可能仍能读公会和概况，但背包、帕鲁、科技、进度会返回错误或旧快照。插件提示 `MISSING_PERMISSION` 时核对权限，提示 `ORIGIN_NOT_ALLOWED` 时核对来源。

<a id="grant"></a>
## 可选的独立发放令牌

只查看数据时可跳过此节。需要发放时，请单独创建一枚新令牌，与读取、处置令牌分开。

如果使用[上面的脚本](#read)，把下面路径换成游戏实际路径。以下命令只生成**物品**发放令牌 `PalConsole-Items.json`。

```sh
TOKENS=/srv/palworld/PalDefender/RESTAPI/Tokens
python3 create-pd-token.py items --dir "$TOKENS"
```

如需下表全部五类权限，可改用 `python3 create-pd-token.py grant --dir "$TOKENS"` 生成 `PalConsole-Grant.json`。手动创建时沿用只读文件的 JSON 结构，换用新文件名、`Name` 和独立的随机 `Token`，在 `Permissions` 里只列需要的发放权限。

| 面板动作 | 插件权限 | 输入含义 |
|---|---|---|
| 物品 | `REST.Items.Give` | 物品 ID 和正整数数量 |
| 普通帕鲁 | `REST.Pals.Give` | 种类和等级，每行一只 |
| 模板帕鲁 | `REST.PalTemplates.Give` | 游戏主机上已核准的模板文件名 |
| 帕鲁蛋 | `REST.PalEggs.Give` | 选择蛋类型，再选帕鲁种类和等级，或选已批准模板 |
| 经验、科技点、古代科技点、遗物点 | `REST.Progression.Give` | 按所选项目增加正整数。遗物点还需从 13 种类型中选一种 |

[让配置生效](#reload)后，将 `PalConsole-Grant.json` 或 `PalConsole-Items.json` 内 `Token` 字段的随机值粘贴到「独立发放令牌」。新站点默认按凭据自动为服主选中整组操作。只给了物品权限时，请取消自动开通，按[只开通物品发放](../README.md#grants)勾选。成员需要另行授权。

## 运营与处置权限

网页的第三个插件令牌栏是「运营与处置令牌」，填写 `PalConsole-Operations.json` 内 `Token` 字段的随机值。踢出、封禁、解封和其他运营命令都使用这一枚 `mod`，与读取、发放令牌分开。按[服主授权指南](host.md)生成的完整 `mod` 默认包含 19 项插件权限，面板对应 14 个操作选项。可先运行 `python3 create-pd-token.py mod --list` 查看清单。只需要账号处置时，在 `mod` 内按需保留 `REST.Punishments.Kick`、`REST.Punishments.Ban`、`REST.Punishments.Unban`，关闭自动开通并选中对应操作。不要将这些权限授予匿名访问。

<a id="reload"></a>
## 让配置生效

首次开启 REST 或变更监听地址后按插件说明正常重启游戏。在已启用的 1.10.2 环境，只修改令牌时可由游戏管理员执行 `/reloadcfg`，再做只读验证。若未生效，等待无人在线，先保存再正常重启。**不必给面板读取令牌增加加载配置的权限**。令牌值未变时，面板一般无需重新录入。

[PalDefender 安装](https://github.com/Zvendson/PalDefender/blob/v1.10.2/docs/en/Installation.md) · [认证和令牌](https://github.com/Zvendson/PalDefender/blob/v1.10.2/docs/en/RESTAPI/authentication.md) · [端点与权限](https://github.com/Zvendson/PalDefender/blob/v1.10.2/docs/en/RESTAPI/Endpoints/index.md) · [重载与重启说明](https://github.com/Zvendson/PalDefender/blob/v1.10.2/docs/en/RESTAPI/Endpoints/reload-config.md)
