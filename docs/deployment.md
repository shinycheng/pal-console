# Docker 网络与访问设置

[快速启动](../README.md#install) · [Compose 安装](../INSTALL.md) · [网页连接游戏服](../README.md#binding) · [可选的 Pal Guard](host.md)

选配置时先看面板从哪里访问游戏服，再看管理员用什么地址打开网页。两条连接互相独立。所有主机都使用同一份 Docker 启动命令或 Compose 项目。

<a id="docker-network"></a>
## 连接游戏与插件

在运行游戏的 Docker 主机查看容器名和网络名。

```sh
docker ps --format 'table {{.Names}}\t{{.Networks}}'
```

| 实际情况 | 面板的 Docker 网络 | 网页里的两个地址 |
| --- | --- | --- |
| 游戏与面板共享用户创建的 Docker 网络 | `docker run` 加 `--network palworld_default`，Compose 用下面的网络设置 | `http://palworld-server:8212` 和 `http://palworld-server:17993` |
| 游戏使用宿主网络、运行在裸机或另一台机器 | 省略上面的游戏网络参数 | 换成面板容器能访问的私网地址或受保护的 HTTPS 网关 |

`palworld_default` 取游戏行的 `NETWORKS`，`palworld-server` 取 `NAMES`。同机时选一个已存在、只供可信服务使用的网络。Compose 项目在面板目录下的 `.env` 设置以下两项，替换已有的同名变量，以后执行 `docker compose up` 会同时加载网络设置。

```dotenv
GAME_NETWORK=palworld_default
COMPOSE_FILE=compose.yaml:deploy/compose.game-network.yaml
```

无需共用游戏网络时，不设 `GAME_NETWORK`，保留 `COMPOSE_FILE=compose.yaml`。如果旧的 `.env` 没有 `COMPOSE_FILE`，先补上这一行。每份配置只定义一次，以 `compose.yaml` 为首项，其他文件用英文冒号依次追加。例如仅启用资源限制时写成 `COMPOSE_FILE=compose.yaml:deploy/compose.resources.yaml`。不要直接以冒号开头。

面板会自动补全原版 `/v1/api` 和插件 `/v1/pdapi`，也可以填完整基址。访问私网或容器服务名时在网页勾选私网授权。面板不接受回环、未指定地址或 `100.64.0.0/10` 作为连接目标，不跟随重定向。

如果插件只监听游戏容器的 `127.0.0.1`，请先[调整受控的监听地址](paldefender.md#listen)。插件 Origin 按它实际允许的来源填写，可以与连接目标不同。玩家入服只需要实际游戏端口，默认 UDP 8211。请勿将原版 REST、插件 REST 或 RCON 暴露到公网。

<a id="access"></a>
## 浏览器访问面板

在以下方式中选一种。Compose 用户改 `.env`。使用 `docker run` 时，按 `-p 主机地址:宿主端口:8080` 映射网页端口，把其余应用变量写成 `-e 名称=值`。容器内端口固定为 TCP 8080，`PUBLIC_BASE_URL` 要和浏览器实际使用的协议、主机、端口及前缀一致。

### 本机或 SSH 隧道

默认仅绑定 `127.0.0.1:18080`。若服务器允许 SSH 转发，在个人电脑执行下列命令，保持连接并打开 `http://127.0.0.1:18080/`。

```sh
ssh -N -L 127.0.0.1:18080:127.0.0.1:18080 user@server.example.org
```

### 可信内网

```dotenv
BIND_ADDRESS=192.168.1.20
PANEL_PORT=18080
PUBLIC_BASE_URL=http://192.168.1.20:18080
PANEL_TRANSPORT=http
ALLOW_PUBLIC_HTTP=false
CLIENT_CIDRS=192.168.1.0/24
```

换成面板主机实际拥有的地址和管理端所在网段。HTTP 明文传输，请在可信网络内使用。无需做路由器公网转发。

### HTTPS 直连

```dotenv
BIND_ADDRESS=203.0.113.20
PANEL_PORT=18443
PUBLIC_BASE_URL=https://panel.example.org:18443/pal/
PANEL_TRANSPORT=https
CLIENT_CIDRS=198.51.100.42/32
```

`203.0.113.20`、`198.51.100.42` 和示例域名都需要替换。准备浏览器信任的证书链和对应私钥。Compose 模板从面板数据卷根目录的 `cert.pem` 和 `key.pem` 读取。只允许容器运行用户读取私钥。用 `docker run` 时额外挂载证书并添加 `-e PANEL_TLS_CERT=/data/cert.pem -e PANEL_TLS_KEY=/data/key.pem`。更换证书后重建面板。

### 已有 HTTPS 反代

```dotenv
BIND_ADDRESS=127.0.0.1
PANEL_PORT=18080
PUBLIC_BASE_URL=https://panel.example.org/pal/
PANEL_TRANSPORT=proxy
TRUSTED_PROXIES=172.20.0.1/32
CLIENT_CIDRS=198.51.100.42/32
```

按[反代示例](../deploy/nginx.conf.example)配置，保留 Host 和路径前缀，覆盖来源和协议头，不重试 POST 请求。`TRUSTED_PROXIES` 必须是面板实际看到的最后一跳代理，`CLIENT_CIDRS` 填管理员的真实出口范围。只让可信反代访问内部 HTTP 入口。面板到游戏服的链路仍需单独保护。

### 公网 HTTP

只有明确允许时才开启。HTTP 会明文传输登录密码、动态验证码、令牌和会话。建议优先选择 HTTPS 或 SSH 隧道，限制访问来源。

```dotenv
BIND_ADDRESS=203.0.113.20
PANEL_PORT=18180
PUBLIC_BASE_URL=http://203.0.113.20:18180
PANEL_TRANSPORT=http
ALLOW_PUBLIC_HTTP=true
CLIENT_CIDRS=198.51.100.42/32
```

`BIND_ADDRESS` 填本机网卡地址，使用 NAT 时可能是私网地址。`PUBLIC_BASE_URL` 填浏览器能够访问的公网地址。`CLIENT_CIDRS` 改成自己的出口 IP 或受控网段。安全组和防火墙只按需放行面板的 TCP 端口，并限制来源。

采用首页 `docker run` 命令时，把 `-p` 和 `-e PUBLIC_BASE_URL` 两行替换为以下参数，其余网络和数据卷设置不变。

```text
  -p 203.0.113.20:18180:8080 \
  -e PUBLIC_BASE_URL=http://203.0.113.20:18180 \
  -e ALLOW_PUBLIC_HTTP=true \
  -e CLIENT_CIDRS=198.51.100.42/32 \
```

## 重新应用配置

在原来的面板项目目录操作。先核对同一份数据卷、网络和镜像。容器管理界面导入的项目可直接更新该项目。

```sh
docker compose config --quiet
docker compose up -d --no-build --pull never
docker compose exec -T pal-console /pal-console health
```

健康命令仅检查面板。启动后回到网页核对世界和角色。需要防止误连真实站点的练习环境可设置 `SIMULATION_ONLY=true`。需要向第三方提供受控汇总数据时可设置 `ENABLE_READ_API=true`，再由服主签发[只读令牌](api.md#第三方接口)。

## 常见问题

- **403**　检查管理员来源是否在 `CLIENT_CIDRS` 内。有些 Docker 网络会将来源转成网桥网关。先查清实际来源并在外层限制管理设备，确有需要时只额外允许对应的单个 `/32`。网关可能代表多台设备，不能加入游戏管理员白名单。
- **421**　检查 `PUBLIC_BASE_URL` 与浏览器地址。使用反代时保留 Host。
- **重建后网关变化**　需要稳定网段时，使用[固定网关覆盖文件](../deploy/compose.stable-network.yaml)。将 `PANEL_NETWORK_CIDR` 和 `PANEL_GATEWAY` 设为不与主机或其他网络冲突的网段和网关，在原 `COMPOSE_FILE` 末尾追加 `:deploy/compose.stable-network.yaml`。只有确认该网关确实是反代时才登记为可信代理。
- **数据目录权限**　面板以 `10001:10001` 运行。使用独立的可写目录或命名卷，私有子目录权限为 `0700`。不要挂载 Docker 套接字、游戏存档目录或插件目录给面板。不要同时运行两个共享账本的面板实例。
- **资源限制**　通用模板设置 384 MiB 内存上限和日志轮转。主机内核支持 CPU CFS 和进程数控制时，可选用[资源限制覆盖文件](../deploy/compose.resources.yaml)，在 `COMPOSE_FILE` 末尾追加 `:deploy/compose.resources.yaml`。

<a id="build"></a>
## 从源码构建

在源码根目录执行以下命令。需要能访问 Docker Hub、npm 与 Go 模块源。安装 ZIP 已带镜像，可以略过此步。

```sh
docker compose build pal-console
docker run --rm --network none pal-console:0.4.0-rc.2 version
```

镜像构建完成后，按[Compose 安装](../INSTALL.md)准备数据目录和 `.env` 并启动，跳过安装包校验和镜像导入。源码目录与离线包的启动参数相同。离线包根目录的 `compose.yaml` 来自[通用运行模板](../deploy/compose.image.yaml)。

参考 [Docker 外部网络](https://docs.docker.com/compose/how-tos/networking/#use-an-existing-external-network)、[Compose 多文件合并](https://docs.docker.com/compose/how-tos/multiple-compose-files/merge/)和[预定义环境变量](https://docs.docker.com/compose/how-tos/environment-variables/envvars/#compose_file)。
