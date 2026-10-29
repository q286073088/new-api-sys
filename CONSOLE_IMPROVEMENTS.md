# 控制台与运营功能使用说明

本次在 new-api 源码上完成七项补充功能，保留 QuantumNous 的项目标识与授权信息。邀请返利、两级团队收益、延期结算、Token 看板和用户邮箱列的说明见 [REFERRAL_REBATES.md](REFERRAL_REBATES.md)。

## 功能入口

| 功能 | 入口与行为 |
| --- | --- |
| 公告弹框 | 用户进入控制台后只弹发布日期最新的一条公告，最新公告已读时不补弹旧公告。方角弹框显示“系统公告”标题、正文、附加信息、发布时间及“知道了”按钮。没有有效公告条目时兼容首页 Notice；已展示记录保存到账号，重新登录或换设备后读取同一记录。 |
| 模型独立重试 | 「系统设置 → 模型与路由 → 路由可靠性 → 模型独立重试次数」。填写 JSON，按客户端原始模型名称精确匹配。 |
| 自动禁用渠道恢复 | 同一设置页启用定期测试，选择「仅检查被自动禁用的渠道」，并开启「成功后重新启用」。健康检查成功后恢复渠道及可用能力。 |
| 错误关键词禁用 | 同一设置页的「失败关键词」，每行一个，匹配失败提示中的任意子串，不区分英文大小写；需开启全局自动禁用和渠道自身的自动禁用。 |
| 用户重试日志 | 用户使用记录和令牌日志只显示本次请求最后一次成功或失败；管理员仍能查询所有中间错误。 |
| 模型广场统计 | 同一次请求的内部重试只发布最后一次实际尝试的状态、延迟、首 Token 延迟和吞吐；Auto 分组重试始终归属首次选定的分组。 |
| 充值与返利邮件 | 配置 SMTP 后，钱包充值成功通知充值用户；一级、二级奖励实际到账时分别通知获奖用户。 |
| 唤醒与批量管理 | 「用户管理 → 唤醒老用户」在有勾选时发送给当前表格选中的用户，没有勾选时发送给有权管理的全部已注册用户。收件范围在打开弹框时固定，并显示在弹框中。勾选用户后也可批量启用、禁用或发送邮件。 |
| 请求诊断 | 管理员在使用记录详情中查看异常请求的连接信息、上游响应头等待时间、流事件与字节数、超时和保活配置、客户端类型及上游请求 ID。新增诊断仅对管理员可见。 |

## 使用细节

### 2026-09-14 最新公告与弹框外观

先从非空公告中选择发布日期最新的一条，再检查该账号是否已经看过。发布日期相同或都缺失时优先数值较大的 ID，无效日期不优先于有效日期。最新公告已经展示过时不回退到旧公告；关闭、刷新或重新登录也不会继续排队弹出旧公告。发布新的最新公告后可再次弹出，原有的按账号保存已读记录继续生效。

弹框继续复用 `AnnouncementDetailModal`、共享 `Dialog` 和 `RichContent`，通过现有插槽增加标题栏、公告图标和确认按钮，采用方角边框与清晰的正文、附加信息分隔。发布时间和“知道了”位于固定底部，长正文在中间区域滚动；按钮、关闭叉和 Escape 均可关闭。看板内手动打开公告详情使用同一外观。新增按钮文案补齐七种语言，本次没有修改数据库或后端行为。

验证：`bun run test src/components/console-announcement-dialog src/features/dashboard/components/overview` 共 **2 个文件、18 项测试**通过，覆盖最新公告选择、已读和账号隔离、新公告更新、确认/关闭/Escape、附件、日期及滚动区域。`bun run typecheck`、三个变更文件的 oxlint、保留版权头的 oxfmt 检查、前端生产构建及 Linux 网关镜像构建通过。浏览器连接返回 `unsupported Codex auth method: apikey`，因此本轮未完成实机截图检查。验证日志保存在 `.local-tests/latest-announcement/`。

### 2026-09-13 人工测试反馈

公告继续复用共享 `Dialog` 与 `RichContent`，隐藏重复的标题，移除内部重复滚动区域。用户管理的顶部邮件按钮直接读取与批量操作相同的表格选中行；弹框打开后保留收件快照，避免后台列表刷新改变发送范围。

`client_gone` / `context canceled` 表示网关观察到下游取消，单凭这一信息不能确定是用户主动停止、客户端超时还是中间代理断开。网关关闭上游响应流后，上游也可能记录相同取消错误。应结合请求 ID、客户端类型、响应头等待时间、距最后上游数据的时长、各层超时配置及客户端/代理日志排查。

新增 `other.admin_info.request_diagnostics`，只为异常请求记录连接诊断；普通用户接口继续移除整个 `admin_info`。该字段不保留请求正文、Cookie、完整请求头或带查询参数的上游 URL，错误文本经过脱敏和长度限制。关闭上游响应体导致的读取错误不作为独立上游故障记录。无计费用量时的文字改为“未获得可用的计费信息，本次未扣费”。诊断只对更新后的新请求生效，旧日志不补填；本次未修改数据库结构或计费计算。

