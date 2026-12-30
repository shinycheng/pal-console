# 服主、游戏守护与本机管理

[回到首次使用教程](../README.md) · [只配置 REST](paldefender.md) · [升级与故障排查](recovery.md)

## 面板默认授权

只有面板服主能管理站点及凭据。新建站点时「按凭据自动开通服主权限」默认选中。只有填入相应凭据的组会被勾选，仍需核对世界和角色。已存在的站点可从「连接与权限」点铅笔，开启自动选择并保存。观察员、发放员和受托管理员继续单独授权。

| 游戏侧准备 | 网页面板 | 作用 |
| --- | --- | --- |
| `AdminPassword` | 游戏管理员密码 | 读取原版世界、指标和名单，操作包括公告和保存 |
| `read` 的 10 项权限 | 插件读取令牌 | 插件版本、角色、物品、帕鲁、进度、科技、公会与封禁 |
| `grant` 的 5 项权限 | 独立发放令牌 | 物品、帕鲁、模板、蛋、经验、两种科技点、遗物点，共 8 个面板选项 |
| `mod` 的 19 项权限 | 运营与处置令牌 | 踢出、封禁与解封、删除据点、科技、召唤、消息、警报和重载等 14 个面板选项 |
| 以下可选的本机通道 | 守护与配置 | 运行状态、受控 RCON、插件文件与日志，共 2 个权限组 |

全部配置后面板有 26 个操作选项。10 项查询不在勾选数内。插件不支持通过一次版本查询列出令牌的全部权限，面板按所填令牌的用途选中，真正可执行的范围由插件逐项校验。若使用自定义最小权限令牌，请关掉自动选择，手动勾选相应操作。只读使用时清空操作并只填写前两组凭据。

在游戏端已有的 `RESTAPI/Tokens` 中创建独立令牌，示例适用于刚部署且没有同名文件的游戏服务器。已有令牌先核对权限，避免重复创建。脚本只依赖 Python 3，不会覆盖原文件或在终端打印令牌。

```sh
TOKENS=/srv/palworld/PalDefender/RESTAPI/Tokens
python3 scripts/create-pd-token.py read  --dir "$TOKENS"
python3 scripts/create-pd-token.py grant --dir "$TOKENS"
python3 scripts/create-pd-token.py mod   --dir "$TOKENS"
```

执行 `python3 scripts/create-pd-token.py mod --list` 可先查看具体权限。三个 Token 值分别保管，填入面板对应栏。保留空的 `DefaultPermissions`，不要授予匿名用户通配符，也不要把 Docker 网关加入管理员名单。只改变令牌时，在游戏内用管理员身份 `/reloadcfg`，检查插件日志中加载的令牌数。

## 何时需要 Pal Guard

面板仍是一个容器，只对接现有游戏和 PalDefender。REST 功能适用于跨主机部署。使用守护、RCON、配置和日志时，游戏容器和管理台需要在同一台 Linux 主机，通过专用 Unix 套接字通信。无需给面板挂载存档、游戏文件或 Docker 套接字。不要将管理端口直接发布到公网。如游戏和面板分布在两台主机上，只使用 REST 即可。需要本机功能时，请把面板与游戏放到同一 Docker 主机。

### 1. 确认游戏已能正常存档

此组件针对 Pocketpair Linux amd64 游戏容器。要求已有原生 PalDefender、持久化 `Saved` 和 `PalDefender` 目录、启用的原版 REST、非空管理员密码、已生成的 `GameUserSettings.ini` 和原世界主文件。RCON 需要在游戏端单独开启，默认使用 25575，守护程序只请求游戏容器回环地址。首次开荒仍由游戏服主完成。

确认容器实际 UID、GID 和原启动参数。命令中的 `999` 为示例。保留正常开服所需的 `-port=...`、`-players=...` 等参数，不能缺失原有存档挂载。请在无人在线并完成正常保存后切换。

### 2. 准备程序和专用套接字目录

