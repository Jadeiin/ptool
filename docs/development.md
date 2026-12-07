# 代码布局

从仓库根目录运行 `go build .`。`ptool.go` 进入 `cmd`，由根命令装配 Cobra 命令树。`internal/app` 为单次运行或交互 shell 管理配置、连接池、客户端与站点实例。

- 新增命令时，在 `internal/cli` 下对应的功能包编写构造函数。父命令负责挂载其直属子命令，在构造函数内绑定参数和补全回调。
- 新增 BT 客户端时，在 `internal/client` 下实现适配器，并在 `internal/app` 注册构造函数。新增站点平台时，采用同样的方式实现 `internal/site` 的接口。使用现有平台的内置站点在 `internal/site/catalog` 添加模板。
- 刷流、辅种、CookieCloud、批量下载和发布的流程分别位于 `internal/brush`、`internal/xseed`、`internal/cookiecloud` 和 `internal/site/workflow`。种子文件操作在 `internal/torrent`。

项目级工具链由根目录的 `mise.toml` 管理，可执行 `mise install` 安装对应版本的 `go` 与 `goreleaser`。

```sh
go test ./...
go test -race ./...
goreleaser build --snapshot --clean
```