本轮验证：用户管理、公告和使用记录相关的 15 个前端测试文件、88 项测试通过；9 个 TypeScript 变更文件 lint、保护版权头的格式处理和类型检查通过。29 个新增文案键已补齐七种语言。后端 `go test ./relay/channel ./relay/helper ./relay/common -count=1` 中，既有 HTTP/2 重试用例首次出现连接重置导致的断言失败；单独复跑及完整 `./relay/channel` 复跑均通过。新增诊断用例覆盖客户端取消传播、上游读取截断、超时与取消区分和正常结束不额外记录诊断。计费专项、日志权限投影、最终重试日志控制器测试和 `go build ./...` 通过。

```powershell
go test ./relay/channel ./relay/helper ./relay/common -count=1
go test ./service -run 'Test.*(TextQuota|TextOther|TextTool|QuotaSaturation|BillingUsage)' -count=1
go test ./model -run '^(TestLogOther.*|TestLogFormatting.*|TestFormatUserLogs.*|TestTaskPluginLogVisibility.*|TestLegacyLogOther.*|TestLegacyRejectReason.*)$' -count=1
go test ./controller -run '^(TestRelayRetryLogsExposeOnlyFinalOutcomeToUsers|TestHTTPRelayRespectsModelRetryLimitsAndFinalLog)$' -count=1
# web 目录
bun run test src/features/users/components/__tests__ src/components/console-announcement-dialog src/features/usage-logs/components/__tests__
bun run typecheck
```

模型重试示例：

```json
{
  "model-a": 2,
  "model-b": 3,
  "no-retry-model": 0
}
```

`2` 表示首次请求失败后最多再试 2 次，即最多 3 次请求；允许 0–10 的整数。单独配置的上限覆盖整个请求；未配置的模型使用全局重试次数。Auto 按顺序跳过没有目标模型的分组，选定分组后只在该分组内重试，不会切换到后续分组。普通转发和任务提交均生效，渠道的模型映射不会改变匹配名称。

关键词配置原先已有入口。本次修复了「错误不允许重试」时提前退出、导致关键词规则被跳过的问题。状态码规则与关键词规则均可触发禁用，仍保留原有开关和渠道权限边界。

自动恢复缺陷已通过真实本地上游请求复现并修复：多密钥全部被自动禁用时，原逻辑无法选出测试密钥，因此没有真正发起健康检查。现在允许探测自动禁用的密钥，跳过手动禁用的密钥；随机和轮询模式均轮换探测，缓存刷新保留恢复进度。已经启用的渠道继续测试可用密钥。若「成功后重新启用」关闭，健康检查只报告结果。

公告有稳定 ID 时按 ID 识别；没有 ID 时按内容和发布日期等字段识别。修改无 ID 公告的内容会视为新公告。首次使用此功能时，只展示最新且尚无账号已读记录的公告。

新的日志可见性规则从升级后的请求开始生效，历史日志不回填。最终渠道失败后，即使后续渠道选择失败，仍保留最后一次实际渠道错误。管理员查询不应用用户侧过滤。

批量启用、禁用沿用现有用户管理接口与角色限制；禁用会撤销已有登录会话。部分操作失败时，成功的用户取消勾选，失败的用户保持选中，便于重试。群发包含已禁用用户，跳过未绑定邮箱、邮箱格式无效及已删除用户。选中发送最多 500 个用户；「唤醒老用户」使用全部可管理用户范围。

## 邮件与后台任务

- 在系统设置中配置 SMTP 服务器、端口和发件地址；根据服务器要求配置账号、密码、SSL 或 STARTTLS。
- 标题最多 160 个字符，正文最多 20,000 个字符；正文按纯文本处理，保留换行并转义 HTML。每个用户单独收信，不暴露其他收件人地址。
- 充值成功与通知排队在同一个事务内完成；返利通知在奖励实际到账时排队。例如延期 3 天，则返利到账后发送奖励邮件。
- 充值邮件覆盖易支付、Stripe、Creem、Waffo、Waffo Pancake 的钱包充值、管理员补单和用户管理中的「增加余额」。订阅购买、兑换码、余额划转、扣减及覆盖余额不属于该通知范围；历史订单不追发。
- 「邮件发送」系统任务每分钟检查一次，每批最多处理 100 封；发送失败会延后重试，最多尝试 5 次。SMTP 失败不撤销充值或返利余额。结果可在系统任务列表查看。
- 没有配置 SMTP 时，充值与结算正常进行，通知保留在队列中；配置完成后由后台任务发送。发送前再次检查用户和邮箱，邮箱已变更或账号已删除则跳过旧通知。
- 多节点部署需保留运行系统任务的主节点，`NODE_TYPE` 不为 `slave`。任务和待发通知均存储在数据库中，重启后可继续处理。

