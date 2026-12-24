# go-musicfox

go-musicfox 是用 Go 写的又一款网易云音乐命令行客户端，支持各种音质级别、UnblockNeteaseMusic、Last.fm、MPRIS 和 macOS 交互响应（睡眠暂停、蓝牙耳机连接断开响应和菜单栏控制等）等功能特性，以及 DLNA 投送。

[官网](https://musicfox.anhoder.com) | [Icon](https://github.com/go-musicfox/go-musicfox-icon)

[![Ask DeepWiki](https://deepwiki.com/badge.svg)](https://deepwiki.com/go-musicfox/go-musicfox) ![GitHub repo size](https://img.shields.io/github/repo-size/go-musicfox/go-musicfox) ![GitHub](https://img.shields.io/github/license/go-musicfox/go-musicfox) ![Last Tag](https://badgen.net/github/tag/go-musicfox/go-musicfox) ![GitHub last commit](https://badgen.net/github/last-commit/go-musicfox/go-musicfox) ![GitHub All Releases](https://img.shields.io/github/downloads/go-musicfox/go-musicfox/total)

![GitHub stars](https://img.shields.io/github/stars/go-musicfox/go-musicfox?style=social) ![GitHub forks](https://img.shields.io/github/forks/go-musicfox/go-musicfox?style=social)

<p><img src="previews/logo.png" alt="logo" width="256"/></p>

*([The icon](https://github.com/go-musicfox/go-musicfox-icon) is based on [kitty-icon](https://github.com/DinkDonk/kitty-icon))*

------------------------------
## 预览

<video src="https://github.com/user-attachments/assets/3a4d1011-14f2-43bb-b70a-1392b7f8ec04"></video>

<video src="https://github.com/user-attachments/assets/4f771321-0529-45a9-89ce-6a96e7d8164f"></video>


## 安装

### Nightly 构建

每天北京时间 02:23（UTC 前一天 18:23）构建默认分支，覆盖与正式版相同的平台。前往 [Nightly Actions](https://github.com/go-musicfox/go-musicfox/actions/workflows/nightly.yaml)，选择最近一次成功运行，在 **Artifacts** 中下载带日期与提交标识的 `musicfox-<基础版本>-nightly.*`；基础版本取版本号最高的稳定 tag（如 `v5.2.1`），排除 nightly、RC 等预发布 tag。产物保留 14 天，下载需要登录 GitHub。也可通过 **Run workflow** 手动触发。

版本格式为 `v<基础版本>-nightly.<UTC日期YYYYMMDD>.<短提交号>`，例如 `v5.2.1-nightly.20261201.91f7f34`。构建前检查完整 tag，已存在则跳过构建、发布和产物上传；同一天不同提交仍可生成新版本。

Nightly 同时发布为独立的预发布 [Release](https://github.com/go-musicfox/go-musicfox/releases)，不替换最新稳定版，也不更新稳定版 Homebrew/Scoop 配置。Homebrew 安装方式如下，三选一：

```sh
# macOS：CLI Cask
brew install --cask go-musicfox/go-musicfox/go-musicfox-nightly

# macOS：MacApp Cask（沿用稳定版 macapp 的启动方式）
brew install --cask go-musicfox/go-musicfox/go-musicfox-macapp-nightly

# Linux 或偏好 Formula 的 macOS 用户
brew install --formula go-musicfox/go-musicfox/go-musicfox-nightly
```

升级时先执行 `brew update`，再将对应安装命令中的 `install` 替换为 `upgrade`，保留 `--cask` 或 `--formula`。

应用内「检查更新」只检查最新稳定版，不检查新 nightly。对于 `v5.2.1-nightly.*`，不会提示安装同基础版本的 `v5.2.1`，发布 `v5.2.2` 等更高稳定版时才提示更新。

Nightly 可能不稳定。若已安装稳定版 Formula，先运行 `brew unlink go-musicfox`；若已安装其他 CLI/MacApp Cask，先卸载对应 Cask。各变体均提供 `musicfox` 命令，不能同时链接。

<details>
<summary>

### macOS
</summary>

#### 1. 通过 Homebrew 安装

```sh
$ brew install anhoder/go-musicfox/go-musicfox  // 指定 --head 使用master代码编译安装
```

如果你之前安装过 musicfox，需要使用下列命令重新链接:

```sh
$ brew unlink musicfox && brew link --overwrite go-musicfox
```

#### 2. 直接下载

在 [Release](https://github.com/go-musicfox/go-musicfox/releases/latest) 下载 macOS 的可执行文件。

</details>

<details>
<summary>

### Linux
</summary>

#### 1. 使用发行版软件包（推荐）

<details>
<summary>

##### Arch Linux
</summary>

###### 从 [AUR](https://aur.archlinux.org/) 安装

```sh
$ paru -S go-musicfox # 下载源代码编译安装
$ paru -S go-musicfox-bin # 下载安装预编译好的二进制
```

###### 从 `archlinuxcn` 安装

首先[添加 archlinuxcn 仓库到系统](https://www.archlinuxcn.org/archlinux-cn-repo-and-mirror/)。

```sh
# pacman -S go-musicfox
```
</details>

<details>
<summary>

##### Fedora Linux
</summary>

###### 从 [Copr](https://copr.fedorainfracloud.org/coprs/poesty/go-musicfox/) 安装。

```sh
$ sudo dnf copr enable poesty/go-musicfox
$ sudo dnf install go-musicfox
```

</details>

<details>
<summary>

##### Debian系发行版（Ubuntu、Deepin、UOS等）
</summary>

###### 从 [星火商店](https://spark-app.store/) 安装。

```sh
$ sudo aptss install go-musicfox  //二进制包部署，同步较慢
$ sudo aptss install go-musicfox-git  //从源码编译，请保持网络通畅
```

</details>

<details>
<summary>

##### Gentoo Linux
</summary>

###### 从 [gentoo-zh Overlay](https://github.com/microcai/gentoo-zh) 安装

```sh
$ eselect repository enable gentoo-zh
$ emerge --sync
$ emerge -a media-sound/go-musicfox
```

</details>

<details>
<summary>

##### NixOS
</summary>

<details>
<summary>
1. flake support
</summary>
下面是一个在nixos配置中使用它的例子

```nix
{
  description = "My configuration";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    go-musicfox.url = "github:go-musicfox/go-musicfox";
  };

  outputs = { nixpkgs, go-musicfox, ... }:
    {
      nixosConfigurations = {
        hostname = nixpkgs.lib.nixosSystem
          {
            system = "x86_64-linux";
            modules = [
              {
                nixpkgs.overlays = [ go-musicfox.overlays.default ];
                environment.systemPackages = with pkgs;[
                  go-musicfox
                ];
              }
            ];
          };
      };
    };
}
```

临时运行:

```sh
$ nix run github:go-musicfox/go-musicfox
```

</details>
<details>
<summary>
2. 配置 configuration.nix 或使用 Home Manager（推荐）
</summary>

```nix
# configuration.nix
environment.systemPackages = [
  pkgs.go-musicfox
];

# home manager
home.packages = [
  pkgs.go-musicfox
];
```

</details>
<details>
<summary>
3. 从 <a href="https://search.nixos.org/packages?channel=unstable&show=go-musicfox&from=0&size=50&sort=relevance&type=packages&query=go-musicfox">Nixpkgs </a>安装
</summary>
安装到本地 profile：

```sh
$ nix-env -iA nixos.go-musicfox
```

临时安装：

```sh
$ nix-shell -p go-musicfox
```
</details>

</details>

<details>
<summary>

##### Void Linux
</summary>

从 [void-packages-zh](https://github.com/voidlinux-zh-association/void-packages-zh#readme) 安装。

</details>

<details>
<summary>

##### Termux(Android)
</summary>

```sh
$ apt install go-musicfox
```
> 如果遇到卡顿，请切换到mpd播放引擎
</details>

#### 2. 通过 Homebrew 安装

```sh
$ brew install anhoder/go-musicfox/go-musicfox  // 指定 --head 使用master代码编译安装
```

如果你之前安装过 musicfox，需要使用下列命令重新链接:

```sh
$ brew unlink musicfox && brew link --overwrite go-musicfox
```

#### 3. 通过 Flatpak 安装

<a href='https://flathub.org/apps/io.github.go_musicfox.go-musicfox'>
    <img width='120' alt='Download on Flathub' src='https://flathub.org/api/badge?locale=zh-Hans'/>
</a>

#### 4. 直接下载

在 [Release](https://github.com/go-musicfox/go-musicfox/releases/latest) 下载 Linux 的可执行文件。

</details>

<details>
<summary>

### Windows
</summary>

#### 1. 通过 scoop 安装

```sh
scoop bucket add go-musicfox https://github.com/go-musicfox/go-musicfox.git

scoop install go-musicfox
```

#### 2. 直接下载

在 [Release](https://github.com/go-musicfox/go-musicfox/releases/latest) 下载 Windows 的可执行文件。

</details>

<details>
<summary>

### 手动编译
</summary>

注：需要 Go v1.22 及以上版本

前往 [下载 Go ](https://go.dev/dl/)页面选择适合你的 Go 安装包体。

#### 在 Linux 上编译

Linux 发布包内嵌 IANA 时区数据。若目标系统缺少系统时区数据库，手动编译时可使用
`go build -tags timetzdata -o musicfox ./cmd`，再用 `TZ=Asia/Shanghai ./musicfox` 指定时区。
如需保留其他构建标签，请将 `timetzdata` 追加到已有的标签列表中。

Linux 需要 `libFLAC-dev` 开发套件

请根据你的发行版，选择适合你的安装命令：

* APT (Debian, Ubuntu)

```sh
$ sudo apt install software-properties-common build-essential
$ sudo add-apt-repository ppa:longsleep/golang-backports //ubuntu默认go语言版本为1.18，需要更新到1.21
$ sudo apt install libflac-dev libasound2-dev golang-go
```

* pacman (Arch)

```sh
$ sudo pacman -S flac
```

* DNF (Fedora)

```sh
$ sudo dnf install flac-devel
```

其他发行版请根据相应文档寻找 `libflac-dev` 开发套件安装说明。

#### 开始编译

```sh
$ git clone https://github.com/go-musicfox/go-musicfox
$ go mod download
$ make # 编译到 bin 目录下
$ make install # 安装到 $GOPATH/bin下
```

</details>

## 使用

```sh
$ musicfox
```

<details>
<summary>

### 注意事项
</summary>

- **请务必使用等宽字体，或将配置项 `doubleColumn` 设为 `false`，否则双列显示排版可能会混乱**
- **如果在使用时出现莫名奇妙的光标移动、切歌或暂停等现象，请将配置项 `enableMouseEvent` 设置为 `false`**
- **本应用不对 macOS 原生终端和 Windows 的命令提示符（CMD）做兼容处理（[#99](https://github.com/go-musicfox/go-musicfox/issues/99)）**
  > macOS 用户推荐使用 [iTerm2](https://iterm2.com/) 或 [Kitty](https://sw.kovidgoyal.net/kitty/)
  >
  > Linux 用户推荐使用 [Kitty](https://sw.kovidgoyal.net/kitty/)
  >
  > Windows 用户推荐使用 [Windows Terminal](https://apps.microsoft.com/store/detail/windows-terminal/9N0DX20HK701)，使用体验更佳
- 如果在执行文件时遇到以下错误，说明你的操作系统内不包含 `libFLAC.so.8`：
  ```
  ./musicfox: error while loading shared libraries: libFLAC.so.8: cannot open shared object file: No such file or directory
  ```
  例如 Ubuntu 23.10 及它的衍生版系列，`libFLAC.so.12` 已经将 `libFLAC.so.8` 替换。

  遇到这种问题，你可以：
  * 找到已安装的新版 `libFLAC.so`，将其软链为`libFLAC.so.8`: `ln -s /xxx/libFLAC.so /xxx/libFLAC.so.8` （**推荐**）
  * 自行安装 `libflac8` （不推荐）
  * 参照[手动编译](#手动编译)一节自行编译。

  > 这里之所以使用 FLAC8，主要是为了兼容大部分系统，因为FLAC是向前兼容的（也就是说 `≥ 8` 的FLAC都可以使用）
- wsl 环境下使用 beep 须安装 `libasound2-plugins`，见 [issues](https://github.com/microsoft/wslg/issues/864)
- XDG 支持：完整的 XDG 支持，部分文件路径变更，见 [XDG 支持说明](./docs/xdg_support.md)
- 配置文件格式：使用 [TOML](https://toml.io/) 格式
- macOS `osx` 引擎在线播放 FLAC 时，关闭缓存（`[storage.cache]` 下 `limit = 0`）后正常顺播不会额外下载整首歌曲。首次跳转才下载临时文件，切歌、停止或退出时清理。开启缓存时，起播后就会后台下载，跳转时复用这次下载。两种模式的首次跳转都需等待文件下载完成。
- 一起听自动同步时，进度偏差小于 500 毫秒不会触发跳转；手动快进、快退不受影响。
- 如果远程 FLAC 或 MP3 刷新音源后仍被拒绝读取，macOS 播放器会尝试完整下载一次再从本地播放，此时起播需等待下载完成。

</details>
<details>
<summary>

### DLNA 投送
</summary>

DLNA 引擎允许你将音乐投送到兼容 DLNA 的设备（如智能电视、音响、游戏机等）。

1. **获取设备 URL**
   - 安装 `gupnp-tools`：`brew install gupnp-tools`（macOS）或 `sudo apt install gupnp-tools`（Linux）
   - 运行 `gupnp-universal-cp`，扫描并复制设备的描述 URL（形如 `http://192.168.1.100:49152/description.xml`）

2. **配置**
   在 `config.toml` 中设置：
   ```toml
   [player]
   engine = "dlna"

   [player.dlna]
   deviceUrl = "http://你的设备IP:端口/description.xml"
   localIP = "本机局域网IP"  # 例如 192.168.1.50
   ```

3. **播放**
   启动应用后，选择歌曲即可自动投送到 DLNA 设备。


</details>
<details>
<summary>
引入完整的主题配置系统，支持运行时切换、自定义配色和多种内置主题。
### 主题系统
</summary>

完整的主题配置系统，支持运行时切换、自定义配色和多种内置主题。

#### 内置主题

- **Default** - 经典网易云红主题，含深色/浅色变体
- **Transparent** - 沿用 Default 调色板，表面背景透明，适配终端背景
- **Dracula** - 流行的 Dracula 配色
- **Nord** - 北欧冷色调
- **Gruvbox** - 复古暖色调
- **GitHub** - GitHub 风格配色

#### 使用方式

1. **配置文件设置**
   ```toml
   [theme]
   activeTheme = "Dracula"  # 启动时加载的主题
   ```

2. **运行时切换**
   - 通过右键菜单选择"切换主题"
   - 或在配置中绑定快捷键：`switchTheme = "t"`

3. **自定义主题**
   - 在用户配置目录下创建 `themes/` 子目录
   - 每个主题一个独立的 `.toml` 文件（例如：
     - macOS: `~/Library/Application Support/go-musicfox/themes/mytheme.toml`
     - Linux: `~/.config/go-musicfox/themes/mytheme.toml`
     - Windows: `%AppData%\go-musicfox\themes\mytheme.toml`）
   - 主题文件必须包含 `name` 字段和 `[dark]` 或 `[light]` 配置表
   - 播放栏、状态栏标识与进度条可在 `[dark.app]` / `[light.app]` 中自定义：
     `playbarSong`、`playbarTime`、`playbarHover`、`statusBarLogo`、`playbarProgressStart`、`playbarProgressEnd`；
     未设置时继承主题调色板（`primary`、`accent`、`info`、`success`、`warning`、`error`、`muted`），
     不再回落到固定的 ANSI 颜色；所有内置主题均已显式配置这些颜色，可直接参考
   - 弹窗动作按钮可在 `[dark.popup]` / `[light.popup]` 下用 `action`、`actionFocused`、`actionHover`
     的 `fg` / `bg` 覆写；默认主题的非选中按钮使用中性背景，聚焦与持久选中使用主色背景
   - `default.toml` 是完整注释模板，列出全部主题配置项、默认值与回退规则
   - 详细配置参见 [内置主题示例](./utils/filex/embed/themes/)

#### 符号集（Symbol Preset）

在配置文件中选择符号集，重启生效；符号集与配色主题相互独立：

```toml
[theme]
symbolPreset = "nerd-font"
```

| 配置值 | 字体要求 | 展示方式 |
| --- | --- | --- |
| `unicode` | 支持常用 Unicode 的等宽字体 | 单色文本符号，操作图标统一单列，不混用彩色 emoji |
| `nerd-font`（默认） | Nerd Font v3 等宽字体 | 原有 Material Design 图标与 Powerline 圆角分隔符 |
| `ascii` | 普通等宽字体 | 使用 `*`、`+`、`-`、`v` 等基础符号，操作图标统一单列，不使用英文缩写 |

符号集控制 musicfox 与 foxful-cli 自身的菜单操作、播放状态、收藏、返回、状态栏、
通知、弹窗、表单、评论层级、启动动画、进度条、频谱和登录二维码。
Glamour 的 Markdown 装饰，以及 bubbles、huh、Lipgloss table 内部生成的字符保持依赖默认值，
不接入主题符号覆写；因此这些依赖内容在 ASCII 模式下仍可能含 Unicode。
ASCII 模式使用字符密度表现频谱，以双列模块绘制二维码；二维码较大时可按页面提示在外部查看。
歌名、歌词、评论和用户输入不作字符替换，选择 ASCII 不会把中文内容转成拼音或英文。

主题文件支持 `[symbols]` 公共覆写，以及 `[symbols.nerd-font]`、`[symbols.unicode]`、
`[symbols.ascii]` 的预设专用覆写；优先级为「内置预设 → 公共覆写 → 当前预设覆写」。
普通图标可填写多个字符；省略键表示继承，`""` 表示隐藏，`" "` 表示保留一格空白。

```toml
# Place these tables in the selected theme file, not config.toml.
[symbols]
menuSelection = "=>"
back = "<< 返回"
playbackIdle = "[paused]"

[symbols.nerd-font]
favorite = "󰋑"
unfavorite = "󰋕"

[symbols.unicode]
favorite = "[喜欢]"
unfavorite = ""

[symbols.ascii]
back = "<<"
favorite = "**"
playbackIdle = "[paused]"
```

符号配置与配色共用同一主题，运行时切换主题会同步更新符号和布局；
明暗变体共用这份符号配置，预设选择仍由 `config.toml` 的 `theme.symbolPreset` 控制。
动作菜单、返回按钮、播放栏、评论等按显示宽度布局，不按字节数或字符个数估算。

绘图单元、边框和密码掩码等必须满足单列网格约束；动画字符序列不能为空，
每个字符必须占一列。盲文基值和二维码模块有编码及尺寸约束。
未知键、控制字符、换行、ANSI 转义或非法尺寸会作为主题配置错误报告。
ASCII 主题覆写必须只含可打印 ASCII；非 ASCII 的公共覆写应移入对应预设表。

既有进度条、频谱和明暗主题分隔符的显式字符配置仍具有更高优先级；
进度条与频谱字符留空时继承主题符号，主题分隔符省略时继承、显式 `""` 时隐藏。
旧式绘图字符配置在 ASCII 模式下继续过滤非 ASCII 字符。
完整符号清单、类型限制与示例见 [主题符号配置](docs/symbols.md)。

</details>
<details>
<summary>

### 闲置播放页
</summary>

播放中，在主菜单或一起听房间详情页连续 10 秒没有键鼠操作后，自动切换至独立播放页，显示歌曲、歌手、专辑、播放状态、封面、播放进度、歌词与频谱。搜索、登录、评论等独立页面及弹窗不会被打断。

歌名、歌手和专辑在同一行居中展示，前面分别显示 `song`、`artist`、`album` 语义图标，字段之间用 `dot` 点图标分隔。图标随 Nerd Font、Unicode、ASCII 字符集切换，支持主题符号覆写与隐藏。

```toml
[main.playbackPage]
enable = true
idleSeconds = 10
showSongInfo = true
showPlaybackStatus = true
showCover = true
showLyrics = true
showSpectrum = true
showProgress = true
coverColors = true
lyricStage = true
energyBreathing = true
energyEffect = "ripple"
energyCentroid = true
energyStereo = true
rippleTrail = true
```

在主菜单按 `Ctrl+P` 可手动打开播放页，播放或暂停时均可使用；通过 `[keybindings.app]` 的 `openPlaybackPage` 自定义快捷键。`idleSeconds <= 0` 时关闭自动进入，但仍可手动打开；正数表示自动进入前的闲置秒数，默认 10 秒。设置 `enable = false` 可完全关闭播放页。切歌、播放和暂停时均保留播放页，暂停后仍显示封面、歌词和进度；切歌过程的临时停止状态不会退出，中断播放时返回原页面。按 `Esc` 或点击「收起」按钮可返回原页面并重新开始闲置计时；`q` / `Q` / `Ctrl+C` 直接退出程序。其他普通键盘、鼠标活动和粘贴不会退出播放页。

喜欢、上一曲、快退、暂停 / 继续、快进、下一曲、收起的图标按钮（不使用方括号包裹）位于进度条上方并以一个空行分隔，播放状态行与歌曲信息之间保留一个空行；使用 `favorite`、`previous`、`seekBackward`、`pause` / `play`、`seekForward`、`next`、`close` 语义符号，自动适配三种字符集并支持主题覆写；快退 / 快进按钮分别后退或前进 5 秒，按住 Ctrl 时改用 `seekBackwardLong` / `seekForwardLong` 图标并后退或前进 10 秒；直播流或未知时长的歌曲及多人房隐藏这两个按钮；未喜欢心形与其他按钮使用相同默认色，已喜欢时显示主题喜欢色，悬停和焦点使用统一控件样式，点击添加或取消喜欢，未登录时提示登录；关闭图标仅返回原页面，不退出程序。`Tab` / `Shift+Tab` 循环切换焦点，首次聚焦收起，`Enter` 激活焦点按钮。播放快捷键与主页面使用同一份配置，并优先于按钮焦点：默认空格始终暂停或继续当前播放曲，`[` / `]` 上一曲 / 下一曲，`X` / `x` 后退 5 / 1 秒，`v` / `V` 前进 5 / 10 秒，`-` / `=` 调音量，`p` 切换播放模式，`,` 喜欢当前播放曲。上一曲、下一曲、暂停 / 播放、快退 / 快进或喜欢功能触发时，对应按钮会短暂高亮，不限于键鼠操作，系统媒体键、远程控制、自动切歌也有相同反馈；不同按钮的高亮独立计时。自定义绑定同样生效；播放 / 暂停作用于当前播放曲，不会播放背后菜单选中的其他歌曲。多人房中禁用本地播放、切歌、快进快退及模式切换，仍可调节音量和收起页面。

鼠标悬停播放页图标时显示操作文字，包括歌词行的播放按钮。喜欢、暂停和快进快退的提示随歌曲状态和 Ctrl 键变化。一起听房间用房型图标打开「房间详情」，多人房另有「想切歌」图标，用于发起切歌请求。

点击播放页进度条可跳转到对应位置，与主页面一样按秒定位，暂停时点击会恢复播放；未知时长的直播流和多人房同步状态不支持本地跳转。

六个 `show*` 开关分别控制歌曲信息、播放状态、封面、歌词、频谱和进度，默认全部开启，仅影响播放页。播放页不受主菜单的 `main.lyric.cover.show`、`main.lyric.show` 或 `main.visualizer.enable` 开关影响。

`coverColors`（封面取色）、`lyricStage`（歌词舞台）和 `energyBreathing`（能量呼吸）是三个独立特效开关，默认全部开启；关闭其中任意一项不影响其他特效，也不改变六个 `show*` 组件开关或「收起」行为。能量呼吸的样式由 `energyEffect` 选择：`ripple`（默认，扩散涟漪）、`spectrum`（按角度铺开最近 8 帧频带的径向频谱）或 `pulse`（节拍冲击波）。`energyCentroid`、`energyStereo`、`rippleTrail` 分别控制频谱质心配色、立体声分侧和 ripple 样式的子帧拖尾，默认开启；关闭其中任意一项不影响呼吸样式本身。特效不负责开启已隐藏的组件：歌词舞台受 `showLyrics` 约束，能量呼吸受 `showCover` 约束。

- **封面取色**：按歌曲异步提取代表色，限制过高饱和度并派生协调的邻近辅助色；用于歌词强调及频谱、进度和呼吸效果，不覆盖播放状态、模式、音量、歌名、歌手和专辑的应用主题配色。过滤灰色、近黑近白与弱色文字易混淆的候选，并保证背景可读性；没有合适彩色时回退主题色，不修改全局主题。
- **歌词舞台**：当前行使用稳定主色，YRC 已唱文字用主色、未唱文字以低饱和中性色呈现；前后文和翻译以不同明度的中性色建立层级，不使用互补色混排或整行变色。等待时在下一句歌词左侧显示至多 5 个圆点，超过 5 秒保持 5 个，最后 5 秒逐秒减少（ASCII 使用 `.`），不显示秒数字样，歌词保持居中；无歌词时留白，将空间让给封面和频谱。关闭舞台后保留普通歌词层级。
- **能量呼吸**：`ripple` 样式在封面外侧绘制三圈圆角细线涟漪，缓慢扩散、淡出，PCM 音频能量控制其强度；`spectrum` 样式将 64 个频带合并为 32 段按角度铺开，并把最近 8 帧的频谱沿径向向外推移，低帧率下形成更长的频谱尾迹；`pulse` 样式在检测到低频瞬态时从封面边缘扩散冲击波，并保留少量余波，冲击波池有固定上限。默认开启的三项增强：频谱质心配色让整体色相随低/高频偏暖或偏冷，立体声源把左右声道分别映射到环带两侧，`ripple` 样式在低帧率下叠加子帧残影减少跳变。Unicode 符号集采用盲文子像素绘制，ASCII 模式使用字符密度回退，不使用频谱方块。不是精准节拍检测，也不会每帧重发封面图片。静音时效果逐渐收敛，没有 PCM 支持时不显示。即使 `showSpectrum = false`，在 `showCover = true` 时仍可独立启用。

歌词区随窗口高度扩展，最多显示 15 行，小窗口自动缩减。开启翻译时，原文与译文上下分行，译文以弱色显示并用 `[]` 包裹；没有译文的歌词只占一行。在播放页上下滚动鼠标滚轮可浏览前后歌词，不改变播放进度；停止滚动 3 秒后自动回到当前播放位置，切歌时立即恢复跟随。浏览时仍以实际播放进度高亮歌词。悬停歌词文字时行尾显示播放按钮：默认使用非选中样式，仅指针悬停按钮本身时高亮；空白区域与空白行不显示。点击按钮定位到该行并继续播放，直播流或未知时长不显示。

主界面和播放页的当前歌词超过可用宽度时，会按本句持续时间与超出宽度自动横向滚动，句首和句尾短暂停留；普通歌词以下一句时间为界，最后一句使用歌曲总时长，逐字歌词使用本句结束时间，缺少时间信息时按 5 秒计算。滚动保留逐字高亮与翻译，暂停时静止，快进快退后随进度重新定位；前后文只截断，不自动滚动。主界面歌词悬停歌词文字时行尾显示播放按钮，默认使用非选中样式，仅指针悬停按钮本身时高亮；空白区域与空白行不显示，点击定位到该行并继续播放，直播流或未知时长不显示。

歌词沿用逐字高亮、翻译与主题设置；频谱复用 `[main.visualizer]` 的渲染样式，支持提供 PCM 的 `osx` / `beep` / `win_media` / `gstreamer` 引擎（`win_media` 需 Windows 10 2004+ / Windows 11）。刷新频率沿用 `main.frameRate`，能量呼吸也按该帧率更新（默认 5 FPS）；需要更顺滑的涟漪可调高 `main.frameRate`（如 30），代价是更高的 CPU。暂停时能量呼吸静止，页面也停止自行刷新（内容不变），恢复播放后继续。小窗口优先保留「收起」按钮，再按空间展示已开启的歌曲与进度。

支持 Kitty 图形协议的终端可同时显示封面，按图片原始比例显示为正方形，不强制拉伸行高；环绕框根据终端报告的单元格像素比例适配封面高度，终端未报告时按常见 2:1 单元格比例估算。复用 `[main.lyric.cover]` 的圆角、旋转等样式设置，是否显示由 `main.playbackPage.showCover` 独立控制。

播放模式与音量放在歌曲名称上方，两者间保留一行空白；封面、歌曲信息、歌词与频谱作为一组在可用区域居中，进度和播放器控制按钮固定在底部。窗口至少 76 列、16 行时封面显示在歌曲与歌词左侧；小窗口、歌曲无封面或终端不支持时自动使用纯文本布局。tmux 中仍需显式开启 `main.lyric.cover.tmuxPassthrough`。

</details>
<details>
<summary>

终端内实时显示音频频谱（支持 `osx`、`beep`、`win_media`、`gstreamer` 播放引擎）。
</summary>

终端 TUI 中的实时音频频谱可视化（支持 macOS `osx`、Windows 10 2004+/Windows 11 `win_media`、Linux `gstreamer` 以及跨平台 `beep` 播放引擎）。

#### 配置

```toml
[main.visualizer]
enable = true              # 启用频谱显示
maxHeight = 10             # 最大高度（行数），0 为自动填充
fullCharHalfBlock = "▌"    # 半填充字符
fullCharFullBlock = "█"    # 全填充字符
emptyCharBlock = " "       # 空白字符
```

频谱会显示在歌词和歌曲信息之间，低频在底部，高频在顶部，使用前景/背景双色渐变提供更高精度的幅度表现。

</details>
<details>
<summary>

### macOS 桌面歌词
</summary>
macOS 原生桌面歌词窗口，支持 YRC 逐字高亮、频谱可视化和完整的视觉定制。

#### 配置

```toml
[main.lyric.desktopLyrics]
enable = true                    # 启用桌面歌词
spectrumEnabled = true          # 显示频谱
spectrumFPS = 30                # 独立刷新帧率（1-60），不受 main.frameRate 限制
spectrumStyle = "capsule"        # bar/line/capsule/dot/mirror/waveform/fire/led/circular/ring_arc/ripple

# 外观定制
fontName = "PingFang SC"
fontSize = 40.0
textColor = "#FFFFFF"
strokeColor = "#000000"
shadowColor = "#000000"
backgroundColor = "#00000080"    # 支持透明度
cornerRadius = 16.0
```

#### 功能

- **YRC 逐字高亮** - 支持网易云的逐字歌词格式
- **拖拽定位** - 按住窗口可自由移动，位置自动保存
- **11种频谱样式** - 从经典柱状到创意 DNA 螺旋
- **完整视觉定制** - 字体、颜色、阴影、圆角、透明度

详细配置选项参见 [changelog](./utils/filex/embed/changelog.md)。

</details>
<details>
<summary>

### Linux 桌面集成
</summary>

虽然 go-musicfox 是一款命令行音乐客户端，不依赖桌面环境也能正常运行，但提供 `.desktop` 文件仍然有其意义。现代
命令行工具（如 Helix、Neovim）在打包时也会提供桌面入口，方便用户通过应用启动器搜索和启动程序，并与桌面环境集成。

#### 安装

执行下列命令即可安装。

```bash
mkdir -p ~/.local/share/applications &&
curl -fsSL https://raw.githubusercontent.com/go-musicfox/go-musicfox/master/deploy/musicfox.desktop -o ~/.local/share/applications/musicfox.desktop
```

</details>
<details>
<summary>

### 启动动画
</summary>

支持 8 种启动动画类型，可配置启动视觉效果：

- `sequential` - 经典序列动画（默认）
- `wave` - 波浪效果
- `pulse` - 脉冲效果
- `typewriter` - 打字机效果
- `matrix` - 黑客帝国字符雨
- `glitch` - 故障艺术
- `neon` - 霓虹灯效果
- `none` - 无动画

```toml
[startup]
style = "matrix"  # 选择启动动画
```

</details>
<details>
<summary>

### 终端窗口标题
</summary>

通过 OSC 2 将当前歌曲同步到终端窗口标题，格式为「歌名 - 歌手」。启动页以跑马灯滚动显示 `idle`，退出时清空标题。

```toml
[main.windowTitle]
enable = true
idle = "musicfox"
```

需终端支持窗口标题；tmux 下还需开启 `set-titles on` 才会传递到外层终端。

</details>
<details>
<summary>

### 右键菜单
</summary>

完整的上下文菜单系统，右键点击不同元素可触发相应操作：

- **菜单项右键** - 显示歌曲/专辑/歌单相关操作（喜欢、下载、收藏等）
- **状态栏右键** - 快速切换主题、播放模式
- **面包屑右键** - 菜单导航操作

可在配置中设置 `enableMouseEvent = true` 以启用完整鼠标支持。

悬停颜色使用当前主题配置。只有左键单击会跳转页面、菜单或打开 URL 的控件显示悬停下划线（如返回、歌手、状态栏播放计数）；播放/暂停、收藏、复制、刷新、切换模式与标签、输入框等原地操作不加下划线。普通列表单击仅选中、双击才进入，因此列表行悬停不加下划线。

列表中超出可用宽度的标题会自动循环滚动，索引和选择标记保持固定；居中、双列布局以及暂停或尚未播放时均可查看完整标题。

</details>

### 播客与广播

在一级菜单「播客/广播」中浏览推荐、分类或搜索播客；「我的播客收藏」显示账号已收藏的播客。选中播客或节目后打开操作菜单，可「收藏播客」或「取消收藏播客」；当前播放的播客节目也支持收藏所属播客，收藏操作需要登录。

「RSS 订阅」支持添加 RSS 2.0 / iTunes 与 Atom feed，可浏览单集、播放、刷新和删除订阅，无需登录；「我的收藏」中的「RSS 播客」展示同一订阅列表；订阅保存在 `config.toml` 的 `[rss].subscriptions`。刷新在后台执行，不阻塞界面。单集保存 feed 地址与 GUID，播放时重新解析 enclosure，避免过期直链；适配 beep、mpv、mpd、DLNA、macOS 与 Windows 播放引擎的格式差异。列表会标记当前引擎不支持的格式，播放时同时触发应用内 toast 与桌面通知，提示切换播放引擎或选择其他单集。发布者提供 `podcast:transcript` / `podcast:chapters` / Podlove 章节时，单集操作菜单会显示「节目文本」和「节目章节」。

播放播客节目时，主界面与播放页隐藏歌曲喜欢心形按钮，歌曲喜欢快捷键与系统媒体喜欢操作不作用于节目。节目资源点赞不同于加入「我喜欢的音乐」，当前客户端不提供节目点赞；收藏所属播客仍通过操作菜单进行。

节目列表默认按发布时间倒序，副标题显示简短日期；按 `|` 可切换排序。节目封面用于主页面和播放页，优先显示本期封面。

提供官方口播文本的节目会在歌词区按播放进度显示文本，沿用歌词显示、滚动与下载功能；未提供文本的节目不会自动进行语音识别。

选中节目或操作当前播放时，可通过「节目评论」进入该期节目独立的评论区，支持评论分页、楼中楼与已有评论操作。

在节目条目上按 `m` 或打开右键操作菜单，或按 `M` 打开当前播放节目的操作菜单，选择「节目章节」查看官方提供的分段时间与标题。点击标题或上下选择后按 `Enter` 可跳到对应进度，暂停时会恢复播放；滚轮浏览章节，`Esc` 返回。只能定位正在播放的同一期节目，其他节目需先开始播放；多人一起听房间不允许本地跳转。没有官方章节的节目显示空状态，不从口播文本自动推断。

播放播客节目时，主界面与独立播放页的进度条自动加载官方章节，以分隔标记显示章节边界。鼠标悬停在进度条上时，其上方显示该位置的章节标题、章节起止时间与对应播放时间；点击章节边界标记跳到该章节开头，点击其他位置仍按秒精确定位。暂停时点击会恢复播放，多人房仅显示只读预览；章节缺失或加载失败时保留普通进度条，仍可通过「节目章节」页面重新加载查看。

### 排行榜

一级菜单「排行榜」展示新版榜单及更新频率，选择榜单进入歌曲列表。歌曲按榜单顺序每批加载 50 首，滚动到底部继续加载；进入或刷新榜单时更新排名。加载失败保留已显示的歌曲，可再次触底重试。榜单内仍可播放歌曲、查看歌单评论和使用心动模式，普通歌单不受影响。
开始播放或从榜单列表将整榜加入队列时，会先补齐当前排名快照的全部歌曲，无需先滚动到底；补齐失败不会替换或追加播放队列。选中单首歌曲加入队列仍只添加该歌曲。

### 心动模式

在任意菜单按 `P`，从「我喜欢的音乐」随机选择一首歌曲开启心动模式，无需进入歌单或选中歌曲。喜欢列表缓存为空时自动重新获取；未登录或登录失效时进入登录页，登录成功后继续启动。喜欢列表仍为空时提示先收藏歌曲，不改变当前播放。多人一起听房间内仍禁用本地心动模式。

心动队列播完后会自动获取下一批推荐，追加到原队列并继续播放；在最后一首手动切到下一首也会续接。获取失败、返回空列表或登录失效时保留原队列并提示失败，可再次切到下一首重试；登录失效时按 `P` 重新登录并开启心动模式。

### 一起听

通过一级菜单「一起听」创建房间，或输入邀请链接、从剪贴板加入。创建、加入或匹配成功后自动打开房间详情；也可点击状态栏的房间图标或在线人数进入。

登录后，在「一起听」→「历史房间」查看当前账号的云端记录，包括手机端参与的双人房和多人房。列表按时间倒序展示成员、开始时间、收听时长和歌曲数，向下到底加载更早的记录。同一房间多次参与会分开显示，匿名和会员可见范围遵循网易云限制。查看历史不会重新入房或中断当前一起听。

选中记录按 `Enter` 打开历史详情弹窗，用方向键或滚轮浏览，`Esc` 关闭并保留列表位置。参与时间、成员和听歌统计对应本次记录，「房间歌曲」是整个房间的曲目，可能与个人听歌数不同。

房间仍开放时，可在弹窗中选择「凭邀请加入」，粘贴原房间的有效邀请链接。历史记录本身不含邀请人信息，已结束的房间无法恢复。「再次邀请」经确认后会创建新房间并邀请列出的听友。已在其他房间时，需先退出再加入或邀请。

房间详情显示房型、在线人数、当前歌曲与进度。双人房可控制播放、查看下一曲。多人房待播歌曲按窗口宽度排成一至三列，从左到右依次排列。在线成员固定在底部按钮上方，以 `在线成员: 昵称 | 昵称` 单行显示，超长时以省略号截断。

- `Tab` / `Shift+Tab` 或 `←` / `→` 切换操作，`Enter` 或单击执行。`y` 复制邀请链接，`r` 刷新房间和待播歌曲。
- 用滚轮、`↑` / `↓` 或 `k` / `j` 浏览；`PgUp` / `PgDn` 翻页，`Home` / `End` 跳到首尾。
- `Esc` 或 `b` 返回，不退出房间。选择「退出房间」并确认后才停止同步。
- 播放页开启状态显示时会标明房型、在线人数和同步方式。双人房保留播放控制，多人房隐藏本地播放模式和不能使用的控制按钮，提供「想切歌」。从播放页的「房间详情」进入后，按 `Esc` 可回到播放页。

#### 多人房「我听过」

在多人房详情页点击「我听过」或按 `w`，查看网易云返回的当前房间最近 100 条已播记录，按播放结束时间倒序排列。当前播放不列入，同一首歌多次播放会分开显示。这里展示的是房间已播记录，不保证每首都在本机听过。

- 歌曲按两列从左到右排列。用方向键或 `h`、`j`、`k`、`l` 选择歌曲。
- 切歌时自动更新，按 `r` 手动刷新。按 `w`、`Esc` 或点击「房间概览」回到待播列表，保留各自的浏览位置。
- 选中歌曲按 `Enter` 或点击歌曲查看详情，可收藏、添加到歌单或再次推荐。查看记录不会切换正在播放的歌曲。

#### 多人房聊天

支持聊天室的多人房可在详情页点击「聊天」或按 `t` 切换概览和聊天。聊天只显示成员发言和简短的推歌记录，互动和系统通知不计入未读。播放页的聊天图标显示未读数，不展示消息正文；点击图标或用 `Tab` 选中并按 `Enter`，可直接进入聊天。双人房不显示聊天入口。

- 按 `i` 或点击输入框开始输入，`Enter` 或点击「发送」提交，`Esc` 先结束输入。每条最多 100 个 UTF-16 单位；发送失败或结果未确认时保留草稿，不自动重发。请先查看历史，再决定是否重新发送。
- `↑` / `↓`、`k` / `j`、翻页键或滚轮浏览，向上到顶加载更早记录。浏览历史时新消息不改变阅读位置；按 `End` 或点击新消息提示回到最新，`r` 手动刷新。
- 点击、右键或选中消息后按 `Enter` / `m` 可复制消息、插入 `@昵称` 文本，推歌消息还可在浏览器打开歌曲。`y` 直接复制，`@` 直接插入昵称。
- 聊天视图不自动切换播放页。非输入状态按 `Esc` 返回概览；从播放页直接进入聊天时返回播放页。聊天记录和草稿仅保存在当前房间会话的内存中，退房或切换账号后清除。

#### 匹配和播放控制

登录后，在「一起听」中选择「匹配双人一起听」或「匹配多人一起听」，用当前播放的歌曲匹配。按 `M` 也可选择这两种模式。在歌曲列表按 `m` 或右键可用选中的歌曲匹配双人或多人房间，无需先播放该曲。直播、播客、RSS 和未匹配的云盘歌曲不支持匹配。已在房间时请先退出原房间。

等待期间继续本地播放，切歌不改变已提交的匹配歌曲。按 `Esc` 或点击「取消匹配」即可取消；取消、超时或失败不会替换播放列表。匹配成功后自动打开房间详情并跟随房间播放，房间当前播放的歌曲可能与匹配用歌不同。若网易云提示歌曲不支持多人一起听，请换一首歌再试。

状态栏房间标识与播放位置计数（如 `[1/543]`）悬停时使用一致高亮；点击房间标识打开详情，点击计数打开当前播放列表并定位正在播放的歌曲。分隔符与音质文本不可点击。

多人房间内由房间同步驱动播放，本地播放/暂停、停止、直接切歌、进度跳转、播放模式及个人播放队列修改均不可用，包括键盘、鼠标和系统媒体控制；仍可调节音量、浏览音乐、收藏和退出房间。退出后恢复本地控制。双人房间保留双向播放控制。
播放栏以「房间同步·只读」标识多人房状态，播放按钮、模式与进度条使用主题弱色显示；音量、收藏、歌名及歌手保持正常样式。退出房间后恢复原样。

多人房间详情提供「想切歌」「推歌到房间」：想切歌向房间提交请求，不直接切换本地歌曲；推歌入口打开歌曲搜索，选中歌曲后在操作菜单（`m` 或右键）选择「推歌到房间」。

多人房内按「当前播放列表」快捷键（默认 `c`）定位到房间详情的待播区。单击或右键待播歌曲，或用 `↑` / `↓`（`k` / `j`）选行、多列时用 `←` / `→`（`h` / `l`）切换歌曲，按 `Enter` 或 `m`，即可在原页顶歌或删除自己的推荐。已顶歌曲不能重复顶歌，删除需再次确认。同一歌曲的不同推荐分别展示、独立操作。待播歌曲自动分批加载，无需手动翻页。后续加载失败时可点击「加载失败，点击重试」或选中后按 `Enter` 重试。按 `r` 刷新，`Tab` 回到底部按钮。

<details>
<summary>

### 列表随机播放
</summary>

按 `p` 切换至「列表随机」（自定义快捷键以个人配置为准）。该模式按随机序列播放整个队列，不在首尾循环；切入模式时，当前歌曲位于新随机序列的首位。这里的「首位」「末位」指随机播放顺序，不是歌单显示的行号。

| 操作场景 | 行为 |
| --- | --- |
| 随机序列首位反复按上一首（默认 `[`） | 不切歌、不改变当前位置；随后按下一首（默认 `]`）正常进入第二首 |
| 随机序列末位反复按下一首 | 不切歌、不改变当前位置；随后按上一首进入倒数第二首 |
| 最后一首自然播放结束 | 停止播放；随后按上一首进入倒数第二首，而不是重播刚结束的末曲 |
| 队列只有一首歌 | 没有上一首或下一首；自然结束后按这两个键仍保持停止，不重播 |

以上针对队列未改变的情况。边界切歌失败不会主动停止仍在播放的歌曲；单曲队列也不等于「单曲循环」模式。

**边界修复说明：** 旧实现会在切歌失败后继续移动内部游标，导致反向切歌时意外重播当前歌曲，或因数组越界退出。修复后，失败请求保持当前位置。默认快捷键及配置格式未改变，无需修改配置或清理播放快照。

</details>
<details>
<summary>

### 配置升级
</summary>

`upgrade-config` 子命令用于同步新版本的配置项：

```sh
musicfox upgrade-config
```

该命令会：
- 将内嵌默认配置中用户文件缺失的叶子项追加到对应 table
- 保留用户已有的值、注释、布局和未知键
- 以原子操作写回，保持文件权限

建议在升级到新版本后运行一次。

</details>
<details>
<summary>

### 快捷键
</summary>

#### 应用内快捷键

##### 不可自定义操作 (内置)

这些是程序核心框架提供的基础操作，其快捷键通常**无法**通过配置文件修改。

| 配置标识符        | 操作说明        | 默认按键                                      |
| :---------------- | :-------------- | :-------------------------------------------- |
| `rerender`        | 重新渲染UI      | `r`, `R`                                      |
| `moveLeft`        | 左              | `h`, `H`, `Left`                              |
| `moveRight`       | 右              | `l`, `L`, `Right`                             |
| `moveUp`          | 上              | `k`, `K`, `Up`                                |
| `moveDown`        | 下              | `j`, `J`, `Down`                              |
| `moveToTop`       | 上移到顶部      | `g`                                           |
| `moveToBottom`    | 下移到底部      | `G`                                           |
| `enter`           | 进入            | `n`, `N`, `Enter`                             |
| `goBack`          | 返回上一级      | `b`, `B`, `Esc`                               |
| `search`          | 搜索当前列表    | `/`, `／`, `、`                             |
| `quit`            | 退出            | `q`, `Q`                                      |

##### 可自定义操作

你可以在配置文件的 `[keybindings]` 部分修改这些操作的快捷键。

| 配置标识符                          | 操作说明                      | 默认按键                                        |
| :---------------------------------- | :---------------------------- | :---------------------------------------------- |
| `help`                              | 帮助信息                      | `?`, `？`                                     |
| `pageUp`                            | 上一页                        | `Ctrl+u`, `PgUp`                                |
| `pageDown`                          | 下一页                        | `Ctrl+d`, `PgDown`                              |
| `playortoggle`                      | 播放/暂停                     | `Space`, ` `, `　`                           |
| `toggle`                            | 切换播放状态                  | *(无)*                                          |
| `previous`                          | 上一首                        | `[`, `【`                                     |
| `next`                              | 下一首                        | `]`, `】`                                     |
| `backwardOneSec`                    | 快退1秒                       | `x`                                             |
| `backwardFiveSec`                   | 快退5秒                       | `X`                                             |
| `forwardFiveSec`                    | 快进5秒                       | `v`                                             |
| `forwardTenSec`                     | 快进10秒                      | `V`                                             |
| `downVolume`                        | 减小音量                      | `-`, `−`, `ー`                                |
| `upVolume`                          | 加大音量                      | `=`, `＝`                                     |
| `switchPlayMode`                    | 切换播放模式                  | `p`                                             |
| `intelligence`                      | 心动模式                      | `P`                                             |
| `clearSongCache`                    | 清除音乐缓存                  | `u`, `U`                                        |
| `logout`                            | 注销并退出                    | `w`, `W`                                        |
| `curPlaylist`                       | 显示当前播放列表              | `c`, `C`                                        |
| `openPlaybackPage`                  | 手动打开播放页                | `Ctrl+p`                                        |
| `appendSongsToNext`                 | 添加为下一曲播放              | `e`                                             |
| `appendSongsAfterCurPlaylist`       | 添加到播放列表末尾            | `E`                                             |
| `delSongFromCurPlaylist`            | 从播放列表删除选中歌曲        | `\`, `、`                                     |
| `likePlayingSong`                   | 喜欢播放中歌曲                | `,`, `，`                                     |
| `dislikePlayingSong`                | 取消喜欢播放中歌曲            | `.`, `。`                                     |
| `trashPlayingSong`                  | 标记播放中歌曲为不喜欢        | `t`                                             |
| `addPlayingSongToUserPlaylist`      | 将播放中歌曲加入歌单          | `` ` ``                                         |
| `removePlayingSongFromUserPlaylist` | 将播放歌曲从歌单中删除        | `~`, `～`                                     |
| `downloadPlayingSong`               | 下载播放中歌曲                | `d`                                             |
| `downloadPlayingSongLrc`            | 下载当前播放音乐歌词          | `Ctrl+l`                                        |
| `openAlbumOfPlayingSong`            | 播放中歌曲的所属专辑          | `a`                                             |
| `openArtistOfPlayingSong`           | 播放中歌曲的所属歌手          | `s`                                             |
| `openPlayingSongInWeb`              | 网页打开播放中歌曲            | `o`                                             |
| `simiSongsOfPlayingSong`            | 与播放中歌曲相似的歌曲        | `f`                                             |
| `likeSelectedSong`                  | 喜欢选中歌曲                  | `<`, `〈`, `＜`, `《`, `«`                 |
| `dislikeSelectedSong`               | 取消喜欢选中歌曲              | `>`, `〉`, `＞`, `》`, `»`                 |
| `trashSelectedSong`                 | 标记选中歌曲为不喜欢          | `T`                                             |
| `addSelectedSongToUserPlaylist`     | 将选中歌曲加入歌单            | `Tab`                                           |
| `removeSelectedSongFromUserPlaylist`  | 将选中歌曲从歌单中删除        | `Shift+Tab`                                     |
| `downloadSelectedSong`              | 下载选中歌曲                  | `D`                                             |
| `downloadSelectedSongLrc`           | 下载选中歌曲的歌词            |                                                 |
| `openAlbumOfSelectedSong`           | 选中歌曲的所属专辑            | `A`                                             |
| `openArtistOfSelectedSong`          | 选中歌曲的所属歌手            | `S`                                             |
| `openSelectedItemInWeb`             | 网页打开选中歌曲/专辑...      | `O`                                             |
| `collectSelectedPlaylist`           | 收藏选中歌单                  | `;`, `:`, `：`, `；`                        |
| `discollectSelectedPlaylist`        | 取消收藏选中歌单              | `'`, `"`                                        |
| `subscribeAlbumOfPlayingSong`       | 收藏播放中歌曲的专辑          | *(无)*                                          |
| `unsubscribeAlbumOfPlayingSong`     | 取消收藏播放中歌曲的专辑      | *(无)*                                          |
| `subscribeArtistOfPlayingSong`      | 收藏播放中歌曲的歌手          | *(无)*                                          |
| `unsubscribeArtistOfPlayingSong`    | 取消收藏播放中歌曲的歌手      | *(无)*                                          |
| `subscribeAlbumOfSelectedSong`      | 收藏选中歌曲的专辑            | *(无)*                                          |
| `unsubscribeAlbumOfSelectedSong`    | 取消收藏选中歌曲的专辑        | *(无)*                                          |
| `subscribeArtistOfSelectedSong`     | 收藏选中歌曲的歌手            | *(无)*                                          |
| `unsubscribeArtistOfSelectedSong`   | 取消收藏选中歌曲的歌手        | *(无)*                                          |
| `simiSongsOfSelectedSong`           | 与选中歌曲相似的歌曲          | `F`                                             |
| `actionOfSelected`                  | 对于选中项或当前播放的操作    | `m`                                          |
| `actionOfPlayingSong`               | 对于当前播放的操作            | `M`                                          |
| `switchTheme`                       | 切换主题样式                  | *(无，可通过右键菜单触发)*                      |
| `toggleSortOrder`                   | 切换排序顺序（电台/播客列表） | `|`                                          |

注意：
- 非字符快捷键大小写不敏感，如 `shift+tab` 等同 `Shift+Tab`，但 `a` 与 `A` 不同
- 多次绑定同一个键的行为是未定义的，以程序最后读取的为准
- [不可自定义操作](#不可自定义操作-内置) 不可自定义且其使用的键也不可用于自定义
- 与歌曲、歌单等存在关联的操作现已默认添加至 `actionOfSelected` 及 `actionOfPlayingSong`


示例配置：
```toml
[keybindings]
# 取消所有默认键绑定（须自定义键以确保正常使用）
useDefaultKeyBindings = false

# 应用内快捷键
[keybindings.app]
# 将“下一首”改为 Alt+N
next = "alt+n"

# 为“帮助”额外添加 Ctrl+H
help = ["?","ctrl+h"]

# 取消“心动模式”的默认 P 键
intelligence = ""

# 将“显示当前播放列表”改为 Ctrl+P
curPlaylist = "ctrl+p"
```

#### 全局快捷键

默认不设置任何全局快捷键，如果需要请在配置文件中的`global_hotkey`下进行配置，例如：

```toml
[keybindings.global]
# 格式：键=功能
"ctrl+shift+space" = "toggle"
```

> 因为Linux下开启全局快捷键需要安装比较多的依赖，可能你并不需要这个功能，所以Releases中的Linux二进制文件是不支持全局快捷键的
>
> 如果需要开启，请安装[依赖](https://github.com/go-vgo/robotgo#requirements)后手动进行编译:
>
> ```shell
> BUILD_TAGS=enable_global_hotkey make build
> ```

</details>
<details>
<summary>


### 鼠标支持
</summary>

完整的鼠标交互支持：

- **点击** - 选择菜单项、点击按钮
- **双击** - 快速进入子菜单或播放
- **滚轮** - 上下滚动列表
- **悬停** - 高亮显示可交互元素
- **右键菜单** - 上下文相关的操作菜单

**配置**：
```toml
[main]
enableMouseEvent = true  # 启用鼠标支持
```

详见 [鼠标支持说明](./docs/mouse_support.md)

</details>
<details>
<summary>

### 自定义分享模板
</summary>

分享文本的内容是完全可定制的，它由一套模板系统驱动（使用 [text/template](https://pkg.go.dev/text/template) ，支持条件判断等高级用法）。

#### 字段分组详解

| 字段分组   | 包含字段                                                                                                   |
| :--------- | :--------------------------------------------------------------------------------------------------------- |
| `Song`     | `SongId`: 歌曲ID <br> `SongName`: 歌曲名称 <br> `SongArtists`: 歌曲的艺术家名 <br> `SongUrl`: 歌曲链接     |
| `Album`    | `AlbumId`: 专辑ID <br> `AlbumName`: 专辑名称 <br> `AlbumUrl`: 专辑链接 <br> `AlbumArtists`: 专辑的艺术家名 |
| `Artist`   | `ArtistId`: 歌手ID <br> `ArtistName`: 歌手姓名 <br> `ArtistUrl`: 歌手链接                                  |
| `Playlist` | `PlaylistId`: 歌单ID <br> `PlaylistName`: 歌单名称 <br> `PlaylistUrl`: 歌单链接                            |
| `User`     | `UserID`: 用户ID <br> `UserName`: 用户昵称 <br> `UserUrl`: 用户链接                                        |
| `DjRadio`  | `DjRadioId`: 播客电台ID <br> `DjRadioName`: 播客电台名称 <br> `DjRadioUrl`: 播客电台链接                   |
| `Episode`  | `EpisodeId`: 播客节目ID <br> `EpisodeName`: 播客节目名称 <br> `EpisodeUrl`: 播客节目链接                   |

**注意：**
*   对于 `episode`（播客节目）类型，由于其本质也是一首“歌曲”，因此它同时拥有 `Episode`、`Song` 和 `Album` 的所有字段。其中 `EpisodeName` 和 `SongName` 的值是相同的。

#### 模板类型与可用字段
不同类型的分享项目，其可用的信息字段也不同。例如，分享一首“歌曲”时，您可以同时获取到“歌曲信息”和它所属的“专辑信息”；而分享一个“歌手”时，则只有“歌手信息”。
不支持自定义模板名

| 模板名称   | 说明                       | 可用字段分组                                  |
| :--------- | :------------------------- | :-------------------------------------------- |
| `song`     | 用于分享一首单曲。         | `Song`, `Album`                               |
| `album`    | 用于分享一张专辑。         | `Album`                                       |
| `artist`   | 用于分享一位歌手。         | `Artist`                                      |
| `playlist` | 用于分享一个歌单。         | `Playlist`, `User`                            |
| `user`     | 用于分享一位用户。         | `User`                                        |
| `djRadio`  | 用于分享一个播客电台。     | `DjRadio`, `User`                             |
| `episode`  | 用于分享播客中的一期节目。 | `Episode`, `DjRadio`, `User`, `Song`, `Album` |

#### 示例

```toml
[share]
song = "分享{{if .SongArtists}}{{.SongArtists}}的{{end}}单曲《{{.SongName}}》: {{.SongUrl}} (来自@网易云音乐)"
```

</details>

## 配置文件

配置文件路径为用户配置目录下的 `config.toml` 文件，详细可参见[配置示例](./utils/filex/embed/config.toml)。

> 用户配置目录路径：
>
> macOS：`$HOME/Library/Application Support/go-musicfox`
>
> Linux：`$XDG_CONFIG_HOME/go-musicfox` 或 `$HOME/.config/go-musicfox`
>
> Windows：`%AppData%\go-musicfox`
>
> 你可以通过设置 `MUSICFOX_ROOT` 环境变量来自定义用户配置的存储位置

## CHANGELOG

See [CHANGELOG.md](./CHANGELOG.md)

## 相关项目

1. [go-musicfox/bubbletea](https://github.com/go-musicfox/bubbletea)：基于 [bubbletea](https://github.com/charmbracelet/bubbletea) 进行部分定制
2. [go-musicfox/netease-music](https://github.com/go-musicfox/netease-music)：fork 自 [NeteaseCloudMusicApiWithGo](https://github.com/sirodeneko/NeteaseCloudMusicApiWithGo) ，在原项目的基础上去除 API 功能，只保留 service 和 util 作为一个独立的包，方便在其他 Go 项目中调用

## 感谢

感谢以下项目及其贡献者们（但不限于）：

* [bubbletea](https://github.com/charmbracelet/bubbletea)
* [beep](https://github.com/faiface/beep)
* [musicbox](https://github.com/darknessomi/musicbox)
* [NeteaseCloudMusicApi](https://github.com/Binaryify/NeteaseCloudMusicApi)
* [NeteaseCloudMusicApiWithGo](https://github.com/sirodeneko/NeteaseCloudMusicApiWithGo)
* [gcli](https://github.com/gookit/gcli)
* ...

<a href="https://www.star-history.com/?type=date&repos=go-musicfox%2Fgo-musicfox">
 <picture>
   <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/chart?repos=go-musicfox/go-musicfox&type=date&theme=dark&legend=top-left&sealed_token=ZAtixBzEM1DC7Qb_x7HYTNMRwdWVEMvfdIf1dn6luTNC7vpVblPHzXHcA96fQ-DGGqRQSaVqgSPOU6aV7F_yK2rPlNEqJXG6uvK488Wd9BtQHTDLfKt4_s3y3O1NUElqoMtH8IcJHj2oYLr_-jq6v7K3nx47Udzs4BDC9eSZHRBac-7pVqfi8dZdWrPL" />
   <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/chart?repos=go-musicfox/go-musicfox&type=date&legend=top-left&sealed_token=ZAtixBzEM1DC7Qb_x7HYTNMRwdWVEMvfdIf1dn6luTNC7vpVblPHzXHcA96fQ-DGGqRQSaVqgSPOU6aV7F_yK2rPlNEqJXG6uvK488Wd9BtQHTDLfKt4_s3y3O1NUElqoMtH8IcJHj2oYLr_-jq6v7K3nx47Udzs4BDC9eSZHRBac-7pVqfi8dZdWrPL" />
   <img alt="Star History Chart" src="https://api.star-history.com/chart?repos=go-musicfox/go-musicfox&type=date&legend=top-left&sealed_token=ZAtixBzEM1DC7Qb_x7HYTNMRwdWVEMvfdIf1dn6luTNC7vpVblPHzXHcA96fQ-DGGqRQSaVqgSPOU6aV7F_yK2rPlNEqJXG6uvK488Wd9BtQHTDLfKt4_s3y3O1NUElqoMtH8IcJHj2oYLr_-jq6v7K3nx47Udzs4BDC9eSZHRBac-7pVqfi8dZdWrPL" />
 </picture>
</a>
