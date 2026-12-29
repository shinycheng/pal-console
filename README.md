# Pal Console · 帕鲁管理台

**用一个 Docker 容器管理已有的《幻兽帕鲁》专用服务器。** 在浏览器里查看玩家背包、帕鲁、科技、成长和公会，按角色发放奖励，并核对每笔回执。适用于群晖 Container Manager 和 Linux VPS，电脑、手机都能使用。

[**下载 Linux amd64 安装包**](https://github.com/shinycheng/pal-console/releases/download/0.3.1-rc.2/pal-console-0.3.1-rc.2-linux-amd64.zip) · [发布说明与校验文件](https://github.com/shinycheng/pal-console/releases/tag/0.3.1-rc.2) · [群晖项目模板](deploy/compose.synology.yaml) · [常见问题](#faq)

![管理台演练服总览，显示在线人数、帧率、世界与两组 API 连接状态](docs/screens/overview.png)

> **第一次使用建议先练习。** 无需游戏服务器也能创建演练服。学会查看角色和核对预览后，再接入真实游戏服。本文截图使用虚拟数据。
>
> **连接真实世界需要提前准备游戏服与 PalDefender。** 本项目只调用现有 REST 接口。它不安装插件、不代管游戏进程、不解析 SAV。面板仅挂载自己的 `/data`，不需要挂载 Docker 套接字、游戏目录或额外数据库。

## 先选一条路线

| 我现在有什么 | 从这里开始 | 完成后应该看到什么 |
|---|---|---|
| 还没搭过游戏服，想先看效果 | [安装面板](#install) → [认领](#claim) → [演练](#training) | 一个可操作的模拟世界 |
| 群晖上已有帕鲁服 | [群晖图形界面](#dsm) → [准备两个接口](#upstream) → [绑定](#binding) | Container Manager 中多一个独立项目 |
| VPS、Linux 服务器 | [终端安装](#linux) → [远程访问](#access) → [绑定](#binding) | 浏览器可登录，游戏接口仍在受控网络内 |
| 已装管理台，但读不到背包 | [只读令牌](#tokens) → [五项读取验证](#readcheck) → [排障](#faq) | 角色在线时获得带时间的详情 |
| 想开发或修改界面 | [源码构建与测试](#development) | 可构建的 Go 与 Vue 3 项目 |

<a id="install"></a>
## 第 1 课 · 准备安装环境

**发布版为 `0.3.1-rc.2`，预构建镜像适用于 Linux x86-64 / amd64。** 已在群晖 DSM 7 的 Container Manager 和 Ubuntu 22.04 的 Docker 环境验证。其他架构请先核对上游支持情况。本文示例以能运行 Docker 的登录账号操作。沿用主机原先的权限管理，需要时在 Docker 命令前加 `sudo`。

1. 群晖从套件中心安装 **Container Manager**。VPS 请按 [Docker 官方 Ubuntu 安装教程](https://docs.docker.com/engine/install/ubuntu/) 或[其他系统安装说明](https://docs.docker.com/engine/install/) 安装 Docker Engine 和 Compose 插件。
2. 在要运行面板的机器上打开终端。群晖可在 DSM 的「控制面板 → 终端机和 SNMP」启用内网 SSH，完成维护后按原有策略关闭。以下命令除标注“个人电脑”外均在服务器执行。
3. 检查架构和服务状态。

```sh
uname -m
docker version
docker compose version
```

看到 `x86_64`、Docker 客户端和服务端版本、Compose 版本后继续。已经有游戏的情况下，先记下游戏容器名及其网络名，后面要用。面板不依赖特定的游戏容器名。

```sh
docker ps --format 'table {{.Names}}\t{{.Networks}}\t{{.Ports}}'
```

### 先分清四个地址

| 用途 | 示例 | 由谁连接 |
|---|---|---|
| 管理台网页 | `http://192.168.1.20:18080/` | 服主的浏览器 |
| 游戏入服 | `192.168.1.20:8211`，UDP | 游戏客户端 |
| 原版 REST | `http://palworld-server:8212/v1/api` | 管理台后端 |
| PalDefender REST | `http://palworld-server:17993/v1/pdapi` | 管理台后端 |

`192.168.1.20`、`192.168.1.0/24`、`palworld-server` 与 `palworld_default` 都是示例。换成你的主机内网 IP、网段、游戏服务名和网络名。面板的容器端口固定为 TCP 8080，默认宿主端口为 TCP 18080。已经占用时同时调整端口映射和 `PUBLIC_BASE_URL`。

**外网玩家只玩游戏时，按游戏实际端口放行 UDP 8211。** 朋友进服不需要面板、REST 或 RCON 端口。不要为接入面板而将 8212、17993、25575 暴露到公网。[Pocketpair 官方网络要求](https://docs.palworldgame.com/getting-started/requirements/)

<a id="linux"></a>
## 第 2 课 A · Linux 或 VPS 终端安装

已经使用群晖图形界面的读者可以直接看 [第 2 课 B](#dsm)。下面两种安装方式只选一种。

### 方式一 · 下载已构建的安装包

在空目录执行。安装包里包含 Docker 镜像、离线 Compose 文件、部署示例和使用说明，无需本机安装 Node 或 Go。没有 `curl` 或 `unzip` 时，可先用系统包管理器安装，或用浏览器下载 ZIP 后在服务器解压。

```sh
mkdir -p "$HOME/pal-console-install"
cd "$HOME/pal-console-install"
release='https://github.com/shinycheng/pal-console/releases/download/0.3.1-rc.2'
curl -fL --retry 3 -o 'pal-console-0.3.1-rc.2-linux-amd64.zip' "$release/pal-console-0.3.1-rc.2-linux-amd64.zip"
curl -fL --retry 3 -o SHA256SUMS "$release/SHA256SUMS"
grep '  pal-console-0.3.1-rc.2-linux-amd64.zip$' SHA256SUMS | sha256sum -c -
unzip -n 'pal-console-0.3.1-rc.2-linux-amd64.zip'
cd pal-console-0.3.1-rc.2
sha256sum -c SHA256SUMS
docker image load -i 'pal-console-0.3.1-rc.2-linux-amd64.tar.gz'
docker run --rm --network none pal-console:0.3.1-rc.2 version
```

最后应输出 `0.3.1-rc.2`。若校验失败，请停止安装并重新取得文件。已导入同版本镜像时可使用[单独的离线 Compose 文件](deploy/compose.image.yaml)。本项目未要求登录镜像仓库。

### 方式二 · 从 GitHub 源码构建

```sh
git clone --branch 0.3.1-rc.2 --depth 1 https://github.com/shinycheng/pal-console.git
cd pal-console
docker compose build
docker run --rm --network none pal-console:0.3.1-rc.2 version
```

Dockerfile 内置前端构建、Go 测试和编译。构建机需要访问 Docker Hub、npm 与 Go 模块源。两种方式都在当前目录继续。

### 创建数据目录和配置

下方命令用于**首次安装**。使用专用目录，已有实例请跳到[更新与维护](#maintenance)。容器以 `10001:10001` 运行，需要对数据目录有读写权限。

```sh
test -e ./panel-data || sudo install -d -m 0700 -o 10001 -g 10001 ./panel-data
cp -n .env.example .env
```

默认只监听宿主回环，适合本机访问或 SSH 隧道。若要从同一局域网的其他电脑访问，在这一目录编辑 `.env`。下面演示已在局域网的主机上使用 HTTP。

```dotenv
BIND_ADDRESS=192.168.1.20
PANEL_PORT=18080
PUBLIC_BASE_URL=http://192.168.1.20:18080
PANEL_TRANSPORT=http
ALLOW_PUBLIC_HTTP=false
CLIENT_CIDRS=192.168.1.0/24
ENABLE_READ_API=false
SIMULATION_ONLY=false
PANEL_DIRECTORY=./panel-data
```

### 选择网络并启动

**游戏与面板在同一 Docker 主机**，想通过游戏服务名连接时，在 `.env` 追加下面两行。已有网络名按第 1 课查到的实际值填写。Linux 上用冒号分隔多个 Compose 文件，后续重建也会带上相同的外部网络。

```dotenv
GAME_NETWORK=palworld_default
COMPOSE_FILE=compose.yaml:deploy/compose.game-network.yaml
```

**尚未安装游戏、只试用或连接其他机器时**，不要添加上述两行。以后要接入同机游戏网络，可以再添加这两行并重新执行下列启动命令。

```sh
docker compose config --quiet
docker compose up -d --no-build --pull never
docker compose ps
docker compose exec -T pal-console /pal-console health
```

首次启动等几秒，`docker compose ps` 应能看到服务运行并逐渐进入 `healthy`。健康命令成功时没有输出。它只检查面板自身，游戏和插件要在网页另行测试。浏览器打开你配置的 `PUBLIC_BASE_URL`，继续[认领管理台](#claim)。

<a id="dsm"></a>
## 第 2 课 B · 群晖 Container Manager 图形界面

1. 下载[完整离线包](https://github.com/shinycheng/pal-console/releases/download/0.3.1-rc.2/pal-console-0.3.1-rc.2-linux-amd64.zip)，解压到一个新目录。进入 Container Manager 的「映像」，选择从文件添加，导入里面的 `pal-console-0.3.1-rc.2-linux-amd64.tar.gz`。也可以[单独下载镜像压缩文件](https://github.com/shinycheng/pal-console/releases/download/0.3.1-rc.2/pal-console-0.3.1-rc.2-linux-amd64.tar.gz)。整个 ZIP 用于分发，导入时选择其中的 `.tar.gz`。
2. 用 File Station 创建项目目录，例如 `docker/pal-console`。再在群晖 SSH 终端为面板准备独立的私有数据目录。请将 `volume1` 换成实际卷号。

   ```sh
   sudo mkdir -p /volume1/@pal-console
   sudo install -d -m 0700 -o 10001 -g 10001 /volume1/@pal-console/data
   ```

3. 打开「项目 → 新增」，项目名可填 `pal-console`，路径选择刚建的项目目录。选用编辑或上传 YAML，使用 [compose.synology.yaml](deploy/compose.synology.yaml)。
4. 把端口映射中的 `192.168.1.20`、网页地址、允许网段、数据卷路径和 `palworld_default` 改成你的值。若仅试用或跨主机连接，删掉服务内的 `networks: [default, game]` 和文件末尾整个顶层 `networks` 段。
5. 启动后，项目中应只有 `pal-console` 一个服务。若使用图形界面创建项目，切勿从另一个目录再次启动一套面板。使用下列命令确认实际容器名。

   ```sh
   sudo docker ps --format 'table {{.Names}}\t{{.Status}}\t{{.Ports}}'
   ```

6. 在浏览器输入示例 `http://192.168.1.20:18080/`，使用你改过的真实 IP。如果收到 403，先看[排障表](#faq)中的 DSM 网桥一项。

<a id="claim"></a>
## 第 3 课 · 首次认领管理台

首次打开会看到「认领你的管理台」。只有能在面板主机取得一次性凭证的人才能创建首位服主。**不要在公开聊天、Issue 或截图中展示认领码、密码、令牌、二维码和恢复码。**

![首次认领空表单](docs/screens/claim.png)

在运行面板的服务器上执行下面一条命令。

```sh
# Linux 或 VPS，在 compose.yaml 所在目录
docker compose exec -T pal-console /pal-console claim
```

群晖也可以直接按实际容器名操作。下例假设容器名为 `pal-console-pal-console-1`。

```sh
sudo docker exec pal-console-pal-console-1 /pal-console claim
```

镜像没有 `bash` 或 `sh`。使用容器终端的“通过命令启动”功能时，直接运行 `/pal-console claim`。

| 页面字段 | 由谁提供 | 填写示例或规则 |
|---|---|---|
| 一次性认领码 | 主机命令生成 | 15 分钟内有效，再次获取会使旧码失效 |
| 面板账号 | 自己设置 | 2 至 30 位，可使用中文、字母、数字、下划线或连字符 |
| 设置独立密码 | 自己设置 | 至少 12 个字符，不超过 72 字节，首尾无空格。与游戏管理员密码分开 |

点击「设置动态验证」，用身份验证器扫描二维码，五分钟内输入当前六位动态码。保存一次性显示的 8 组恢复码，每组只能使用一次，再点「进入管理台」。动态码也不能重复使用，刚退出又想登录时请等待下一组。

<a id="training"></a>
## 第 4 课 · 在演练服完成第一笔操作

1. 选择「创建演练服」，输入刚设置的面板密码确认，界面应显示“模拟数据，仅供演练”。
2. 进入「玩家目录」，观察两个同名的“栗子”。选择平台尾号 **1235** 的角色，查看背包，初始金币为 **350**。
3. 打开「物资发放」，选中同一个角色，搜索 `金币` 或 `Money`，输入 **25**，加入清单。
4. 点「预览发放」，核对站点、世界、目标尾号与总数，再在演练服点「确认发放」。页面会要求再次输入面板密码。
5. 在「操作记录」打开回执，再回到「玩家目录 → 背包」刷新。应看到目标余额为 **375**，尾号 1234 的另一个同名角色仍是 **250**。
6. 可选练习中，可以切换至“回执丢失”，换另一种物品，观察“待核实”的处理方式。结束后切回正常场景。

以上数字只适用于全新的演练服。进程重启会重置演练背包与名单，面板里的站点、操作单和审计仍保留。若部署时设置 `SIMULATION_ONLY=true`，只允许演练站点，接入实服前须改回 `false` 并重建面板容器。

<a id="upstream"></a>
## 第 5 课 · 准备真实游戏服的两个接口

已运行游戏服的读者**不要重装或覆盖存档**。在线服务变更前先核对人数，完成游戏保存并选择维护窗口。没有游戏服的读者可先按[从空机准备游戏端](docs/game-server.md)安装官方 Linux 专服和原生 PalDefender。面板与游戏放在不同 Compose 项目里，独立启停。

### 5.1 原版 REST

在游戏主机编辑**现有世界使用的** `PalWorldSettings.ini`。Pocketpair 官方 Docker 示例把 `Saved` 挂载到宿主机，因此常见路径为 `Saved/Config/LinuxServer/PalWorldSettings.ini`。先停止游戏再编辑，在原 `OptionSettings=(...)` 内更新对应字段，保留其他设置。

| 字段 | 建议填写 |
|---|---|
| `RESTAPIEnabled` | `True` |
| `RESTAPIPort` | `8212`，可按实际环境修改 |
| `AdminPassword` | 生成独立随机密码，供面板访问原版 REST |
| `ServerPassword` | 玩家进服使用的另一份密码，有现值可保留 |

不必开启 RCON。原版 REST 使用名为 `admin` 的身份认证，管理台会设置请求头。网页填写 **AdminPassword 的值**，无需手工编码。原版账号可能具备写能力，即使面板不开写入也要保护它。

### 5.2 PalDefender REST

游戏首次加载插件后，查看游戏侧 `PalDefender/RESTAPI/RESTConfig.json`。Linux 原生安装通常位于 `Pal/Binaries/Linux/PalDefender/`，Windows 位于 `Pal/Binaries/Win64/PalDefender/`。使用 Docker 时请找到**持久化的宿主机目录**。完整路径取决于你的游戏安装方式。

- 保留插件生成的完整 JSON，只修改 `Enabled`、`Address`、`Port` 等需要的字段。保持 `DefaultPermissions` 为空数组。
- 同机不同容器各有自己的 `127.0.0.1`。若插件只监听游戏容器回环，面板无法通过服务名连入。可以绑定稳定私网地址，或在仅限受信服务的隔离容器网络内将 REST 的 `Address` 设为 `0.0.0.0`，端口设为 `17993`，不要发布这个端口。
- `0.0.0.0` 表示监听当前网络环境中的所有 IPv4 接口。面板目标仍填实际服务名或网关。裸机及 host 网络不能直接照搬容器中的全地址监听。
- 查看插件的 `Cors.Allowed-Origins`。若已允许 `http://127.0.0.1:17993`，面板的“插件 Origin”可照填该值，哪怕目标地址使用游戏服务名。保留来源限制，不要设为通配符，也不要把 Docker 网关加入游戏管理员自动登录白名单。
- 跨主机时，填写面板容器能到达的私网 URL 或受保护的 HTTPS 网关 URL。Docker 服务名不能直接跨主机使用。面板支持在两个标准 API 前加网关路径，不跟随重定向。

<a id="tokens"></a>
## 第 6 课 · 为面板准备读写分离的令牌

请区分 **插件读取令牌**、**插件发放令牌**、**插件处置令牌** 和 **面板签发的第三方查询令牌**。前三种在游戏主机上管理，最后一种在面板网页里管理。只想看状态、背包和公会时，先配读取令牌即可。

### 6.1 推荐生成只读令牌

可选工具 [create-pd-token.py](scripts/create-pd-token.py) 只用 Python 3 标准库。它在游戏主机的现有 `RESTAPI/Tokens` 目录创建一枚独立令牌，不访问网络、不覆盖已有文件、不输出令牌本身。先查看权限，再在**游戏主机**上设置正确的绝对路径。面板与游戏不同机时，只需把工具传到游戏主机。

```sh
python3 scripts/create-pd-token.py read --list

# 替换为实际插件目录。在确认路径之前不要执行创建命令。
TOKENS=/srv/palworld/PalDefender/RESTAPI/Tokens
python3 scripts/create-pd-token.py read --dir "$TOKENS"
```

生成文件名为 `PalConsole-Read.json`。建议用游戏服务账号执行。需要管理员权限时先核对目录归属，确保生成的文件能被游戏进程读取。文件权限为 0600。仅在受控终端或受保护的文件管理器中读取其中的 `Token` 值，稍后粘贴到面板。**不要把整个 JSON、双引号或 Bearer 前缀粘进去。** 若已有面板专用令牌，在原文件补齐权限即可，不必更换 Token 值。

### 6.2 手动填写完整只读权限表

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

### 6.3 让改动生效

首次开启 REST 或变更监听地址后按插件说明正常重启游戏。在已启用的 1.10.2 环境，只修改令牌时可由游戏管理员执行 `/reloadcfg`，再做只读验证。若未生效，等待无人在线，先保存再正常重启。**不必给面板读取令牌增加加载配置的权限**。令牌值未变时，面板一般无需重新录入。

[PalDefender 安装](https://github.com/Zvendson/PalDefender/blob/v1.10.2/docs/en/Installation.md) · [认证和令牌](https://github.com/Zvendson/PalDefender/blob/v1.10.2/docs/en/RESTAPI/authentication.md) · [端点与权限](https://github.com/Zvendson/PalDefender/blob/v1.10.2/docs/en/RESTAPI/Endpoints/index.md) · [重载与重启说明](https://github.com/Zvendson/PalDefender/blob/v1.10.2/docs/en/RESTAPI/Endpoints/reload-config.md)

<a id="binding"></a>
## 第 7 课 · 添加站点、测试连接、核对世界

以服主身份登录，进入「连接与权限 → 新建站点」。首次没有站点时也可从首页点「连接已有服务器」。

| 面板输入项 | 同一 Docker 网络的参考值 | 实际填写方法 |
|---|---|---|
| 站点名称 | 好友服 | 便于区分不同游戏世界的别名 |
| 原版 REST 地址 | `http://palworld-server:8212/v1/api` | 用你的服务名或网关，标准后缀可省略 |
| PalDefender REST 地址 | `http://palworld-server:17993/v1/pdapi` | 别填成游戏 UDP 地址或面板自身地址 |
| 插件 Origin | `http://127.0.0.1:17993` | 仅当插件允许该来源时使用。没有要求时可留空 |
| 允许连接私网 IP | 同机容器时勾选 | 仅授权登记目标，不要指向无关的内网服务 |
| 游戏管理员密码 | 第 5 课设置的值 | 不填玩家入服密码或面板密码 |
| 插件读取令牌 | 第 6 课文件中的 Token | 首次接入先只填这一枚插件令牌 |
| 独立发放令牌、独立处置令牌 | 先留空 | 需要对应能力时分别设置 |
| 操作权限与额度 | 先不勾选写操作 | 先测试读取，不会隐式尝试发奖 |

1. 保存站点并输入面板密码。选中刚添加的站点，点「测试连接」。
2. 查看游戏版本、运行指标、在线玩家、插件版本和角色名单这五项结果。**测试连接只探测这五项，不能代替详情页测试。**
3. 先看当前世界标识是否正确。让一名普通角色进入游戏，完成建角并保持在线，刷新到它出现在配对下拉框。核对名称、平台、账号尾号和角色编号，确认两个接口指向同一个服。
4. 选中角色，点「核对并绑定」并进行二次验证。成功后应显示“已配对”。这一步不会发放任何奖励。
5. 若仅绑定原版，插件详情和发放会保持锁定。若只接插件，服主可先看版本和角色名单。检测到世界更换、未知版本或身份不一致时，先排查再重新绑定。

<a id="readcheck"></a>
## 第 8 课 · 验证背包、帕鲁、科技、成长和公会

进入「玩家目录」，选择在线且已就绪的角色，点右侧箭头。逐个打开标签，在每个标签上点一次「刷新详情」。检查采集时间和下面的字段。

| 验收项 | 页面 | 核对内容 | 读取权限 |
|---|---|---|---|
| 角色概况 | 玩家目录 → 概况 | 昵称、公会、账号状态与可用位置 | `REST.Player.Read` |
| 背包 | 玩家目录 → 背包 | 物品名、原始 ID、容器和数量 | `REST.Items.Read` |
| 帕鲁 | 玩家目录 → 帕鲁 | 队伍、终端、等级、昵称与词条 | `REST.Pals.Read` |
| 科技 | 玩家目录 → 科技 | 已学习科技及未收录 ID | `REST.Techs.Read` |
| 成长 | 玩家目录 → **进度** | 等级、经验、剩余属性点、科技点、古代科技点 | `REST.Progression.Read` |
| 公会 | 公会与据点 → 点击公会 | 会长、成员、据点、可用坐标 | `REST.Guilds.Read` 和 `REST.Guild.Read` |
| 封禁名单 | 管理命令 → 账号封禁 | 当前有效的账号封禁，不包含主机作弊日志 | `REST.Banlist.Read` |

![演练服的背包读取结果](docs/screens/read-items.png)

[帕鲁页示例](docs/screens/read-pals.png) · [科技页示例](docs/screens/read-techs.png) · [成长进度示例](docs/screens/read-progression.png) · [公会与据点示例](docs/screens/read-guilds.png)

**为什么在线了还要点开每个标签？** 面板按需读取详细数据。成功快照在面板加密保存七天，短时间内可复用。角色退出后插件可能仍能查到概况和公会，但背包、帕鲁、科技和成长可能只能在在线期间查询。没有快照时应当显示不可用，不能把它解释为空背包或零经验。

在 1.10.2 的真实离线检查中，背包、科技和成长曾返回 `400 REQUEST_FAILED`，帕鲁返回 `404 PLAYER_NOT_FOUND`。角色不在线时先重新进服再刷新。若是 `403 MISSING_PERMISSION`，回到第 6 课核对令牌。若为 `403 ORIGIN_NOT_ALLOWED`，检查 Origin。不要靠扩大写权限处理读取失败。

<a id="grants"></a>
## 第 9 课 · 可选的真实发放、礼包和管理权限

只查玩家数据的用户可以跳过本课。**面板读取成功不能证明写入权限。** 在准备真实写入前，确认你有相应世界的管理许可，先在获准测试角色上核对。

### 9.1 独立发放令牌

在游戏主机执行以下命令之一。示例的 `TOKENS` 需按第 6 课设置。不要把发放权限加到只读令牌里。

```sh
# 只需要发物品时，选这一条
python3 scripts/create-pd-token.py items --dir "$TOKENS"

# 需要全部五类奖励时，改选这一条
python3 scripts/create-pd-token.py grant --dir "$TOKENS"
```

| 面板动作 | 插件权限 | 输入含义 |
|---|---|---|
| 物品 | `REST.Items.Give` | 物品 ID 和正整数数量 |
| 普通帕鲁 | `REST.Pals.Give` | 种类和等级，每行一只 |
| 模板帕鲁 | `REST.PalTemplates.Give` | 游戏主机上已核准的模板文件名 |
| 帕鲁蛋 | `REST.PalEggs.Give` | 选择蛋类型，再选帕鲁种类和等级，或选已批准模板 |
| 经验、科技点、古代科技点 | `REST.Progression.Give` | 三种独立增量。填 100 表示增加 100 |

1. 重新加载插件配置。回到「连接与权限 → 编辑站点」，把新文件的 `Token` 值粘入“独立发放令牌”。
2. 只勾选需要的动作，核对每次、每人、操作人、单品及全站额度。首次使用时可先将物品单次上限设为 1。日额度按 UTC 零点重置，即北京时间 08:00。
3. 打开「物资发放」，选择在线角色，搜索中文名、别名或 ID。先核对 ID，再填数量。同名的武器和不同品质的道具可能有不同的编号。
4. 选中多人时，预览会冻结当时的名单。后来上线的玩家不会加入。预览有效三分钟，确认时重新核对身份、在线情况和额度，必要时要求新的动态验证码。
5. 「操作记录」中逐人、逐明细核对。若只是检查接入，到预览即可返回，不要点击确认。

![演练服中两名玩家各 100 金币和两把剑的清单](docs/screens/grant.png)

[手机确认页示例](docs/screens/mobile.png)

| 回执状态 | 应当怎么做 |
|---|---|
| 已确认 | 接口返回与申请吻合。可刷新角色详情核对实际变化 |
| 已拒绝 | 检查权限、物品编号、容量或配额 |
| 已跳过 | 目标离线或尚未发送，先重新核对目标 |
| 部分完成 | 逐行对账，不要整批再发 |
| 待核实 | 请求可能已经生效。保留额度，不自动重发，先由服主记录证据与结论 |

### 9.2 其它功能

- **奖励礼包**。在清单中添加奖励后点「另存为礼包」。同一礼包可在当前世界发布新版本，旧订单保留原始明细。
- **模板帕鲁**。在「礼包与模板」编辑草稿，核对等级、属性与被动技能。服主须先按插件规则在游戏侧准备同名文件并确认启用。面板不上传文件，也不会自动修改游戏主机。模板蛋会占用蛋与模板两类额度。
- **成员邀请**。服主在「成员与令牌」选择站点和角色，生成 30 分钟有效的邀请。观察员只看汇总，发放员按授权类别发放，受托管理员可看详情并按授权办理运营动作。每人独立账号和验证器，勿共享服主密码。
- **公告与保存**。使用原版 REST，可以设有期限的每日计划。保存回执只表明服务器接受请求。游戏停机期间错过的计划不会集中补发。
- **踢出和封禁**。仅在需要时签发独立处置令牌。按账号分别授予 `REST.Punishments.Kick`、`REST.Punishments.Ban`、`REST.Punishments.Unban`。面板不提供 IP 封禁、Shell 或任意 RCON 命令。
- **状态展示**。匿名页面在每个站点单独开启。第三方只读 API 默认关闭，需设置 `ENABLE_READ_API=true`，再从「成员与令牌」签发指定站点、指定范围和期限的令牌。它不能用于登录或发奖。见[接口文档](docs/api.md)和 [OpenAPI](docs/openapi.yaml)。

<a id="access"></a>
## 第 10 课 · 在外网使用自己的面板

选择一种入口即可。调整 `.env` 后运行 `docker compose config --quiet` 和 `docker compose up -d --no-build --pull never`，使用新的浏览器地址重新登录。改协议、换站点或升级前先检查未完成的批次。

### A. 只自己使用，先用 SSH 隧道

面板保持默认 `127.0.0.1:18080`。在**个人电脑**的终端执行下列命令，把用户名、服务器域名和 SSH 端口改为实际值。保持终端连接，用浏览器访问 `http://127.0.0.1:18080/`。

```sh
ssh -N -L 127.0.0.1:18080:127.0.0.1:18080 user@server.example.org
```

### B. 直接使用公网 IP 和 HTTP

无需域名，也不会强制跳转 HTTPS。**HTTP 明文可能泄露账号、动态验证码、会话及游戏密钥，也可能让请求被篡改。** 建议用受保护链路进行认领和敏感凭据录入，固定管理来源，并优先使用 HTTPS 长期运行。多因素认证不能给 HTTP 加密。

```dotenv
BIND_ADDRESS=203.0.113.20
PANEL_PORT=18180
PUBLIC_BASE_URL=http://203.0.113.20:18180
PANEL_TRANSPORT=http
ALLOW_PUBLIC_HTTP=true
CLIENT_CIDRS=198.51.100.42/32
```

以上两个公网地址为文档占位。把 `203.0.113.20` 换为服务器 IP，`198.51.100.42/32` 换成管理员上网时实际的出口地址。云主机有 NAT 时，`BIND_ADDRESS` 应填本机拥有的网卡地址，`PUBLIC_BASE_URL` 填浏览器访问的完整公网地址。云安全组、主机防火墙或家庭路由器只按需要放行面板的 TCP 端口并限制来源。不要向公网暴露游戏原始管理接口。

### C. 直接 HTTPS 或使用已有反代

直接 HTTPS 需要与你的域名匹配的证书，按模板将证书链和私钥放在面板数据卷根目录的 `cert.pem` 和 `key.pem`，让容器用户可以读取。设置 `PANEL_TRANSPORT=https` 与正确的 `https://` 外部地址。已有反代则设置 `PANEL_TRANSPORT=proxy` 和精确的 `TRUSTED_PROXIES`，上游覆盖来源头并保留路径前缀和 Host。

完整示例见[HTTPS、反代和固定网关](docs/deployment.md#https-直连)与 [Nginx 模板](deploy/nginx.conf.example)。面板对外使用 HTTPS，并不会自动加密面板到游戏之间的 HTTP 请求，跨主机时仍要保护上游。

<a id="maintenance"></a>
## 第 11 课 · 日常维护和升级

```sh
docker compose ps
docker compose logs --tail=50 pal-console
docker compose exec -T pal-console /pal-console version
docker compose exec -T pal-console /pal-console health
```

升级前暂停计划和发放，处理待核实项，停止面板，在受控存储中保护完整数据目录（含 SQLite、密钥、锁标记）。导入新镜像，更新 Compose 中的版本标签，确认仍挂载原目录后再启动。**不要把同一个活动数据库同时挂给两个实例，不要只复制一个数据库文件。** 面板和游戏项目可以独立启停。

```sh
# 在面板项目目录执行，先确认只列出 pal-console
docker compose config --services
docker compose up -d --force-recreate --no-build --pull never
docker compose ps
```

重启会清除旧会话与预览。中断时已登记发送中的明细转为待核实，尚未发出的明细转已跳过。若要卸载，只在面板项目目录执行 `docker compose down`，保留数据目录，撤回专用令牌和外部入口。升级不要直接用新安装包覆盖正在使用的 `.env` 和 `panel-data`。

<a id="faq"></a>
## 排障速查

| 现象 | 排查顺序 |
|---|---|
| 无法打开网页 | 检查 `docker compose ps`、宿主端口、绑定 IP、浏览器地址。默认回环只接受本机访问 |
| 目录无权限，容器反复重启 | 查看日志，检查数据目录是否允许 10001:10001 写入，私有子目录为 0700，不要给整个共享文件夹放开权限 |
| DSM 提示不支持 CPU 或 PIDs 限制 | 先使用通用模板，避免叠加可选资源限制 |
| 页面 421 | 核对 `PUBLIC_BASE_URL` 中的 IP、域名、协议、端口和可选前缀。代理保留 Host |
| 群晖内网访问 403 | 检查 `CLIENT_CIDRS`。部分 DSM 将来源转成专用网桥网关。核实后按需额外允许该网关的单个 /32，并在外层限制真正的管理来源。不要把它设为游戏管理员 |
| 登录或认领失败 | 检查时间同步、一次性凭证是否过期及动态码是否已用。已认领时可用恢复码，丢失设备可按[恢复流程](docs/recovery.md#找回账号)操作 |
| 游戏能进但接口不通 | UDP 游戏和 REST 管理端口独立。检查 Docker 网络、服务名、监听网卡、API 启用状态和路径。面板里的 localhost 仅指面板自身 |
| 原版 401 或插件 401 | 核对游戏 AdminPassword 与插件各自的 Token，确认没有把入服密码当管理密码 |
| 插件 403 | 按提示检查 Origin、读取范围、Token 文件名及是否已重新加载 |
| 单次连接测试通过但详情不可用 | 五项连接检查不包含角色细节。再查权限、版本、唯一在线角色、双端配对与快照时间 |
| 角色刚上线或同名玩家无法选择 | 完成建角，等下一次采集，核对平台尾号。标识冲突、世界不符或版本未经验证时不会强行发送 |
| 发奖后超时 | 打开原操作单对账，不要重复点击或换接口补发 |
| 登录页或只读 API 返回 429 | 核对来源限制，暂停密集重试。外部只读 API 每枚令牌每分钟最多 60 次请求 |

<a id="development"></a>
## 版本、验证和参与开发

当前写入兼容基线为 Pocketpair 游戏服 `v1.1.1.106792` 与 PalDefender `1.10.2` 正式版。版本不匹配时可继续查看可解析的信息，受影响的写入会被锁定。内置目录收录 2,156 个物品、289 个帕鲁、55 种蛋和 114 个被动技能条目，图标是通用分类图形。不同游戏版本或模组可能有额外 ID。

[本版本验证范围](docs/verification.md) · [操作手册](docs/usage.md) · [部署参数](docs/deployment.md) · [维护与恢复](docs/recovery.md) · [开发与复现](docs/development.md)

源码开发使用 Go 1.27.5、Node 24 或 25 和 npm。先构建前端，Go 编译时会嵌入静态文件。下面的命令在**源码根目录**运行，浏览器测试需要 Chrome。

```sh
make build
go vet ./...
go test -race -count=1 -timeout 3m ./...
python3 -B tests/test_token_tool.py -v
cd web
npm run format:check
npm run test:e2e
```

提交问题请附面板、游戏、插件版本，部署方式、错误码、已脱敏的重现步骤和失败标签页。不要上传 `.env`、Token 文件、二维码、玩家标识、坐标、存档或完整数据库。

本项目独立开发。参考 [PST](https://github.com/zaigie/palworld-server-tool)、[Pocketpair 官方 Docker 项目](https://github.com/pocketpairjp/palworld-dedicated-server-docker) 与 [PalDefender](https://github.com/Zvendson/PalDefender)。第三方数据来源和许可证见 [NOTICE](NOTICE) 及 [licenses](licenses/)。