重复支付回调、重复结算和同一邮件提交重试不会重复创建通知。发送任务使用逐条领取与租约避免多个正在运行的工作进程重复发送；SMTP 已接受正文后，QUIT 失败不再触发重发。SMTP 与数据库不能组成一个事务：若进程在 SMTP 接受邮件后、数据库记账前崩溃，租约恢复时仍可能重发该封邮件。

## 数据库与验证结果

首次启动自动创建 `announcement_views`、`email_notifications`，并为日志添加 `hidden_for_user`。公告账号与公告键、邮件事件键均有唯一约束。原邀请返利迁移仍保留。

使用真实数据库验证了新建、从发布版相关表结构升级、重复启动迁移和已有数据保留；日志还分别验证了独立 SQLite、MySQL、PostgreSQL 和 ClickHouse 实例。

| 数据库 | 实测版本 | 验证结果 |
| --- | --- | --- |
| SQLite | 3.50.4 | 通知、公告、渠道恢复、配置保存、日志过滤及升级通过 |
| MySQL | 8.0.45 | 同上，通过 |
| PostgreSQL | 16.13 | 同上，通过 |
| ClickHouse（独立日志库） | 25.8.33.6 | 日志新建、升级、重复迁移、用户及管理员查询通过 |

升级样本沿用邀请返利验证的 `v1.0.0-rc.36` User、TopUp、Option 相关表，日志使用新增可见性字段前的表结构。验证保留旧订单、余额、日志、索引与唯一约束。此次没有使用依赖更高版本的主数据库专有 SQL；未另行测试 MySQL 5.7.8 和 PostgreSQL 9.6。

环境：Go 1.25.1、Bun 1.3.14、Node 24.19.0，Windows。以下测试 DSN 必须指向专用可销毁数据库；模型矩阵拒绝使用已有表的数据库，并清理自身创建的表。

```powershell
# 先设置 TEST_MYSQL_DSN、TEST_POSTGRES_DSN、TEST_CLICKHOUSE_DSN
go test ./model -run '^(TestNotificationOutboxDatabaseMatrix|TestEmailDeliveryClaimsAndRecipientChanges|TestChannelHealthProbeDatabaseMatrix|TestClickHouseRetryLogVisibilityMigration)$' -count=1 -v
go test ./model -run 'Test.*(Channel|Cache)' -count=1

# 分别验证三种主数据库与同类型独立日志库
$env:TEST_MANAGE_USER_SEPARATE_LOG_DB='1'
foreach ($engine in @('sqlite','mysql','postgres')) {
  $env:TEST_MANAGE_USER_DIALECT=$engine
  go test ./controller -run '^(TestHTTPRelayRespectsModelRetryLimitsAndFinalLog|TestRelayRetryLogsExposeOnlyFinalOutcomeToUsers|TestUserEmailRecipientsAndAuthorization|TestAnnouncementViewsUseAuthenticatedAccount)$' -count=1 -v
  go test ./controller -run '^(TestUpdateModelRetrySettingValidationAndPersistence|TestChannelFailureKeywordMatching|TestPassiveChannelRecoveryEnablesHealthyChannel|TestTaskSubmissionRespectsModelRetryLimit|TestExecuteTaskSubmission.*)$' -count=1 -v
}
go test ./common ./service -run 'ModelRetry|SMTP|ShouldDisableChannel|SendEmail' -count=1
go build ./...

# web 目录；使用 Node 24 运行前端工具
bun run typecheck
bun run test src/features/dashboard src/features/wallet src/features/users src/features/system-settings/billing src/features/system-settings/models/__tests__/retry-limits.test.tsx src/components/console-announcement-dialog
bun run i18n:sync
bun run build
```

以上专项测试与构建通过。前端共 **16 个文件、86 项测试**通过；42 个变更的 TypeScript 文件通过 lint、保护版权头的格式检查。全部 68 个新增文案键（邀请返利 46 个、本次 22 个）在七种语言中完整，插值一致。所有邮件测试使用模拟发送器或本地测试 SMTP，没有向真实用户发送邮件。

另执行了 `go test ./common ./model ./service ./controller ./setting/...`：common、model、setting 通过；完整 service、controller 测试集存在以下基线失败，因此不宣称全量测试通过：

- controller 的既有认证、审计测试在 Windows 清理仍被占用的 `audit.db` 临时文件时失败；在未修改提交 `bdef11750` 上运行 `go test ./controller -run '^TestAuditDatabaseMatrix$/^sqlite$' -count=1 -v` 已复现。
- service 的既有渠道亲和缓存用例出现计数串扰，涉及 `MixedMode` 和 `UnsupportedModeKeepsEmpty`；在同一原始提交上运行 `go test ./service` 以及 `go test ./service -run '^TestObserveChannelAffinityUsageCacheByRelayFormat_' -count=1` 分别复现。

