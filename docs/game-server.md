# 新手附录 · 先准备游戏端

本项目的安装包只包含面板。尚未运行游戏的读者可以先完成[演练课](../README.md#training)，再准备本页的上游。已有游戏服的读者直接跳到[原版 REST](../README.md#upstream)，不要用新服文件覆盖现有世界。

## 1. 选择版本和主机

以下按 Linux x86-64 和 Pocketpair 官方 Docker 示例说明。游戏端和面板各有自己的目录与 Compose 项目。请为游戏单独规划 CPU、内存和磁盘空间，面板的 384 MiB 限制不适用于游戏。当前面板的写入基线为专服 `v1.1.1.106792` 和 PalDefender `1.10.2`。实际游戏客户端、服务端和插件也要互相兼容。不要为了匹配本示例而降级已有存档。

- [官方硬件、操作系统与网络要求](https://docs.palworldgame.com/getting-started/requirements/)
- [Pocketpair 官方 Docker 仓库](https://github.com/pocketpairjp/palworld-dedicated-server-docker) · [官方 Compose](https://github.com/pocketpairjp/palworld-dedicated-server-docker/blob/main/compose/compose.yaml) · [官方启动脚本](https://github.com/pocketpairjp/palworld-dedicated-server-docker/blob/main/compose/helper.sh)
- [PalDefender 1.10.2 Linux 安装说明](https://github.com/Zvendson/PalDefender/blob/v1.10.2/docs/en/Installation.md#linux) · [发布页](https://github.com/Zvendson/PalDefender/releases/tag/v1.10.2)

## 2. 先跑通原版服务器

在已有 Docker、Compose、Git 的 Linux 机器上，使用**新的空目录**。以下命令检出的是官方游戏服项目。不要在管理台的安装目录中执行。

```sh
git clone --depth 1 https://github.com/pocketpairjp/palworld-dedicated-server-docker.git palworld-upstream
cd palworld-upstream/compose
ls -l compose.yaml helper.sh
docker compose -p palworld config --services
```

查看 `compose.yaml`，确认服务名、镜像标签、游戏端口、挂载和启动脚本符合需求。上游 main 可能变化。首次启动前，在网络侧先限制游戏入口到受信来源。管理员和入服密码未设置前不要向公网开放。使用独立的 `./Saved`，不要指向个人主目录或无关文件夹，官方示例启动脚本会处理该目录的所有权。

```sh
docker compose -p palworld up -d
docker compose -p palworld ps
docker compose -p palworld logs --tail=40 palworld-server
docker compose -p palworld exec -T palworld-server id
docker compose -p palworld exec -T palworld-server sh -c 'test -f /pal/Package/PalServer.sh && test -d /pal/Package/Pal/Binaries/Linux'
```

核对 `./Saved/Config/LinuxServer/PalWorldSettings.ini` 和 `./Saved/SaveGames/` 已生成。在隔离内网核对可登录、存档可更新。进入日常运营后，每次停机都应先在游戏里执行管理员保存并正常关服，确认写入完成。Docker 的停止动作本身无法证明存档已落盘。

## 3. 修改游戏配置

确认无人在线并正常停服。确保已有世界数据安全后，在现有的 `OptionSettings=(...)` 里更新字段，不要重复创建整个设置段，也不要编辑镜像内的默认示例文件。可在游戏主机用 `openssl rand -hex 16` 分别生成两次独立随机值并保存在密码管理器中。

| 字段 | 说明 |
|---|---|
| `ServerName` | 游戏内显示的房间名 |
| `ServerPassword` | 接受游戏客户端连接时使用的入服密码 |
| `AdminPassword` | 管理指令及原版 API 的管理员凭据，与玩家密码不同 |
| `RESTAPIEnabled=True` | 启用原版管理接口 |
| `RESTAPIPort=8212` | 原版管理口，在受控网络内使用 |
| `ServerPlayerMaxNum=32` | 示例人数。另检查容器命令中是否有 `-players` 覆盖 |

不要把管理员密码写进公开 Compose、命令行参数或 Git 仓库。原版 API 需要由面板后端访问，通常无需映射到宿主机。使用 [官方启动参数](https://docs.palworldgame.com/settings-and-operation/arguments/) 核对实际监听端口和人数。启动确认原版设置生效后，再正常保存并停服。

## 4. 让已有游戏容器加载 Linux 原生插件

从发布页取得对应版本的 `PalDefender_Linux.zip`，只在游戏主机上解压。可使用以下命令验证 **v1.10.2** 包的 SHA-256。使用其他版本时以该版本的上游发布记录为准。

```sh
echo '51d7db174b7339af15454332708b9ad72588c937723199db494ad92862a0eb05  PalDefender_Linux.zip' | sha256sum -c -
unzip -l PalDefender_Linux.zip
```

将归档中的 `PalDefender.so` 放到官方游戏 Compose 文件所在目录，建立同目录的 `PalDefender/` 用于持久化插件配置。确保游戏容器实际 UID 和 GID 能读取动态库、读写插件数据目录。不要给整套目录设置 777 权限。

如果采用上述官方目录布局，在游戏服务的 **现有** `volumes` 列表中追加下面两项，保留原有的 `Saved` 和 `helper.sh` 挂载。

```yaml
      - ./PalDefender.so:/pal/Package/Pal/Binaries/Linux/PalDefender.so:ro
      - ./PalDefender:/pal/Package/Pal/Binaries/Linux/PalDefender
```

确认官方示例的入口确实调用 `helper.sh`。保留上游准备目录所有权的步骤，在脚本最后启动游戏的命令**前**设置插件的完整路径。仅示意脚本末尾两行。

```sh
export LD_PRELOAD=/pal/Package/Pal/Binaries/Linux/PalDefender.so
exec /bin/sh /pal/Package/PalServer.sh "$@"
```

不要把上面两行添加到管理台容器中。不要将 `LD_PRELOAD` 设置为宿主机全局环境变量。如果游戏主机已有启动包装器或其他预加载插件，应按现有启动方式合并，保留其保存和关服逻辑。

```sh
docker compose -p palworld config --quiet
docker compose -p palworld up -d
docker compose -p palworld logs --tail=60 palworld-server
```

应能看到插件版本和加载信息，并在宿主的插件数据目录看到生成的配置文件。若没有生成，先查版本、文件名、路径、UID/GID、库依赖和访问权限。不要将游戏目录挂进面板容器排错。

## 5. 准备读取并接入面板

1. 正常停服后调整 `PalDefender/RESTAPI/RESTConfig.json` 中的监听和来源，按[第 5 课](../README.md#upstream)执行。仅限受控专用容器网络时，可在游戏容器内监听所有 IPv4 接口。不要发布原始管理口。
2. 按[第 6 课](../README.md#tokens)建立独立只读令牌。建议先不要创建发放令牌或开启写操作。
3. 再次启动游戏并检查插件日志，核对已有世界仍然正确。使用 `docker network inspect palworld_default` 核对网络成员。若使用了自定义项目名或网络名，改用实际名称。
4. 回到**面板项目目录**，参阅[同机网络步骤](../README.md#linux)接入该网络。按[第 7 课](../README.md#binding)添加站点并选择在线角色。

游戏服务和插件由服主独立维护。升级游戏前检查两边的兼容性，服务商托管或其他镜像请使用其实际部署说明。
