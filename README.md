# NENO Desktop

[![CI](https://github.com/openneno/neno_desktop/actions/workflows/ci.yml/badge.svg)](https://github.com/openneno/neno_desktop/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/openneno/neno_desktop)](https://github.com/openneno/neno_desktop/releases/latest)

[NENO](https://github.com/openneno/neno) 卡片笔记的桌面版。界面用 [mygo](https://github.com/egoist/mygo) 的原生界面（`ui` 包）重新写了一遍，由 mygo 直接在 GPU 上绘制（Windows 用 Direct3D 11，macOS 用 Metal，Linux 用 OpenGL）。不需要 WebView 和 HTML，打包后就是一个约 15 MB 的 Go 程序，不需要 cgo。

笔记的数据格式、仓库结构和同步算法跟网页版完全一样。网页版、桌面版、浏览器插件、CLI 可以同时使用同一个 GitHub 仓库。

## 下载

在 [Releases](https://github.com/openneno/neno_desktop/releases/latest) 页面下载对应平台的安装包：

| 平台 | 文件 |
|---|---|
| Windows | `neno-setup-<版本>-amd64.exe`（ARM 设备用 `arm64`） |
| macOS | `neno-<版本>.dmg`（同时支持 Apple 芯片和 Intel） |
| Linux | `.deb`、`.rpm`，或解压 `.tar.gz` 后运行 `install.sh` |

安装后，新版本发布时程序会自动提示更新，也可以在 **设置 → 关于** 中手动检查。

> 安装包目前没有代码签名。Windows 可能弹出 SmartScreen 提示，点「更多信息 → 仍要运行」即可；macOS 第一次打开需要在 Finder 中右键选择「打开」。

## 功能

- **快速记录**：在任何程序里按 `Ctrl+Shift+N`，屏幕上方弹出一个只有编辑器的小窗。按 `Ctrl+Enter` 保存后小窗自动消失；按 `Esc` 或切到别的窗口时收起，草稿会保留。
- **记录**：
  - 富文本编辑，支持加粗、列表、引用、链接，也支持 Markdown 快捷输入。输入 `#` 会补全已有的标签。
  - 主窗口的编辑器平时收起成一行，点击或按 `N` 展开。
  - 图片可以通过按钮添加，也可以粘贴或拖入。从其他程序拖进来的文字和链接会直接变成草稿，`Ctrl+Shift+V` 用剪贴板内容新建笔记。
- **浏览**：
  - 笔记按天分组，组标题是「今天」「昨天」「11月28日 周五」，滚动时固定在顶部，卡片里只显示几点几分。
  - 卡片平时只有很淡的边框，指针移上去才显示编辑、批注、更多操作。
  - 可以按关键词（高亮）、标签（含子标签）或日期筛选。过长的笔记会折叠。
  - 列表只渲染可见的部分，笔记很多也不卡。
- **批注和详情**：窗口够宽时显示在右侧面板，不遮住列表；面板会跟着选中的笔记变化。窗口窄时改用对话框。
- **键盘**：
  - `Ctrl+K` 打开命令面板，可以执行操作、跳到标签、查找笔记。
  - 列表中 `↑` `↓`（或 `J` `K`）选择笔记，`Enter` 编辑，`R` 批注，`Delete` 删除，`/` 搜索，`Esc` 取消。
  - 完整的快捷键列表在 **设置 → 桌面** 中。
- **侧边栏**：
  - 一行统计数字，下面是最近 12 周的热力图（可以收起，点击某天只看当天的笔记）。
  - 标签按层级显示，标签多时可以过滤，支持置顶、设置 emoji 图标和重命名。
- **回顾**：
  - 每日回顾：包括「那年今日」，以及每天固定的 5 条随机笔记。挑选用的随机种子与网页版相同，所以同一天两边看到的是同一批笔记。
  - 随机漫步：可以按标签筛选，用 ← → 键切换。
- **语音输入**：
  - 点击麦克风录音，每段最长 2 分钟，由 DeepSeek 识别为文字后插入笔记。
  - 语音条的样式与网页版相同：播放进度画在按钮外的细圈上，左右拖动可以调整进度，识别出的原文可以展开查看。
  - DeepSeek API Key 保存在系统凭据管理器里，只在这台设备上使用。
- **分享**：把笔记生成图片卡片，提供纸笺、极光、夜空三种模板，可以按 3 倍分辨率保存为 PNG 或复制到剪贴板。
- **Markdown 模式**：编辑器可以切换为直接编辑 Markdown 源码。
- **搜索高亮**：搜索结果中的关键词会高亮显示。
- **同步**：
  - 平时不显示同步状态，只在拉取新内容时显示进度。同步失败（比如离线）并且有修改没推送出去时，会显示「N 处修改未同步」。
  - 设置向导：生成 Token，然后选择已有仓库或新建一个私有仓库。
  - 也可以粘贴其他设备的 neno token 或同步链接来导入配置。
  - 可以用二维码或同步链接把配置分享给其他设备。
  - Token 保存在系统的凭据管理器里，不写进配置文件。
- **数据**：导出或导入备份，格式与网页版的 `nenodata.txt` 相同，两边可以互相导入。
- **Notion**：可以把同步到 Notion 的 GitHub Action 写入仓库。
- **外观**：浅色、深色或跟随系统，可选 6 种主题色。
- **桌面**：
  - 标题栏融入界面：顶部空白处可以拖动窗口，窗口按钮由界面画出。
  - 侧栏可以隐藏或显示，快捷键 `Ctrl+\`，状态会记住。
  - 关闭窗口后程序留在系统托盘，第一次会提示一次；也可以设置为关闭时退出。
  - 托盘图标左键打开窗口，右键弹出菜单。
  - 可以设置开机时启动，启动后在托盘中运行。
  - 可以设置每日回顾提醒：每天在设定的时间发一条系统通知，点击直接打开每日回顾。
  - 同一时间只运行一个实例。
  - 程序会记住窗口的位置和大小。

## 开发

需要 Go 1.27.3 或更高版本，不需要 Node 或 Bun。

```sh
go run .              # 运行
go tool mygo dev      # 修改代码后自动重新编译并重启
go test ./...         # 测试（包括界面测试和模拟 GitHub 的同步测试）
go tool mygo build    # 打包到 build/<os>-<arch>/
```

打包时可以交叉编译到其他平台：`go tool mygo build -platform darwin/universal,windows/amd64,linux/amd64`。

## 发版

1. 修改 `mygo.json` 中的 `version`，并在 `CHANGELOG.md` 中写好这个版本的更新内容（会显示在更新提示里）
2. 提交后推送同名的 tag：

   ```sh
   git tag v0.3.1
   git push origin v0.3.1
   ```

[Release 工作流](.github/workflows/release.yml) 会在三个平台上同时构建安装包和自动更新文件，全部成功后发布 Release。tag 必须与 `mygo.json` 的版本一致，否则不会构建。

自动更新的文件需要签名。签名私钥保存在仓库的 `MYGO_UPDATER_PRIVATE_KEY` secret 中，对应的公钥写在 `mygo.json` 里。已安装的程序只接受这个私钥签名的更新，所以私钥一定不能丢失：丢了的话，已安装的程序就再也收不到更新。

每次提交和 PR 都会运行 [CI](.github/workflows/ci.yml)：在 Windows、Linux、macOS 上运行 vet 和测试，并打包一次，安装包作为构建产物保留。

## 目录结构

| 路径 | 内容 |
|---|---|
| `internal/neno/` | 数据层：笔记模型、本地存储、备份、GitHub 接口和同步引擎。写入的笔记与网页版 `JSON.stringify(note, null, "\t")` 的输出逐字节一致 |
| `main.go` | 程序入口：窗口、托盘、全局快捷键、单实例 |
| `app.go` | 界面状态和根视图 |
| `sidebar.go` | 侧边栏：统计、热力图、标签树 |
| `notes.go` | 笔记列表、笔记卡片、批注面板、图片查看 |
| `composer.go` | 编辑器：工具栏、标签补全、图片 |
| `review.go` | 每日回顾和随机漫步 |
| `settings.go` | 设置：同步向导、外观、备份、Notion |
| `titlebar.go` | 标题栏、窗口按钮、侧栏开关 |
| `audio.go`、`composer_voice.go` | 语音条、录音和识别、Markdown 模式 |
| `share.go` | 分享卡片和搜索高亮 |
| `internal/voice/` | 录音（Windows 使用 winmm）和 DeepSeek 语音识别 |
| `updater.go` | 自动更新 |
| `content.go` | 笔记 html 与编辑器文本、Markdown 之间的转换 |

本地数据保存在用户数据目录下的 `NENO/neno/`，内容包括：

- 笔记和图片
- 待同步的记录和同步进度
- 设置

## 平台说明

- **语音录入**：Windows 上通过系统的 winmm 接口录音，不需要 cgo。录音格式与网页版相同，为 16kHz 单声道 WAV，识别由 DeepSeek 完成。macOS 和 Linux 上暂不支持录音（mygo 还没有麦克风接口），但可以播放和查看其他设备录的语音。
- **窗口按钮**：Windows 和 Linux 上由界面画出最小化、最大化、关闭按钮；macOS 保留系统的红绿灯。

## 许可

GPL-3.0，与 NENO 相同。图标来自 [Remix Icon](https://remixicon.com/)（Apache-2.0）。
