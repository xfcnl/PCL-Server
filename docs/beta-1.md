# PCL Server 第三方服务器管理版 0.2.0-beta.1

原作：龙腾猫跃（Plain Craft Launcher），[赞助原作者](https://meloong.com/afd/a/LTCat)。本软件由 xfcnl 基于 PCL 独立二次创作，非官方产品。源码：https://github.com/xfcnl/PCL-Server ，分发说明见随包 LICENCE。

## Windows x64 桌面版试用

1. 校验 ZIP 的 SHA-256 后解压到本地目录，双击 `PCL.Server.Desktop.exe`。未签名，自带 .NET，**不含 Java 和 Minecraft 服务端**。
2. 安装与版本匹配的 64 位 Java。建议首次测试使用 Vanilla 1.21.1 和 Java 21。选择系统 Java 时，先在终端用 `java -version` 确认 PATH。26.x 通常需要 Java 25。
3. 点击「新建服务器」，指定名称和空目录的父目录，选择类型、版本、内存和 Java，确认后创建。下载期间不要退出应用。
4. 点击「启动」。先阅读 https://aka.ms/MinecraftEULA ，只有在同意后才确认写入 eula.txt。请支持正版 Minecraft。
5. 看到进程 PID 并不代表开服成功。等日志出现 Done 后发送 `list`，测试后点击「停止」，等待进程退出再关闭面板。

默认实例位于 `%LOCALAPPDATA%\PCL.Server\servers`，索引为 `%LOCALAPPDATA%\PCL.Server\desktop-servers.json`。请使用新测试目录，不要导入生产存档。默认游戏端口通常为 25565，请勿开公网端口。

## 已知限制

- 仅提供 Windows x64 桌面测试包。已实测创建服务器并正常运行，尚未覆盖所有服务端类型和版本；上游网络、构建及 Java 兼容性均可能导致失败。安装失败可能留下文件，重试请换新空目录。
- 不包含 Web 面板、自动备份、插件管理和自动更新。请停服后手动备份。反馈问题时请提供服务端类型、版本、Java 版本及脱敏后的日志。
