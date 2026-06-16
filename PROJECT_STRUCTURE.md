# 项目结构说明

这个后端是一个最小 WordPress 部署平台，当前通过 `kubectl`、`helm` 和 `minikube` 命令管理 Kubernetes 里的博客实例。

## 目录结构

```text
wordpress-platform/
  main.go
  go.mod
  go.sum
  config.yaml
  PROJECT_STRUCTURE.md
  web/
    index.html
  generated/
    *-values.yaml
  backups/
    *.sql.gz
  internal/
    api/
      router.go
    config/
      config.go
    service/
      access.go
      blog.go
      command.go
      database.go
      errors.go
      runtime.go
      types.go
```

## 启动入口

`main.go`

程序入口，只做三件事：

1. 设置本地时区。
2. 读取配置。
3. 创建 Gin Router 并监听端口。

如果要改启动方式、监听地址、初始化顺序，优先看这里。

## 配置层

`internal/config/config.go`

负责读取页面设置和环境变量。

页面里的“平台设置”会保存到项目根目录的 `config.yaml`：

```yaml
accessMode: minikube
baseDomain: ""
urlScheme: http
ingressClassName: ""
nodeIp: ""
portForwardHost: ""
portForwardBindAddress: "0.0.0.0"
portForwardStartPort: 18080
```

环境变量优先级更高，适合部署到服务器或容器时覆盖页面设置：

- `HOST`：默认 `0.0.0.0`
- `PORT`：默认 `8080`
- `ACCESS_MODE`：访问模式，默认 `minikube`
- `BASE_DOMAIN`：Ingress 模式下的根域名，例如 `blog.example.com`
- `URL_SCHEME`：返回 URL 的协议，默认 `http`
- `INGRESS_CLASS_NAME`：可选，Ingress Controller 的 class
- `NODE_IP`：可选，NodePort 模式下手动指定节点 IP
- `PORT_FORWARD_HOST`：可选，minikube 局域网转发模式返回给浏览器的主机/IP
- `PORT_FORWARD_BIND_ADDRESS`：可选，`kubectl port-forward` 绑定地址，默认 `0.0.0.0`
- `PORT_FORWARD_START_PORT`：可选，端口转发起始端口，默认 `18080`

默认监听 `0.0.0.0` 是为了让 `127.0.0.1` 可以访问，避免只绑定 IPv6 `[::1]`。

## API 层

`internal/api/router.go`

负责 HTTP 路由和 JSON 返回，不直接写 Kubernetes 业务逻辑。

当前接口：

```text
GET    /
GET    /healthz
GET    /settings
PUT    /settings
POST   /blogs
GET    /blogs
GET    /blogs/:blogId/status
DELETE /blogs/:blogId
POST   /blogs/:blogId/start
POST   /blogs/:blogId/database/export
POST   /blogs/:blogId/database/import
POST   /blogs/:blogId/database/import/upload
POST   /blogs/:blogId/backup/export
POST   /blogs/:blogId/backup/import
POST   /blogs/:blogId/backup/import/upload
GET    /backups/:fileName
```

如果要新增接口，通常在这里加路由和 handler，然后调用 `internal/service`。

## 业务层

`internal/service/blog.go`

负责博客生命周期：

- 创建博客
- 查询博客列表
- 查询博客状态
- 停止博客
- 恢复博客
- 删除博客
- 校验 `blogId`
- 生成 Helm values 文件

`internal/service/database.go`

负责本地数据库备份和恢复：

- 从源博客 MariaDB 导出 `wordpress` 数据库为 `.sql.gz`
- 把 `.sql.gz` 保存到本地 `backups/`
- 通过 `GET /backups/:fileName` 下载备份
- 把本地 `.sql.gz` 导入目标博客 MariaDB
- 上传本地 `.sql.gz` 文件并导入目标博客 MariaDB
- 导入后更新目标博客的 `siteurl` 和 `home`

当前只处理数据库数据，包括文章、页面、评论、用户和站点配置。图片、主题、插件这些 WordPress 文件数据不在这一阶段处理。

`internal/service/full_backup.go`

负责更接近实际使用的整站备份包：

- 导出数据库 `database.sql.gz`
- 导出图片/附件目录 `wp-content/uploads` 为 `uploads.tar.gz`
- 生成 `manifest.json`
- 打包成单个 `*.wpbackup.tar.gz`
- 上传或导入这个整站备份包

网页控制台默认使用整站备份包，因为它能恢复文章文字和图片附件。

命名约定：

```text
blogId      = plus-blog
namespace   = blog-plus-blog
releaseName = wordpress-plus-blog
```