下载 [Linux amd64 的 Pal Guard](https://github.com/shinycheng/pal-console/releases/download/0.4.0-rc.2/pal-guard-linux-amd64) 后，运行 `sudo install -m 0755 pal-guard-linux-amd64 /srv/palworld/pal-guard` 并跳过下面两条构建与安装命令。也可以从源码构建。以下路径只做示例。套接字目录单独创建，不能复用存档或凭据目录。

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o pal-guard ./cmd/pal-guard
sudo install -m 0755 pal-guard /srv/palworld/pal-guard
sudo install -d -m 0750 -o 999 -g 999 /srv/palworld/control
sha256sum /srv/palworld/PalDefender.so
```

### 3. 把守护程序放进已有的游戏项目

在原游戏项目加入 [游戏项目覆盖文件](../deploy/compose.pal-guard.yaml) 中的设置。覆盖文件示例的服务名为 `palworld-server`。设置以下变量，`PAL_GUARD_UDP` 填游戏容器内的监听端口，若有 `-port` 启动参数则以该参数为准。[官方文档](https://docs.palworldgame.com/settings-and-operation/arguments/)说明 `-publicport` 只改变对外展示的端口。最后一项取上一步实际安装的 `.so` 文件哈希，不要用 ZIP 的摘要。

```dotenv
PAL_GUARD_DIRECTORY=/srv/palworld/control
PAL_GUARD_BINARY=/srv/palworld/pal-guard
PAL_GUARD_UDP=8211
PALDEFENDER_SHA256=替换为插件动态库的64位小写摘要
```

把覆盖文件放在游戏项目目录，先用 `docker compose -f compose.yaml -f compose.pal-guard.yaml config --quiet` 检查。确认服务、世界存档、插件文件、游戏参数、镜像标签和端口映射后，再用相同的两个 `-f` 执行 `up -d --no-build --pull never`。管理界面只能导入一份 YAML 时，可以用相同的 `-f` 参数执行 `config` 查看合并结果。重建后需要保留覆盖配置。守护在原有游戏容器内直接启动专服并加载插件，原启动脚本中的自定义准备动作需要自行保留。请勿重复预加载动态库。保留 240 秒的容器停服宽限期，以便慢存档完成。守护会独占锁定挂载的 `Saved` 目录，另一个守护实例无法同时启动。仍应避免把同一数据目录交给其他未启用锁的游戏服务。

需要在切换前核对原世界时，可以在**游戏项目**目录运行下列只读预检。按实际服务名替换 `palworld-server`。它检查配置文件中的有效设置、主存档和配置的插件摘要，执行完就退出，不启动第二个游戏进程，也不向游戏发命令。它不能代替启动后的网络与存档验证。

```sh
docker compose -f compose.yaml -f compose.pal-guard.yaml run --rm --no-deps --entrypoint /pal/pal-guard palworld-server --check
```

### 4. 在独立面板项目中接入本机通道

使用 [面板覆盖文件](../deploy/compose.owner.yaml)。游戏端对上述目录可写，面板只读挂载同一个专用目录并加入其数字 GID。在**面板项目**配置以下变量。

```dotenv
PAL_GUARD_DIRECTORY=/srv/palworld/control
PAL_GUARD_GID=999
PAL_GUARD_GAME=http://palworld-server:8212
```

`PAL_GUARD_GAME` 与网页「原版 REST 地址」一致。保留面板已有的端口映射、访问地址、数据卷及游戏网络。使用 [Compose 安装示例](../INSTALL.md)且两个项目共用游戏网络时，将面板 `.env` 中原来的 `COMPOSE_FILE` 替换为下方这一行。

```dotenv
COMPOSE_FILE=compose.yaml:deploy/compose.game-network.yaml:deploy/compose.owner.yaml
```

不需要共用游戏网络时可写成 `COMPOSE_FILE=compose.yaml:deploy/compose.owner.yaml`。如果已采用其他设置，保留以 `compose.yaml` 开头的列表，只在末尾追加 `:deploy/compose.owner.yaml`，不要重复定义 `COMPOSE_FILE`。在面板目录执行 `docker compose config --quiet`，确认无误后执行 `docker compose up -d --no-build --pull never`。

使用 `docker run` 时，可在启动命令中镜像名之前加入以下选项。

```text
  --group-add 999 \
  --mount type=bind,src=/srv/palworld/control,dst=/run/pal-owner,readonly \
  -e PAL_GUARD_SOCKET=/run/pal-owner/guard.sock \
  -e PAL_GUARD_GAME=http://palworld-server:8212 \
```

该目录提供管理能力，仅授予可信面板。文件权限为 `0660`，套接字不监听 TCP。新建站点时勾选自动授权，已有站点在编辑页重新保存授权。完成世界配对后，在「守护与配置」核对状态。

## 运行规则

- 实际运行时每 30 秒检查原版世界标识、在线人数、帧率和主存档时间。新进程启动前两分钟有宽限期。单纯断网、超时、凭据失败或世界变化只显示异常。
- 曾成功加载的世界若连续三次明确消失、玩家列表为空、主文件和元数据都已至少 90 秒未写入、文件仍在且无活跃写入，终止前再核对一次。确认后不调用保存和关服接口，只停止并重启自己的游戏子进程。守护不自动切换存档目录。
- 世界依然有效、空服且存档超过 150 秒未更新时，连续三次确认后，在没有存档临时目录的前提下请求一次补存，核对主文件与元数据的更新。不会对仍有玩家的世界强制重启或不断重试保存。
- 正常停服时会核对存档提交。保存请求超时后守护仍会检查写盘状态，未核实写完不会主动向游戏进程发终止信号。若出现 `stop-save-unverified`，请检查存储。Docker 到达停服宽限时间后仍可能强制结束容器。
- 子进程意外退出时等待 8 秒再拉起。同一守护进程 30 分钟内最多自动重启两次，超限后需服主检查事件与原有存档。主动停止容器不会触发子进程自动拉起。
- 事件面板保留本次运行的最近 96 条事件，容器日志可按 `guard event=` 筛选。不会还原旧世界或重置账号。守护用于识别故障并恢复服务，无法消除游戏内部的存档缺陷。

## 验证

请使用演练服练习有副作用的操作。开发环境可运行 `go test -race ./...`，在独立 Linux 测试主机运行 `sh tests/contract.sh` 和 `sh tests/guard.sh`。后者只挂载测试程序并在内存中创建模拟世界，不连接游戏网络，不挂载真实存档。真实发放、处置和删除据点需要服主另行授权及验证。