日志位于忽略目录 `.local-tests/improvements/`；原邀请返利验证日志位于 `.local-tests/referral/`。

## 复用与权限校验

公告复用 `AnnouncementDetailModal`；用户操作复用 `DataTableBulkActions`、`ConfirmDialog` 和 `Dialog`；模型设置复用 `JsonEditor` 和现有设置表单。新增组件仅承载公告已读状态、邮件表单等业务逻辑，没有新增通用 UI 替代实现。

权限检查在服务端执行，测试覆盖普通用户、未登录请求、同级管理员越权、越权批次回滚、公告账号隔离及禁用后的会话撤销。邮件审计仅记录发送范围和计数，不记录邮件正文。参考 OWASP ASVS **5.0.0** 的 V7.4.1、V7.4.2、V8.2.1、V8.2.2、V8.3.1、V16.2.5，以及 [Authentication](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html)、[Session Management](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html)、[Authorization](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html)、[CSRF](https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html) 指南；这些是本次相关控制的验证记录，不代表整站完成 ASVS 认证。

## 2026-09-13 模型广场最终尝试统计

原实现的性能计时从整次网关请求开始，成功重试时会包含前面失败渠道的耗时。现在每次尝试有独立计时，计费流程只提供当前尝试的输出 Token 数；控制器在每次尝试结束时保存不可变快照，在整个请求结束时只发布最终快照。后续选渠失败时保留最后一次实际尝试，异步发布的排队时间不会进入延迟。管理员的原始请求总耗时和各次错误日志继续保留。

例如先失败 30 秒，第二次请求耗时 7 秒、首 Token 耗时 2 秒并输出 50 Tokens：模型广场只记一次成功，延迟 7 秒、首 Token 延迟 2 秒、吞吐 10 Tokens/s。非流式吞吐以最后一次尝试总耗时计算。这里的重试指同一次网关请求内部的尝试，客户端另发的新请求仍独立统计。

统计口径对更新后的新请求生效，历史聚合数据无法还原每次尝试的原始时间，保留在原有时间窗口内。本次没有修改性能统计或日志数据库结构。

验证：`go test ./pkg/perf_metrics ./relay/common ./relay/helper -count=1`、计费相关 `./service` 专项及 `go build ./...` 通过。固定时间用例复现并修复了旧逻辑将 7 秒算作 37 秒的问题，同时覆盖流式/非流式、最终失败和先前尝试的首响应时间失效。真实本地上游的重试测试在三种主数据库及同类型独立日志库上通过，覆盖第一次失败、第二次成功、重试耗尽和跨分组归属；用户只见最终日志，管理员仍见全部日志。

前端 `bun run typecheck`、四个修改文件的 oxlint 和保留原版权头的 oxfmt 检查通过；`bun run test src/features/wallet` 共 4 个文件、10 项测试通过，覆盖手动增加余额的账单金额、支付方式和加载/空状态。

`./relay/channel` 整包中的既有 `TestUpstreamGetBody_HTTP2CannotRetryWithoutGetBody` 在 Windows 下仍有连接重置导致的失败，单独运行通过；在未修改的 **bdef11750** 独立工作区执行 `go test ./relay/channel -count=1` 复现了相同失败。因此本轮不宣称该整包全部通过，失败输出和专项结果保存在 `.local-tests/settlement-final-attempt/`。

## 2026-09-14 模型广场展示首 Token 延迟最低的分组

模型列表卡片的延迟和吞吐改为取最近 24 小时平均首 Token 延迟最低的有效分组，两项数据始终来自同一组。按各组的首 Token 样本数计算平均值，先合并数据库和内存中的统计，再选择分组；平均值相同时按分组名固定排序。缺少有效首 Token 延迟的分组不参与选择；所有分组都缺少数据时显示占位符。所选分组没有吞吐数据时也显示占位符，不借用其他分组的数据。

例如 `codex` 为 24.31s / 32.5 t/s、`codex-hb` 为 35.77s / 70.4 t/s、`default` 为 10.50s / 44.5 t/s，列表卡片显示 **10.50s / 44.5 t/s**。延迟提示复用已有的“平均首 Token 延迟”译文。吞吐保持与分组明细相同的原始精度，由共享格式函数显示，避免多次舍入造成差异。

卡片成功率和状态条仍采用原有全分组汇总。接口 `/api/perf-metrics/summary` 新增可选的 `best_group`，保留原有汇总字段，其他看板和分组明细统计口径保持原样。仍使用一次批量查询，不为每张模型卡片单独请求接口。此次只修改主库已有 `perf_metrics` 的聚合查询，没有表结构、迁移或日志库变更。

