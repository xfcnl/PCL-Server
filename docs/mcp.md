# PCL Server MCP 服务

## PCL.Server.UiMcp —— 桌面 UI 自动化（Windows）

让 AI 助手直接操作正在运行的桌面端：点按钮、填文本、读控件状态、截图核对配色与动效。基于 FlaUI（UI Automation）+ 窗口截图像素分析。

| 工具                   | 用途                                                                      |
| ---------------------- | ------------------------------------------------------------------------- |
| `ui_connect`           | 附加到已运行的桌面端，或用 `exePath`（可选 `dataDir` 隔离数据）启动新实例 |
| `ui_tree`              | 控件树：类型、名称、启用状态、坐标尺寸                                    |
| `ui_find` / `ui_state` | 按名称查找控件（支持模糊、`auto:Id`），读文本值/勾选/展开/选中            |
| `ui_click`             | 点击：Invoke → Select → Toggle → 鼠标点中心，自动选择                     |
| `ui_set_text`          | 文本框写入（ValuePattern 或键盘输入）                                     |
| `ui_key`               | 发送 ENTER / ESCAPE / TAB / UP / DOWN 等按键                              |
| `ui_screenshot`        | 窗口截图 PNG（自动还原最小化并置前台）                                    |
| `ui_analyze`           | 截图主色板占比 + 4x4 区域平均色（模型不支持看图时用它核对配色）           |
| `ui_pixel`             | 窗口相对坐标的精确 RGB 颜色                                               |
| `ui_diff`              | 双帧差异百分比，判断动效是否发生（0% = 无动画）                           |

构建：`dotnet build PCL.Server.UiMcp -c Release`（`net8.0-windows`，仅 Windows）。

配置（`~/.pi/agent/mcp.json` 的 `mcpServers` 中追加）：

```json
"pcl-server-ui": {
  "command": "<仓库绝对路径>/PCL.Server.UiMcp/bin/Release/net8.0-windows/PCL.Server.UiMcp.exe",
  "description": "PCL Server 桌面 UI 自动化与视觉验收",
  "exposure": "direct",
  "timeout": 120
}
```

注意：截图与鼠标点击会真实操作用户桌面（置前台、移动光标）；验收时避免并行操作电脑。控件 Invoke 不需要前台。

---

## PCL.Server.Mcp —— 服务器实例管理

`PCL.Server.Mcp` 让 AI 助手（pi、Claude Code、Cursor 等支持 MCP 的客户端）直接管理 PCL Server 的 Minecraft 服务器实例，无需通过 UI 转述需求。

## 能力一览（17 个工具）

| 分类 | 工具                                                     | 说明                                                                   |
| ---- | -------------------------------------------------------- | ---------------------------------------------------------------------- |
| 实例 | `list_servers` / `get_server_info` / `list_server_files` | 查看实例列表、配置、目录内容                                           |
| 实例 | `remove_server`                                          | 仅删除注册记录，**保留目录与世界存档**，需 `confirm=true`，运行中禁止  |
| 进程 | `start_server` / `stop_server` / `restart_server`        | 启停。EULA 未同意时必须显式 `accept_eula=true`                         |
| 进程 | `send_command` / `read_console`                          | 发送单行指令、读取最近日志（每实例保留 2000 行环形缓冲）               |
| 下载 | `list_server_types` / `list_mc_versions` / `list_builds` | 类型与版本查询（含兼容性判断）                                         |
| 下载 | `create_server`                                          | 下载并创建实例，自动按设备内存配置 G1GC 参数                           |
| 配置 | `update_server_settings`                                 | 内存 / JVM 参数 / Java 路径 / 名称                                     |
| 配置 | `read_server_properties` / `set_server_property`         | 读写 `server.properties`（端口、motd、online-mode 等），运行中禁止修改 |
| 环境 | `list_java`                                              | 列出检测到的 Java 安装                                                 |

## 构建

```bash
dotnet build PCL.Server.Mcp -c Release
# 产物：PCL.Server.Mcp/bin/Release/net8.0/PCL.Server.Mcp.exe
```

## 配置（pi 示例）

写入 `~/.pi/agent/mcp.json`（用户级）：

```json
{
  "mcpServers": {
    "pcl-server": {
      "command": "<仓库绝对路径>/PCL.Server.Mcp/bin/Release/net8.0/PCL.Server.Mcp.exe",
      "description": "PCL Server 面板：管理 Minecraft 服务器实例",
      "exposure": "direct",
      "timeout": 600
    }
  }
}
```

其他客户端同理：stdio 类型，command 指向该可执行文件即可。`timeout` 建议 ≥ 600 秒（`create_server` 需下载与执行安装器）。

## 数据共享与限制

- **实例数据与桌面端共用** `%LOCALAPPDATA%\PCL.Server\servers_config.json`，桌面端创建的实例立即可见。
- 设置环境变量 `PCL_DESKTOP_DATA` 可切换到隔离数据目录（测试用）。
- **进程状态不跨进程共享**：`send_command` / `read_console` / `stop_server` 只对本 MCP 进程启动的实例有效。桌面端启动的实例通过目录锁检测，`start_server` 会明确报错而不是重复启动。
- MCP 进程退出时会停止由它启动的所有服务器（`ProcessManager.DisposeAsync`，30 秒优雅停止）。
- 管理 API 无鉴权，仅供本机受信任的 AI 客户端使用，不要暴露到公网。