当前没有数据库，所以 `GET /blogs` 会把所有 `blog-` 开头的 namespace 当成博客实例。

## 访问地址

`internal/service/access.go`

负责生成访问地址。

访问模式可以在网页“平台设置”里选择，也可以由 `ACCESS_MODE` 环境变量覆盖：

```text
minikube     本地开发，使用 minikube service --url
minikube-port-forward 本机或局域网访问，使用 kubectl port-forward --address 0.0.0.0
ingress      集群推荐，返回 https?://<blogId>.<BASE_DOMAIN>
nodeport     返回 http://<nodeIP>:<nodePort>
loadbalancer 返回 http://<loadBalancerIP 或 hostname>
```

通常用法：

- 本机 minikube 测试：选择 `minikube`
- minikube 给局域网访问：选择 `minikube-port-forward`
- 真正 Kubernetes 集群：选择 `ingress`，填写 `Base Domain`
- 没有 Ingress Controller：临时选择 `nodeport`
- 云厂商自动分配负载均衡：选择 `loadbalancer`

### minikube 模式

在 Linux + Docker driver 的 minikube 环境里，浏览器通常不能稳定访问：

```text
http://192.168.49.2:<nodePort>
```

所以项目优先使用：

```bash
minikube service <serviceName> -n <namespace> --url
```

它会返回：

```text
http://127.0.0.1:<port>
```

注意：这个命令对应的进程必须保持运行，否则转发端口会失效。因此 `access.go` 会缓存并保活 minikube service 进程。

### minikube-port-forward 模式

如果希望手机或局域网其他电脑访问当前机器上的 minikube 服务，可以在页面里选择 `minikube 局域网转发`。

这个模式会为每个 Ready 的博客启动并保活类似命令：

```bash
kubectl port-forward --address 0.0.0.0 -n blog-test-blog svc/wordpress-test-blog 18080:80
```

返回给页面的地址类似：

```text
http://192.168.1.20:18080
http://192.168.1.20:18080/wp-admin
```

接口会同时返回多个候选地址，页面会渲染成多组按钮：

```json
{
  "accessUrls": [
    {"label": "本机", "accessUrl": "http://127.0.0.1:18080", "adminUrl": "http://127.0.0.1:18080/wp-admin"},
    {"label": "局域网 192.168.1.20", "accessUrl": "http://192.168.1.20:18080", "adminUrl": "http://192.168.1.20:18080/wp-admin"}
  ]
}
```

配置说明：

- `转发访问 IP`：浏览器访问时使用的 IP；留空时后端会自动选择一块非回环 IPv4 网卡地址
- `转发绑定地址`：默认 `0.0.0.0`，表示绑定所有本机网卡
- `转发起始端口`：默认 `18080`，不同博客会自动错开端口

这个模式仍然需要后端进程保持运行，因为 `kubectl port-forward` 是由后端进程启动并保活的。

### Ingress 模式

真实集群里推荐使用：

```bash
ACCESS_MODE=ingress
BASE_DOMAIN=blog.example.com
URL_SCHEME=https
```

创建 `plus-blog` 时，平台会按约定生成：

```text
https://plus-blog.blog.example.com
https://plus-blog.blog.example.com/wp-admin
```

同时 Helm values 会开启 WordPress chart 的 ingress 配置。

### NodePort / LoadBalancer 模式

如果集群没有 Ingress，也可以用：

```bash
ACCESS_MODE=nodeport
NODE_IP=<你的节点IP>
```

或：

```bash
ACCESS_MODE=loadbalancer
```

这些模式更依赖集群网络环境，生产环境通常还是优先 Ingress。

## 运行状态和进度条

`internal/service/runtime.go`

负责计算博客是否 Ready，以及列表页进度条。

它会读取：

- WordPress Deployment 的 `spec.replicas` 和 `status.readyReplicas`
- MariaDB StatefulSet 的 `spec.replicas` 和 `status.readyReplicas`

只有 WordPress 和 MariaDB 都 Ready 时，页面才显示“打开 / 后台”按钮。

## 命令执行

`internal/service/command.go`

统一封装命令执行：

- `kubectl`
- `helm`
- `minikube`

当前第一版直接调用系统命令。以后如果改成 Kubernetes Go Client，可以从这里开始替换。

## 数据模型

`internal/service/types.go`

统一放请求、响应和 Kubernetes JSON 解析结构体。

如果接口返回字段要改，通常先看这个文件。

## 前端页面

`web/index.html`

一个无构建工具的最小控制台，直接由后端 `GET /` 托管。