验证环境为 SQLite **3.50.4**、MySQL **8.0.45**、PostgreSQL **16.13**。以下专项验证通过，覆盖数据库、内存、混合数据源、不同时间桶的加权均值、过期和已移除分组过滤、无首 Token 数据、并列值、吞吐精度，以及原有汇总成功率和状态条保持不变：

```powershell
# TEST_MYSQL_DSN、TEST_POSTGRES_DSN 指向专用空测试数据库
go test ./pkg/perf_metrics -count=1 -v
go test ./controller -run '^TestHTTPRelayRespectsModelRetryLimitsAndFinalLog$' -count=1
go build ./...

# web 目录
bun run typecheck
bun run test src/features/pricing/__tests__/model-cards.test.tsx
bun run i18n:sync
bun run build
```

前端共 **25 项测试**通过，四个修改的 TypeScript 文件通过 oxlint 和保留版权头的 oxfmt 检查。继续复用 `ModelCardGrid`、`ModelPerfBadge` 及共享格式函数，没有新增通用 UI 组件。验证日志位于忽略目录 `.local-tests/best-group-performance/`。

## 2026-09-14 按访问域名选择易支付商户

在「系统设置 → 计费设置 → 支付网关 → Epay → 易支付域名收款账户」添加域名、商户 ID、商户密钥和可选的支付地址，最后点击「保存所有设置」。钱包充值与套餐购买都使用这套映射。

| 网站域名 | 易支付商户 ID | 支付地址 |
| --- | --- | --- |
| `cn.example.com` | `10001` | 留空，使用上方默认易支付地址 |
| `overseas.example.com` | `10002` | 可填写另一个易支付网关地址 |

每个商户都需填写自己的密钥。已保存的密钥不会回传浏览器，编辑时留空保留；更换商户 ID 或支付地址时必须重新填写密钥。列表最多 100 条，同一域名只能配置一次。删除映射后，该域名的新订单使用默认账户。

匹配依据是 new-api 收到的 HTTP `Host`，按域名精确匹配，忽略大小写、HTTP/HTTPS、端口和末尾的点。不支持通配符，不自动匹配子域名。未匹配的域名使用原默认商户；默认商户未配置时，该域名不提供易支付。域名账户有完整独立配置时，即使没有默认商户也能使用。

反向代理需要保留用户访问的域名，例如 Nginx 使用 `proxy_set_header Host $host;`。`Origin`、`Referer` 和 `X-Forwarded-Host` 不用于选择商户。回调地址继续使用「支付回调地址」或「服务器地址」配置，不要求回调域名与下单域名相同。多节点环境应先统一升级支付和回调节点，再启用域名映射；节点使用同一个主数据库保存订单及商户绑定。

新订单与下单时的商户凭据在同一个事务内保存到 `epay_order_bindings`。后续编辑、删除域名配置或轮换默认商户，都不改变已创建订单的验签凭据。回调按订单验证商户 ID、签名、订单类型和支付金额，使用与下单完全相同的金额舍入方式；例如原始金额为 `1.005`、发送到易支付的金额为 `1.00` 时，按 `1.00` 验证。数据库读取异常会拒绝回调，不回退到默认商户。重复回调只充值、创建返利及排队充值通知一次。

升级前没有商户绑定的订单仍依赖原默认商户配置；这部分待付款订单处理完之前，应保留原默认配置。首次启动自动创建绑定表，不改写旧充值订单。商户密钥按现有支付配置方式存放在主数据库中，绑定记录不作为 API 数据返回，写入凭据时关闭 SQL 日志。设置接口沿用 `RootAuth`，普通用户和普通管理员不能读写配置；操作审计不含密钥或可用访问令牌。

实际验证使用 SQLite **3.50.4**、MySQL **8.0.45**、PostgreSQL **16.13**。三库均通过新建、基于 `v1.0.0-rc.36` 相关表结构的升级、重复迁移、旧订单及默认设置保留、唯一约束、绑定失败后的事务回滚，以及配置持久化与重新加载验证。下单和回调测试另外使用同类型独立日志库，覆盖域名匹配、伪造转发头、默认账户回退、无默认账户、跨域名回调、配置删除、错误商户/密钥/金额、重复通知、充值返利及套餐重复回调。

```powershell
# TEST_MYSQL_DSN、TEST_POSTGRES_DSN 指向专用空测试数据库
go test ./model -run '^TestEpayOrderBindingDatabaseMatrix$' -count=1 -v
$env:TEST_MANAGE_USER_SEPARATE_LOG_DB = '1'
foreach ($engine in @('sqlite', 'mysql', 'postgres')) {
  $env:TEST_MANAGE_USER_DIALECT = $engine
  go test ./controller -run '^TestEpay' -count=1 -v
}
go test ./controller -run '^(TestTopUpQuotaValidation|TestValidateTopUpQuotaReturnsMaximumAmount|TestRequestAmount.*)$' -count=1
go build ./...

# web 目录
bun run typecheck
bun run test src/features/system-settings/integrations/__tests__/epay-domains.test.tsx
bun run i18n:sync
bun run build
```

