# 2B 桌宠

《NieR:Automata》同人 Windows 桌宠，包含 2B 和 Pod 042。非官方作品，与游戏发行方或 ChatGPT 无关。

## 下载和使用

在 [GitHub Releases](https://github.com/YuzH1/2B-Desktop-Pet/releases/latest) 下载 Windows 便携版。Intel / AMD 选择 x64，Windows on ARM 选择 ARM64。解压后运行对应的 EXE，不需要安装或管理员权限。

- 鼠标靠近时，2B 会转头；移开后恢复待机。右键可切换跟随方式。v1.9.2 起，鼠标离远 12 秒会低头打盹，靠近时抬头；「一直跟随」不会打盹。
- 轻点有爱心，双击小跳，头顶停一会儿会挥手，在发梢来回划一下能摸头。
- 右键可召唤 Pod 042、调整大小或检查更新。只有主动检查才联网，确认后才下载新版。v1.9.1 起优先读取 GitHub 发行版的静态版本文件。
- 从 v1.9.0 开始，位置、大小和跟随模式会保存在当前 Windows 用户下；拔掉外接屏时会自动回到可见区域。

## 源码

本仓库包含 Go 源码、测试、PNG 素材和动画生成脚本。[BUILD.md](BUILD.md) 记录编译和发布步骤。桌宠可以离线使用，不上传鼠标位置。

如果需要与已发布二进制完全对应的源码快照，请在对应发行版的 Assets 里下载单独的 `2B-Desktop-Pet-…-Source.zip`。最早的 v1.8.0 标签创建于源码提交之前，GitHub 自动生成的标签压缩包并非该版本的完整源码。
