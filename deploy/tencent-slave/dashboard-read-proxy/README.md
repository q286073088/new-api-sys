# 国内网页日志和统计分流测试

将本目录的 `api.flystarai.com.conf` 和 `apply.sh` 上传到**国内服务器**的同一目录，例如 `/tmp/new-api-dashboard-read-proxy/`。这是现有站点文件的完整替换版；应用脚本会覆盖原文件，不需要另外新建一个同域名站点。

## 本轮范围

浏览器继续访问 `https://api.flystarai.com`。下面 13 个路径的 HTTPS GET 请求，由国内 Nginx 转发到 `https://api.flystarglobal.com`：

```text
/api/log
/api/log/
/api/log/stat
/api/log/self
/api/log/self/stat
/api/data
/api/data/
/api/data/self
/api/data/users
/api/data/flow
/api/data/flow/self
/api/data/token-usage
/api/dashboard/business-report
```

`/api/log`、`/api/data` 在代理内部补尾斜杠，保留筛选和分页参数。上述路径的非 GET 请求返回 405。这些路径在当前代码中均为查询接口。

模型调用、登录与令牌刷新、静态页面资源和其他接口继续使用国内的 `127.0.0.1:3011`。HTTP 80 端口维持你提供的配置行为。日志令牌查询、节点缓存与运行状态、旧的日志搜索接口、业务报表导出均未加入本轮分流。

两端需要共用主数据库、使用相同的 `SESSION_SECRET`，并运行兼容的鉴权和接口版本。现有两套本地 Redis 可以保留。此配置不修改应用、数据库或 Redis。

## 应用

先在国内服务器建立上传目录：

```bash
mkdir -p /tmp/new-api-dashboard-read-proxy
```

上传两个文件后，执行以下命令。先检查国内服务器到国外 HTTPS 服务的连通性及证书，检查成功才运行应用脚本：

```bash
cd /tmp/new-api-dashboard-read-proxy
curl --fail --silent --show-error --output /dev/null \
  --connect-timeout 10 --max-time 20 \
  --write-out 'overseas_http=%{http_code} tls_verify=%{ssl_verify_result} total=%{time_total}s\n' \
  https://api.flystarglobal.com/api/status &&
sudo bash ./apply.sh
```

预检成功时通常显示 `overseas_http=200 tls_verify=0`。这个公开状态请求只用于检查连通性，其耗时不代表日志查询性能。

脚本会：

1. 检查当前配置，通过 `nginx -T` 定位现有 `api.flystarai.com` 站点文件，并解析软链接。
2. 选择系统 CA 证书包，备份原文件到 `/var/backups/new-api-dashboard-read-proxy/`。备份不放在 Nginx 配置包含目录中。
3. 替换原文件，执行 `nginx -t`，成功后发送 `nginx -s reload` 平滑重载信号。
4. 检查或重载命令失败时，恢复备份并尝试重载原配置。
5. 打印实际站点路径、备份路径和可直接执行的回退命令。

此脚本按标准的 `nginx` 命令和默认配置入口运行。若无法唯一定位站点、匹配文件还包含其他站点或全局配置，会停止而不覆盖它。找不到系统证书包时，安装发行版的 `ca-certificates` 包后再运行。

## 复测

刷新国内网站，在登录状态下打开使用日志和统计页面，使用与之前相同的账号、时间范围、筛选条件和分页大小比较请求耗时。最好连续测 3 次，同时检查数据是否正常返回。

在服务器查看新加的分流日志：

```bash
sudo tail -n 30 /var/log/nginx/new-api-dashboard-read-access.log
```

- `uri`：这次分流的接口路径。
- `upstream`：实际连接的国外上游地址。
- `upstream_status`：国外上游返回的状态码。
- `upstream_time`：国内 Nginx 等待国外上游响应的耗时，包含网络与国外处理时间，单位秒。
- `request_time`：国内 Nginx 处理这个请求的总耗时，单位秒。

该专用日志不记录查询参数、Cookie 或 Authorization。其他请求维持原来的日志配置。

若出现 401，先核对两端已有 `SESSION_SECRET` 和鉴权版本；403 仍需按账号权限处理。若出现 502，查看 Nginx error log 中的上游连接或证书错误；证书验证保持开启。若是 404，核对国外实例是否已部署对应接口版本。

预期收益是让这些查询在国外服务内完成数据库访问，减少跨境 SQL 往返。实际改善取决于国内到国外的 HTTPS 链路及国外查询耗时，不能用国外站点的 355 毫秒直接作为分流后的保证值。

## 回退

保存脚本成功时打印的整行回退命令。它包含真实路径，形式如下：

```bash
sudo cp -p -- <备份文件绝对路径> <原站点文件绝对路径> && sudo nginx -t && sudo nginx -s reload
```

执行打印出的命令即可恢复该次应用前的配置。每次运行都会生成新备份；要恢复到首次分流前，使用第一次应用所打印的备份。应用时发生错误，脚本会自动尝试恢复。

## 本地验证记录（2026-10-09）

采用真实 Nginx 容器和本地模拟国内/国外服务验证，未连接生产数据库，也未部署到服务器。

- Nginx **1.29.8**、**1.25.5**：`nginx -t` 均通过；保留真实国外域名和系统 CA，仅替换入站测试证书路径。
- Nginx **1.29.8** 代理验证：13 个 GET 路径正确分流；尾斜杠别名无客户端重定向；编码和重复查询参数保留。
- Authorization、Cookie、旧版 `New-Api-User` 等请求头透传；Host、TLS SNI 和转发元数据正确；继承的安全响应头保留；上游连接复用成功。
- 18 个非 GET 用例在转发前返回 405；21 个其他 HTTPS 路径和 13 个 HTTP 路径保持国内路由；HTTP 浏览器跳转保持原行为。
- 上游 401/403 原样返回；来自国外域名的 HTTP/HTTPS 绝对重定向改为国内入口；专用日志具备耗时且不含测试凭据或查询参数。
- 不可信上游证书和域名不匹配分别返回 502；这两种失败均没有向模拟国外服务发送后续认证 HTTP 请求。
- `apply.sh`：Bash 语法、站点发现、软链接保留、备份内容与文件权限、正常重载均验证通过。
- 无效配置触发自动恢复；模拟一次重载命令失败后，自动恢复并完成真实 Nginx 重载；手动从首份备份回退也验证通过。

鉴权相关参考：OWASP ASVS **5.0.0**、[Authentication Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html)、[Session Management Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html)。本次检查范围是代理的凭据传输、TLS 验证和鉴权响应保留；生产环境跨节点登录兼容性与实际页面耗时仍待上传后复测。
