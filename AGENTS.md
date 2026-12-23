# Go 测试

根目录、`third_party/ssh_config` 和 `third_party/trzsz-go` 是三个独立的 Go 模块。在根目录运行 `go test ./...` 不会覆盖后两个模块。提交前按 `.github/workflows/gotest.yml` 分别验证，从仓库根目录执行以下命令。

```sh
go test -count=1 ./...
(cd third_party/ssh_config && go test -count=1 ./...)
(cd third_party/trzsz-go && go test -count=1 ./...)
```

Linux CI 对三个模块都启用 `-race`。修改并发或资源清理逻辑时，在支持竞态检测的环境中加上 `-race`。推送后检查 GitHub Actions 的 Linux、macOS 和 Windows 测试结果，交叉编译只能验证编译是否通过。

## 文件关闭断言

在 `third_party/trzsz-go/trzsz` 的测试中，复用 `transfer_lifecycle_test.go` 中的 `requireFileClosed(t, file)`。它尝试读取一个字节并用 `require.ErrorIs` 检查 `os.ErrClosed`，可以区分已关闭的文件和仍打开的空文件。

不要用 `file.Stat()` 断言 `os.ErrClosed`。Windows 上的 `GetFileType` 可能返回无效句柄错误。保留对具体错误的检查，避免其他 I/O 错误让测试误通过。
