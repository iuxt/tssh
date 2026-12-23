## tssh: 高度兼容 OpenSSH 并提供丰富扩展功能的 SSH 客户端

[![MIT License](https://img.shields.io/badge/license-MIT-green.svg?style=flat)](https://choosealicense.com/licenses/mit/)
[![GitHub Release](https://img.shields.io/github/v/release/trzsz/trzsz-ssh)](https://github.com/trzsz/trzsz-ssh/releases)
[![WebSite](https://img.shields.io/badge/WebSite-https%3A%2F%2Fiuxt.github.io%2Ftssh-blue?style=flat)](https://iuxt.github.io/tssh/)
[![中文文档](https://img.shields.io/badge/%E4%B8%AD%E6%96%87%E6%96%87%E6%A1%A3-https%3A%2F%2Ftrzsz.github.io%2Fcn%2Ftssh-blue?style=flat)](https://trzsz.github.io/cn/tssh)

tssh 设计为 ssh 客户端的直接替代品，提供与 openssh 完全兼容的基础功能，同时实现其他有用的扩展功能。

### 为什么做

- 服务器太多，记不住所有别名，`tssh` 内置登录界面，支持搜索和选择服务器登录。

- `tssh` 登录服务器后，内置支持 trzsz ( trz / tsz ) 和 lrzsz zmodem ( rz / sz )，传文件无需另外新开窗口。

- 有些服务器不支持公钥登录，`tssh` 支持记住密码，支持自动交互，提升登录的效率。

### 安装方法

从源码构建需要 Go 1.25 或更高版本和 Python 3。

```sh
git clone --depth 1 https://github.com/iuxt/tssh.git
cd tssh
python3 scripts/build.py tssh
```

将生成的 `dist/bin/tssh`（Windows 下为 `dist/bin/tssh.exe`）放入 PATH 中的目录。

### 版本、构建与发布

仓库根目录的 `VERSION` 是唯一版本源。运行 `./scripts/version.py get` 查看版本，运行 `./scripts/version.py check` 校验客户端和官网的版本副本。通过 `bump-patch`、`bump-minor` 或 `bump-major` 升级并同步版本。直接编辑 `VERSION` 后，运行 `./scripts/version.py sync` 同步。版本格式为 `major.minor.patch`，每段为 0 到 65534 的整数。

- `./build.sh` 只构建 `tssh` 到 `~/OneDrive/bin/`。GitHub Actions 发布包仍包含 `tssh`、`trz` 和 `tsz`。
- `./scripts/build.py` 构建 `tssh`、`trz`、`tsz` 和 `trzsz` 到 `dist/bin/`；`./scripts/build.py website` 构建官网到 `website/public/`。使用 `all` 构建两者，使用 `--output` 指定输出目录。
- 根目录 `VERSION` 的变更推送到 `main` 后，GitHub Actions 会自动构建、创建 `v<版本>` 标签并发布到 GitHub Releases。也可以用 `./scripts/deploy.py` 手动推送发布标签，使用 `--dry-run` 预览。官网随 `main` 的相关变更由 GitHub Pages 部署。

### 登录界面

- 配置默认保存在 `~/.tssh/config` ( Windows 是 `C:\Users\xxx\.tssh\config`, `xxx` 换成用户名 )。可以直接在登录界面按 `n` 新增主机，首次保存会创建配置文件。

- 主配置默认统一读取 `~/.tssh/config`，不读取 `$XDG_CONFIG_HOME/tssh/tssh.conf`、`~/.config/tssh/tssh.conf` 或旧的 `~/.tssh.conf`。可使用 `tssh -F /path/to/config` 显式指定其他主配置文件。

- 关于如何配置 `~/.tssh/config`，请参考 [openssh](https://manpages.debian.org/bookworm/openssh-client/ssh_config.5.en.html)，或参考 tssh wiki [SSH基本配置](https://github.com/trzsz/trzsz-ssh/wiki/SSH%E5%9F%BA%E6%9C%AC%E9%85%8D%E7%BD%AE)。

- 直接无参数运行 `tssh` 命令就会打开登录界面，或者有除目标机器外的其他参数也会打开登录界面。

- 如果目标机器参数是 `~/.tssh/config` 中别名的一部分，不能完全匹配某个别名，也会打开登录界面。

- 从主机列表发起前台连接时，界面中央会显示等待动画、主机别名和连接目标。弹窗中按 `Esc` 可取消连接并保留当前筛选和选中位置。需要确认主机指纹、输入密码等交互时，会切换到终端提示。登录失败时，按 `Esc` 或 `Enter` 关闭错误弹窗。

- 交互式 SSH 会话断开后会进入登录界面。从主机列表发起的连接会保留搜索筛选，光标停在刚才连接的主机上。按 `q` 退出登录界面。

- 如果配置了 `HideHost yes`，或者别名中含有 `*` 或 `?` 通配符时，则不会显示在登录界面中。

- 登录界面默认使用简体中文，支持中文别名和分组标签搜索。宽屏并排显示主机列表与连接详情，列表显示主机名称和地址。窄屏自动切换为紧凑列表，按 `v` 可查看选中主机的详情。

- 主机列表按配置顺序平铺，每台主机只显示一次；`GroupLabels` 标签用于搜索筛选。滚轮可浏览指针所在的列表、详情或帮助，也可在编辑表单中切换字段，在转发规则页中切换规则。鼠标点击不触发操作。

- 键盘操作适用于受支持系统上的 ANSI 终端；鼠标操作取决于终端的鼠标事件上报。旧 Windows 输入回退模式禁用鼠标捕获，保留键盘操作。构建验证范围、终端条件与实机验证步骤见 [TUI 兼容性评估](docs/tui-compatibility.md)。

- 在非搜索模式下，按 `n` 新增主机，按 `e` 编辑选中主机。表单支持别名、地址、用户、端口、分组标签、私钥、密码与密码命令、认证选项、跳板机与代理命令、代理与端口转发、超时与保活、主机密钥检查、压缩（仅 OpenSSH 主连接支持）、终端与远程命令，以及 trzsz、Zmodem、拖拽上传开关与上传命令（trz / rz）、剪贴板、终端日志和默认传输目录。

- 新建和编辑主机时，宽屏左侧显示分组，右侧显示当前组的配置项和当前值。窄屏在表头显示当前分组。按 `PgUp` / `PgDn` 切换分组。移动光标时，底部会显示当前字段的 SSH 指令和填写提示。改动过的字段用 `*` 标记，密码和密码命令不显示原值。

- 表单中用 `Tab` / `Shift+Tab` 或 `↑↓` 切换字段，`Enter` 移到下一项或打开转发规则，`←→` / `Home` / `End` 移动输入光标，`Ctrl+U` 清空当前项，`Ctrl+S` 保存，`Esc` 放弃更改。私钥可用 `Ctrl+N` 添加一行或直接粘贴多行。路径与命令按 SSH 配置语法填写，含空格的路径使用双引号。保存成功后清空筛选并选中已保存主机。

- 在新建或编辑表单中按 `F5` 跳到「端口转发」，选中本地转发、远程转发或 SOCKS 代理后按 `Enter`。先填入口的监听端口，按 `Tab` 或 `Enter` 填目标端口，再按需填写地址。监听地址留空沿用连接设置，目标地址留空使用 `localhost`。下方的「转发路径」随输入更新。比如远程转发填 `2222` 和 `8888`，访问 SSH 服务器的 `2222` 端口就会转到本机的 `localhost:8888`。本地转发方向相反，目标地址由 SSH 服务器访问。

- 规则页用 `Ctrl+N` 添加、`Ctrl+D` 删除、`PgUp` / `PgDn` 切换规则。需要填写 Unix Socket 等配置时，可用 `Ctrl+R` 切换到 SSH 原文并粘贴规则值，每行一条。`Ctrl+S` 将规则应用到连接表单，回到连接表单后再按 `Ctrl+S` 写入配置文件。

- 所有 `yes / no` 字段均可按空格切换，主机密钥检查与终端分配按空格循环各自的可选值，也可以直接输入。字段留空时从当前生效的继承值或默认值开始切换；`Ctrl+U` 清空后恢复继承。普通文本、路径和命令字段中的空格正常输入。

- 连接时发现主机密钥变化，会显示警告和新指纹；输入 `yes` 或完整指纹后更新用户 `known_hosts` 中该主机的旧记录并继续连接，输入 `no` 则拒绝。`StrictHostKeyChecking yes` / `accept-new` 仍拒绝变更；全局主机密钥记录需手动维护。

- 编辑表单只填写当前 `Host` 块的配置，留空会继承其他匹配块或程序默认值。`Include` 中的主机直接保存到来源文件；共用 `Host a b` 的主机在修改时拆出选中别名，保留其他别名的配置。未编辑的指令、注释和 `Match` 块保持原样；文件在编辑期间被其他程序修改时，会提示重新打开表单。

- 非搜索模式下，按 `Delete` 或 `F6` 删除选中主机。确认弹窗显示别名和来源文件，默认选中“取消”；用 `Tab` / `←→` 切到“删除”后按 `Enter`，或按 `y` 确认，`Esc` / `n` 取消。删除会移除主配置及 `Include` 文件中该别名的所有显式定义，共用块保留其他别名和通配符配置。完成后刷新列表、保留筛选条件；弹窗期间文件被外部修改时会停止删除。此操作不可撤销。

- 已存密码不会回显，未修改时原样保留；输入新密码会写入 `encPassword`，`Ctrl+U` 清除当前 `Host` 块的 `Password` / `encPassword`。继承的密码、密码命令和 `~/.tssh/password` 中的配置仍然生效，扩展文件优先。`encPassword` 的保护范围见下文“记住密码”。

- 浏览主机时，按 `v` 切换左右面板，按 `a` 切换已配置项和全部配置。搜索时字母键用于输入，可用 `F2` 切换面板、`F3` 切换配置范围。

- 首页列表浏览时，按 `PageUp` / `PageDown` 将选中主机上移 / 下移一位，光标跟随主机，顺序自动保存到主配置路径加 `.order.json` 的文件（默认 `~/.tssh/config.order.json`），下次打开继续使用。筛选后只交换相邻匹配主机，其他主机位置保持不变。显示顺序独立保存，不改变 SSH 配置的匹配优先级。列表仍可用 `←/→` 翻页；搜索输入、详情和帮助中，`PageUp/PageDown` 仍用于翻页。

- 连接详情默认只列出当前主机已配置的项目（含 `Host *`、`Match`、`Include` 和扩展配置）。按 `a` 查看全部配置，包括程序默认值和未设置的字段；再按 `a` 返回已配置项。配置项标注“配置”“扩展配置”或“默认”；密码等敏感字段以掩码显示。配置中的命令和连接时才展开的 token 按原配置展示。

- 宽屏左侧用绿色高亮选中主机，右侧直接显示连接目标和配置详情。按 `v` 将焦点移到详情，左侧用 `✓` 保留当前主机位置。短配置按两列对齐，长路径和多值配置完整换行。用 `↑/↓` 滚动详情、`←/→` 或 `PageUp/PageDown` 翻页、`Home/End` 跳到首尾。按 `v` 或 `Esc` 返回列表。窄屏下按 `v` 切换列表与详情页。

- 顶部显示搜索或筛选条件，列表标题显示页码，底部显示当前位置、匹配主机数和当前可用操作。按 `?` 打开快捷键帮助，可用方向键和翻页键滚动，按 `?` 或 `Esc` 返回。

- 按 `/` 搜索，`Enter` 锁定当前筛选条件，再按一次 `Enter` 连接选中主机。更新或清空筛选时，若原先选中的主机仍符合条件，光标会留在该主机上。搜索时按 `Esc` 取消本次输入，按 `Ctrl+E` 清空全部筛选。

- `tssh` 支持以下快捷键和搜索功能。

  | 操作      | 全局快捷键                      | 非搜索快捷键 | 快捷键描述      |
  | --------- | ------------------------------- | ------------ | --------------- |
  | 切换面板  | F2                              | v V          | 切换左右操作区域 |
  | 全部配置  | F3                              | a A          | 切换已配置与全部（含默认值） |
  | 新增配置  |                                 | n N          | 打开新增主机表单 |
  | 编辑配置  |                                 | e E          | 编辑选中主机配置 |
  | 删除配置  |                                 | Delete F6    | 弹窗确认后删除选中主机 |
  | 上移主机  |                                 | PageUp       | 上移选中主机并保存顺序 |
  | 下移主机  |                                 | PageDown     | 下移选中主机并保存顺序 |
  | 确认连接   | Enter                           |              | 确认并登录      |
  | 退出界面 | Ctrl+C Ctrl+Q                   | q Q          | 取消并退出      |
  | 上一主机 | Ctrl+K Shift+Tab ↑              | k K          | 往上移光标      |
  | 下一主机 | Ctrl+J Tab ↓                    | j J          | 往下移光标      |
  | 向上翻页   | Ctrl+H Ctrl+U Ctrl+B ←          | h H u U b B  | 往上翻一页      |
  | 向下翻页 | Ctrl+L Ctrl+D Ctrl+F →          | l L d D f F  | 往下翻一页      |
  | 首个主机 | Home                            | g            | 跳到第一行      |
  | 末个主机  | End                             | G            | 跳到最尾行      |
  | 清空筛选 | Ctrl+E                          |              | 擦除搜索关键字  |
  | 切换搜索 | /                               |              | 切换搜索功能    |
  | 快捷键帮助  | ?                               |              | 切换帮助信息    |

### 保存终端日志

- 默认关闭。在首页选中主机按 `e`，找到“扩展功能 → 保存终端日志”，按空格切换 `yes` / `no`，按 `Ctrl+S` 保存。也可直接填写 `yes` / `no`；清空字段后继承其他匹配配置。

- 开启后自动创建 `~/.tssh/log/`，保存到 `主机别名-YYYY-MM-DD.log`，例如 `~/.tssh/log/开发环境-2026-10-21.log`。日期取连接开始时的本地日期，同一主机当天重复连接会追加写入；别名中的路径分隔符等不适合文件名的字符替换为 `_`。目录和新建日志文件权限分别为 `0700` 和 `0600`。

- 日志记录远程标准输出和标准错误，去掉 ANSI 颜色、终端标题等控制序列，统一使用换行符；不单独记录键盘输入，远程回显的命令会随输出保存。trzsz / Zmodem 开启时，记录传输过滤后的输出。日志是按输出顺序保存的文本，不还原 vim、top 等全屏程序的最终画面。日志创建或写入失败时提示并停止记录，SSH 会话继续运行。

- 可在 `~/.tssh/config` 或 `~/.tssh/password` 中配置，扩展文件优先。按主机启用示例：

  ```
  Host dev
    HostName dev.example.com
    EnableSessionLog yes
  ```

- 在 `Host *` 中设置可对所有主机启用。单次连接也可使用 `tssh -o EnableSessionLog=yes dev`，临时关闭使用 `tssh -o EnableSessionLog=no dev`。

### 支持 trzsz 上传和下载

- `trz / tsz` 功能默认开启。服务器需要安装 `trzsz`，本地只需要 `tssh`。

- 使用 `tssh` 登录服务器后，执行 `trz`，在弹出的文件选择框中选择本地文件，上传到服务器当前目录；执行 `tsz /path/to/file`，选择本地保存目录，下载服务器上的文件。多个文件可用 `tsz file1 file2`，目录可用 `trz -d` 上传或 `tsz -d /path/to/directory` 下载。

- 可在 `~/.tssh/config` 或 `~/.tssh/password` 中配置上传文件选择框的初始目录和下载保存目录。设置 `DefaultDownloadPath` 后，下载会直接保存到该目录。

  ```
  Host *
    EnableTrzsz yes
    DefaultUploadPath ~/Downloads
    DefaultDownloadPath ~/Downloads
  ```

- 设置 `EnableTrzsz No` 可禁用 `trz / tsz`，也可在命令行中使用 `-o EnableTrzsz=No`。

- 直接通过命令行下载时，需要使用 `-t` 分配终端：

  ```sh
  tssh -t xxx_server 'tsz /path/to/file1 /path/to/file2'
  ```

### 支持 lrzsz zmodem

- `rz / sz` 功能默认开启。

- 除了服务器，本地电脑也要安装 `lrzsz`，Windows 可以从 [lrzsz-win32](https://github.com/trzsz/lrzsz-win32/releases) 下载，解压并加到 `PATH` 环境变量中，也可以如下安装：

  ```
  scoop install lrzsz / choco install lrzsz / winget install lrzsz
  ```

- 在 `~/.tssh/config` 或 `~/.tssh/password` 中，配置 `EnableZmodem` 为 `No` 禁用 `rz / sz` 功能。

  ```
  Host no_zmodem
    # tssh 专有配置也可以放在 ~/.tssh/password 中
    EnableZmodem No
  ```

- 关于 `rz / sz` 进度条，己传大小和传输速度会有一点偏差，它的主要作用只是指示传输正在进行中。

- 可在命令行中使用 `sz` 直接下载文件到本地，如：

  ```sh
  tssh -t xxx_server 'sz /path/to/file1 /path/to/file2'
  ```

### 支持 scp sftp

- 使用了 `tssh` 记住密码的功能，登录时不用手工输入密码了，`scp` 和 `sftp` 也一样可以不用手工输入密码。

- 只要 `scp` 和 `sftp` 使用 `-S` 选项指定 `tssh`，或者配置个 alias 即可使用 `tssh` 提供的一些功能，如：

  ```sh
  sftp -S tssh xxx
  scp -S tssh xxx @xxx:/tmp/
  alias tscp='scp -S tssh'
  alias tsftp='sftp -S tssh'
  ```

### 分组标签

- 如果服务器数量很多，分组标签 `GroupLabels` 可以在按 `/` 搜索时，快速找到目标服务器。

- 按 `/` 输入分组标签后，`回车`可以锁定；再按 `/` 可以输入另一个分组标签，`回车`再次锁定。

- 按 `Ctrl + E` 可以清空当前搜索标签，搜索和浏览模式下均可使用。

- 支持在一个 `GroupLabels` 中以空格分隔，配置多个分组标签；支持配置多个 `GroupLabels`。

- 支持以通配符 \* 的形式，在多个 Host 节点配置分组标签，`tssh` 会将所有的标签汇总起来。

  ```
  # 以下 testAA 具有标签 group1 group2 label3 label4 group5
  Host test*
      GroupLabels group1 group2
      GroupLabels label3
  Host testAA
      GroupLabels label4 group5
  ```

### 终端保活

- 在首页选中主机按 `e`，在“连接行为”中找到“自动发送保活字符”，按空格切换开关；可填写“字符保活间隔”和“保活发送字符”，按 `Ctrl+S` 保存。清空字段后继承其他匹配配置或默认值。

- SSH 协议层保活继续使用 `ServerAliveInterval` 和 `ServerAliveCountMax`。如需通过自动输入字符防止终端会话空闲超时，可以单独开启 `EnableTerminalKeepAlive`（默认关闭）。

  ```
  Host my-server
      EnableTerminalKeepAlive Yes  # 自动发送字符开关
      TerminalKeepAliveInterval 60  # 无键盘输入多久后发送，单位秒，必须为正整数
      TerminalKeepAliveChars \x20   # 默认空格；也可配置 \x20\b（空格后退格）
  ```

- 可配置在 `~/.tssh/config` 或 `~/.tssh/password` 中，也支持命令行 `tssh -o EnableTerminalKeepAlive=Yes my-server`。字符支持 `\xNN`、`\r`、`\n`、`\t`、`\b`、`\\` 等转义；不会额外追加回车。非法间隔或转义会产生警告并禁用本次字符保活。
- 仅在本地终端且远程分配了 TTY 的会话中生效。键盘输入会重新计时；文件传输和 SSH 控制台打开期间暂停，会话结束后停止。自动字符相当于实际键盘输入，可能出现在命令行或影响正在运行的程序，请按主机需要开启。

### 自动交互

- 支持类似 `expect` 的自动交互功能，在登录服务器之后，自动匹配服务器的输出，然后自动输入。

  ```
  Host auto
      ExpectCount 2  # 配置自动交互的次数，默认是 0 即无自动交互
      ExpectTimeout 30  # 配置自动交互的超时时间（单位：秒），默认是 30 秒
      ExpectPattern1 *assword  # 配置第一个自动交互的匹配表达式
      ExpectSendText1 123456\r  # 配置第一个自动输入（明文），需要指定 \r 才会发送回车
      ExpectPattern2 hostname*$  # 配置第二个自动交互的匹配表达式
      ExpectSendText2 echo tssh expect\r  # 配置第二个自动输入（明文），需要指定 \r 才会发送回车
  ```

- 在每个 `ExpectPattern?` 匹配之前，如果遇到可选的匹配则自动输入，用法如下：

  ```
  Host case
      ExpectCount 1  # 配置自动交互的次数，默认是 0 即无自动交互
      ExpectPattern1 hostname*$  # 配置第一个自动交互的匹配表达式
      ExpectSendText1 ssh xxx\r  # 配置第一个自动输入
      ExpectCaseSendText1 yes/no y\r  # 在 ExpectPattern1 匹配之前，若遇到 yes/no 则发送 y 并回车
      ExpectCaseSendText1 y/n yes\r   # 在 ExpectPattern1 匹配之前，若遇到 y/n 则发送 yes 并回车
  ```

- 在匹配到指定输出时，自动生成 `totp` 2FA 双因子验证码，然后自动输入，用法如下：

  ```
  Host totp
      ExpectCount 1  # 配置自动交互的次数，默认是 0 即无自动交互
      ExpectPattern1 token:  # 配置第一个自动交互的匹配表达式
      ExpectSendTotp1 xxxxx  # 配置 totp 的 secret（明文），一般可通过扫二维码获得
  ```

- 在匹配到指定输出时，执行指定的命令获取动态密码，然后自动输入，用法如下：

  ```
  Host otp
      ExpectCount 1  # 配置自动交互的次数，默认是 0 即无自动交互
      ExpectPattern1 token:  # 配置第一个自动交互的匹配表达式
      ExpectSendOtp1 oathtool --totp -b xxxxx  # 配置获取动态密码的命令（明文）
  ```

- 可能有些服务器不支持连着发送数据，如输入 `1\r`，要求在 `1` 之后有一点延迟，然后再 `\r` 回车，则可以用 `\|` 间开。

  ```
  Host sleep
      ExpectCount 2  # 配置自动交互的次数，默认是 0 即无自动交互
      ExpectSleepMS 100  # 当要间开输入时，sleep 的毫秒数，默认 100ms
      ExpectPattern1 x>  # 配置第一个自动交互的匹配表达式
      ExpectSendText1 1\|\r  # 配置第一个自动输入，在发送 1 之后，先 sleep 100ms，再发送 \r 回车
      ExpectPattern2 y>  # 配置第二个自动交互的匹配表达式
      ExpectSendText2 \|1\|\|\r  # 先 sleep 100ms，然后发送 1，再 sleep 200ms，最后发送 \r 回车
  ```

- 有些服务器连密码也不支持连着发送，则需要配置 `ExpectPassSleep`，默认为 `no`，可配置为 `each` 或 `enter`：

  - 配置 `ExpectPassSleep each` 则每输入一个字符就 sleep 一小段时间，默认 100 毫秒，可配置 `ExpectSleepMS` 进行调整。
  - 配置 `ExpectPassSleep enter` 则只是在发送 `\r` 回车之前 sleep 一小段时间，默认 100 毫秒，可配置 `ExpectSleepMS` 进行调整。

- 配置 `ExpectPattern2` 时，可先手动登录，选取第二次提示中稳定的一段文字作为匹配模式。`tssh --debug` 会记录匹配结果和捕获字节数，省略收发的原文。

### 记住密码

- 推荐使用公钥认证登录，可参考 openssh 的文档，或者参考 tssh wiki [公钥认证登录](https://github.com/trzsz/trzsz-ssh/wiki/%E5%85%AC%E9%92%A5%E8%AE%A4%E8%AF%81%E7%99%BB%E5%BD%95)。

- 如果只能使用密码登录，建议至少设置一下配置文件的权限，如：

  ```sh
  chmod 700 ~/.ssh && chmod 600 ~/.ssh/password ~/.ssh/config
  ```

- 下面配置 `test1` 和 `test2` 的密码是 `123456`，其他以 `test` 开头的密码是 `111111`：

  ```
  # tssh 专有配置也可以放在 ~/.tssh/password 中
  Host test1 test2
      Password 123456

  # ~/.ssh/config 和 ~/.ssh/password 是支持通配符的，tssh 会使用第一个匹配到的值。
  # 这里希望 test2 使用区别于其他 test* 的密码，所以将 test* 放在了 test2 的后面。

  Host test*
      Password 111111
  ```

- 密码包含 `#` 等特殊字符时，可以运行 `tssh --enc-secret`，在隐藏输入的提示中输入密码，得到每次都不同的密文。将输出配置为 `encPassword`，tssh 登录时会自动解密。下面的示例密文解密后是 ``example\_52;with@'#symbols``：

  ```
  Host special-password
      encPassword 50431eb14e84bac5ca60885455034e6869e1235ea71d32a5cf067804ffc5039cc6aae926eb784a492c9ddef92ab8e68a638fe32dd7cf
  ```

  `encPassword` 使用兼容旧版本的 AES-GCM 格式，但解密密钥内置在 tssh 中，本质上只能避免明文直接暴露，不能替代密码管理器或文件权限保护。如果同时配置，读取优先级为 `encPassword`、`PasswordCommand`、`Password`；无效的 `encPassword` 会产生警告并回退。

- 如果记住密码后还是要求输入密码，可能是需要[记住答案](#%E8%AE%B0%E4%BD%8F%E7%AD%94%E6%A1%88)，可配置 `QuestionAnswer1` 试试：

  ```
  Host test1
      QuestionAnswer1 123456
  ```

- 如果启用了 `ControlMaster` 多路复用，或者是在旧版本 `Warp` 终端，需要使用前面 `自动交互` 的方式实现记住密码的效果。配置方式请参考前面 `自动交互`，加上 `Ctrl` 前缀即可，如：

  ```
  Host ctrl
      CtrlExpectCount 1  # 配置自动交互的次数，一般只要输入一次密码
      CtrlExpectPattern1 *assword    # 配置密码提示语的匹配表达式
      CtrlExpectSendText1 123456\r  # 配置明文密码并发送回车
  ```

- 支持记住私钥的`Passphrase`（ 推荐使用 `ssh-agent` ）。支持与 `IdentityFile` 一起配置, 支持使用私钥文件名代替 Host 别名设置通用密钥的 `Passphrase`。举例：

  ```
  # IdentityFile 和 Passphrase 一起配置
  Host test1
      IdentityFile /path/to/id_rsa
      Passphrase 123456

  # 在 ~/.ssh/config 中配置通用私钥 ~/.ssh/id_ed25519 对应的 Passphrase
  # 可以加上通配符 * 以避免 tssh 搜索和选择时，文件名出现在服务器列表中。
  Host id_ed25519*
      Passphrase 111111

  # 在 ~/.ssh/password 中配置则不需要通配符*，也不会出现在服务器列表中。
  Host id_rsa
      Passphrase 111111
  ```

- `记住密码`之后还提示输入密码？可能服务器的认证方式是 `keyboard interactive`，请参考下文`记住答案`。

### 外部密码管理器

- 对于任何密钥配置项（如 `Password`、`Passphrase`、`QuestionAnswer1`、`TotpSecret1`），可以在配置项名称后加 `Command` 后缀，通过外部命令在运行时获取密钥。命令的标准输出（去除首尾空白）将作为密钥值。

- 命令中支持以下 token，执行前会自动展开：

  | Token | 展开为 |
  | ----- | ------ |
  | `%n`  | Host 别名（ssh config 中的 `Host` 值） |
  | `%h`  | 远程主机名（`HostName`） |
  | `%r`  | 远程用户名（`User`） |
  | `%p`  | 远程端口（`Port`） |
  | `%%`  | 字面量 `%` |

- 优先级：`enc{Key}`（加密）> `{Key}Command`（外部命令）> `{Key}`（明文）。

- 各种密码管理器配置示例：

  ```
  # gopass (https://github.com/gopass-io/gopass)
  Host server1
      PasswordCommand gopass show -o ssh/%n
      PassphraseCommand gopass show -o ssh/%n/passphrase

  # pass (https://www.passwordstore.org)
  Host server2
      PasswordCommand pass show ssh/%n

  # 1Password CLI
  Host server3
      PasswordCommand op read "op://Vault/ssh-%n/password"

  # macOS 钥匙串
  Host server4
      PasswordCommand security find-generic-password -a %r -s %n -w

  # Bitwarden CLI
  Host server5
      PasswordCommand bw get password ssh-%n

  # HashiCorp Vault
  Host server6
      PasswordCommand vault kv get -field=password secret/ssh/%n

  # 为所有主机使用统一命令
  Host *
      PasswordCommand gopass show -o ssh/%n
  ```

### 记住答案

- 除了私钥和密码，还有一种登录方式，英文叫 keyboard interactive ，是服务器返回一些问题，客户端提供正确的答案就能登录，很多自定义的一次性密码就是利用这种方式实现的。

- 对于只有一个问题，且答案（密码）固定不变的，只要配置 `QuestionAnswer1` 即可。对于有多个问题的，可以按问题的序号进行配置，也可以按问题的 hex 编码进行配置。

- 使用 `tssh --debug` 登录，会输出问题的 hex 编码，从而知道该如何使用 hex 编码进行配置。配置举例：

  ```
  # tssh 专有配置也可以放在 ~/.tssh/password 中
  Host test1
      QuestionAnswer1 答案一
  Host test2
      QuestionAnswer1 答案一
      QuestionAnswer2 答案二
      QuestionAnswer3 答案三
  Host test3
      6e616d653a20 my_name  # 其中 `6e616d653a20` 是问题 `name: ` 的 hex 编码
      636f64653a20 my_code  # 其中 `636f64653a20` 是问题 `code: ` 的 hex 编码, `my_code` 是明文答案
  ```

- 对于 `totp` 2FA 双因子验证码，则可以如下配置（同样支持按序号或 hex 编码进行配置）：

  ```
  Host totp
      TotpSecret1 xxxxx  # 按序号配置 totp 的 secret（明文），一般可通过扫二维码获得
      totp636f64653a20 xxxxx  # 按 `code: ` 的 hex 编码 `636f64653a20` 配置 totp 的 secret（明文）
  ```

- 对于可以通过命令行获取到的动态密码，则可以如下配置（同样支持按序号或 hex 编码进行配置）：

  ```
  Host otp
      OtpCommand1 oathtool --totp -b xxxxx  # 按序号配置获取动态密码的命令
      otp636f64653a20 oathtool --totp -b xxxxx  # 按 `code: ` 的 hex 编码 `636f64653a20` 配置获取动态密码的命令
  ```

- 可以自己实现获取动态密码的程序，指定 `%q` 参数可以得到问题内容，将动态密码输出到 stdout 并正常退出即可。为保护认证信息，即使启用 `--debug`，tssh 也会省略认证命令的参数和标准错误输出。配置举例（序号代表第几个问题，一般只有一个问题，只需配置 `OtpCommand1` 即可）：

  ```
  Host custom_otp_command
      OtpCommand1 /path/to/your_own_program %q
      OtpCommand2 python C:\your_python_code.py %q
  ```

- 如果启用了 `ControlMaster` 多路复用，或者是在旧版本 `Warp` 终端，请参考前面 `自动交互` 加 `Ctrl` 前缀来实现。

  ```
  Host ctrl_totp
      CtrlExpectCount 1  # 配置自动交互的次数
      CtrlExpectPattern1 code:  # 配置密码提示语的匹配表达式（这里以 2FA 验证码举例）
      CtrlExpectSendTotp1 xxxxx  # 配置 totp 的 secret（明文），一般可通过扫二维码获得

  Host ctrl_otp
      CtrlExpectCount 1  # 配置自动交互的次数
      CtrlExpectPattern1 token:  # 配置密码提示语的匹配表达式（这里以动态密码举例）
      CtrlExpectSendOtp1 oathtool --totp -b xxxxx  # 配置获取动态密码的命令（明文）
  ```

### 配置注释

- `tssh` 配置中的注释基本与 `openssh` 一致，详见下表：

  | 注释                  | openssh |  tssh  |
  | :-------------------- | :-----: | :----: |
  | `#` 开头的配置行      | 是注释  | 是注释 |
  | `Key Value # Comment` | 看情况  | 是注释 |
  | `Key=Value # Comment` | 看情况  | 非注释 |

- `#` 开头的配置行，`openssh` 和 `tssh` 都会认为是注释。
- `Key Value # Comment` 配置（没有 `=` 号），`openssh` 有些情况认为 `#` 后的内容是注释，有些情况认为不是注释；`tssh` 一律认为 `#` 后的内容是注释。
- `Key=Value # Comment` 配置（有 `=` 号），`openssh` 有些情况认为 `#` 后的内容是注释，有些情况认为不是注释；`tssh` 一律认为 `#` 后的内容不是注释。

### Wayland 集成

- 在 `~/.tssh/config` 或 `~/.tssh/password` 中，配置 `EnableWaypipe` 为 `Yes` 启用 Wayland (waypipe) 集成功能。

  ```
  Host xxx
    # tssh 专有配置也可以放在 ~/.tssh/password 中
    EnableWaypipe Yes
  ```

- 启用 Wayland (waypipe) 集成功能后，无需再显式使用 waypipe 程序，tssh 将在后台自动运行 waypipe 程序。

- 如果客户端 waypipe 程序在 PATH 路径下找不到，可以通过 `WaypipeClientPath` 配置指定 waypipe 程序的路径。

- 如果服务端 waypipe 程序在 PATH 路径下找不到，可以通过 `WaypipeServerPath` 配置指定 waypipe 程序的路径。

- 可以根据需要，通过 `WaypipeClientOption` 和 `WaypipeServerOption` 配置指定 waypipe 程序的一些参数，注意不要指定 `-s`、`--socket`、`--login-shell`、`--display`、`client`、`server` 这些参数，配置举例：

  ```
  Host xxx
    EnableWaypipe Yes
    WaypipeClientPath /usr/bin/waypipe
    WaypipeServerPath /usr/bin/waypipe
    WaypipeClientOption -c lz4
    WaypipeServerOption -c lz4
  ```

### 剪贴板集成

- 在 `~/.tssh/config` 或 `~/.tssh/password` 中，配置 `EnableOSC52` 为 `Yes` 启用剪贴板集成功能。

  ```
  Host *
    # tssh 专有配置也可以放在 ~/.tssh/password 中
    EnableOSC52 Yes
  ```

- 启用剪贴板集成功能后，支持远程服务器通过 OSC52 序列写入本地剪贴板。

- 在 Linux 系统，剪贴板集成功能需要安装 `xclip` 或 `xsel` 命令。

### SSH 控制台

- `tssh` 控制台是类似 OpenSSH escape sequences 的功能，计划提供更友好、更强大的 SSH 控制功能。目前已支持的功能有：

  - 发送转义字符 '~' ( ~ : 相当于输入 `~`，可作为控制台误触发后的补救措施 )。
  - 暂停当前 SSH 进程 ( ^Z : 相当于 `Ctrl + Z`，不是作用于远程服务器上的进程，而是作用于 `tssh` 自身 )。
  - 退出当前 SSH 会话 ( . : 相当于 Exit / Kill，当因为网络等原因导致 `tssh` 卡死时，可通过此功能退出 )。

- 上面 `(` 与 ``:` 之间的字符是快捷键，兼容 OpenSSH escape sequences，例如回车后 `~.` 可以快速退出当前 SSH 会话。

- 可通过 `EscapeChar` 选项配置进入 SSH 控制台的转义字符（ 默认是 `~` ），只支持一个字符，或者 ^ 带一个字母，并且不能与其他快捷键冲突。

- 可通过 `ConsoleEscapeTime` 选项配置按下 `回车` 键后多少秒内按下 `~` 键即进入 SSH 控制台，默认值是 `1` 秒，可以配置为 `0` 禁用控制台功能：

  ```
  Host xxx
    EscapeChar ~
    ConsoleEscapeTime 1
  ```

### 其他功能

- 关于修改终端标题，其实无需 `tssh` 就能实现，只要在服务器的 shell 配置文件中（如`~/.bashrc`）配置：

  ```sh
  # 设置固定的服务器标题
  PROMPT_COMMAND='echo -ne "\033]0;固定的服务器标题\007"'

  # 根据环境变量动态变化的标题
  PROMPT_COMMAND='echo -ne "\033]0;${USER}@${HOSTNAME}: ${PWD}\007"'
  ```

  - 如果在主机配置中设置了 `SetTerminalTitle Yes`，则会在登录后自动设置终端标题，但是服务器上的 `PROMPT_COMMAND` 会覆盖 `tssh` 设置的标题。
  - 在 `tssh` 退出后不会重置为原来的标题，你需要在本地 shell 中设置 `PROMPT_COMMAND`，让它覆盖 `tssh` 设置的标题。

- 支持 DNS SRV，假设你家里有多台主机，但你只有一个公网 IP，你可以像下面这样设置 SRV 记录，并在 `~/.ssh/config` 中类似配置：

  ```sh
  $ dig +short _ssh._tcp.myhost.mydomain.com SRV
  1 1 22029 gateway.mydomain.com.
  ```

  ```
  Host xxx
    DnsSrvName myhost.mydomain.com
  ```

### 故障排除

- 在旧版本 Warp 终端，分块 Blocks 的功能需要将 `tssh` 重命名为 `ssh`，推荐建个软链接（ 对更新友好 ）：

  ```
  sudo ln -sv $(which tssh) /usr/local/bin/ssh
  ```

  - 软链后，`ssh -V` 应输出 `tssh` 加版本号，如果不是，说明软链不成功，或者在 `PATH` 中 `openssh` 的优先级更高，你要软链到另一个地方或者调整 `PATH` 的优先级。

  - 为了让 `tssh` 搜索登录也支持分块 Blocks 功能，需要在 `~/.bash_profile` ( bash ) 或 `~/.zshrc` ( zsh ) 中建一个 `tssh` 函数：

    ```sh
    tssh() {
        if [ $# -eq 0 ]; then
            ssh FAKE_DEST_IN_WARP
        else
            ssh "$@"
        fi
    }
    ```

- 如果你在使用 Windows7 或者旧版本的 Windows10 等，遇到 `enable virtual terminal failed` 的错误。

  - 可以尝试在 [Cygwin](https://www.cygwin.com/)、[MSYS2](https://www.msys2.org/) 或 [Git Bash](https://www.atlassian.com/git/tutorials/git-bash) 内使用 `tssh`。

  - 从 `v0.1.21` 起，默认的 Windows 版本不再支持 Windows7，需要在 [Releases](https://github.com/trzsz/trzsz-ssh/releases) 中下载带有 `win7` 关键字的版本来使用。

- 如果在 `~/.ssh/config` 中配置了 `tssh` 特有的配置项后，标准 `ssh` 报错 `Bad configuration option`。

  - 请将 tssh 专有配置移动到 `~/.tssh/config` 或 `~/.tssh/password` 中。配置项直接使用 `Key Value` 格式书写。
