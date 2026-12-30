# 用 Docker Compose 启动帕鲁管理台

群晖、VPS 和其他 Linux amd64 主机使用同一套 Docker 镜像、Compose 文件和网页。已有运行中的游戏服和 PalDefender，并已启用两边的 REST 接口，就能接入。游戏服和面板各自独立启停。

**只想用两条 Docker 命令启动？** 直接看[快速启动](README.md#install)。已运行面板请看[网页认领](README.md#claim)或[升级步骤](docs/recovery.md#升级或移除)，不要再启动一套指向原数据卷的服务。

## 1. 导入镜像

在 Docker 主机的新目录解压[完整安装包](https://github.com/shinycheng/pal-console/releases/download/0.4.0-rc.2/pal-console-0.4.0-rc.2-linux-amd64.zip)，进入 `pal-console-0.4.0-rc.2` 目录执行。下列命令用于首次安装。

```sh
sha256sum -c SHA256SUMS
docker load -i pal-console-0.4.0-rc.2-linux-amd64.tar.gz
sudo install -d -m 0700 -o 10001 -g 10001 ./panel-data
cp -n .env.example .env
```

如已用容器管理界面导入同一份 `.tar.gz`，跳过 `docker load`。镜像只需导入一次。源码用户可以[自行构建](docs/deployment.md#build)，再使用同样的配置。

## 2. 填好地址和网络

编辑 `.env`。示例假定游戏容器和面板在同一台主机，浏览器从内网访问。把地址、允许的网段和[游戏网络名](docs/deployment.md#docker-network)换成你的实际值。替换已有同名变量，每项只保留一行，其余保留默认值。

```dotenv
BIND_ADDRESS=192.168.1.20
PANEL_PORT=18080
PUBLIC_BASE_URL=http://192.168.1.20:18080
CLIENT_CIDRS=192.168.1.0/24
GAME_NETWORK=palworld_default
COMPOSE_FILE=compose.yaml:deploy/compose.game-network.yaml
```

- 游戏在另一台机器或用宿主网络时，不设 `GAME_NETWORK`，保留 `COMPOSE_FILE=compose.yaml`，在网页填写面板能访问的私网地址。
- 远程访问可选 [HTTPS、反向代理、SSH 隧道或公网 HTTP](docs/deployment.md#access)。更换访问方式只需调整入口参数。
- 需要自动恢复、RCON、配置和日志管理时，先按 [Pal Guard 指南](docs/host.md)接入本机通道。只使用 REST 可以跳过。

## 3. 启动并打开网页

```sh
docker compose config --quiet
docker compose up -d --no-build --pull never
docker compose ps
docker compose exec -T pal-console /pal-console claim
```

等面板启动后再执行最后一条命令。复制输出的认领码，打开 `PUBLIC_BASE_URL` 对应的网页，按[首次使用教程](README.md#claim)创建面板账号。游戏密码和插件令牌只在网页录入。

使用项目管理界面时，可以在同一目录执行 `docker compose config`，把解析后的 YAML 用作该项目的配置，确认挂载目录和端口再启动。这样也适用于界面不读取 `.env` 或只允许导入单个 YAML 的情况。图形界面已启动项目时，跳过上面的启动命令。镜像没有 Shell。使用界面的「执行命令」功能时，指定可执行文件 `/pal-console` 和参数 `claim`，也可在 Docker 主机执行 `docker exec 实际容器名 /pal-console claim`。

[网络和访问参数](docs/deployment.md) · [权限和守护](docs/host.md) · [常见问题](docs/recovery.md)
