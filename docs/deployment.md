# 群晖与 VPS 安装

## 安装前提

已有独立的 Palworld 专服与 PalDefender。二者可以运行在本机、同一 Docker 网络或远程主机。只要面板能通过网络访问已有的 REST 接口即可。连接配置填 URL，不需要存档、游戏程序、密钥文件或插件目录的路径。

本轮验证平台为 Linux amd64 上的 Synology Container Manager（Docker 24.0.2，Compose 2.20.1）和 Ubuntu 22.04（Docker 29.8.1，Compose 5.5.1）。两端均使用同一应用镜像与容器端口 8080。已有服务端口可直接绕开，修改左侧宿主端口及浏览器完整地址即可。

<a id="docker-network"></a>
## 首页 Docker 命令里的网络和地址怎么填

### 同一台机器

在面板主机执行以下命令，找到游戏服那一行。

```sh
docker ps --format 'table {{.Names}}\t{{.Networks}}'
```

- `NETWORKS` 下的游戏专用网络名用在 [Docker 启动命令](../README.md#install) 的 `--network` 后，例如 `palworld_default`。多个网络选一个可访问两个 REST 接口的专用网络。
- `NAMES` 下的游戏容器名用在[网页的两个地址](../README.md#binding)里，例如 `palworld-server`。容器名解析需要用户自建的 Docker 网络，Compose 创建的默认项目网络也可以用。
- `-p` 左侧的 IP 是面板主机拥有的内网地址。`18080` 端口被占用时，同步改端口映射、`PUBLIC_BASE_URL` 和浏览器地址，容器内端口保留 `8080`。
- 如果游戏在裸机、`host` 模式或另一台服务器上，省略 `--network palworld_default` 这一整行。网页的两个地址填面板容器能访问的私网地址或受保护的网关。不要用面板容器的 `127.0.0.1`。详见[插件监听说明](paldefender.md#listen)。

### VPS 或远程浏览器

若主机允许 SSH 转发，个人使用可绑定 `127.0.0.1`，用 SSH 隧道访问。在首页启动命令把两处内网 IP 都改成 `127.0.0.1`，然后在个人电脑运行以下命令。将 `user@server.example.org` 换为你自己的 SSH 登录目标。连接保持期间浏览器打开 `http://127.0.0.1:18080/`。

```sh
ssh -N -L 127.0.0.1:18080:127.0.0.1:18080 user@server.example.org
```

需要直接从公网访问时，优先选 [HTTPS](#https-直连) 或[已有反代](#已有-https-反代)。也支持[公网 HTTP](#vps-公网-http)，明文会暴露密码和会话。仅使用 `docker run` 时，将首页命令中 `-p` 和 `-e PUBLIC_BASE_URL` 两行换成下面四行，确认已把示例地址换成实际地址。服务端有 NAT 时，`-p` 使用主机实际网卡 IP。`CLIENT_CIDRS` 填管理员上网的出口地址。

```text
  -p 203.0.113.20:18180:8080 \
  -e PUBLIC_BASE_URL=http://203.0.113.20:18180 \
  -e ALLOW_PUBLIC_HTTP=true \
  -e CLIENT_CIDRS=198.51.100.42/32 \
```

只开放所需的面板入口并限制来源。玩家只需要游戏端口，默认 UDP 8211。不要把原版 REST、插件 REST 或 RCON 暴露在公网。

使用首页命令启动后，直接[在浏览器里认领](../README.md#claim)。面板自己的数据保存在 `pal-console-data` 命名卷中。下文介绍 Compose 部署，已经启动的面板无需再建一份。

## 选择镜像来源

### 从源码构建

以本项目根目录为工作目录。初次构建需要能访问 Docker Hub、npm 和 Go 模块源。Dockerfile 已固定 Node 和 Go 镜像的多架构摘要，最终镜像只带可执行文件、证书信任库和许可声明。

```sh
docker compose build
docker image inspect pal-console:0.3.1-rc.2 --format '{{.Os}}/{{.Architecture}} {{.Id}}'
```

### 使用离线镜像

从 [GitHub Releases](https://github.com/shinycheng/pal-console/releases/tag/0.3.1-rc.2) 下载 Linux amd64 安装 ZIP，解压后进入 `pal-console-0.3.1-rc.2` 子目录，在目标 Linux 机器就地导入。可在群晖 Container Manager 的“映像”中从文件添加，或在目标主机执行以下命令。目录内的校验表须与所用版本一致。

```sh
sha256sum -c SHA256SUMS
docker image load -i pal-console-0.3.1-rc.2-linux-amd64.tar.gz
docker run --rm --network none pal-console:0.3.1-rc.2 version
```

离线安装使用同目录的 `compose.yaml`，即仓库中的 [compose.image.yaml](../deploy/compose.image.yaml)，无需构建环境。镜像名为本地标签，不能从公开镜像站直接拉取。

## 准备专用目录

仅对新目录执行以下命令。运行用户是 `10001:10001`。将已有共享目录改权限可能影响其他程序，请为本应用另建目录。面板在卷内创建私有 `panel/`，权限为 0700，密钥和数据库为 0600。路径应位于本机可用的持久存储，单实例独占，避免同时启动两个指向同一卷的项目。

```sh
sudo install -d -m 0700 -o 10001 -g 10001 ./panel-data
```

群晖可将数据放到独立的非共享卷目录，示例 `/volume1/@pal-console/data`，按实际卷号替换。若 DSM 共享文件夹使用 ACL，必须验证容器内用户能独立读写且不会被普通用户读取。不要映射 `/var/run/docker.sock` 和游戏数据目录。

## 一套模板，按入口选参数

把本节所选配置写入与 Compose 文件同目录的 `.env`。若使用 DSM 图形界面且没有加载 `.env`，将这些值直接填进 YAML 对应的端口、卷和环境变量字段。已有登录凭据只在面板网页录入。

### 群晖或 Linux 内网

以下示例选取一个内网地址。宿主机必须实际拥有该地址，浏览器也要使用同一地址。家庭路由保持不做端口转发。

```dotenv
BIND_ADDRESS=192.168.1.20
PANEL_PORT=18080
PUBLIC_BASE_URL=http://192.168.1.20:18080
PANEL_TRANSPORT=http
ALLOW_PUBLIC_HTTP=false
CLIENT_CIDRS=192.168.1.0/24
PANEL_DIRECTORY=./panel-data
```

1. 群晖在 Container Manager 的“项目”中新增独立项目 `pal-console`。选择空的专用项目目录，导入离线模板或创建配置，检查卷路径、端口和上述变量。
2. 启动项目，确认只有一个业务容器。客户端收到 403 时检查面板看到的真实来源。某些 DSM 版本会把连接显示为 Docker 网桥网关。仅在网络受控且已核对来源转换的情况下，额外登记该面板专用网关的单一 `/32`，同时绑定内网网卡。网关地址可能代表多个设备，绝对不要将其加入游戏管理员白名单。使用上游网络策略控制真实来源，不能依靠应用在地址转换后区分设备。
3. 在 DSM 的容器终端中以命令方式运行 `/pal-console claim`，或通过 SSH 执行下方的 `docker compose exec`。极简镜像不含 bash 或 sh。
4. 部分 DSM 内核不支持 CPU CFS 配额，进程数限制也会被忽略。通用模板保留 384 MiB 内存限制与日志轮转。在支持相应控制器的 Linux 主机，按需叠加 [资源覆盖文件](../deploy/compose.resources.yaml)。

### VPS 公网 HTTP

示例地址为文档保留地址。换为服务器的公网地址或已有映射的访问地址。若公网 IP 经云 NAT 映射，绑定实际网卡地址，将 `PUBLIC_BASE_URL` 设为浏览器看到的地址。允许来源也要替换为本人真实出口地址。

```dotenv
BIND_ADDRESS=203.0.113.20
PANEL_PORT=18180
PUBLIC_BASE_URL=http://203.0.113.20:18180
PANEL_TRANSPORT=http
ALLOW_PUBLIC_HTTP=true
CLIENT_CIDRS=198.51.100.42/32
PANEL_DIRECTORY=./panel-data
```

公网 HTTP 不需要域名、证书或强制跳转，支持认证、查询、预览、发放和其他获准命令。**明文链路暴露口令、动态码、上游密钥和会话，第三方可窃听或篡改。** 它无法由 TOTP 或 CSRF 防护替代。建议首次认领与输入真实凭据时使用 HTTPS 或 SSH 隧道。空的 `CLIENT_CIDRS` 不再额外筛选客户端，显式开启公网 HTTP 时会扩大访问范围。入站策略由部署者管理。面板不自动改防火墙、路由器、UPnP、云安全组或游戏服务器。

### HTTPS 直连

```dotenv
BIND_ADDRESS=203.0.113.20
PANEL_PORT=18443
PUBLIC_BASE_URL=https://panel.example.org:18443/pal/
PANEL_TRANSPORT=https
CLIENT_CIDRS=198.51.100.42/32
PANEL_DIRECTORY=./panel-data
```

在面板数据卷根目录自行提供与访问域名或 IP 匹配的 `cert.pem`（含中间证书链）和 `key.pem`。只让 UID 10001 读取私钥，证书更新后重建面板。正式环境让客户端使用可信证书。内部自签证书测试仅能验证被固定信任的这张证书。更换协议会终止旧会话。启用过 HSTS 的域名再次访问 HTTP 可能被浏览器强制升级。

### 已有 HTTPS 反代

绑定面板到内部端口，使用 [Nginx 配置示例](../deploy/nginx.conf.example)。最后一跳代理必须覆盖客户端自带的来源和协议头，保留 `Host` 及路径前缀。外部地址用于校验 Host、Origin 并生成 Cookie 路径。请确认代理不会重试 POST 请求。

```dotenv
BIND_ADDRESS=127.0.0.1
PANEL_PORT=18080
PUBLIC_BASE_URL=https://panel.example.org/pal/
PANEL_TRANSPORT=proxy
TRUSTED_PROXIES=172.20.0.1/32
CLIENT_CIDRS=198.51.100.42/32
```

`TRUSTED_PROXIES` 填面板实际看到的最后一跳，绝不能填所有来源。位于容器网桥的最后一跳可能并非 127.0.0.1。代理到面板的 HTTP 不能被外部直接访问。代理须正确设置 `X-Forwarded-Proto: https` 和单个 `X-Real-IP`，启用流式转发并关闭缓冲。原版和插件的上游协议可以独立选择。

### 避免重建后网关变化

若最后一跳受信来源是面板的 Docker 网桥网关，重建网络后其地址可能变化，原先的 /32 会导致 403。建议在部署前查明并选择不与其他 Docker 网络、VPN 或宿主路由重叠的网段，再叠加 [固定网关模板](../deploy/compose.stable-network.yaml)。下面只是示例。仅在最后一跳确为该网关且后端端口不对外暴露时，才按示例登记受信来源。

```dotenv
PANEL_NETWORK_CIDR=172.30.6.0/28
PANEL_GATEWAY=172.30.6.1
TRUSTED_PROXIES=172.30.6.1/32
```

```sh
docker compose -f compose.yaml -f deploy/compose.stable-network.yaml config --quiet
docker compose -f compose.yaml -f deploy/compose.stable-network.yaml up -d --no-build --pull never
```

每次重建后核对实际网关、代理来源和允许客户端范围。直接从公网访问时保留 `CLIENT_CIDRS` 的明确来源限制。若不设来源范围，极多不同来源同时打开首页可能暂时用满登录入口的限流容量，出现 429。此时等待一个限流窗口，收紧来源或在现有网关分离访问策略。不要通过扩大可信代理地址来处理这种问题。

## 启动、认领与核对

```sh
docker compose config --quiet
docker compose up -d --no-build --pull never
docker compose ps
docker compose exec -T pal-console /pal-console health
docker compose exec -T pal-console /pal-console claim
```

首次启动等待数据库建表与健康检查。最后一条命令只在尚未认领时可用，输出一次性凭证。它不会进入常规日志。打开 `PUBLIC_BASE_URL` 填写凭证、面板账号及独立密码，扫码绑定 TOTP。使用一次性恢复码时会立即消耗一枚。此后可先选择“创建演练服”。设置 `SIMULATION_ONLY=true` 可为培训环境禁用真实地址接入，设置 `ENABLE_READ_API=true` 可开启独立只读 API。匿名状态页仍须由服主按站点单独开启。

## 连接游戏与插件

| 网页字段 | 候选值 | 说明 |
|---|---|---|
| 游戏 REST | `http://palworld-server:8212/v1/api` | 后端使用 Basic 认证，用户名为 admin |
| 插件 REST | `http://palworld-server:17993/v1/pdapi` | 需要独立的 Bearer 令牌 |
| 插件 Origin | `http://127.0.0.1:17993` | 仅当插件的允许来源与此一致时填写 |
| 私网连接 | 受控私网或 Docker 服务名时勾选 | 解析出的私网地址须经服主明确授权 |

基址可以带或不带标准后缀，前面可有受控的网关路径。面板不跟随重定向，不使用环境代理访问上游，不接受用户信息、查询参数、云元数据地址或回环目标。安装时不要把自己游戏服务器的 IP 填成面板容器里的 `127.0.0.1`。出于隔离，默认拒绝共享运营商网段 `100.64.0.0/10`，包括相应虚拟网络地址。可使用受控网关或已有可路由的私网地址。

**同一 Docker 主机。** 接入已经存在的专用游戏网络，示例 `GAME_NETWORK=palworld_default`。在源码根目录执行以下部署命令，离线包解压后同样可以在包含 compose.yaml 的目录使用 deploy 子目录中的覆盖文件。上游只发布游戏所需端口，服务名由 Docker DNS 解析，无需将 8212、17993、25575 发布到宿主公网。

```sh
docker compose -f compose.yaml -f deploy/compose.game-network.yaml up -d --no-build --pull never
```

**插件只监听回环。** 仅加入 Docker 网络无法解决这个问题。游戏侧需已有一条可达、受保护的接口。可由服主在维护窗口让插件绑定稳定私网地址，或在严格隔离的容器网络内将 REST 的 `Address` 调整为 `0.0.0.0`。该值表示监听所有网卡，不能作为面板目标地址。保留 Origin 和分项令牌，勿改 `adminIPs`。若已有可信网关能访问回环，可保留监听设置。面板不会代做这些调整。

**跨主机。** 使用目标可达的私网、VPN 地址或已有 HTTPS 网关。两个地址分别可达后再核对同一世界和玩家。用户浏览器访问的是面板，无需直接连接游戏接口。开启面板公网 HTTP 不会自动开通游戏接口。

参考 [Docker 端口发布](https://docs.docker.com/engine/network/port-publishing/)、[Compose 网络](https://docs.docker.com/compose/how-tos/networking/) 和 [PalDefender 认证](https://github.com/Zvendson/PalDefender/blob/v1.10.2/docs/en/RESTAPI/authentication.md)。
