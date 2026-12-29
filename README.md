## tssh: 支持主机管理与文件传输的 SSH 客户端

[![MIT License](https://img.shields.io/badge/license-MIT-green.svg?style=flat)](https://choosealicense.com/licenses/mit/)
[![GitHub Release](https://img.shields.io/github/v/release/trzsz/trzsz-ssh)](https://github.com/trzsz/trzsz-ssh/releases)
[![WebSite](https://img.shields.io/badge/WebSite-https%3A%2F%2Ftssh.babudiu.com-blue?style=flat)](https://tssh.babudiu.com/)
[![中文文档](https://img.shields.io/badge/%E4%B8%AD%E6%96%87%E6%96%87%E6%A1%A3-https%3A%2F%2Ftrzsz.github.io%2Fcn%2Ftssh-blue?style=flat)](https://trzsz.github.io/cn/tssh)

tssh 使用独立的 YAML 配置，支持常用 SSH 命令行选项、交互式主机管理和终端文件传输。

![tssh 登录界面，左侧选中 web01，右侧显示连接地址、用户和配置来源](website/static/screenshots/hosts.png)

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
- 本地构建脚本默认使用 `-trimpath -ldflags="-s -w"`，去除本机源码路径、符号表和调试信息。需要保留调试信息时，可运行 `go build -o dist/bin/tssh-debug .`。
- 根目录 `VERSION` 的变更推送到 `main` 后，GitHub Actions 会自动构建、创建 `v<版本>` 标签并发布到 GitHub Releases。也可以用 `./scripts/deploy.py` 手动推送发布标签，使用 `--dry-run` 预览。官网随 `main` 的相关变更由 GitHub Pages 部署。

### 源码结构

命令行从 [main.go](main.go) 进入 [tssh/main.go](tssh/main.go) 的 `TsshMain`。Go 程序也可以通过 [tssh/ssh.go](tssh/ssh.go) 的 `SshLogin` 建立连接。

| 功能 | 代码位置 |
| --- | --- |
| SSH 登录与会话 | `tssh/login_options.go` 解析目标和连接参数，`login.go` 建立连接，`session.go` 启动会话，`session_process.go` 管理子进程 |
| 配置 | `tssh/config_*.go` 定义字段、继承和命令行覆盖规则，[internal/configfile](internal/configfile) 负责 YAML 解码、保留注释的编辑和加锁写入 |
| 端口转发 | [internal/forward](internal/forward) 解析命令行、配置文件和编辑器共用的转发规则，`tssh/forward*.go` 负责建立转发 |
| 交互界面 | `tssh/prompt.go` 处理主机选择和搜索，`prompt_*editor.go` 处理编辑，`prompt_*view.go` 负责渲染 |
| 文件传输 | `tssh/trzsz.go` 接入独立的 [third_party/trzsz-go](third_party/trzsz-go) 模块 |

两个 Go 模块需要分别[运行测试](AGENTS.md#go-测试)。

### YAML 配置

运行 `tssh`，按 `n` 新增主机并按 `Ctrl+S` 保存。首次保存会创建 `~/.tssh/config.yaml`，Windows 路径为 `%USERPROFILE%\.tssh\config.yaml`。也可以手动创建以下文件，然后执行 `tssh web01`。

```yaml
version: 1
defaults:
  port: 22
  connect_timeout: 10
profiles:
  prod:
    user: deploy
    identity_files: [~/.ssh/id_ed25519]
hosts:
  - name: web01
    host: 192.0.2.11
    profile: prod
    tags: [生产, Web]
    session:
      log: true
```

- `tssh -F /path/to/config.yaml` 指定另一份 YAML。只读取新格式，不读取 `~/.ssh/config`、旧的 `~/.tssh/config`、`password` 和 `config.order.json`，也不会转换这些文件。
- `version: 1` 表示配置格式版本。字段名区分大小写。请使用空格缩进，省略无需填写的字段。未知字段、重复别名、无效模板和多文档 YAML 都会报错。共享配置请用 `profiles`，不支持 YAML 锚点和合并键。
- `hosts` 中的 `name` 是唯一别名，省略 `host` 时用别名作为连接地址。`tags` 用于搜索，`hidden: true` 隐藏列表项，仍可通过别名连接。`defaults` 也作用于直接输入的地址。
- 主机字段优先于 `profile` 引用的模板，模板优先于 `defaults`，最后使用内置默认值。`session` 和 `transfer` 逐字段覆盖，列表整体替换，可用 `[]` 清空。命令行仍可使用 `-p`、`-l`、`-J`、`-i` 和 `-o Key=Value`。单值参数优先，多值参数如额外私钥和转发规则会追加。
- `proxy_jump` 可以填写逗号分隔的多跳别名。同一层不能同时指定 `proxy_jump` 和 `proxy_command`。`forwards` 支持 `local`、`remote`、`dynamic`。路径含空格时直接作为一个 YAML 字符串填写。
- [完整配置示例](config.example.yaml) 包含主机、密码和交互答案的写法。示例地址需要替换成实际地址。

### ControlMaster 连接复用

在 macOS 或 Linux 上安装系统 `ssh`，并为需要复用的主机设置以下选项。将它们放在 `hosts` 的对应主机下，或者使用模板共享。

```yaml
control_master: auto
control_path: ~/.tssh/cm-%C
control_persist: 10m
compression: true
```

tssh 会把生效的连接选项写入临时 OpenSSH 配置，供系统 `ssh` 和跳板子进程读取。登录完成后清理临时文件。密码、口令命令和自动交互内容不会写入该文件。系统 `ssh` 独立处理主连接认证，需要自动应答时可配置 `ctrl_expect`。Windows 不支持连接复用。压缩仅适用于 OpenSSH 主连接。

### 登录界面

- 直接无参数运行 `tssh` 命令就会打开登录界面，或者有除目标机器外的其他参数也会打开登录界面。

- 如果目标机器参数是 `~/.tssh/config.yaml` 中别名的一部分，不能完全匹配某个别名，也会打开登录界面。

- 从主机列表发起前台连接时，界面中央会显示等待动画、主机别名和连接目标。弹窗中按 `Esc` 可取消连接并保留当前筛选和选中位置。主机指纹在弹窗中确认，输入密码等交互仍使用终端提示。登录失败时，按 `Esc` 或 `Enter` 关闭错误弹窗。

- 交互式 SSH 会话断开后会进入登录界面。从主机列表发起的连接会保留搜索筛选，光标停在刚才连接的主机上。按 `q` 退出登录界面。

- 登录界面默认使用简体中文，支持中文别名和分组标签搜索。宽屏并排显示主机列表与连接详情，列表显示主机名称和地址。窄屏自动切换为紧凑列表，按 `v` 可查看选中主机的详情。

  ![按 / 输入“生产”，筛选出 8 台匹配的主机，当前选中 api01](website/static/screenshots/search.png)

- 主机列表按配置顺序平铺，每台主机只显示一次；`tags` 标签用于搜索筛选。滚轮可浏览指针所在的列表、详情或帮助，也可在编辑表单中切换字段，在转发规则页中切换规则。鼠标点击不触发操作。

- 键盘操作适用于受支持系统上的 ANSI 终端；鼠标操作取决于终端的鼠标事件上报。旧 Windows 输入回退模式禁用鼠标捕获，保留键盘操作。构建验证范围、终端条件与实机验证步骤见 [TUI 兼容性评估](docs/tui-compatibility.md)。

- 在非搜索模式下，按 `n` 新增主机，按 `e` 编辑选中主机。表单支持别名、地址、用户、端口、分组标签、私钥、密码与密码命令、认证选项、跳板机与代理命令、代理与端口转发、超时与保活、主机密钥检查、压缩（仅 OpenSSH 主连接支持）、终端与远程命令，以及 trzsz、Zmodem、拖拽上传开关与上传命令（trz / rz）、剪贴板、终端日志和默认传输目录。

- 新建和编辑主机时，宽屏左侧显示分组，右侧显示当前组的配置项和当前值。窄屏在表头显示当前分组。按 `PgUp` / `PgDn` 切换分组。移动光标时，底部会显示当前字段的选项名和填写提示。改动过的字段用 `*` 标记，密码和密码命令不显示原值。

  ![编辑 web01 的基本连接设置，光标位于主机地址字段](website/static/screenshots/edit.png)

- 表单中用 `Tab` / `Shift+Tab` 或 `↑↓` 切换字段，`Enter` 移到下一项或打开登录应答、转发规则，`←→` / `Home` / `End` 移动输入光标，`Ctrl+U` 清空当前项，`Ctrl+S` 保存，`Esc` 放弃更改。私钥可用 `Ctrl+N` 添加一行或直接粘贴多行。含空格的路径直接填写，无需额外加引号。保存成功后清空筛选并选中已保存主机。

- 按 `e` 编辑或 `n` 新增主机，在「认证 → 登录应答」按 `Enter`，再按 **`F7 试登录`**。认证成功后自动返回配置界面，选择服务器发来的问题并设置回答。详见[试登录并配置应答](#试登录并配置应答)。

- 在新建或编辑表单中按 `F5` 跳到「端口转发」，选中本地转发、远程转发或 SOCKS 代理后按 `Enter`。先填入口的监听端口，按 `Tab` 或 `Enter` 填目标端口，再按需填写地址。监听地址留空沿用连接设置，目标地址留空使用 `localhost`。下方的「转发路径」随输入更新。比如远程转发填 `2222` 和 `8888`，访问 SSH 服务器的 `2222` 端口就会转到本机的 `localhost:8888`。本地转发方向相反，目标地址由 SSH 服务器访问。

- 规则页用 `Ctrl+N` 添加、`PgUp` / `PgDn` 切换规则。按 `Ctrl+D` 后在弹窗中确认删除。需要填写 Unix Socket 等配置时，可用 `Ctrl+R` 切换到 SSH 原文并粘贴规则值，每行一条。`Ctrl+S` 将规则应用到连接表单，回到连接表单后再按 `Ctrl+S` 写入配置文件。

- 所有 `yes / no` 字段均可按空格切换，主机密钥检查与终端分配按空格循环各自的可选值，也可以直接输入。字段留空时从当前生效的继承值或默认值开始切换；`Ctrl+U` 清空后恢复继承。普通文本、路径和命令字段中的空格正常输入。

- 主机列表连接、试登录和交互式命令行直连需要确认 SSH 主机密钥时，弹窗会显示主机、密钥类型和完整的 SHA256 指纹。首次连接时，核对指纹后选择“信任”。密钥变更时，请先向管理员核实新指纹，再选择“替换”来更新用户的 `known_hosts`。窗口太小时需放大后才能确认。`StrictHostKeyChecking yes` 和 `accept-new` 仍会拒绝密钥变更，全局主机密钥记录需手动维护。

- 编辑表单显示当前主机直接填写的字段，清空后会恢复继承。对于显式设为空字符串或空列表的字段，按 `Ctrl+U` 后保存即可恢复继承。可填写模板名来复用配置。保存时会重新排版 YAML，保留未编辑字段和注释。

- 多个 tssh 实例通过配置文件旁的空锁文件协调保存。默认锁文件为 `~/.tssh/.config.yaml.lock`，保存后会保留。遇到其他实例正在写入，或检测到配置已被修改时，tssh 会停止保存。请重新打开配置，核对最新内容后再编辑。

- 非搜索模式下，按 `Delete` 或 `F6` 删除选中主机。删除会移除当前主机及其保存的密码和交互答案，保留模板。

- 主机指纹、删除主机或规则、清除临时登录提示、导入优先于题号匹配的规则等确认弹窗均默认选中“取消”。按 `Tab` 或方向键切换，再按 `Enter` 执行所选操作。也可直接按 `y` 确认，按 `Esc` 或 `n` 取消。

- 已存密码不会回显，输入新密码会在当前主机下写入 `enc_password`。`Ctrl+U` 清除当前主机的 `password` 和 `enc_password`，密码命令或继承的密码仍可生效。

- 浏览主机时，按 `v` 切换左右面板，按 `a` 切换已配置项和全部配置。搜索时字母键用于输入，可用 `F2` 切换面板、`F3` 切换配置范围。

- 在首页用 `PageUp` / `PageDown` 调整主机顺序，直接保存到 YAML 的 `hosts` 列表。筛选后只交换相邻匹配主机，其他主机位置保持不变。搜索输入、详情和帮助中仍用于翻页。

- 连接详情默认只显示已配置项，标注来源为“配置”“模板”或“全局”。按 `a` 查看全部选项，包括内置默认值和未设置字段。敏感字段以掩码显示，浏览时不执行配置中的命令。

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
  | 登录提示  |                                 | F7           | 仅在登录应答页试登录或选择提示 |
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

- 默认关闭。在首页选中主机按 `e`，找到“扩展功能 → 保存终端日志”，按空格切换 `yes` / `no`，按 `Ctrl+S` 保存。也可直接填写 `yes` / `no`；清空字段后恢复模板或全局设置。

- 开启后自动创建 `~/.tssh/log/`，保存到 `主机别名-YYYY-MM-DD.log`，例如 `~/.tssh/log/开发环境-2026-10-21.log`。日期取连接开始时的本地日期，同一主机当天重复连接会追加写入；别名中的路径分隔符等不适合文件名的字符替换为 `_`。目录和新建日志文件权限分别为 `0700` 和 `0600`。

- 日志记录远程标准输出和标准错误，去掉 ANSI 颜色、终端标题等控制序列，统一使用换行符；不单独记录键盘输入，远程回显的命令会随输出保存。trzsz / Zmodem 开启时，记录传输过滤后的输出。日志是按输出顺序保存的文本，不还原 vim、top 等全屏程序的最终画面。日志创建或写入失败时提示并停止记录，SSH 会话继续运行。

- 在主机或模板中配置 `session: {log: true}`。单次连接也可使用 `tssh -o EnableSessionLog=yes dev`，临时关闭使用 `-o EnableSessionLog=no`。

### 支持 trzsz 上传和下载

- `trz / tsz` 功能默认开启。服务器需要安装 `trzsz`，本地只需要 `tssh`。

- 使用 `tssh` 登录服务器后，执行 `trz` **上传文件**。在弹出的文件选择框中选择本地文件，文件会上传到服务器当前目录。上传整个目录可用 `trz -d`。

  ![trz 接收 release.tar.gz，随后用 du 查看上传的文件大小](website/static/screenshots/upload.png)

- 执行 `tsz /path/to/file` **下载文件**，然后选择本地保存目录。下载多个文件可用 `tsz file1 file2`，下载整个目录可用 `tsz -d /path/to/directory`。

  ![运行 tsz app.log 后，日志已保存到本地 Downloads 目录](website/static/screenshots/download.png)

- `transfer.upload_path` 设置上传起始目录，`transfer.download_path` 设置自动保存目录。设置 `transfer.trzsz` 为 `false` 可以禁用，也可以在命令行中使用 `-o EnableTrzsz=no`。这里和下文的点号表示 YAML 嵌套层级，具体写法见 [示例](config.example.yaml)。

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

- 设置 `transfer.zmodem` 为 `false` 可禁用 `rz / sz`。设置 `transfer.drag_file` 为 `true` 启用拖拽，`transfer.upload_command` 可填 `rz` 或 `trz`。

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

### 终端保活

协议保活使用 `server_alive_interval` 和 `server_alive_count_max`。若需要自动输入字符，在主机中填写以下配置。

```yaml
session:
  terminal_keep_alive: true
  terminal_keep_alive_interval: 60
  terminal_keep_alive_chars: '\x20\b'
```

仅在本地终端且远程分配了 TTY 时生效。键盘输入会重新计时，传输和控制台打开期间暂停。自动输入会影响正在运行的程序，不会额外追加回车。示例发送空格后退格。

### 记住密码和交互答案

密码、私钥口令和交互答案直接写在 `config.yaml` 的对应主机下。建议用单引号包住密码，保留其中的空格、反斜杠和 `#`。

```yaml
version: 1
hosts:
  - name: work
    host: work.example.com
    user: deploy
    password: '请替换为实际密码'
    answers:
      - answer: 'yes'
      - question: 'code: '
        otp: my-otp-helper
```

在主机列表按 `e`，进入「认证 → 登录应答」并按 `Enter`。例如上面的配置可以这样填写。

1. 第一条保留「按题号」和「固定回答」，按两次 `Tab` 后输入 `yes`。
2. 按 `Ctrl+N` 新增规则，按空格切换到「提示原文」。按 `Tab` 输入 `code:` 和一个空格。界面用 `␠` 标出空格。
3. 按 `Tab`，用空格切换到「OTP 命令」，再按 `Tab` 输入 `my-otp-helper`。按 `Ctrl+S` 应用到主机表单，再按一次保存文件。按 `Esc` 放弃当前页的改动。

- `answers` 用于 SSH 键盘交互认证。优先精确匹配 `question`，包括首尾空格，再按从 1 开始的题号尝试。列表中每条规则都占一个位置。只想按题号回答第 2 题时，第 1 条选择「手动输入」（保存为 `{}`）。同一提示再次出现时需要手动回答。
- 可选固定回答（`answer`）、命令输出（`command`）、TOTP 动态码（`totp`，填写密钥）或 OTP 命令（`otp`，可用独立参数 `%q` 传入提示原文）。一条规则使用多种应答方式时，请在 YAML 中编辑该组合。
- 用 `PgUp` / `PgDn` 或滚轮切换规则，按 `Ctrl+D` 后在弹窗中确认删除。删除会使后续按题号匹配的规则提前。删除全部并应用会写入 `answers: []`，禁用本机自动应答。在主机表单的「登录应答」上按 `Ctrl+U` 则恢复继承。修改继承的规则会将整组复制到当前主机。
- 回答、密钥和命令在界面上用掩码显示，按 `Ctrl+U` 清空后可重新输入。编辑规则时不执行应答命令。**应答内容会以明文写入 YAML**，避免将真实凭据提交到版本库。

- 主机内的密码设置覆盖模板和全局配置。同一层依次尝试 `enc_password`、`password_command`、`password`。私钥口令对应 `enc_passphrase`、`passphrase_command` 和 `passphrase`。
- 命令取标准输出并去除首尾空白，支持 `%n` 别名、`%h` 地址、`%r` 用户、`%p` 端口和 `%%` 字面百分号。只加载可信配置。
- `tssh --enc-secret` 的编码可用程序内置密钥还原。在 Unix 上建议将 `~/.tssh` 权限设为 `0700`，`config.yaml` 权限设为 `0600`。避免将实际凭据提交到版本库。

#### 试登录并配置应答

只有在「登录应答」页发起试登录时，tssh 才会暂存目标主机发来的键盘交互问题。普通登录仍会使用已配置的应答规则，不记录问题。

1. 按 `e` 编辑或 `n` 新增主机，填写连接信息。在「认证 → 登录应答」按 `Enter`，再按 **`F7 试登录`**。试登录使用当前表单，包括未保存的修改。
2. 手动回答目标主机的键盘交互问题。认证成功后自动返回配置界面，不进入远程终端，也不执行登录后命令。
3. 用 `↑↓` 选择一行，按 `Enter` 导入提示原文或定位到已有规则。按空格选择应答方式，按 `Tab` 填写内容。再按 **`F7 选提示`** 可继续配置其他问题，无需重新登录。
4. 按 `Ctrl+S` 将规则应用到主机表单，再按一次写入配置文件。回到主机列表后，试登录的临时提示会清除。

在「试登录提示」页，按 `Esc` 返回当前规则草稿，按 `Ctrl+R` 重新试登录，按 `Ctrl+U` 后按 `y` 清除临时提示。只暂存服务器发来的问题，不记录你输入的回答。

修改登录目标后，如果同一提示标记为「原目标规则」，按 `Enter` 定位旧规则，按 `Ctrl+D` 和 `y` 删除，再按 `F7` 为新目标重新导入。

试登录使用前台原生 SSH，跳过目标主机的连接复用和已有键盘交互应答。跳板机、普通密码和公钥认证照常进行。若仅通过密码或公钥完成认证，就没有键盘交互问题可选。

例如 `code:␠` 末尾的 `␠` 表示一个空格，导入时会原样保留。相同问题合并显示，保留首次题号和出现次数。长提示可用 `PgUp` / `PgDn` 翻页。

已有相同原文时，按 `Enter` 会直接定位到已有规则。若只有题号匹配，在弹窗中确认后追加原文规则，原有题号保持不变。提示每次都会变化时，建议在「认证 → 登录应答」中手动按题号配置。

临时列表只保存在内存中，最多保留 16 个不同问题，每个最多 1024 字节。空提示、无效文本和含终端转义序列的提示会跳过。在问题选择页按 `Ctrl+U` 后按 `y` 可清除临时提示，已保存的规则不受影响。

### 自动交互

`expect` 在登录后按顺序匹配输出。系统 SSH 建立复用连接时使用 `ctrl_expect`。示例为主机下的字段。

```yaml
expect_timeout: 30
expect_sleep_ms: 100
expect:
  - pattern: '*$'
    send: 'pwd\r'
  - pattern: 'token:'
    otp: my-otp-helper
```

模式可以直接填写中文。`*` 匹配任意文本，`?` 匹配一个 Unicode 码点，例如 `操作?成` 能匹配 `操作完成`。分多次收到的 UTF-8 字符也能匹配。

`send` 支持 `\r` 回车、`\n` 换行、`\t` 制表符和 `\|` 暂停。推荐使用 YAML 单引号保留反斜杠。每步可选择 `send`、`otp` 或 `totp`，也可用 `cases` 数组配置匹配主提示前的可选应答，例如 `cases: ['y/n yes\r']`。`expect_pass_sleep` 可填 `no`、`each` 或 `enter`。主连接对应选项使用 `ctrl_` 前缀。

### Wayland 和剪贴板

`waypipe: true` 启用 Wayland 转发。可用 `waypipe_client_path`、`waypipe_server_path` 指定程序路径，用 `waypipe_client_option`、`waypipe_server_option` 指定参数。`session.osc52` 设为 `true` 时允许远程应用写入本地剪贴板。Linux 需要 `xclip` 或 `xsel`。

### SSH 控制台

- `tssh` 控制台是类似 OpenSSH escape sequences 的功能，计划提供更友好、更强大的 SSH 控制功能。目前已支持的功能有：

  - 发送转义字符 '~' ( ~ : 相当于输入 `~`，可作为控制台误触发后的补救措施 )。
  - 暂停当前 SSH 进程 ( ^Z : 相当于 `Ctrl + Z`，不是作用于远程服务器上的进程，而是作用于 `tssh` 自身 )。
  - 退出当前 SSH 会话 ( . : 相当于 Exit / Kill，当因为网络等原因导致 `tssh` 卡死时，可通过此功能退出 )。

- 上面 `(` 与 ``:` 之间的字符是快捷键，兼容 OpenSSH escape sequences，例如回车后 `~.` 可以快速退出当前 SSH 会话。

- `escape_char` 默认为 `'~'`。`console_escape_time` 控制按下回车后触发控制台的时间窗口，默认 1 秒，设为 0 禁用。

### 其他功能

- 关于修改终端标题，其实无需 `tssh` 就能实现，只要在服务器的 shell 配置文件中（如`~/.bashrc`）配置：

  ```sh
  # 设置固定的服务器标题
  PROMPT_COMMAND='echo -ne "\033]0;固定的服务器标题\007"'

  # 根据环境变量动态变化的标题
  PROMPT_COMMAND='echo -ne "\033]0;${USER}@${HOSTNAME}: ${PWD}\007"'
  ```

  - 如果在主机配置中设置了 `session.title` 为 `true`，则会在登录后自动设置终端标题，但是服务器上的 `PROMPT_COMMAND` 会覆盖 `tssh` 设置的标题。
  - 在 `tssh` 退出后不会重置为原来的标题，你需要在本地 shell 中设置 `PROMPT_COMMAND`，让它覆盖 `tssh` 设置的标题。

- 在主机中配置 `dns_srv_name: myhost.mydomain.com` 可使用 DNS SRV 查询 SSH 地址和端口。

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
