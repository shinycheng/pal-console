# 帕鲁管理台 · 离线安装

适用于已安装 Docker 和 Compose 的 Linux amd64 主机。包中包含面板和可选的 Pal Guard 守护程序，不含游戏、插件、玩家数据、账号或生产密钥。直接使用 Docker 命令请看[快速启动](README.md#install)。下文供离线包和群晖项目使用，两种方式任选其一。群晖已有独立项目时，不要再创建第二份指向同一卷的实例。

## Linux 与 VPS

在目标主机的空目录解压本安装包，进入解压后的 `pal-console-0.4.0-rc.1` 子目录。使用有 Docker 操作权限的本机账号。提前准备好已有游戏服的两个 API 地址和各自凭据。若只想演练可先不填。

```sh
sha256sum -c SHA256SUMS
docker image load -i pal-console-0.4.0-rc.1-linux-amd64.tar.gz
sudo install -d -m 0700 -o 10001 -g 10001 ./panel-data
cp -n .env.example .env
```

编辑新建的 `.env`，设置访问地址后启动。默认只绑定本机。通过网络访问时须同时设置 BIND_ADDRESS 和 PUBLIC_BASE_URL，浏览器地址应与后者一致。不要把示例公网 IP 当成真实目标。

```sh
docker compose config --quiet
docker compose up -d --no-build --pull never
docker compose ps
docker compose exec -T pal-console /pal-console claim
```

若希望从另一台机器直接通过公网 HTTP 管理，修改 `.env` 中的以下选项并替换示例 IP。公网 HTTP 不加密，建议长期管理使用 HTTPS。不要在公网 HTTP 上传递长期密钥。

```dotenv
BIND_ADDRESS=203.0.113.20
PANEL_PORT=18180
PUBLIC_BASE_URL=http://203.0.113.20:18180
PANEL_TRANSPORT=http
ALLOW_PUBLIC_HTTP=true
CLIENT_CIDRS=198.51.100.42/32
```

## 群晖

首次使用请下载[完整离线包](https://github.com/shinycheng/pal-console/releases/download/0.4.0-rc.1/pal-console-0.4.0-rc.1-linux-amd64.zip)。

1. 在 Container Manager 的“映像”上传 `pal-console-0.4.0-rc.1-linux-amd64.tar.gz`。若使用命令行可执行上方的 `docker image load`。
2. 在目标卷准备面板专用目录，允许 UID/GID 10001 写入。建议把私有数据放在单独的非共享路径。
3. 在“项目”中新建单服务项目，同机接入已有游戏网络时可直接采用 [DSM 模板](deploy/compose.synology.yaml)，先替换地址、网段、卷号和网络名。若 DSM 不加载 `.env`，将端口和变量直接改为实际固定值。内网部署使用群晖真实内网地址与自选端口，不做路由转发。确认挂载源是刚准备的专用目录。
4. 容器启动后，通过 SSH 在该项目目录执行 `sudo docker compose exec -T pal-console /pal-console claim`。该命令只为未认领实例生成一枚 15 分钟有效的凭证。面板镜像没有 Shell。

取得认领码后打开面板，按[网页图文教程](README.md#claim)填写认领码、创建账号并连接游戏服。已经取得认领码时可跳过教程中的取码命令。

需要本机自动恢复、RCON、插件文件及日志时，请按 [Pal Guard 步骤](docs/host.md)启用。ZIP 内的 `pal-guard-linux-amd64` 是单独的 Linux 可执行文件，不能导入 Docker 映像列表。已有旧版可保留原数据卷升级。

[部署细节](docs/deployment.md) · [操作手册](docs/usage.md) · [接口](docs/api.md) · [维护与故障处理](docs/recovery.md)