前端 **10 项交互测试**、8 个修改/新增 TypeScript 文件的 lint、保留版权头的格式检查及类型检查通过。15 个新增文案键在七种语言中完整。前端生产构建、Go 完整构建和预览 Linux 镜像构建通过；Rsbuild 总产物为 58,628.6 kB（gzip 16,915.3 kB，含全部按需加载资源）。界面复用 `StaticDataTable`、`StaticRowActions`、`Dialog`、`PasswordInput` 和项目表单组件，新组件只组合域名账户的业务数据与校验。

另验证了 Root 权限边界与审计脱敏、金额舍入及绑定表不可用时拒绝回调。支付校验参考 [OWASP Third Party Payment Gateway Integration](https://cheatsheetseries.owasp.org/cheatsheets/Third_Party_Payment_Gateway_Integration_Cheat_Sheet.html) 的订单金额校验、签名验证和幂等处理要求；没有修改用户登录或会话协议。专项结果位于忽略目录 `.local-tests/epay-domains/`。测试使用 SDK 生成的签名，不涉及真实付款；本轮未完成浏览器视觉验证。

## 2026-09-14 缺少可用计费信息时重试

原来上游返回空流、空结果或全零 usage 时，结算只记录“未获得可用的计费信息，本次未扣费”，转发函数仍返回成功；部分流式适配器还会提前发送结束标记。现在这一情况返回 **HTTP 502 / `missing_usage`**，并进入现有渠道切换流程。OpenAI Chat、Responses（含 compact 和协议转换）、Claude、Gemini 在发送响应正文或结束标记前校验最终用量；统一文本结算也会返回错误，避免其他适配器将无用量请求记录成成功。

重试继续遵守模型覆盖值、全局次数、可重试状态码范围、固定渠道和亲和路由规则，无需新增开关。要重试，现有状态码范围需包含 502，且该模型允许的重试次数大于零。上游没有 usage，但正常内容可以估算 Token 时继续正常结算；按次计费、实际工具调用和免费分组的合法零费用不会触发此错误。已识别的上游内容拒绝使用不可重试的 400。

仅在客户端连接有效、响应尚未发送时切换渠道。已经发送的流无法改写 HTTP 状态或撤回内容，因此记录 502 并发送协议对应的流错误，不再拼接其他渠道的输出；客户端取消后不继续请求上游。失败尝试准备但尚未发送的 SSE 响应头会清除，避免下一渠道的 JSON 响应或最终 502 被误识别成 SSE。

失败尝试保留当前预扣，不提前结算为零；最终成功只结算一次，全部失败退回预扣。用户日志只显示最终结果，管理员保留每次尝试的状态码和错误码；模型广场仍只统计最终尝试。没有数据库结构或迁移变更。

验证使用 SQLite **3.50.4**、MySQL **8.0.45**、PostgreSQL **16.13**。31 个真实本地上游 HTTP 场景在三种主数据库和各自独立日志库上通过，覆盖空流、空 JSON、空 Responses 完成事件、不同协议、禁用重试、成功重试、退款、已发送响应、客户端取消、无 usage 的正常输出、固定费用、工具费用及已识别的内容拒绝。另验证了固定费用的三库预扣/结算/退款路径、连接状态与固定渠道的重试限制。

```powershell
# DSN 指向专用测试实例，不使用预览或线上数据。
$env:TEST_MANAGE_USER_SEPARATE_LOG_DB = '1'
foreach ($engine in @('sqlite', 'mysql', 'postgres')) {
  $env:TEST_MANAGE_USER_DIALECT = $engine
  go test ./controller -run '^(TestHTTPRelayRespectsModelRetryLimitsAndFinalLog|TestMissingUsageRetryHonorsConnectionState|TestShouldRetryHonorsPinRetryMode)$' -count=1 -v
}
go test ./service -run '^TestFixedPriceBillingDatabaseMatrix$' -count=1 -v
go test ./relay/channel/openai ./relay/channel/claude ./relay/channel/gemini ./relay/channel/aws ./relay/channel/codex ./relay/helper ./relay/common ./pkg/perf_metrics -count=1
go test ./service -run 'Test(FixedPriceBillingDatabaseMatrix|CalculateText|PostText|.*BillingUsage|BuildTieredTokenParams|TryTiered)' -count=1
go build ./...

# relaykit 目录
$env:GOWORK = 'off'
go build ./...
```

以上专项测试、主模块构建、relaykit 独立构建以及预览环境的前端生产构建和 Linux 镜像构建通过。验证日志保存在忽略目录 `.local-tests/missing-usage/`；测试仅请求本地模拟上游。

## 2026-09-14 渠道测试题与回答日志

入口为「系统设置 → 模型与路由 → 路由可靠性 → 渠道健康检查」。新增「渠道测试题目」和「测试最大输出 Token」，手动测试、批量测试及定时测试共用配置。题目最多 20,000 个 Unicode 字符；留空时使用“9.11 和 9.9 哪个数更大？请简要说明理由。”。输出上限默认为 4,096，可设置 1–32,768，取代原来大多数聊天测试的 16 Token 上限。上游适配器仍遵守各自协议，例如 Codex 专用渠道继续移除其不支持的 `max_output_tokens`。

在「使用记录」中打开“模型测试”的详情，管理员可查看和复制当次题目与模型回答。OpenAI Chat、Responses/Codex、Claude 和 Gemini 的文本结果会转换为可读文字；流式片段合并，Responses 的增量和最终快照不重复记录。失败测试同样写错误日志，并保留已收到的可读回答；健康检查触发自动禁用时不重复写同一条测试错误。

回答保存在已有日志字段 `other.admin_info.channel_test` 中，只保留前 32 KiB，按 UTF-8 字符边界截断并显示提示。界面按纯文本展示，模型返回的 HTML 不会执行。只在渠道测试控制器中收集回答，普通请求不增加响应正文记录；用户日志接口继续移除整个 `admin_info`。嵌入、重排及图像测试保留各自原有探测请求，不记录向量、图片二进制或加密压缩内容。本功能供管理员观察回答，没有自动评分或按答案禁用渠道的规则。

配置使用已有 `options` 表中的 `monitor_setting.channel_test_prompt` 和 `monitor_setting.channel_test_max_tokens`，没有数据库结构或迁移变更。界面复用现有设置表单、`Textarea`、`Input`、`DetailSection` 与 `CopyButton`；11 个新文案键已补齐七种语言。

## 按国内、国外节点排除渠道

当前版本新增环境变量 **`NODE_EXCLUDED_CHANNEL_IDS`**，填写当前节点不应使用的渠道 ID，以英文逗号分隔。它保存在各节点的进程配置中，不修改共享数据库的渠道状态。此前分支只有节点命名功能，没有渠道排除配置。

例如渠道列表中的 ID `12`、`34` 只能在国外访问，在**国内节点**的 Docker Compose `new-api` 服务已有 `environment` 列表中追加：

```yaml
      - NODE_NAME=cn-1
      - NODE_EXCLUDED_CHANNEL_IDS=12,34
```

**国外节点**保留全部渠道：

```yaml
      - NODE_NAME=overseas-1
      - NODE_EXCLUDED_CHANNEL_IDS=
```

两边都先部署包含本次改动的镜像，再分别在对应机器重建应用容器以加载环境变量：

```sh
docker compose up -d --force-recreate new-api
```

`new-api` 是仓库默认服务名，自定义 Compose 使用实际应用服务名；不需要重建 MySQL 或 Redis。仅修改宿主机 `.env` 不一定会传入容器，需在 Compose 的 `environment`/`env_file` 中显式传入。`NODE_NAME` 用于标识节点，不参与排除匹配；系统也不会自动判断国内、国外。

首次路由、重试、固定渠道和亲和渠道均执行本节点排除策略；内存缓存与数据库选渠路径一致。定时、批量健康检查跳过本节点排除的渠道，避免国内的网络不可达改变其全局启用状态；单独手动测试返回明确的本节点排除提示。当前节点所有候选渠道都被排除时返回无可用渠道，不回退到排除项。既有异步任务仍绑定原渠道，排除配置不迁移任务，也不代替异步任务轮询节点的网络配置。

本轮验证使用真实 SQLite **3.50.4**、MySQL **8.0.45**、PostgreSQL **16.13** 及各自独立日志库，覆盖设置保存与重载、非法值拒绝、带引号/换行/中文/emoji 的题目、协议实际发送、回答持久化和用户接口过滤。节点用例覆盖优先级、重试、内存/数据库路径、全部排除、手动/自动测试跳过以及共享渠道状态不变；原来的 31 项 HTTP 转发/重试场景也在三种数据库上通过，并确认普通请求没有测试回答字段。未修改 relaykit 或数据库依赖。

```powershell
# TEST_MYSQL_DSN、TEST_POSTGRES_DSN 指向专用空测试实例。
$env:TEST_MANAGE_USER_SEPARATE_LOG_DB = '1'
foreach ($engine in @('sqlite', 'mysql', 'postgres')) {
  $env:TEST_MANAGE_USER_DIALECT = $engine
  go test ./controller -run '^(TestChannelTest.*|TestNodeChannelExclusionsRouteAndSkipHealthChecks|TestHTTPRelayRespectsModelRetryLimitsAndFinalLog)$' -count=1 -v
}
go test ./model -run '^(TestFilterCandidateIDs|TestChannelSatisfiesFilters|TestTaskPluginChannelSelectionFiltersBothCachePaths)$' -count=1
go build ./...

# web 目录
bun run test src/features/system-settings/models/__tests__/retry-limits.test.tsx src/features/usage-logs/components/__tests__
bun run typecheck
bun run i18n:sync
bun run build
```

前端 **10 个测试文件、77 项测试**通过，包含设置保存/恢复默认/校验、数字输入清空重填、回答复制、HTML 按文字显示、截断提示和管理员权限。9 个修改/新增 TypeScript 文件的 lint、保留版权头的格式检查、类型检查、Go 完整构建、前端生产构建和 Linux 预览镜像构建通过。验证日志位于忽略目录 `.local-tests/channel-tests/`；数据库与上游测试均使用独立本地环境。


## 后台 API 地址关联节点与动态渠道排除

在“系统设置 → 内容管理 → API 地址”维护地址关联节点与节点级渠道策略。各节点必须部署支持本功能的版本，连接同一主数据库，并配置稳定且唯一的 `NODE_NAME`（例如 `cn-1`）。关联可选择多个节点，但只记录管理关系，不修改 DNS、负载均衡或网络出口；选渠始终按实际处理请求的节点执行，不根据请求 Host 推断节点。

节点策略独立保存在现有 `options` 表的 `NodeChannelPolicies` 中，格式为节点名到排除渠道 ID 数组的 JSON 对象，例如 `{"cn-1":[12,34],"overseas-1":[]}`。地址关联保存在 `console_setting.api_info` 的可选 `node_names` 数组中；删除或取消关联地址不会删除节点策略。公开的状态接口不展示内部节点关联。

- **未配置后台策略**：继续使用该节点的 `NODE_EXCLUDED_CHANNEL_IDS`。
- **已配置后台策略**：完整覆盖该节点的环境变量排除列表，不取并集；空数组明确表示不排除任何渠道。
- **恢复环境变量**：删除该节点的后台策略，其他节点的策略不变。
- **动态生效**：接收保存请求的节点更新本地快照，其他节点通过已有设置同步加载，默认周期为 60 秒，无需重建容器。首次部署功能或变更 `NODE_NAME` 仍需更新应用容器。
- **生效确认**：实例心跳每 30 秒上报实际策略和来源；后台显示匹配、待同步、离线或未上报。心跳和页面轮询也有延迟，不将旧版本或离线节点视为已生效。

配置不改变渠道全局状态，继续覆盖缓存/数据库选渠、固定/亲和渠道和健康检查；全部候选被排除仍返回无可用渠道。不迁移既有异步任务，不实现海外代理或跨节点自动转发。

本次后端验证：SQLite **3.50.4**、MySQL **8.0.45**、PostgreSQL **16.13**，均使用隔离测试库及独立日志库，覆盖后台保存、非法配置拒绝、空数组覆盖、删除恢复、重复重载、选渠/健康检查、心跳上报、地址兼容及数据库写入失败时保留旧策略。无数据库结构或依赖变更。使用以下命令，三种数据库均通过；MySQL/PostgreSQL 测试库已清理。

```powershell
# TEST_MYSQL_DSN / TEST_POSTGRES_DSN 指向本地测试实例；夹具创建独立数据库。
$env:TEST_MANAGE_USER_SEPARATE_LOG_DB = '1'
foreach ($engine in @('sqlite', 'mysql', 'postgres')) {
  $env:TEST_MANAGE_USER_DIALECT = $engine
  go test ./controller -run '^(TestNodeChannelPoliciesPersistenceAndRouting|TestNodeChannelExclusionsRouteAndSkipHealthChecks)$' -count=1 -v
}
go test ./common ./setting/console_setting
go test ./model -run '^(TestFilterCandidateIDs|TestChannelSatisfiesFilters|TestTaskPluginChannelSelectionFiltersBothCachePaths)$' -count=1
go build ./...
```

前端复用 `MultiSelect`、`SettingsSwitchField`、`ErrorState`、`Dialog` 和既有渠道查询接口；原有模型价格同步专用 `ChannelSelectorDialog` 绑定端点及虚拟负数渠道，不适合节点排除，因此以共享多选组件组合真实渠道分页选择。七语言各补齐 31 个文案键。以下相关回归为 **6 文件、35 项通过**；另对既有报表测试的 HTMLElement 类型修复执行单项测试通过。12 个功能文件 lint/format、全量 typecheck 和生产构建均通过。测试需使用本次验证的 Node **24.19.0**；机器默认 Node 20 无法加载当前 jsdom 依赖。

```powershell
# web 目录，Node 24.19.0 位于 PATH 首位
bun run test src/features/system-settings/content/__tests__/node-channel-policies.test.tsx src/features/system-info/__tests__/system-tasks-panel.test.tsx src/features/keys/components/__tests__/api-addresses.test.tsx src/components/multi-select/__tests__
bun run test src/features/dashboard/components/__tests__/business-report.test.tsx
bun run typecheck
bun run i18n:sync
bun run build
```
