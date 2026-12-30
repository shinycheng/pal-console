# 开发与复现

## 目录

| 路径 | 职责 |
|---|---|
| `cmd/pal-console` | HTTP / TLS 生命周期、健康检查、本机认领和恢复 |
| `internal/upstream` | 只允许明确的 REST 读取、发放和处置端点，按类型解析回执 |
| `internal/panel` | 登录和角色、站点和采样、模板和礼包、计划、操作单、额度与审计 |
| `internal/catalog` | 版本化中文 ID 目录与允许列表 |
| `internal/sim` | 进程内演练传输，无网络拨号 |
| `web/src` | Vue 3、TypeScript 和响应式页面 |
| `web/e2e` | Playwright 本机回归及可选隔离环境验收 |
| `tests` | 测试专用上游和代理，未打入交付镜像 |
| `deploy` | 离线模板、可选游戏网络、可选资源限制与反代示例 |
| `cmd/pal-guard` | 单游戏进程保护、世界核验、受限恢复、本机 Unix 套接字 |
| `internal/ops` | RCON 表单白名单、配置及脱敏日志、管理通道协议 |

## 构建与检查

```sh
make build
go mod verify
go vet ./...
python3 -B tests/test_token_tool.py -v
go test -race -count=1 -timeout 3m -coverpkg=./internal/... -coverprofile=.coverage-local ./...
go tool cover -func=.coverage-local
cd web
npm run format:check
npm run test:e2e
```

`make build` 使用锁文件安装网页依赖，执行 vue-tsc 与 Vite。浏览器用例生成临时面板，使用进程内演练服、随机密码与独立目录。用例结束后移除临时数据。默认寻找 Chrome，可用 `PLAYWRIGHT_CHANNEL` 调整已安装的兼容浏览器。测试程序不应指向现有游戏服。

`web/e2e/remote.mjs` 面向未认领且 `SIMULATION_ONLY=true` 的一次性隔离面板，参数为带结尾斜杠的浏览器入口，认领码从 stdin 读取。仅在受控测试实例运行，真实面板会被拒绝。设置 `EXPECT_REBUILD=1` 后，测试输出 READY 才能重建该测试实例，脚本验证会话撤销和既有回执。HTTPS 测试应使用受信证书或测试证书公钥的固定摘要，禁止把全局跳过证书校验加到生产服务中。

`tests/upstream-fixture` 把模拟协议暴露为真正的 HTTP 请求，仅用于隔离 Docker 网络。需要验证实际连接器时，使用 [隔离网络用例](https://github.com/shinycheng/pal-console/blob/0.4.0-rc.2/tests/contract.sh)。无本机 Go 时可将由本项目源码构建的同架构 Linux 测试程序路径传给 PC_TEST_FIXTURE。它会另建临时网络、临时测试容器和一次性面板，不发布端口，不访问已安装的游戏服。真实交付只运行一个面板。测试辅助代理仅用于核对 TLS 终止与请求头覆盖。

## 不可变约束

1. 所有写入都以站点、世界、操作者、单号、内容摘要及角色引用为边界。授权只取账号与站点许可的交集，真实插件仍按自身令牌授权。昵称只能用于检索。
2. 确认前再采样，同一单号重复确认返回原批次，改参得到冲突。按站点串行，先以 SQLite IMMEDIATE 事务预留额度，再逐行登记发送中。发送后无法确认就转待核实。没有从发送中或待核实回到可重发状态的自动路径。
3. 确认写入不依赖代理重试。不要为上游 POST 设置重试中间件。不要使用原版或 RCON 兜底。用户看到的状态、缓存、日志和外部 API 只能传递白名单字段。
4. 更换世界、URL 或版本后必须验证旧授权与新世界的隔离。新增命令须补上允许列表、参数校验、回执计数、最小权限与失败测试。
5. 固定写入版本是保守兼容策略。只有取得真实授权的隔离角色样本、确认映射、请求和容量边界后才能扩展兼容清单。

## 数据与来源

目录修订号位于 `internal/catalog/catalog.go`。如需复现，取 [PST 固定版本](https://github.com/zaigie/palworld-server-tool/tree/f45a48ef25ce08a5311a27e55b17062ba0bb4362/web/src/assets)中的 items.json、pal.json、skill.json 到独立的源码输入目录。执行 `node scripts/catalog.mjs /path/to/assets` 会核对 Git blob 后生成筛选过的本地目录。更改数据需同步修订目录版本和测试。依赖安装完成后可运行 `python3 scripts/notices.py` 整理运行时许可。不要把插件令牌、凭据、游戏配置或真实原始响应放入源码、工单和外部评审材料。

## 独立故障验证

使用已安装的官方 Linux 游戏镜像运行 `sh tests/guard.sh`，也可通过 `PAL_TEST_IMAGE` 指定本地的官方镜像摘要。脚本不启动正式游戏，模拟数据在独立 tmpfs 中，七个容器均使用 `--network none`。关服测试覆盖 31 秒和 116 秒两种慢写盘，后者超过显式保存的等待时间。若协议用例的容器间连接全部超时，请给 `tests/contract.sh` 的 `PC_TEST_SUBNET` 指定一个不冲突、允许测试容器彼此通信的空闲私网子网。原版公告与存档、插件新操作和其他奖励共 24 类操作各重复确认一次，要求实际只写入 24 次。

## Google CLI 验收

使用 Google Antigravity CLI（`agy`）进行独立静态审阅。先用 `agy models` 确认有 `gemini-4-carbon-high`，再按模块提交公开源码、完整变更、测试和文档。截图单独检查。只使用模拟数据，不提交私有部署文件、登录凭据或真实玩家记录。

逐组核对输入文件摘要、`init.model`、`result.status`、退出码和回复中的材料标记。超时、空回复、只有摘要的评审均不能计作对应源码通过。发现问题后核对实际行为，补齐回归测试，再将修改内容送复审。CLI 审阅与浏览器、容器及真实服只读验证分别记录。[查看实测范围](verification.md)
