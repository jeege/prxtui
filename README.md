# prxtui

prxtui 是一个参考 [v2rayN](https://github.com/2dust/v2rayN) 设计的终端代理管理工具（TUI），使用 Go 编写，基于 [Bubble Tea](https://github.com/charmbracelet/bubbletea) 构建界面，支持 **Xray** 与 **sing-box** 双核心。

## 功能特性

- **节点管理**：添加/导入分享链接（支持批量粘贴多行），编辑备注、删除、搜索过滤、按订阅分组查看、复制分享链接、延迟测试（直连节点地址 TCP 延迟，单节点/全部并发，重测前清空旧结果）、批量真连接测速（通过临时核心与各节点真实请求测速 URL）、按延迟排序（直接调整并保存节点顺序）、删除重复配置、删除无效配置（含测速失败）、经代理下载测速。
- **分享链接解析**：支持 `vmess://`、`vless://`、`trojan://`、`ss://`、`ssr://`（ss 风格）、`socks://`、`http://`（socks/http 分享格式）、`hysteria2://` / `hy2://`、`tuic://`、`wireguard://`、`anytls://`、`naive+https://` 等常见格式。
- **订阅管理**：添加/编辑/删除订阅，自定义备注、过滤正则、User-Agent、更新走代理、启用开关、更新间隔；支持手动更新、全部更新与到期自动更新；自动识别 Base64 / 明文链接 / Clash YAML / SIP008 内容，更新时尽量保留节点 ID 与测速结果。
- **路由规则**：内置「绕过大陆」「黑名单」「全局」等规则集，可切换活动路由集、规则模式（规则/全局/直连）、最终出站；支持规则的新增/编辑/删除/启停，规则可以指定出站为 `proxy`、`direct`、`block` 或其他节点（自动生成额外出口）。
- **DNS 设置**：简洁 DNS、远程/直连/引导 DNS、FakeIP、阻止 AAAA、直连/代理 IP 策略，以及自定义 Xray / sing-box DNS JSON。
- **TUN 模式**：开启 TUN 入站（Xray 与 sing-box 均适配），自动包含防泄漏与 DNS 劫持规则。
- **核心管理**：自动选择 Xray 或 sing-box（依据协议/传输支持情况与全局偏好），支持自定义核心路径、自动启动、一键下载/更新官方最新版核心（GitHub Release，可配合 `PRXTUI_GH_PROXY` 镜像），并预下载 sing-box rule-set 到本地。核心以后台常驻进程运行，退出 TUI 不会中断代理，可通过 `start` / `stop` / `status` 子命令管理。
- **系统代理**：macOS 使用 `networksetup` 设置 HTTP/HTTPS/SOCKS 代理与绕过列表；Linux 使用 `gsettings`；Windows 写入注册表 Internet Settings。
- **流量统计与连接**：Xray 通过 metrics `/debug/vars` 统计 `proxy` 出站流量；sing-box 通过 Clash API `/connections` 获取累计流量、实时速率与连接列表。
- **日志**：展示核心进程输出，支持滚动、跟随、清空。
- **备份与恢复**：将 `config.json`、`profiles.json`、`subscriptions.json`、`routings.json` 打包为 zip 备份，可从备份恢复（恢复前自动再备份当前配置）。

## 构建

需要 Go 1.24+：

```bash
go build -o prxtui .
```

交叉编译可使用脚本 `scripts/build.sh`（纯 Go + `CGO_ENABLED=0`，无需目标平台工具链）：

```bash
./scripts/build.sh                          # 编译当前平台到 dist/<os>-<arch>/
./scripts/build.sh -t linux/amd64           # 指定目标，可多次指定
./scripts/build.sh -t darwin/arm64 -t windows/amd64
./scripts/build.sh --all                    # 编译全部支持的平台
./scripts/build.sh --all --version 1.2.3    # 注入版本号
./scripts/build.sh --list                   # 列出支持的平台
```

输出文件为 `dist/<os>-<arch>/prxtui`（Windows 为 `prxtui.exe`），默认带 `-trimpath -ldflags "-s -w"`；用 `--no-strip` 可保留符号信息，`-o DIR` 可改输出目录。支持平台：`linux/amd64`、`linux/arm64`、`linux/arm`、`darwin/amd64`、`darwin/arm64`、`windows/amd64`、`windows/arm64`。

## 运行

```bash
./prxtui                         # 启动 TUI
./prxtui -home /path/to/data     # 指定数据目录
./prxtui -version                # 显示版本
./prxtui -list-profiles          # 列出节点
./prxtui -export-config          # 输出当前激活节点生成的核心配置 JSON
./prxtui -export-config -core sing-box

./prxtui start                   # 在后台启动核心并设置系统代理
./prxtui start -core xray        # 指定核心类型
./prxtui status                  # 查看后台核心状态（未运行时退出码为 1）
./prxtui stop                    # 停止后台核心并清除系统代理
```

数据目录优先级：`-home` > 环境变量 `PRXTUI_HOME` > 用户配置目录下的 `prxtui`（如 macOS 的 `~/Library/Application Support/prxtui`）。

首次使用可在「设置」页下载核心，或将 `xray` / `sing-box` 放到 `$HOME_DATA/core/bin/` 或加入 `PATH`。

### 后台运行

- 核心以独立会话（Unix `setsid` / Windows 独立进程组）启动，stdout/stderr 追加写入 `core/core.log`，进程信息保存在 `core/daemon.json`。
- `prxtui start` 同时按配置应用系统代理（`proxy.type` 为 `set` 时设置，`clear` 时清除，`unchanged` 时不动）。
- TUI 内退出（`q` / `Ctrl+C`）只关闭界面，**不会停止核心，也不会清除系统代理**；需要停止核心时使用界面内停止键（如节点页 `x`）或 `prxtui stop`。
- `prxtui stop` 停止核心，并在系统代理模式不为 `unchanged` 时清除系统代理。
- 重新打开 TUI 会自动发现已在后台运行的核心，接管统计轮询与日志显示；TUI 中启动/重启核心同样以后台方式运行。

### 数据目录结构

```
<data>/
├── config.json          # 全局设置
├── profiles.json        # 节点列表
├── subscriptions.json   # 订阅列表
├── routings.json        # 路由规则集
├── backups/             # 备份 zip
└── core/
    ├── config-xray.json        # 最近一次生成的 Xray 配置
    ├── config-sing-box.json    # 最近一次生成的 sing-box 配置
    ├── core.log                # 后台核心日志（追加写入）
    ├── daemon.json             # 后台核心进程状态（PID/核心/配置路径）
    └── bin/
        ├── xray / sing-box
        ├── geoip.dat / geosite.dat
        └── srss/                 # sing-box rule-set 本地缓存
```

## TUI 使用

顶部为 8 个页面，使用 `Tab` / `Shift+Tab` 或数字键 `1`-`8` 切换：**节点、订阅、 路由、DNS、设置、统计、日志、备份**。按 `?` 查看当前帮助，`q` 或 `Ctrl+C` 退出 TUI（核心与系统代理保持后台运行；停止核心请在界面按 `x` 或执行 `prxtui stop`）。

### 节点页

| 按键 | 说明 |
| --- | --- |
| `↑`/`↓` 或 `j`/`k` | 移动光标 |
| `PgUp` / `PgDn`（或 `Ctrl+B` / `Ctrl+F`） | 整页翻动 |
| `Ctrl+U` / `Ctrl+D` | 半页翻动 |
| `Home` / `H`（或 `Ctrl+Home`） | 快速回到顶部 |
| `End` / `G`（或 `Ctrl+End`） | 快速跳到底部 |
| `Enter` | 激活节点并启动/重启核心 |
| `Space` | 设为活动节点（核心运行时自动重启） |
| `x` | 启动/停止核心 |
| `t` / `T` | 测试当前节点 / 全部节点延迟（直连节点地址测 TCP 延迟；重新测试前清空对应旧延迟结果） |
| `R` | 批量真连接测速（启动临时核心，经每个节点实际请求测速 URL 得到端到端延迟；清空旧结果并写入延迟列，失败同样记为延迟失败） |
| `b` | 通过当前代理测速（需激活该节点并运行核心；重新测速前清空旧测速结果） |
| `a` | 添加分享链接（可多行）或订阅地址（http/https 自动识别为订阅） |
| `e` / `d` | 修改备注 / 删除节点 |
| `u` | 复制分享链接到剪贴板 |
| `/` / `c` | 关键字过滤 / 清除过滤 |
| `g` | 在全部节点与各订阅之间切换显示 |
| `s` | 按延迟排序并直接调整、保存节点顺序（成功节点按延迟升序，未测其次，失败最后） |
| `D` | 删除重复配置节点（保留首个，优先保留活动节点） |
| `I` | 删除无效配置节点（字段校验失败、协议不受支持或延迟测试失败） |
| `C` | 生成并保存核心配置预览到 `core/preview-<core>.json` |

### 订阅页

`a` 添加订阅，`u` 更新当前，`U` 更新全部，`e` 修改地址，`r` 修改备注，`f` 修改过滤正则，`i` 修改更新间隔，`p` 切换更新是否走代理，`Space` 启用/禁用，`d` 删除订阅及其节点，`Enter` 跳转到节点页并按该订阅过滤。

### 路由页

- `a` 添加规则，`e` 编辑规则，`d` 删除规则，`Space` 启用/禁用规则。
- 规则格式：`出站|备注|域名|IP|端口|网络|协议`，例如：
  - `direct|绕过局域网IP||geoip:private|||`
  - `proxy|代理Google|geosite:google|||`
  - `block|阻断udp443|||443|udp|`
  - `节点备注|特殊站点|full:special.example.com|||`
- 出站可填写 `proxy`、`direct`、`block`、`dns-out` 或任意节点备注；IP 支持 `geoip:xx` 与 CIDR，域名支持 `geosite:xx`、`domain:`、`full:`、`keyword:`、`regexp:` 前缀。
- `m` 切换规则模式（规则/全局/直连），`f` 修改最终出站，`[` `]` 切换活动路由集，`n` 新建路由集，`D` 删除路由集。

### DNS / 设置页

使用 `↑`/`↓` 移动光标，`Enter` 编辑文本、切换布尔值/枚举或执行操作。设置页包含入站（端口、局域网、UDP、嗅探、认证）、核心偏好与路径、TUN、系统代理、测速参数、统计端口、订阅默认间隔、下载/更新核心、查看版本、应用/清除系统代理等操作。

### 统计 / 日志 / 备份页

- 统计：展示核心状态、活动节点、系统代理状态、实时速率、累计流量与连接列表（sing-box）。
- 日志：`↑`/`↓` 或 `PgUp`/`PgDn` 滚动，`f` 切换跟随，`c` 清空，`x` 启动/停止核心。
- 备份：`b` 创建备份，`Enter` 恢复，`d` 删除，`r` 刷新。

## 协议与核心支持

| 协议 | Xray | sing-box |
| --- | --- | --- |
| VMess / VLESS / Trojan | 支持 | 支持 |
| Shadowsocks | 支持（无传输层/插件时） | 支持（含 obfs-local / v2ray-plugin） |
| SOCKS / HTTP | 支持 | 支持 |
| Hysteria2 | 支持（hysteria v2） | 支持 |
| WireGuard | 支持 | 支持（endpoint） |
| TUIC / AnyTLS / Naive | 不支持 | 支持 |

传输层支持 `raw(tcp)`、`ws`、`grpc`、`httpupgrade`、`kcp`、HTTP 伪装（raw header http）；XHTTP 仅 Xray 支持（自动模式下会优先选择 Xray）。TLS / Reality（uTLS）按节点参数生成。

## 已知限制

- sing-box 不支持 XHTTP 传输，若显式指定 sing-box 核心且节点使用 XHTTP，生成配置时会忽略该传输层；自动模式下会优先使用 Xray。
- Xray 26 已移除 `allowInsecure`，节点中的该选项仅对 sing-box 生效；Xray 下跳过证书校验可使用证书指纹/名称校验字段。
- Xray 核心不提供连接详情接口，连接列表仅 sing-box（Clash API）可用。
- 系统代理在 macOS 上需要当前用户有修改网络设置的权限；Linux 依赖 GNOME `gsettings`（无 `gsettings` 的环境如服务器/容器中，设置代理会给出提示，清除代理静默跳过）；Windows 写入当前用户注册表。

## 开发与测试

```bash
go test ./...
```

核心相关测试包含可选的真实核心集成测试（未设置环境变量时自动跳过）：

```bash
# 下载真实核心到测试目录（使用项目内的下载逻辑）
PRXTUI_TEST_HOME=/tmp/prxtui-test-home go test ./internal/core -run TestDownloadCores -v

# 使用真实 xray / sing-box 校验生成的配置
PRXTUI_CORE_BIN_DIR=/tmp/prxtui-test-home/core/bin go test ./internal/core -run TestRealCoreConfigValidation -v

# 验证真实核心进程启动、端口监听与停止
PRXTUI_TEST_HOME=/tmp/prxtui-test-home go test ./internal/core -run TestRealCoreStartStop -v
```

## 目录结构

```
.
├── main.go
├── internal/
│   ├── model/          # 节点、全局配置、路由、订阅数据结构
│   ├── store/          # JSON 持久化、备份与恢复
│   ├── link/           # 分享链接解析与生成
│   ├── subscription/   # 订阅下载与解析（链接/Base64/Clash/SIP008）
│   ├── core/           # Xray / sing-box 配置生成、进程管理、核心下载、rule-set 缓存
│   ├── sysproxy/       # 系统代理设置（macOS/Linux/Windows）
│   ├── nettest/        # 延迟测试与下载测速
│   ├── stats/          # 流量统计与连接信息采集
│   └── ui/             # Bubble Tea 终端界面
```
