# tssh 官网

使用 Hugo 渲染的中文介绍页面。自包含模板，无外部主题、字体、npm 或 Go 模块依赖。

## 本地开发

安装 Hugo（CI 固定为 0.168.0），在仓库根目录运行：

```sh
hugo server --source website
```

访问命令输出的本地地址。生产构建：

```sh
./scripts/build.py website
```

输出到 `website/public/`，不提交构建产物。

## 内容与样式

- `hugo.toml`：站点地址、SEO 描述、项目链接。
- `data/features.yaml`：功能介绍。
- `assets/VERSION`：首页页脚版本，由仓库根目录的 `VERSION` 同步。
- `layouts/home.html`：首页结构与其他中文文案。
- `assets/css/main.css`：响应式样式，支持减少动态效果的系统设置。
- `assets/js/main.js`：截图和安装方式切换、命令复制。
- `static/screenshots/`：官网和仓库根目录 README 共用的终端截图，点击可查看原图。

主机列表、搜索和编辑截图来自运行示例配置的 tssh。上传和下载截图来自本机 SSH 会话中实际执行的 `trz` 和 `tsz`。更新截图时请使用独立的示例配置，避免包含私人主机、用户名和路径。网页本身不会发起 SSH 连接。

## GitHub Pages

工作流：`.github/workflows/pages.yml`。在仓库 **Settings → Pages → Build and deployment → Source** 选择 **GitHub Actions**。

推送网站、版本文件或相关构建脚本的变更到 `main` 后，自动构建并部署；也可在 Actions 中手动运行。PR 只验证构建，不部署。部署步骤使用 Pages 返回的 `base_url`，兼容项目子路径与自定义域名。

默认地址：https://tssh.babudiu.com/

部署只需要 GitHub 自动提供的 `GITHUB_TOKEN`，无需额外密钥。修改域名后，需同步 `hugo.toml` 中的 `baseURL` 以保持本地生产构建地址一致。