支持：

- 创建博客
- 查看博客列表
- 修改访问模式
- 查看状态
- 停止博客
- 恢复博客
- 彻底删除博客
- 显示 Pod Ready 进度
- 打开 WordPress 前台和后台

如果只是改页面文案、按钮、表格、进度条，通常只需要改这个文件。

## 生成文件

`generated/*-values.yaml`

创建博客时生成的 Helm values 文件。

这些文件是运行产物，不是核心代码。

`backups/*.sql.gz`

数据库导出文件，只包含 MariaDB 数据。

`backups/*.wpbackup.tar.gz`

整站备份包，包含数据库和 `wp-content/uploads`。

这些文件是本地备份产物，用于导入到新的测试博客。

## 常见修改入口

新增一个 API：

1. 在 `internal/api/router.go` 加路由。
2. 在 `internal/api/router.go` 加 handler。
3. 在 `internal/service/` 里加业务函数。
4. 在 `internal/service/types.go` 加请求/响应结构体。

修改部署参数：

1. 看 `internal/service/blog.go` 的 `generateValuesFile`。
2. 修改生成的 values 内容。

修改访问 URL 逻辑：

1. 看 `internal/service/access.go`。

修改数据库导出/导入逻辑：

1. 看 `internal/service/database.go`。
2. 当前 MariaDB Pod 命名约定是 `wordpress-<blogId>-mariadb-0`。
3. 当前数据库名是 `wordpress`。

修改整站备份导出/导入逻辑：

1. 看 `internal/service/full_backup.go`。
2. 当前 WordPress uploads 路径是 `/bitnami/wordpress/wp-content/uploads`。
3. 当前整站备份包后缀是 `.wpbackup.tar.gz`。

修改博客列表状态：

1. 看 `internal/service/runtime.go`。
2. 看 `web/index.html` 的进度条渲染。

修改前端：

1. 看 `web/index.html`。

## 本地运行

默认运行：

```bash
go run main.go
```

指定端口：

```bash
PORT=8081 go run main.go
```

本地 minikube 开发：

```bash
ACCESS_MODE=minikube PORT=8081 go run main.go
```

集群 Ingress 模式：

```bash
ACCESS_MODE=ingress BASE_DOMAIN=blog.example.com URL_SCHEME=https go run main.go
```

健康检查：

```bash
curl http://127.0.0.1:8080/healthz
```

运行编译测试：

```bash
GOCACHE=/tmp/wordpress-platform-go-build go test ./...
```

## 数据库导出和导入

推荐优先使用整站备份，因为数据库备份只包含文字和配置，不包含图片文件。

导出整站备份：

```bash
curl -X POST http://127.0.0.1:8080/blogs/source-blog/backup/export
```

返回里会有：

```json
{
  "backupFile": "backups/source-blog-20260616-223000.wpbackup.tar.gz",
  "downloadUrl": "/backups/source-blog-20260616-223000.wpbackup.tar.gz",
  "components": ["database", "uploads"]
}
```

上传整站备份并导入目标博客：

```bash
curl -X POST http://127.0.0.1:8080/blogs/target-blog/backup/import/upload \
  -F "file=@source-blog-20260616-223000.wpbackup.tar.gz"
```

网页控制台里可以点击“导出备份”下载整站备份，也可以点击“导入备份”选择文件，或者把 `.wpbackup.tar.gz` 直接拖到目标博客行。

### DB-only 备份

导出源博客数据库：

```bash
curl -X POST http://127.0.0.1:8080/blogs/source-blog/database/export
```

返回里会有：

```json
{
  "backupFile": "backups/source-blog-20260616-213000.sql.gz",
  "downloadUrl": "/backups/source-blog-20260616-213000.sql.gz"
}
```

下载备份：

```bash
curl -O http://127.0.0.1:8080/backups/source-blog-20260616-213000.sql.gz
```

创建一个新的测试博客后，把服务端已有备份导入目标博客：

```bash
curl -X POST http://127.0.0.1:8080/blogs/target-blog/database/import \
  -H "Content-Type: application/json" \
  -d '{"backupFile":"backups/source-blog-20260616-213000.sql.gz"}'
```

上传本地备份并导入目标博客：

```bash
curl -X POST http://127.0.0.1:8080/blogs/target-blog/database/import/upload \
  -F "file=@source-blog-20260616-213000.sql.gz"
```

网页控制台里也可以直接点击“选择导入”，或者把 `.sql.gz` 拖到目标博客行里的导入区域。

导入成功后，访问目标博客，确认文章、页面、评论、用户和站点配置恢复。
