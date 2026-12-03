# 飞心开发者文档

飞心同时提供三类文档：

- **使用指南**：控制台的数据看板、API 密钥、聊天入口、游乐场、各类日志、钱包、个人设置、定价与客服。
- **AI 应用**：常用工具的配置教程，包括 AI 编程、桌面客户端、知识库、聊天机器人、翻译工具和自动化平台。
- **AI 文档**：按任务调用文本、视觉、图片、语音、向量、重排序和异步视频模型的接口说明。

API 地址统一为 `https://api.flystarai.com`，API Key 使用飞心控制台「API 密钥」创建的令牌。文中的 `<CHAT_MODEL>` 等占位符须替换为平台中的实际模型 ID；`gpt-image-2` 是图片调用示例，使用前确认当前令牌可访问该模型。模型是否开放、支持哪些参数以及使用价格，以平台当前的模型说明和账号权限为准。

<!-- guide -->

## 数据看板

> 登录后进入控制台，左侧「常规 → 概览」与「常规 → 数据看板」汇总当前账户的调用量、消耗和请求统计；管理员还可以在「管理员 → 经营报表」查看全站数据。

概览页按时间范围展示请求数、消耗额度、Token 用量和成功率，数据看板则按模型维度拆分调用趋势，用来判断哪些模型消耗最多、哪些请求失败。切换顶部的时间范围会同时刷新所有卡片和图表。

![数据看板](https://static.world-m2m.com.cn/flystar/docs/screenshots/1796112615738-dashboard.png)

查看时注意三点：

1. 统计只包含当前账户有权限看到的请求汇总。
2. 消耗按实际结算记录汇总，充值和赠送额度不计入模型消耗。
3. 图表中的时间按浏览器所在时区展示，跨时区协作时先确认时区。

数据看板只用于观察趋势，逐条排查请求请到「使用日志」按模型、令牌和时间筛选。

## API 密钥

> 「常规 → API 密钥」用于创建、查看和编辑调用模型接口所需的令牌，对应控制台地址 `/keys`。API Key 只在这里创建，个人资料中的登录凭据不能用于模型调用。

创建步骤：

1. 点击右上角「创建 API 密钥」，填写名称，可以选择单分组，全局分组和多分组。如果想一个key用多个不同分组模型请选多分组。
2. 按需设置额度上限、过期时间和 IP 白名单；不确定时先留空，后续可以再改。
3. 保存后复制生成的密钥，立即保存到密码管理器或服务端环境变量。
4. 如果企业需要知道每个key的实际用量，可以点击右上角的用量统计，查看每个key的使用情况。

![API密钥](https://static.world-m2m.com.cn/flystar/docs/screenshots/1796112732422-api-keys.png)

![新建密钥](https://static.world-m2m.com.cn/flystar/docs/screenshots/1796112811439-add-key.png)

列表中的每一行显示密钥名称、分组、已用额度、剩余额度和最近使用时间。点击「编辑」可以调整额度与限制，点击「禁用」会立即停止该令牌的调用，删除后无法恢复。

令牌安全要求：

- 一个应用使用一个独立令牌，便于单独限流和吊销。
- 不要把完整密钥写入代码仓库、前端代码、截图、聊天记录或公开日志。
- 怀疑泄露时先禁用再删除，然后检查使用日志中的异常调用。
- 密钥只在创建时完整显示一次，遗失后只能重新生成。

## 聊天

> 「聊天 → 聊天」提供常用聊天应用的快捷入口，用当前账户的 API Key 和接口地址一键打开应用，或把配置导入到本地客户端。

列表会读取平台配置的聊天应用模板，点击后按应用支持的协议生成跳转链接或配置。需要导入配置的应用要先在本地安装对应客户端；也可以按「AI 应用」中的教程手动填写地址、密钥和模型。

使用前确认：

1. 已经创建可用的 API Key，并包含要使用的模型分组。
2. 本地客户端版本支持导入链接，浏览器弹出打开外部应用时选择允许。
3. 导入后检查客户端中的接口地址是否为 `https://api.flystarai.com` 或 `https://api.flystarai.com/v1`，与对应教程一致。

跳转只携带配置，不会替你安装软件；应用内的模型选择、上下文和工具权限仍由客户端自己管理。

## 游乐场

> 「聊天 → 游乐场」是控制台内置的调试页面，可以直接选择模型、调整参数并发送请求，适合在不写代码的情况下验证令牌和模型是否可用。

使用步骤：

1. 打开游乐场，在模型选择器中选择要测试的模型。
2. 选择已启用的令牌，按需调整温度、最大输出等参数。
3. 输入测试消息发送，确认能够正常返回。

![游乐场](https://static.world-m2m.com.cn/flystar/docs/screenshots/1796113140108-playgroud.png)

游乐场走的是与 API 相同的计费链路，每次发送都会产生真实消耗。排查时先用一句短消息确认连通，再逐步加入系统提示、图片或工具调用。

如果返回 401，检查所选令牌是否有效；返回 403 或模型不存在，检查令牌分组是否包含该模型；返回 429，说明触发了速率限制，降低频率后重试。

## 使用日志

> 「常规 → 使用日志」按请求记录令牌分组、模型、消耗和结果，页面内再分为「通用日志」「绘图日志」「任务日志」三个标签页；这里只显示当前账户有权查看的调用记录，是排查计费和失败原因的主要入口。

每一行对应一次模型请求，包含时间、模型 ID、令牌名称、分组、提示与补全 Token、消耗额度和状态。点击记录可以展开请求详情，查看错误的 HTTP 状态与返回正文。

![使用日志](https://static.world-m2m.com.cn/flystar/docs/screenshots/1796113380617-usage-logs.png)

常用筛选方式：

- 按时间范围定位某次调用，跨时区时先确认页面时区。
- 按模型或令牌筛选，区分是单个应用的问题还是全局问题。
- 按状态筛选失败请求，结合错误正文判断是参数、权限还是上游问题。

日志存在延迟，刚发出的请求可能几秒后才出现。日志只用于核对，不包含完整密钥；分享排障信息时不要附带 Authorization 请求头。

## 任务日志

> 「常规 → 任务日志」（或「使用日志」中的「任务日志」标签页）记录视频生成、音乐生成等异步任务，对应平台的任务协议，与同步的文本和图片请求分开管理。

任务日志按任务 ID 展示提交时间、模型、状态、进度和结果地址。异步任务需要先提交再轮询，日志中的状态就是平台向上游查询后的结果。

处理异步任务时注意：

- 提交成功后立即保存任务 ID，后续查询和下载都依赖它。
- 任务处于排队或生成中时不要重复提交，避免重复计费。
- 查询到终态后再下载结果，链接过期需要重新查询。
- 失败的请求先看错误正文，再决定修改参数还是换模型重试。

视频和音乐模型的价格通常按次或按秒计算，提交前确认当前分组的价格与额度。

## 钱包

> 「个人 → 钱包」用于充值、兑换码兑换、查看余额和推荐奖励，是账户额度的唯一入口。

页面顶部显示当前余额、累计充值和累计消耗。充值区可以选择支付方式与金额，确认后跳转到对应的支付页面；兑换码区输入卡密后立即到账。

![钱包](https://static.world-m2m.com.cn/flystar/docs/screenshots/1796113542031-wallet.png)

充值与额度说明：

- 充值比例1:1，充值1块钱，到账1美金。
- 充值到账后无需刷新令牌，额度限制按令牌自身设置独立计算。
- 偶尔会出包月订阅，具体使用规则可看订阅的描述；我的订阅里可以设置扣款的顺序；
- 兑换码一次性使用，兑换后不能撤回。

支付遇到问题时先确认订单状态，再联系客服并提供订单号和时间，最好发送完整支付凭证截图。

## 个人设置

> 「个人 → 个人资料」与「个人 → 安全与访问」用于查看账号信息、绑定登录方式、修改密码和管理安全设置。

个人资料页展示用户名、角色、注册时间和当前分组。可用模型区域列出当前账户可以调用的模型，点击模型名可以复制模型 ID，配置应用时直接粘贴。

![个人资料](https://static.world-m2m.com.cn/flystar/docs/screenshots/1796113954781-profile.png)

其它设置包括：

- 通知设置：配置接收通知的方式，平台支持邮件和 Webhook 时按提示填写。
- 接受未定价模型：控制是否接受未单独设置价格的模型，关闭后这类模型不会出现在可用列表中。

## 定价

> 顶部导航「模型广场」或地址 `/pricing` 展示模型的基础价格与计价类型，是选择模型和控制成本的参考。

模型卡片显示模型 ID、输入输出单价和计价方式。点击卡片可以查看官方定价、不同分组的实际消耗价格，以及动态计费或按次计费的说明。

![模型广场](https://static.world-m2m.com.cn/flystar/docs/screenshots/1796115293867-pricing.png)

查看价格时注意：

1. 实际扣费 = 模型价格 × 分组倍率 × 用量，分组倍率在令牌或用户分组中配置。
2. 缓存命中的输入、图片张数、视频秒数等计费口径以模型说明为准。
3. 状态是绿色每个点代表一个小时，绿色表示当前时间用户使用成功率100%

## 联系客服

> 控制台任意页面右上角都有「联系客服」按钮，可咨询账户、充值、额度、接口接入和使用日志等问题。

点击右上角的「联系客服」打开对话框，扫码或复制客服账号。咨询时准备好账号、请求时间和具体问题，涉及调用失败时附上模型 ID、接口路径、HTTP 状态和错误正文。

![联系客服](https://static.world-m2m.com.cn/flystar/docs/screenshots/1796114124092-support.png)


支持范围：

- 账户、充值、余额、API Key、接口可用性和调用记录等平台服务问题。
- 平台文档中的接口用法、参数和错误含义。

第三方客户端、本地环境、网络代理、脚本改造、私有部署和机器人配置属于应用侧问题，请先按「AI 应用」中的对应教程排查；需要代为配置时按客服说明申请技术支持。

客服工作时间以控制台公告为准，非工作时间提交的问题会在下一个工作时段处理。

<!-- apps -->

## WorkBuddy

> AI 编程工具 · 腾讯 WorkBuddy 办公 Agent，通过自定义 OpenAI 兼容供应商接入。



1. 点左下角的个人名字进入设置页面。

![设置页面](https://static.world-m2m.com.cn/flystar/docs/screenshots/1796115637499-workbuddy-1.png)

![设置页面2](https://static.world-m2m.com.cn/flystar/docs/screenshots/1796115663368-workbuddy-2.PNG)

2. 在设置里找到模型，添加模型，提供商拉到最下面，选择一个自定义模型。

![模型](https://static.world-m2m.com.cn/flystar/docs/screenshots/1796115709549-workbuddy-3.PNG)

![自定义模型](https://static.world-m2m.com.cn/flystar/docs/screenshots/1796115728016-workbuddy-4.png)

![自定义模型2](https://static.world-m2m.com.cn/flystar/docs/screenshots/1796115749653-workbuddy-5.png)

3. 在api平台创建key

![API密钥](https://static.world-m2m.com.cn/flystar/docs/screenshots/1796112732422-api-keys.png)

![新建密钥](https://static.world-m2m.com.cn/flystar/docs/screenshots/1796112811439-add-key.png)

4. 填写url，key，模型名称
https://api.flystarai.com/v1
上图复制api key信息。
模型名字跟分组里的模型保持一致。具体可以在模型广场里查看模型名字。比如codex分组里可以用gpt模型
那么模型名称就可以填gpt-6.1-sol

![模型广场](https://fwsfhd63k9g.feishu.cn/d9c0c341-87b3-47fd-ac0b-62df93b03b4f)

总结： WorkBuddy 的“设置 → 模型 → 自定义模型 → 添加模型”中选择“自定义”供应商：

| WorkBuddy 配置项 | 填写内容 |
| --- | --- |
| 供应商 | `自定义` |
| 接口地址 | `https://api.flystarai.com/v1` |
| API Key | 飞心 API Key |
| 模型名称 | 模型广场中的准确模型 ID |

WorkBuddy 的自定义模型只支持 OpenAI 兼容协议，接口地址必须带 `/v1`，不要填写 `/v1/messages`。高级配置中勾选“工具调用”；“图片输入”和“思考模式”只在模型支持时勾选；“仅思考模式”和“自定义协议”不要勾选。点击“测试连接”通过后保存，在对话模型选择器中选中该模型并发送测试消息。

## Claude Code

> AI 编程工具 · Anthropic 官方终端、桌面 App 与 VS Code 扩展，通过 Anthropic Messages 协议接入飞心。

### 1. 开始前准备

1. 已在飞心控制台「API 密钥」创建好 API Key（`sk-` 开头），并确认令牌所属分组包含可用的 Claude 模型、账户额度充足。
2. 按你的使用习惯选择下方的接入方式（终端命令行 / 桌面 App / VS Code 扩展）；三种方式可共用同一个飞心 API Key。

### 2. 方式一：终端命令行（macOS / Windows / Linux）

安装 Claude Code CLI 并确认版本：

```bash
# macOS / Linux 终端
curl -fsSL https://claude.ai/install.sh | bash
claude --version
```

```powershell
# Windows 原生 PowerShell（普通窗口即可，无需管理员）
irm https://claude.ai/install.ps1 | iex
claude --version
```

在 `~/.claude/settings.json`（Windows 为 `%USERPROFILE%\.claude\settings.json`）中配置以下两项：

| 配置项 | 填写内容 |
| --- | --- |
| `ANTHROPIC_BASE_URL` | `https://api.flystarai.com` |
| `ANTHROPIC_AUTH_TOKEN` | 飞心控制台创建的 API Key |

```json
{
  "env": {
    "ANTHROPIC_BASE_URL": "https://api.flystarai.com",
    "ANTHROPIC_AUTH_TOKEN": "sk-你的飞心密钥"
  }
}
```

`ANTHROPIC_BASE_URL` **不要带 `/v1`**，Claude Code 会自行拼接 `/v1/messages`。同时**不要设置 `ANTHROPIC_API_KEY`**：该变量会优先生成 `x-api-key` 请求头，旧密钥会导致 401。`settings.json` 中的值优先于终端环境变量。

保存后**关闭当前终端并重新打开一个新窗口**，运行 `claude`，输入 `/status` 确认 `Anthropic base URL` 显示为 `https://api.flystarai.com`。

### 3. 方式二：Claude 桌面 App（macOS / Windows）

Linux 暂无官方桌面 App，请使用上方的终端命令行或下方的 VS Code 扩展。

1. 前往 [claude.ai/download](https://claude.ai/download) 下载并安装官方 Claude 桌面 App（支持聊天、Cowork 与 Claude Code）。
2. 按照「方式一」的格式，在本机 `~/.claude/settings.json`（Windows 为 `%USERPROFILE%\.claude\settings.json`）中写入 `ANTHROPIC_BASE_URL` 与 `ANTHROPIC_AUTH_TOKEN`。
3. **完全退出并重新打开 Claude 桌面 App**（仅关闭窗口不生效）：
   - macOS：按 `⌘ + Q` 完全退出后重新打开。
   - Windows：在屏幕右下角系统托盘右键点击 Claude 图标 →「退出」，再重新打开。

### 4. 方式三：VS Code 扩展

VS Code 的 Claude Code 扩展在登录检查时不读取 `~/.claude/settings.json`。

1. 安装 VS Code 后，在左侧「扩展」面板搜索并安装 `Claude Code`（发布者：Anthropic）。
2. 在 VS Code 用户设置 `settings.json` 中加入以下配置：

```json
"claudeCode.environmentVariables": [
  { "name": "ANTHROPIC_BASE_URL", "value": "https://api.flystarai.com" },
  { "name": "ANTHROPIC_AUTH_TOKEN", "value": "sk-你的飞心密钥" }
]
```

3. 使用菜单「退出 / Quit」**完全退出 VS Code 再重新打开**（只关窗口不够），点开侧边栏 Claude Code 面板即可直接对话。

### 5. 装好后的常用操作

- **切换模型**：桌面 App 在输入框旁的模型菜单中选择；终端 / VS Code 中输入 `/model` 切换，所选模型需在当前飞心 API Key 的可用分组内。
- **查看用量**：登录飞心控制台，在「使用日志」或「数据看板」中查看请求记录与额度消耗。

### 6. 常见问题排查

| 现象 | 处理方式 |
| --- | --- |
| 终端输入 `claude` 提示找不到命令 | 关掉当前终端窗口，重新打开一个新窗口再试；仍不行可重跑一次对应系统的安装命令 |
| 桌面 App / VS Code 打开后仍要求登录 Anthropic | 需要**完全退出**后重开：macOS 按 `⌘ + Q`，Windows 右键托盘图标 →「退出」，VS Code 用菜单「退出 / Quit」 |
| 提示 401 / 403 或鉴权失败 | 检查系统环境变量是否残留 `ANTHROPIC_API_KEY`；确认 `ANTHROPIC_BASE_URL` 未多写 `/v1`；确认飞心 API Key 有效且额度充足 |
| 连不上或报 `connection dropped` | 检查本机网络代理或加速器（如 TUN 模式冲突或同时开启多个代理软件），可切换节点或临时关闭后重试 |

## Codex CLI

> AI 编程工具 · OpenAI 命令行 AI 编程助手，通过 Responses 协议接入飞心。

### 1. 准备与安装

1. 已在飞心控制台「API 密钥」创建好 API Key（`sk-` 开头），确认令牌分组包含目标模型且额度充足。
2. macOS / Linux 使用终端；Windows 请使用**原生 PowerShell**。
3. 安装 Codex CLI 并确认版本：

```bash
npm i -g @openai/codex
codex --version
```

### 2. 写入配置文件

编辑 `~/.codex/config.toml`（或由 `$CODEX_HOME` 指定的目录）。Windows 原生环境为 `%USERPROFILE%\.codex\config.toml`；使用 WSL 时请写入 WSL 用户目录，而不是 Windows 用户目录：

```toml
model = "<MODEL_ID>"
model_provider = "feixin"
model_reasoning_effort = "high"

[model_providers.feixin]
name = "飞心"
base_url = "https://api.flystarai.com/v1"
wire_api = "responses"
supports_websockets = false
experimental_bearer_token = "sk-你的飞心密钥"
```

配置要点：

- `base_url` **必须保留 `/v1`**：Codex 只会在后面追加 `/responses`，不会自动补 `/v1`。
- `wire_api` 填 `responses`；如果目标模型不支持 Responses 协议，请更换支持 Responses 的模型，或改用支持 Chat Completions 的客户端。
- 不要把密钥写进 `auth.json`，新版 Codex 从当前 Provider 的 `experimental_bearer_token` 读取鉴权信息。

### 3. 验证是否接上

1. 完全退出并重新打开终端，执行 `codex` 启动。
2. **新建会话 / 新线程**（旧会话可能仍沿用之前的请求地址）。
3. 发送一条简单消息，成功后在飞心控制台「使用日志」中确认请求记录与消耗。

### 4. 常见问题排查

| 现象 | 处理方式 |
| --- | --- |
| 鉴权失败 / 401 | 核对 `config.toml` 中的 `experimental_bearer_token` 是否为有效的飞心 Key（`sk-` 开头）；确认未在 `auth.json` 中残留旧密钥；确认账户与令牌额度充足 |
| 仍走官方或其它地址 | **新建会话 / 新线程**；完全退出终端重开；检查是否存在多份 `config.toml`（如 WSL 与 Windows 各一份）或 `CODEX_HOME` 指向了其他目录 |
| 请求报错或协议不兼容 | 确认 `base_url` 包含 `/v1` 且 `wire_api = "responses"`；确认 `<MODEL_ID>` 属于飞心模型广场中的可用模型且支持 Responses 协议 |
| 额度消耗较快 | 长上下文、多轮连续对话或 `model_reasoning_effort = "high"` 会加快额度消耗；可精简上下文或调低推理强度 |
| Windows 命令或配置异常 | 确认在原生 PowerShell 中操作，原生配置文件路径为 `%USERPROFILE%\.codex\config.toml` |

## Codex 客户端

> AI 编程工具 · Codex 桌面客户端与 IDE 插件，读取本机 `~/.codex` 配置。

Codex 桌面客户端（macOS / Windows）和 IDE 插件与 Codex CLI 共用 `~/.codex/config.toml`（Windows 原生环境为 `%USERPROFILE%\.codex\config.toml`；Windows 桌面版内置 CLI 通常位于 `%LOCALAPPDATA%\Programs\OpenAI\Codex\bin\codex.exe`）。按上方「Codex CLI」章节写入飞心 Provider 后，客户端会自动读取同一份配置。

1. **完全退出** Codex 桌面客户端或 IDE（macOS 按 `⌘ + Q`，Windows 在系统托盘右键退出，只关闭窗口不够）。
2. 确认 `~/.codex/config.toml`（或 `%USERPROFILE%\.codex\config.toml`）中的 `model_provider` 已指向 `feixin`。
3. 重新打开客户端。若首次启动遇到登录提示，请先完成客户端解锁，不要继续使用官方订阅会话，切回配置文件中的飞心 Provider，并在模型选择器中选择对应的模型 ID。
4. **新建会话 / 新线程**，发送一条只读测试消息，在飞心控制台「使用日志」中确认请求已走飞心。

桌面版模型选择器可能显示 `Custom`，这是自定义 Provider 的正常显示方式，实际模型以 `config.toml` 中的 `model` 为准。如果客户端仍请求官方地址，请检查是否存在多份 `config.toml`（例如 WSL 与 Windows 各一份），以及 IDE 设置中是否覆盖了 Codex 的配置目录（`CODEX_HOME`）。

## CC Switch

> AI 编程工具 · 统一管理 Claude Code、Codex、Gemini CLI、OpenCode 等工具的供应商配置。

选择“添加供应商”或“创建自定义供应商”，按工具分别填写：

| 工具 | API 地址 | 协议 |
| --- | --- | --- |
| Claude Code | `https://api.flystarai.com` | Anthropic Messages |
| Codex | `https://api.flystarai.com/v1` | Responses |
| Gemini CLI | `https://api.flystarai.com` | Gemini 原生 |
| 其他 OpenAI 兼容工具 | `https://api.flystarai.com/v1` | Chat Completions |

粘贴 API Key，模型 ID 从飞心模型广场复制，保存后启用该供应商。Claude Code 通常立即生效；Codex 和 Gemini CLI 需要重启对应 CLI，Codex 桌面版需要完全退出后重新打开。当前 CC Switch 版本如果没有飞心预设，按上表手动填写即可，不要沿用其他服务商的预设。

## Cline

> AI 编程工具 · VS Code 的 AI 编程助手，通过 OpenAI Compatible 模式接入。

在 VS Code 中安装 Cline 扩展后，打开设置并填写：

| Cline 配置项 | 填写内容 |
| --- | --- |
| API Provider | `OpenAI Compatible` |
| Base URL | `https://api.flystarai.com/v1` |
| API Key | 飞心 API Key |
| Model ID | 模型广场中的准确模型 ID |

必须选择 `OpenAI Compatible`，不要选择普通的 OpenAI 固定地址。填好 Base URL 和 API Key 后，Cline 会请求 `/v1/models`；列表加载成功后可以直接选择模型，加载失败时手动填写完整模型 ID。`Base URL` 只填到 `/v1`，不要填写 `/v1/chat/completions`。首次测试先发送只读消息，例如“请只回复连接成功，不要修改文件”，再在飞心使用日志中确认请求。

## Continue

> AI 编程工具 · 开源 IDE AI 编程助手，通过 `config.yaml` 接入。

在 Continue 的 `config.yaml` 中增加模型。保留文件中原有的其他配置，只添加需要的内容：

```yaml
name: 飞心
version: 1.0.0
schema: v1

models:
  - name: 飞心 Chat
    provider: openai
    model: <MODEL_ID>
    apiBase: https://api.flystarai.com/v1
    apiKey: ${{ secrets.OPENAI_API_KEY }}
    useResponsesApi: false
    roles:
      - chat
      - edit
      - apply
    capabilities:
      - tool_use
```

`apiBase` 固定填到 `/v1`，密钥放在 `.env` 的 `OPENAI_API_KEY` 中，不要把明文写入 `config.yaml`。`useResponsesApi: false` 让 Continue 使用兼容性更广的 `/chat/completions`；只有确认所选模型支持 Responses 时才改为 `true`。`capabilities` 中的 `tool_use` 只在模型确实支持工具调用时添加，否则 Agent 模式可能报错。保存后重新加载 IDE，在模型列表中选择“飞心 Chat”并测试一次普通对话。

## Aider

> AI 编程工具 · 终端 AI 结对编程助手，通过 OpenAI 兼容端点接入。

安装后在用户主目录的 `.env`（Windows 为 `%USERPROFILE%\.env`）中追加：

```bash
AIDER_MODEL=openai/<MODEL_ID>
AIDER_OPENAI_API_BASE=https://api.flystarai.com/v1
AIDER_OPENAI_API_KEY=sk-你的飞心密钥
```

`AIDER_MODEL` 必须保留 `openai/` 前缀。进入 Git 仓库后运行 `aider`，先发送只读任务验证连接。临时切换模型时使用：

```bash
aider --model openai/<OTHER_MODEL_ID>
```

如果系统环境变量中已经存在 `OPENAI_BASE_URL`，Aider 使用的 LiteLLM 会优先读取它，导致请求发到其他地址。请删除该变量，或在同一个 `.env` 中追加 `OPENAI_BASE_URL=https://api.flystarai.com/v1`。项目目录中的 `.env` 优先级更高，使用时加入 `.gitignore`。

## VS Code

> AI 编程工具 · 用 REST Client 扩展在 `.http` 文件中直接调用飞心，密钥运行时输入，不写入文件。

安装 REST Client 扩展（`humao.rest-client`），新建 `feixin.http`：

```http
@baseUrl = https://api.flystarai.com/v1
@model = <MODEL_ID>

### 飞心 Chat Completions
# @prompt password 粘贴飞心 API Key（输入时自动隐藏）
POST {{baseUrl}}/chat/completions
Authorization: Bearer {{password}}
Content-Type: application/json

{
  "model": "{{model}}",
  "messages": [
    {
      "role": "user",
      "content": "请用一句话介绍你自己。"
    }
  ],
  "stream": false
}
```

把光标放在请求区域，点击 Send Request 或按 `Ctrl+Alt+R`（macOS 为 `Command+Option+R`），在弹窗中粘贴密钥。REST Client 会把最近请求历史保存在本机 `~/.rest-client/history.json`，其中包含实际的 Authorization 请求头；在共享电脑上测试后，执行 `Rest Client: Clear Request History` 清理历史。分享 `.http` 文件前确认没有写入明文密钥。

## TRAE

> AI 编程工具 · AI 编程助手，通过自定义模型接入。

在 TRAE 的“设置 → 模型 → 添加模型”中选择“自定义配置”：

| TRAE 配置项 | 填写内容 |
| --- | --- |
| API 格式 | `OpenAI Chat Completions` |
| 完整 URL | 关闭 |
| 自定义请求地址 | `https://api.flystarai.com/v1` |
| 模型 ID | 模型广场中的准确模型 ID |
| API 密钥 | 飞心 API Key |
| 多模态 | 仅模型支持图片输入时开启 |

如果打开“完整 URL”，请求地址改为 `https://api.flystarai.com/v1/chat/completions`，两种模式不要同时使用。使用 Claude 模型并选择 Anthropic Messages 格式时，完整 URL 关闭则填 `https://api.flystarai.com`，打开则填 `https://api.flystarai.com/v1/messages`。添加后在模型列表中启用，新建对话时关闭 Auto Mode 并手动选择该模型；Auto Mode 只会调用 TRAE 内置模型。

## ZCode

> AI 编程工具 · 智谱 ZCode 桌面编程 Agent，按协议填写 Base URL。

在“设置 → 模型设置 → 添加供应商 → 创建自定义供应商”中按 API 格式分别创建供应商。ZCode 不会自动去掉或补全路径，Base URL 必须与格式匹配：

| API 格式 | Base URL | 实际请求地址 |
| --- | --- | --- |
| Anthropic Messages | `https://api.flystarai.com` | `https://api.flystarai.com/v1/messages` |
| Responses | `https://api.flystarai.com/v1` | `https://api.flystarai.com/v1/responses` |
| Chat Completions | `https://api.flystarai.com/v1` | `https://api.flystarai.com/v1/chat/completions` |

不要在 Base URL 后面再写 `/chat/completions`、`/responses` 或 `/v1/messages`，否则会拼出重复路径。每个供应商分别填写 API Key，点击“添加模型”手动填写模型 ID 和上下文窗口，打开启用开关。用只读任务测试后，在飞心使用日志中核对模型和请求时间。

## DeepSeek Harness

> AI 编程工具 · DeepSeek Harness Web UI，通过自定义 Responses 协议接入。

在 DeepSeek Harness Web UI 中点击“设置 → 模型 → 添加模型提供商”，切换到“自定义模型 API”：

| 配置项 | 填写内容 |
| --- | --- |
| Provider ID | `feixin` |
| 显示名称 | `飞心` |
| API 地址 | `https://api.flystarai.com/v1` |
| API 协议 | `OpenAI Responses` |
| API 密钥 | 飞心 API Key |
| 模型目录 | 模型广场中的准确模型 ID |

Provider ID 必须以小写字母开头，保存后不要随意修改。API 地址填写到 `/v1`，不要追加 `/responses`。在“模型目录”中添加至少一个模型；需要图片输入时，在模型选项中同时勾选“文本”和“图片”，保存后新建会话再测试。选择工作区后先发送只读任务，确认模型能够回复并能在飞心使用日志中看到请求。

## Factory Droid CLI

> AI 编程工具 · Factory AI 的命令行软件工程代理，通过自定义模型（BYOK）接入。

安装 Droid CLI。Windows 在 PowerShell 中执行：

```bash
irm https://app.factory.ai/cli/windows | iex
```

macOS / Linux 执行：

```bash
curl -fsSL https://app.factory.ai/cli | sh
```

Droid 通过 `~/.factory/settings.json`（Windows 为 `%USERPROFILE%\.factory\settings.json`）中的 `customModels` 接入第三方模型。文件已存在时只合并 `customModels` 数组，保留其他设置：

```json
{
  "customModels": [
    {
      "model": "<MODEL_ID>",
      "displayName": "飞心模型",
      "baseUrl": "https://api.flystarai.com/v1",
      "apiKey": "sk-你的飞心密钥",
      "provider": "openai",
      "maxOutputTokens": 32000
    }
  ]
}
```

`provider` 为 `openai` 时 `baseUrl` 必须带 `/v1`；使用 Claude 模型时可改为 `provider: anthropic`，此时 `baseUrl` 填 `https://api.flystarai.com`，不带 `/v1`。`maxOutputTokens` 按模型实际输出上限填写。旧版 `~/.factory/config.json` 只在启动时复制到 `settings.json`，之后修改不再生效，请以 `settings.json` 为准。

保存后重新启动 `droid`，输入 `/model`，在 Custom models 分组中选择刚添加的模型；不切换时 Droid 会使用 Factory 官方模型，请求不经过飞心。Droid CLI 需要登录 Factory 官方账号（免费）后才能使用。

## Cherry Studio

> 桌面客户端 · 支持多模型对话的桌面 AI 客户端。

在“设置 → 模型服务”中启用内置的 `New API` 服务商，或添加 OpenAI 兼容服务商：

| 配置项 | 填写内容 |
| --- | --- |
| API 密钥 | 飞心 API Key |
| API 地址 | `https://api.flystarai.com` |
| 模型 | 从飞心同步后选择准确模型 ID |

Cherry Studio 的 New API 服务商会按协议自动补 `/v1` 或 `/v1beta`，因此 API 地址填根地址即可；如果使用普通 OpenAI 兼容服务商，则按界面要求填写 `https://api.flystarai.com/v1`。不要以 `#` 结尾，也不要粘贴 `/chat/completions`。添加后在模型列表点击“同步模型”，逐个添加需要的模型，返回聊天页面选择该模型。使用图片生成模型时，按模型实际协议选择正确的服务商和模型类型；只支持 Gemini 原生调用的图片模型不能通过 OpenAI 生图接口调用。

## Chatbox

> 桌面客户端 · 跨平台 AI 客户端。

在“设置 → 模型提供方 → 添加自定义提供商”中填写：

| Chatbox 配置项 | 填写内容 |
| --- | --- |
| API 模式 | `OpenAI API 兼容` |
| API 密钥 | 飞心 API Key |
| API 主机 | `https://api.flystarai.com/v1` |
| API 路径 | 留空 |
| 模型 ID | 模型广场中的准确模型 ID |

`API 主机` 和 `API 路径` 是两个独立字段。主机填到 `/v1`，路径留空，Chatbox 会使用默认的 `/chat/completions`；不要把完整地址同时写入两个字段。点击“检查”并选择刚添加的模型，显示连接成功后回到对话页面测试。视觉、推理、工具使用等能力开关只在模型确实支持时勾选。

## NextChat

> 桌面客户端 · 轻量跨平台聊天客户端，应用会自动拼接 `v1/chat/completions`。

| NextChat 配置项 | 填写内容 |
| --- | --- |
| 模型服务商 | `OpenAI` |
| 接口地址 | `https://api.flystarai.com` |
| API Key | 飞心 API Key |
| 自定义模型名 | `-all,+<MODEL_ID>@OpenAI` |
| 默认模型 | 刚添加的飞心模型 |

`-all` 会隐藏 NextChat 内置模型，`@OpenAI` 强制该模型走上面配置的 OpenAI 兼容接口。多个模型写成 `-all,+<MODEL_ID_A>@OpenAI,+<MODEL_ID_B>@OpenAI`。自托管部署可以使用环境变量：

```bash
OPENAI_API_KEY=<飞心 API Key>
BASE_URL=https://api.flystarai.com
CODE=<访问密码>
CUSTOM_MODELS=-all,+<MODEL_ID>@OpenAI
DEFAULT_MODEL=<MODEL_ID>
```

公开部署时必须设置 `CODE`，否则任何拿到网址的人都能消耗账户余额。接口地址多写 `/v1` 会拼成 `/v1/v1/chat/completions`，出现该路径时删掉接口地址末尾的 `/v1`。

## LobeHub

> 桌面客户端 · AI Agent 与模型工作台，使用内置 New API 服务商连接飞心。

LobeHub 的新版本内置 `New API` 服务商，飞心兼容该接口：

| LobeHub 配置项 | 填写内容 |
| --- | --- |
| 启用 New API | 开启 |
| API Key | 飞心 API Key |
| API 地址 | `https://api.flystarai.com` |
| 模型列表 | 获取后打开需要的模型 |
| 使用 Responses API 规范 | 默认关闭 |

API 地址不要带 `/v1`，LobeHub 会按模型类型自动补充路径。填写后点击“获取模型列表”，再在“连通性检查”中选择一个飞心模型测试；默认的 `gpt-4o-mini` 可能不在账户模型列表中，直接检查会失败。普通聊天保持 Responses 规范关闭，只有模型明确支持 Responses 时再开启。模型需要识图时，在模型设置中勾选“支持视觉识别”后才能上传图片。

## DeepChat

> 桌面客户端 · 全功能 AI Agent 客户端，内置 New API 服务商。

打开 DeepChat“设置 → 服务商设置”，在列表中找到内置的 `New API`（不要使用“添加自定义服务商”），点击“编辑连接”：

| DeepChat 配置项 | 填写内容 |
| --- | --- |
| API URL | `https://api.flystarai.com` |
| API Key | 飞心 API Key |
| 模型 | 保存后点击“刷新模型”，按需启用 |

New API 服务商会自动补 `/v1`，API URL 填 `https://api.flystarai.com` 即可，填 `https://api.flystarai.com/v1` 也可以。保存后点击“测试连接”，选择一个模型点击“开始测试”，提示“模型测试成功”即配置正确。再打开 New API 右侧的“启用”开关，点击“刷新模型”→“全部启用”，即可在对话中选择使用。

如果一定要用“添加自定义服务商”，API 类型选 `OpenAI Completions`，API 地址必须填 `https://api.flystarai.com/v1`，不带 `/v1` 会请求失败。识图时，DeepChat 只把模型列表中名称旁带眼睛图标的模型当作看图模型；没有图标时点击该模型右侧齿轮打开“视觉能力”再保存。只为确实支持图片输入的模型打开“视觉能力”。

## Open WebUI

> 桌面客户端 · 开源自托管 AI 对话平台。

管理员进入“管理员面板 → 设置 → 外部连接”，在“管理 OpenAI 接口连接”右侧点击 `+`：

| Open WebUI 配置项 | 填写内容 |
| --- | --- |
| 连接类型 | 外部 |
| URL | `https://api.flystarai.com/v1` |
| 认证方式 | Bearer |
| API 密钥 | 飞心 API Key |
| 接口类型 | `Chat Completions` |
| 提供商 | 默认 |
| 模型 ID | 留空包含全部模型，或手动添加准确模型 ID |

URL 必须保留 `/v1`。点击 URL 右侧的刷新图标，出现“已验证服务器连接”后保存；回到新对话页面选择飞心模型并发送测试消息。自托管部署也可以使用环境变量：

```bash
OPENAI_API_BASE_URL=https://api.flystarai.com/v1
OPENAI_API_KEY=<飞心 API Key>
```

这些变量是持久化配置，只在首次启动时写入数据库；已经运行的实例请直接在管理面板中修改。只有确认模型支持 Responses API 时才把接口类型切换为 Responses，URL 仍填写 `/v1`。

## AionUi

> 桌面客户端 · 免费开源的桌面办公 Agent，支持多种 AI 代理。

打开 AionUi 设置页面，进入“模型”页，点击右上角“添加模型”：

| AionUi 配置项 | 填写内容 |
| --- | --- |
| 模型平台 | `自定义` |
| API 请求地址 | `https://api.flystarai.com/v1`（必须带 `/v1`） |
| 完整 URL | 关闭 |
| API Key | 飞心 API Key |
| 模型名称 | 下拉选择，可一次选多个 |
| 视觉输入、OpenAI 请求接口 | 保持“自动识别” |

点击“确定”后，“自定义”平台下会列出刚添加的模型，开关为打开状态即可使用。回到聊天页面选择 Aion CLI 助手，再在右上角选择飞心模型开始对话；AionUi 目前只有 Aion CLI 使用这里添加的模型，Claude Code、Codex 等代理使用各自的内置配置。

选中 `claude-*` 模型时 AionUi 会自动切换为 Anthropic 协议，请手动改回 OpenAI，否则请求会变成 `https://api.flystarai.com/v1/v1/messages` 并返回 404。识图时选择支持图片输入的模型，把图片拖入或粘贴到输入框后提问。

## OpenClaw

> 桌面客户端 · 自托管 AI 助手平台，支持多渠道 AI 代理管理。

OpenClaw 通过 `models.providers` 接入自定义模型网关。安装并启动 Gateway 后，把密钥写入 `~/.openclaw/.env`，不要只依赖终端中的 `export`，否则后台服务读不到变量：

```bash
FEIXIN_API_KEY=sk-你的飞心密钥
```

在 `~/.openclaw/openclaw.json` 中加入或合并以下配置：

```json
{
  "models": {
    "mode": "merge",
    "providers": {
      "feixin": {
        "baseUrl": "https://api.flystarai.com/v1",
        "apiKey": "${FEIXIN_API_KEY}",
        "api": "openai-completions",
        "models": [
          { "id": "<MODEL_ID>", "name": "飞心模型" },
          { "id": "<FALLBACK_MODEL_ID>", "name": "飞心备用模型" }
        ]
      }
    }
  },
  "agents": {
    "defaults": {
      "model": {
        "primary": "feixin/<MODEL_ID>",
        "fallbacks": ["feixin/<FALLBACK_MODEL_ID>"]
      }
    }
  }
}
```

`baseUrl` 必须带 `/v1`，`api` 使用 `openai-completions`，模型 ID 必须与飞心实际提供的名称一致。`agents.defaults.model.primary` 的格式必须是 `供应商/模型ID`。保存后执行 `openclaw gateway restart`，再用 `openclaw models list` 检查 `feixin/` 前缀的模型，或在 Control UI 中发起一次对话。若配置未生效，先确认密钥写入的是 Gateway 能读取的 `.env`，再检查 `models.providers` 与模型引用是否对应。

## Dify

> 自动化平台 · 可视化 AI 应用开发平台。

在“集成 → 模型供应商”中安装 `OpenAI-API-compatible` 插件，点击“添加模型”：

| Dify 配置项 | 填写内容 |
| --- | --- |
| 模型名称 | 模型广场中的准确模型 ID |
| 模型类型 | `LLM` |
| API Key | 飞心 API Key |
| API Base URL | `https://api.flystarai.com/v1` |
| 对话类型 | 对话 |
| API 类型 | `Chat Completions API (/chat/completions)` |
| 上下文长度 | 按模型实际能力填写 |
| 最大 token 上限 | 按模型实际输出上限填写 |

API Base URL 填到 `/v1`，不要追加 `/chat/completions`。能力开关按实际情况配置：函数调用、流式函数调用、视觉支持等只在模型支持时开启，纯文本模型不要勾选视觉。填写后点击“添加”，Dify 会在线验证凭据。先在聊天应用中用纯文本测试，再在飞心使用日志中核对请求。知识库的“高质量”索引需要单独的 Embedding 模型，聊天模型不能代替向量模型；如果当前令牌没有可用的向量模型，请选择“经济”索引或为知识库单独配置 Embedding 供应商。

## n8n

> 自动化平台 · AI 自动化工作流平台。

在 n8n 中新建 Workflow，连接 `Chat Trigger → AI Agent`，在 AI Agent 的 Chat Model 端口添加 `OpenAI Chat Model` 子节点。创建 OpenAI 凭据：

| n8n 凭据字段 | 填写内容 |
| --- | --- |
| API Key | 飞心 API Key |
| Organization ID | 留空 |
| Base URL | `https://api.flystarai.com/v1` |
| Add Custom Header | 关闭 |

n8n 的凭据测试会请求 `GET https://api.flystarai.com/v1/models`，测试失败时先检查 Base URL、API Key 和 `/v1/models` 是否可访问。回到 OpenAI Chat Model 节点，在 Model 中选择返回的模型，或切换到 ID 模式手动填写准确模型 ID。`Use Responses API` 默认开启，只有目标模型明确支持 `/v1/responses` 时才保留开启；否则关闭，让请求走 `/v1/chat/completions`。不要把 Base URL 写成完整聊天接口地址。保存 Workflow 后发送测试消息，并检查执行日志和飞心使用日志。n8n 的 OpenAI 应用节点包含图片、视频、文件等多种操作，凭据测试通过不代表这些操作都兼容，需按实际接口单独验证。

## RAGFlow

> 知识库与检索 · 开源 RAG 与 Agent 平台，通过 OpenAI-API-Compatible 供应商接入聊天模型。

RAGFlow v0.27.x 稳定版和 v1.0 都提供 `OpenAI-API-Compatible` 供应商；v0.26–v0.27.x 也可以选择 `New API`，字段填写方式相同。RAGFlow 把聊天、Embedding、Rerank、视觉和语音模型分开管理。

1. 点击右上角头像进入用户设置，打开左侧“模型提供商”。
2. 在“可选模型”中搜索并选择 `OpenAI-API-Compatible`。
3. 在所选供应商下点击“添加实例”，填写：

| RAGFlow 字段 | 填写内容 |
| --- | --- |
| 实例名称 | `飞心` 或便于识别的名称 |
| API Key | 飞心 API Key |
| 基础 URL | `https://api.flystarai.com/v1` |

基础 URL 填到 `/v1`，不要追加 `/models`、`/chat/completions` 或 `/embeddings`，RAGFlow 会按模型类型自行调用对应路径。点击“模型列表”从 `/v1/models` 获取模型，在列表中找到目标模型点击右侧加号添加；添加后模型右侧出现对勾即表示验证通过。列表中没有目标模型时，点击“模型列表”右侧的 `+` 手动添加，模型名称必须填写飞心返回的精确模型 ID，模型类型按真实用途选择。

进入“设置默认模型”：LLM 选择已添加的飞心聊天模型；Embedding 选择 RAGFlow 内置 TEI 提供的向量模型（如 `BAAI/bge-small-en-v1.5`）或其他服务商的向量模型。飞心当前没有 Embedding 模型，知识库必须另行配置 Embedding，聊天模型不能代替向量模型。启用内置 TEI 可在 RAGFlow 的 `docker/.env` 中取消注释 `COMPOSE_PROFILES=${COMPOSE_PROFILES},tei-cpu`（有 GPU 用 `tei-gpu`），默认模型需要约 25GB 内存，可设置 `TEI_MODEL=BAAI/bge-small-en-v1.5` 使用约 1.2GB 的小模型。更换 Embedding 模型后，已有知识库通常需要重新解析或重建索引，避免向量维度不一致。

新建一个简单 Chat 或 Agent，选择飞心 LLM 发送纯文本测试，再在飞心使用日志中核对调用记录。验证识图时，在聊天设置中把模型切换为支持图片输入的模型，上传图片并提问即可。

## AnythingLLM

> 知识库与检索 · 本地知识库与 AI Agent。

在 AnythingLLM 中应选择 `Generic OpenAI`，不要选择只允许连接 OpenAI 官方地址的普通 OpenAI 选项。点击左下角扳手图标进入设置，打开 AI 提供商中的 LLM 设置：

| AnythingLLM 字段 | 填写内容 |
| --- | --- |
| LLM 提供商 | `Generic OpenAI` |
| Base URL | `https://api.flystarai.com/v1` |
| API Key | 飞心 API Key |
| Selected Model | 飞心返回的准确模型 ID |
| Model context window | 按当前模型实际上下文设置，必填 |
| Max Tokens | 按当前模型允许的输出上限设置 |

`Model context window` 必须填写，留空时无法保存。`Max Tokens` 默认值通常为 1024，会限制单次回答长度，应按模型支持范围调整但不要超过最大输出。点击右上角保存，返回工作区选择该模型并发送测试消息，再在飞心使用日志中核对。

如果 Base URL 能正常返回模型列表，`Selected Model` 显示下拉列表；获取失败时会提供自由输入框，此时必须复制完整模型 ID，大小写和符号保持一致。知识库功能请在 `Settings → AI Providers → Embedder` 中保持默认的 AnythingLLM Embedder，不要把 Embedder 也改为 Generic OpenAI 指向飞心。

## Flowise

> 知识库与检索 · 可视化 LLM 工作流平台。

Flowise 的预设列表不一定包含飞心的模型，应使用 `OpenAI Custom Model`（Flowise 3.0.x 及更早版本名为 `ChatOpenAI Custom`）。新建 Chatflow，点击画布左上角的 `+` 打开节点列表（LangChain → Chat Models），找到 `OpenAI Custom Model` 拖到画布：

| Flowise 字段 | 填写内容 |
| --- | --- |
| Model Name | 飞心返回的精确模型 ID |
| Connect Credential → OpenAI Api Key | 飞心 API Key |
| Additional Parameters → Base Path | `https://api.flystarai.com/v1` |
| Base Options | 保持为空 |

`Base Path` 只填到 `/v1`，不要填写 `https://api.flystarai.com/v1/chat/completions`，Flowise 会根据节点操作自行拼接请求路径。`Base Options` 会作为 JSON 默认请求头传给 OpenAI SDK，正常使用 Bearer API Key 时保持为空即可。

添加 `Conversation Chain` 节点和一个 `Memory` 节点（如 Buffer Memory），把 `OpenAI Custom Model` 的输出连接到 Conversation Chain 的 Chat Model 输入，把 Memory 连接到 Memory 输入，保存 Chatflow。点击右上角聊天按钮发送纯文本消息，确认返回正常并在飞心使用日志中找到对应调用。建议先用最小流程验证普通对话，再加入 Retriever、Tools 或 Agent 节点，便于区分是模型接入问题还是工作流编排问题。

## LibreChat

> 知识库与检索 · 可自托管的多模型对话平台，通过 `librechat.yaml` 配置。

LibreChat 的自定义服务商通过项目根目录的 `.env` 和 `librechat.yaml` 配置，Docker 部署还必须把 YAML 挂载到 API 容器。

在 `.env` 中保存密钥，变量名不能以数字开头：

```bash
FEIXIN_API_KEY=<你的飞心 API Key>
```

在 `librechat.yaml` 中定义 endpoint：

```yaml
version: 1.3.17
cache: true
endpoints:
  custom:
    - name: "飞心"
      apiKey: "${FEIXIN_API_KEY}"
      baseURL: "https://api.flystarai.com/v1"
      models:
        default:
          - "<MODEL_ID>"
        fetch: true
      titleConvo: true
      titleModel: "current_model"
      modelDisplayLabel: "飞心"
```

`baseURL` 填到 `/v1`，LibreChat 会自动追加 `/chat/completions`。`models.default` 至少填写一个准确模型 ID；`models.fetch` 控制是否从服务端获取模型列表，列表加载慢或失败时改为 `false`。不要把真实密钥直接写入 `librechat.yaml`，也不要把 `.env` 提交到公开仓库。

不要在这个 endpoint 上添加 `provider: anthropic`：即使通过飞心使用 Claude 模型，这里仍是 OpenAI 兼容接口，添加后会改变请求协议。如需原生 Messages 协议，请另建一个 endpoint，设置 `provider: anthropic`，`baseURL` 填 `https://api.flystarai.com`（不带 `/v1`），并将 `models.fetch` 设为 `false`、手动列出 Claude 模型。

Docker 用户确认 `docker-compose.override.yml` 的 `api` 服务包含 YAML 挂载：

```yaml
services:
  api:
    volumes:
      - type: bind
        source: ./librechat.yaml
        target: /app/librechat.yaml
```

已有其他挂载项时合并这段配置，不要覆盖原内容。修改后执行 `docker compose down && docker compose up -d`；非 Docker 部署重启后端进程。打开 LibreChat，点击左上角模型选择器，在“飞心”下选择模型并发送测试消息。多用户部署不希望管理员统一保存密钥时，把 `apiKey` 改为 `user_provided`，用户可在模型选择器的齿轮图标中填写自己的飞心 API Key。

## Memoh

> 知识库与检索 · 容器化 AI 智能体平台，支持长期记忆与多渠道接入。

Memoh 支持接入任何 OpenAI 兼容的模型提供商。登录 Memoh 后，打开“设置 → 服务商”，添加服务商时在模板中选择 `New API`（客户端类型为 OpenAI Completions）：

| Memoh 字段 | 填写内容 |
| --- | --- |
| 名称 | `飞心` |
| 接口地址 | `https://api.flystarai.com/v1`（必须带 `/v1`） |
| API 密钥 | 飞心 API Key |

点击“保存修改”，可点“测试连接”测试连通性，并确认顶部的启用开关已打开。点击 `Import Models` 勾选需要的模型；批量导入的模型默认是禁用状态，请在模型列表中打开对应模型的启用开关，否则机器人设置里会显示 `No models available`。

在“交互方式”设置中，将“默认对话模型”选择为刚启用的飞心模型。下拉列表中没有模型时，说明导入的模型尚未启用，请先在服务商的模型列表中打开开关。Memoh 当前版本不会把聊天中上传的图片交给模型，模型只能看到附件的文件路径，需要识图时请改用其他客户端。

## Jupyter

> 数据分析 · 在 JupyterLab 或 Jupyter Notebook 中通过 Python SDK 调用飞心。

需要 Python 3.10 或更高版本。安装 JupyterLab 和最新版 OpenAI Python SDK：

```bash
python -m pip install --upgrade jupyterlab openai
jupyter lab
```

经典 Notebook 使用 `python -m pip install --upgrade notebook openai` 后运行 `jupyter notebook`。打开 Notebook 后运行 `import sys; print(sys.executable)` 可确认当前内核使用的 Python 路径。

在系统终端（Windows 为 PowerShell）或 JupyterLab 的 Terminal 中设置环境变量，不要在 Notebook 单元格里执行启动脚本。Windows PowerShell：

```powershell
$env:OPENAI_BASE_URL = 'https://api.flystarai.com/v1'
$env:OPENAI_API_KEY = 'sk-你的飞心密钥'
```

macOS / Linux：

```bash
export OPENAI_BASE_URL='https://api.flystarai.com/v1'
export OPENAI_API_KEY='sk-你的飞心密钥'
```

`OPENAI_BASE_URL` 必须带 `/v1`，SDK 会在后面追加 `/responses` 或 `/chat/completions`。要长期生效可写入 IPython 启动文件 `~/.ipython/profile_default/startup/`（Windows 为 `%USERPROFILE%\.ipython\profile_default\startup\`），但不要把含密钥的文件上传到 Git、网盘或发送给他人，也不要在 Notebook 输出中打印完整密钥。

设置后重启 Jupyter 内核（Kernel → Restart Kernel），新建一个 Python 单元格验证：

```python
import os
print("API 地址:", os.getenv("OPENAI_BASE_URL"))
print("API Key:", "已配置" if os.getenv("OPENAI_API_KEY") else "未配置")
```

第一次调用，使用 Responses API：

```python
from openai import OpenAI

client = OpenAI()
response = client.responses.create(
    model="<MODEL_ID>",
    input="用三点说明为什么 Jupyter 适合数据分析。",
)
print(response.output_text)
```

需要兼容传统消息格式时改用 Chat Completions：

```python
from openai import OpenAI

client = OpenAI()
response = client.chat.completions.create(
    model="<MODEL_ID>",
    messages=[
        {"role": "system", "content": "你是一名数据分析助手。"},
        {"role": "user", "content": "给出一份 CSV 数据清洗检查清单。"},
    ],
)
print(response.choices[0].message.content)
```

流式输出适合较长回答：

```python
from openai import OpenAI

client = OpenAI()
stream = client.responses.create(
    model="<MODEL_ID>",
    input="解释一下什么是向量检索。",
    stream=True,
)
for event in stream:
    if event.type == "response.output_text.delta":
        print(event.delta, end="", flush=True)
print()
```

模型是否支持 Responses 取决于具体模型；不支持时改用 Chat Completions。Notebook 中重复运行同一个计费单元格会创建新的请求，调试时注意减少无效调用。

## AstrBot

> 聊天机器人 · 开源一站式 Agent 聊天机器人平台，可接入 QQ、飞书、钉钉、企业微信等。

打开 AstrBot 管理面板，进入“模型提供商”页面，保持在“对话”分类下，点击“提供商源”旁的“新增”按钮，在“新建模型提供商”列表中选择 `OpenAI Compatible`：

| AstrBot 字段 | 填写内容 |
| --- | --- |
| ID | `feixin`（可自定义） |
| API Key | 飞心 API Key |
| API Base URL | `https://api.flystarai.com/v1`（必须以 `/v1` 结尾） |

AstrBot 同时兼容 OpenAI Chat Completions 和 Responses 接口。推荐选择 `OpenAI Compatible`（Chat Completions），可使用飞心上全部对话模型；`OpenAI Responses` 仅适用于支持 Responses 的模型，Gemini 系列模型不支持 Responses，请勿在该类型下使用。

填写完成后点击右上角“保存配置”，再在下方“模型”区域点击“获取模型列表”，在“可用模型”列表中找到要使用的模型点击右侧 `+` 添加；列表未加载时可点击“自定义模型”手动输入模型 ID。添加后的模型会出现在“已配置的模型”中，可点击模型右侧的测试图标确认可用。

进入“配置文件”页面，选择正在使用的配置文件，在“AI → AstrBot 内置 AI → 模型”中，将“对话模型”选择为刚添加的飞心模型（显示为 `feixin/<MODEL_ID>` 这类“提供商源 ID/模型 ID”形式），然后保存。对话模型使用支持图片输入的模型时，可以直接在对话中发送图片让模型识别。

## LangBot

> 聊天机器人 · 开源即时通信机器人开发平台，支持飞书、钉钉、QQ、企业微信、Telegram 等。

在 LangBot 左下角点击“模型配置”，点击“添加供应商”：

| LangBot 字段 | 填写内容 |
| --- | --- |
| 供应商名称 | `飞心` |
| 供应商类型 | “中转平台”分组中的 `New API`（也可选择 `OpenAI`） |
| 请求 URL | `https://api.flystarai.com/v1`（末尾必须带 `/v1`） |
| API Key | 飞心 API Key |

选择 `New API` 后请求 URL 会自动填入 `http://localhost:3000/v1`，必须替换为上面的地址。点击“保存”后，在飞心供应商卡片上点击“添加模型”，在“对话”页填写模型名称；需要识图时必须为视觉模型勾选“视觉能力”，需要工具调用时勾选“函数调用”。也可以点击卡片上的扫描图标，选择“扫描模型”，勾选需要的模型后点击“添加所选模型”。

在左侧“处理器”中打开要使用的处理器，切换到“AI 能力”页，将“运行器”设为“本地 Agent”，在“本地 Agent → 模型”中选择刚添加的飞心模型，然后保存。可在处理器页面的“对话调试”中测试，或与绑定到该处理器的机器人对话。

飞心目前未提供 Embedding 模型，知识库的向量化需要使用其他嵌入模型，对话部分仍可使用飞心模型。

## LunaTranslator

> 翻译工具 · 开源 GalGame 翻译器，通过 OpenAI 兼容接口接入。

飞心的 API 接口地址填写 `https://api.flystarai.com`（不带 `/v1`），LunaTranslator 会自动补全 `/v1` 和具体请求路径。

1. 在飞心控制台“令牌”页面创建或选择一个密钥，复制 API Key。
2. 在 LunaTranslator 中打开“设置 → 翻译设置 → 大模型”，点击 `+` 添加接口。
3. 选择复制“大模型通用接口”模板，将新接口命名为“飞心”，点击确定。
4. 点击新增接口右侧的齿轮打开设置：API 接口地址填 `https://api.flystarai.com`；粘贴 API Key；点击 `model` 下拉框旁的刷新按钮获取飞心模型列表，选择或输入模型名称；点击确定保存。
5. 打开该接口旁边的开关启用接口。

翻译窗口会显示飞心返回的译文，文字颜色与接口旁的色块一致。

## FluentRead

> 翻译工具 · 开源的浏览器翻译插件。

点击浏览器工具栏中的 FluentRead 图标，在弹窗中点击“设置”打开完整设置页，进入左侧的“翻译服务”。点击服务列表上方的 `+ 自定义服务`，在“添加 OpenAI 兼容服务”窗口中填写：

| FluentRead 字段 | 填写内容 |
| --- | --- |
| 服务名称 | `飞心`（任意便于识别的名称） |
| 接口地址 | `https://api.flystarai.com`（填 `https://api.flystarai.com/v1` 也可以） |
| API Key | 飞心 API Key（`sk-` 开头） |
| 首个模型 | 飞心模型 ID，如 `<MODEL_ID>` |

点击“保存服务”。在服务详情页确认模型、接口地址和 API Key，API Key 下方显示“检查通过”即表示连接正常。回到“通用设置”，在“默认网页翻译服务”中选择刚添加的服务即可开始使用。

<!-- docs -->

## 1. 开始前准备

1. 登录平台，在“令牌”页面创建用于模型调用的 API Key。
2. 确认账号余额、令牌额度、所选分组和模型权限。
3. 在模型广场找到目标模型，复制**模型 ID**，确认对应的 API 路径。不要用展示名称代替模型 ID。
4. 将平台地址和 API Key 配置到自己的服务端环境。

以下命令适用于 macOS、Linux 或 WSL 的 Bash / Zsh。替换占位值后，在同一个终端执行后续示例：

```bash
export PLATFORM_API_URL='https://api.flystarai.com'
export PLATFORM_API_KEY='<YOUR_PLATFORM_API_KEY>'
export CHAT_MODEL='<CHAT_MODEL>'
```

`PLATFORM_API_URL` 填 API 根地址，不带末尾 `/`，也不带 `/v1`。API Key 使用平台“令牌”页面生成的模型调用密钥；个人资料中的管理令牌不用于这些模型接口。密钥应保存在服务端环境变量中。

大多数接口使用以下请求头：

```http
Authorization: Bearer <YOUR_PLATFORM_API_KEY>
Content-Type: application/json
```

上传图片、音频等文件时使用 `multipart/form-data`，让 cURL 或 SDK 自动生成带 boundary 的 `Content-Type`。

### 1.1 查询当前可见模型

```bash
curl --fail-with-body "$PLATFORM_API_URL/v1/models" \
  -H "Authorization: Bearer $PLATFORM_API_KEY"
```

从响应的 `data[].id` 读取模型 ID。模型列表用于发现模型；具体端点、文件输入、流式能力及参数限制还需查看该模型的说明。

### 1.2 Base URL 应该怎么填

| 使用方式 | 填写内容 |
| --- | --- |
| 本指南的 `PLATFORM_API_URL` | `https://api.flystarai.com` |
| OpenAI Python SDK 的 `base_url` | `https://api.flystarai.com/v1` |
| OpenAI JavaScript SDK 的 `baseURL` | `https://api.flystarai.com/v1` |
| 要求完整聊天接口 URL 的客户端 | `https://api.flystarai.com/v1/chat/completions` |
| Anthropic SDK 的 `base_url` | API 根地址，由 SDK 拼接 `/v1/messages` |
| Gemini 原生 HTTP 接口 | `https://api.flystarai.com/v1beta/models/<MODEL>:generateContent` |

第三方客户端对 Base URL 的定义不同。保存前检查最终请求地址，避免出现 `/v1/v1/...` 或缺少 `/v1`。

## 2. 按任务选择接口

下表路径均相对于 API 根地址。

| 任务 | 方法与路径 | 请求格式 | 主要返回内容 |
| --- | --- | --- | --- |
| 查询模型 | `GET /v1/models` | 无请求体 | 模型列表 |
| 文本对话、兼容的视觉问答 | `POST /v1/chat/completions` | JSON | `choices`，或 SSE |
| Responses 模型 | `POST /v1/responses` | JSON | `output`，或 SSE |
| Claude 原生 Messages | `POST /v1/messages` | JSON | `content`，或 SSE |
| Gemini 原生生成 | `POST /v1beta/models/<MODEL>:generateContent` | JSON | `candidates` |
| Gemini 原生流式 | `POST /v1beta/models/<MODEL>:streamGenerateContent?alt=sse` | JSON | SSE |
| 图片生成 | `POST /v1/images/generations` | JSON | 图片 Base64 或 URL |
| 图片编辑、图生图 | `POST /v1/images/edits` | 优先使用 multipart | 图片 Base64 或 URL |
| 异步图片（支持任务模式的模型，见 6.5） | `POST /v1/responses` | JSON，设置 `background: true` | 响应 ID 和 `metadata.task_id` |
| 查询 Responses 任务 | `GET /v1/responses/<RESPONSE_ID>` | 无请求体 | 状态及完成后的 `output` |
| 列出任务结果文件 | `GET /v1/tasks/<TASK_ID>/artifacts` | 无请求体 | `artifacts[]` |
| 文本向量 | `POST /v1/embeddings` | JSON | 向量数组 |
| 文档重排序 | `POST /v1/rerank` | JSON | 文档索引和相关度 |
| 语音识别 | `POST /v1/audio/transcriptions` | multipart | 识别文本 |
| 音频翻译 | `POST /v1/audio/translations` | multipart | 模型支持的翻译文本 |
| 语音合成 | `POST /v1/audio/speech` | JSON | 音频二进制 |
| 兼容 OpenAI Video 的视频模型 | `POST /v1/videos` | JSON 或 multipart | 视频任务 ID |
| 查询视频任务 | `GET /v1/videos/<VIDEO_ID>` | 无请求体 | 状态和进度 |
| 下载视频结果 | `GET /v1/videos/<VIDEO_ID>/content` | 无请求体 | 视频二进制 |
| Realtime 模型 | `GET /v1/realtime?model=<MODEL>` | WebSocket 升级 | 双向事件 |

`openai` 表示 Chat Completions 协议，`openai-response` 表示 Responses，`image-generation` 表示图片生成。**图片编辑使用 `/v1/images/edits`**。模型广场的标签可能包含渠道推断或管理员补充的信息，调用时以模型的明确说明和上述具体路径为准。

## 3. 文本对话与视觉问答

### 3.1 最小聊天请求

把 `<CHAT_MODEL>` 替换为可用的聊天模型 ID：

```bash
curl --fail-with-body "$PLATFORM_API_URL/v1/chat/completions" \
  -H "Authorization: Bearer $PLATFORM_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "<CHAT_MODEL>",
    "messages": [
      {"role": "user", "content": "请用一句话介绍你能帮助我完成哪些任务。"}
    ]
  }'
```

普通文本回答位于 `choices[0].message.content`。多轮对话需要在 `messages` 中附上之前的用户消息和助手回复。

### 3.2 Python SDK：流式输出

在项目虚拟环境中安装 `openai` 后运行。该示例使用第 1 节设置的环境变量：

```python
import os
from openai import OpenAI

client = OpenAI(
    api_key=os.environ["PLATFORM_API_KEY"],
    base_url=os.environ["PLATFORM_API_URL"].rstrip("/") + "/v1",
    timeout=120.0,
    max_retries=0,
)

stream = client.chat.completions.create(
    model=os.environ["CHAT_MODEL"],
    messages=[{"role": "user", "content": "用三个要点解释向量检索。"}],
    stream=True,
)
for chunk in stream:
    if chunk.choices:
        text = chunk.choices[0].delta.content
        if text:
            print(text, end="", flush=True)
print()
```

流式响应使用 SSE；原始 HTTP 客户端应逐个解析事件，不能把整个响应一次性当成 JSON。最后一个统计事件可能没有 `choices`。连接关闭也不总意味着生成完整，应检查协议的结束标记及错误事件。

示例显式关闭 SDK 自动重试，便于在首次接入时看清一次请求的结果；生产重试策略见第 10 节。

### 3.3 Node.js SDK

在 Node.js 项目中安装 `openai`，将以下代码保存为 `.mjs` 文件，在服务端运行：

```javascript
import OpenAI from 'openai'

const client = new OpenAI({
  apiKey: process.env.PLATFORM_API_KEY,
  baseURL: process.env.PLATFORM_API_URL.replace(/\/$/, '') + '/v1',
  timeout: 120000,
  maxRetries: 0,
})

const completion = await client.chat.completions.create({
  model: process.env.CHAT_MODEL,
  messages: [{ role: 'user', content: '给我一个学习 Python 的简短建议。' }],
})
console.log(completion.choices[0]?.message.content)
```

### 3.4 让视觉模型理解图片

选择明确支持图片输入和 Chat Completions 的模型。将 `<IMAGE_URL>` 替换为上游可读取的图片地址；支持 Data URL 的模型也可使用 `data:image/png;base64,...`。

```bash
curl --fail-with-body "$PLATFORM_API_URL/v1/chat/completions" \
  -H "Authorization: Bearer $PLATFORM_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "<VISION_MODEL>",
    "messages": [{
      "role": "user",
      "content": [
        {"type": "text", "text": "描述这张图片的主要内容。"},
        {"type": "image_url", "image_url": {"url": "<IMAGE_URL>"}}
      ]
    }]
  }'
```

图片理解的主要结果是文字；要生成或修改图片，请使用第 6 节的图片接口。

工具调用 `tools` / `tool_choice`、结构化输出 `response_format`、思考强度、采样参数等只对支持它们的模型使用。先验证最小请求，再逐项加入可选参数。模型返回工具调用时，实际工具由你的应用执行，平台不会自动执行你定义的业务函数。

## 4. Responses 接口

模型标注支持 `openai-response` 时可使用：

```bash
curl --fail-with-body "$PLATFORM_API_URL/v1/responses" \
  -H "Authorization: Bearer $PLATFORM_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "<RESPONSES_MODEL>",
    "input": "请用通俗语言解释什么是 API 网关。"
  }'
```

Responses 使用 `input`，普通文字在 `output` 数组中的消息内容里。OpenAI SDK 提供 `response.output_text` 便捷读取文字；原始 JSON 不应假定一定存在顶层 `output_text`。

流式调用添加 `"stream": true`，按事件类型解析，例如 `response.output_text.delta` 和 `response.completed`。图片、视频等工具输出需要按对应的输出类型读取，不能只取文字。

`background: true`、`previous_response_id`、响应查询、内置工具以及 `/v1/responses/compact` 的可用性取决于目标模型及平台接入方式。只有平台明确说明支持时才使用，不能仅凭支持 `/v1/responses` 推定这些功能全部可用。

支持任务模式的万相图片模型可使用 `background: true`；完整的提交、查询和图片下载示例见 [6.5 图片异步调用](#images-6-5)。

## 5. Claude 与 Gemini 原生接口

### 5.1 Claude Messages

选择支持 `anthropic` 端点的模型，使用平台令牌：

```bash
curl --fail-with-body "$PLATFORM_API_URL/v1/messages" \
  -H "x-api-key: $PLATFORM_API_KEY" \
  -H 'anthropic-version: 2023-06-01' \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "<CLAUDE_MODEL>",
    "max_tokens": 1024,
    "messages": [{"role": "user", "content": "写一段简短的产品介绍。"}]
  }'
```

从 `content` 数组中读取 `type: "text"` 的块。Claude 的系统提示放在顶层 `system`，并按 Claude 协议处理工具调用和流式事件。不要直接照搬 Chat Completions 的消息结构。

### 5.2 Gemini 原生生成

先把实际模型 ID 放入环境变量，URL 中不额外添加 `models/` 前缀：

```bash
export GEMINI_MODEL='<GEMINI_MODEL>'

curl --fail-with-body \
  "$PLATFORM_API_URL/v1beta/models/$GEMINI_MODEL:generateContent" \
  -H "x-goog-api-key: $PLATFORM_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{
    "contents": [{
      "role": "user",
      "parts": [{"text": "用一个例子解释机器学习。"}]
    }]
  }'
```

从 `candidates[].content.parts[]` 读取结果。普通文字使用 `text`，多模态输出可能使用其他字段。流式地址改为 `:streamGenerateContent?alt=sse`，cURL 可加 `-N` 关闭输出缓冲。

若模型同时开放 OpenAI 兼容协议，也可以按第 3 节接入；原生协议特有字段仍应按对应协议发送。

## 6. 图片生成、编辑与异步调用

6.1–6.4 使用 `gpt-image-2` 演示 Images API；6.5–6.6 使用支持异步任务的万相模型演示另一种调用方式。

### 6.1 文字生成图片

```bash
curl --fail-with-body "$PLATFORM_API_URL/v1/images/generations" \
  -H "Authorization: Bearer $PLATFORM_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "gpt-image-2",
    "prompt": "一只戴眼镜的橘猫在书店读书，温暖自然光，水彩插画",
    "size": "1024x1024",
    "n": 1
  }' \
  --output generated-image.json
```

GPT Image 通常返回 `data[].b64_json`；部分兼容服务返回 `data[].url`。收到响应后先检查错误字段和图片字段，不要只读取 `url`。下面用 Python 将 Base64 结果保存为图片；如果返回的是 URL，则输出该地址：

```python
import base64
import json
from pathlib import Path

result = json.loads(Path("generated-image.json").read_text())
if result.get("error"):
    raise RuntimeError(result["error"])
items = result.get("data") or []
if not items:
    raise RuntimeError("响应中没有图片数据")

extension = {"png": "png", "jpeg": "jpg", "webp": "webp"}.get(
    result.get("output_format", "png"), "png"
)
for index, item in enumerate(items, start=1):
    if item.get("b64_json"):
        path = Path(f"generated-{index}.{extension}")
        path.write_bytes(base64.b64decode(item["b64_json"], validate=True))
        print(path)
    elif item.get("url"):
        print(item["url"])
    else:
        raise RuntimeError(f"第 {index} 个结果没有图片 Base64 或 URL")
```

本文请求未指定输出格式，解码示例按默认 PNG 处理；若接入的服务使用其他格式，请按其响应或文件内容确定扩展名。图片 URL 可能有有效期，应及时保存结果。

### 6.2 编辑已有图片、图生图

准备本地 `input.png`，请求 `/v1/images/edits`。单图上传使用 `image`：

```bash
curl --fail-with-body "$PLATFORM_API_URL/v1/images/edits" \
  -H "Authorization: Bearer $PLATFORM_API_KEY" \
  -F 'model=gpt-image-2' \
  -F 'prompt=保留主体和构图，将背景改成黄昏海边，光影自然' \
  -F 'image=@input.png;type=image/png' \
  -F 'size=1024x1024' \
  -F 'n=1' \
  --output edited-image.json
```

返回结构与图片生成一致。将上一节解码代码中的输入文件名改为 `edited-image.json` 即可。

不要给上传请求手写 `Content-Type: application/json`，也不要把本地路径作为 JSON 字符串发送；服务器无法读取你电脑上的文件路径。

### 6.3 多张参考图

模型和上游支持多图输入时，重复使用 `image[]`：

```bash
curl --fail-with-body "$PLATFORM_API_URL/v1/images/edits" \
  -H "Authorization: Bearer $PLATFORM_API_KEY" \
  -F 'model=gpt-image-2' \
  -F 'prompt=把第一张图的商品自然地放入第二张图的场景，保留商品外观' \
  -F 'image[]=@product.png;type=image/png' \
  -F 'image[]=@scene.png;type=image/png' \
  -F 'size=1024x1024' \
  -F 'n=1' \
  --output composite-image.json
```

参考图的数量、文件格式和体积限制以模型说明为准。支持局部重绘的模型还可上传 `mask`；使用与原图尺寸匹配、包含 Alpha 通道的遮罩，并先确认该模型和上游对遮罩的支持。

### 6.4 gpt-image-2 参数选择

| 参数 | 建议 |
| --- | --- |
| `model` | 使用平台模型 ID，例如 `gpt-image-2` |
| `prompt` | 说明目标画面；编辑时明确哪些内容保留、哪些内容改变 |
| `size` | 首次接入使用 `1024x1024`；其他尺寸先确认上游支持 |
| `n` | 首次接入使用 `1`，批量上限由模型和平台决定 |
| `quality` | 官方 GPT Image 2 支持 `low`、`medium`、`high`、`auto`；兼容上游以实际支持为准 |
| `input_fidelity` | 官方 `gpt-image-2` 自动使用高保真输入，不应额外设置这个参数 |
| `response_format` | 最小示例省略；同时兼容返回的 `b64_json` 和 `url` |

图片生成常比文本请求耗时长，客户端需要留出足够的等待时间。HTTP 超时不一定意味着上游没有生成图片，避免直接重复提交造成重复任务。

`gpt-image-2` 的直接生成和编辑请使用 Images API。若要通过 Responses 使用图像工具，需选择平台明确支持该工具的主模型，不能把 Images API 的请求体直接发到 `/v1/responses`。

### 6.5 图片异步调用：提交、查询与下载

**平台支持部分图片模型的异步任务，但没有将任意 Images 请求转成后台任务的统一开关。** `/v1/images/generations` 和 `/v1/images/edits` 等待图片结果后返回；即使万相上游返回任务 ID，平台也会在这次 Images 请求内等待任务完成。给这两个接口添加 `async: true` 或 `background: true` 不能启用平台异步任务，`stream: true` 也不等于先返回任务 ID。

需要“先取得任务 ID，稍后查询图片”时，可以通过 `/v1/responses` 调用支持异步任务的图片模型，并设置 `background: true`。以下以 `wan2.6-t2i` 为例：管理员需已启用 `alibaba` 任务插件、配置对应模型渠道，且当前令牌有权调用该模型。此示例不适用于直接调用 `gpt-image-2`。

**第一步：提交图片任务。** 使用 `input` 描述画面；省略 `stream`，保持普通 JSON 响应：

```bash
curl --fail-with-body "$PLATFORM_API_URL/v1/responses" \
  -H "Authorization: Bearer $PLATFORM_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "wan2.6-t2i",
    "input": "一只戴眼镜的橘猫在书店读书，温暖自然光，水彩插画",
    "background": true,
    "size": "1024x1024",
    "n": 1
  }'
```

上游接收任务后，平台返回 HTTP 200。以下为响应中的关键字段示意，此时 `output` 通常为空：

```json
{
  "id": "resp_example",
  "status": "queued",
  "background": true,
  "output": [],
  "metadata": {
    "task_id": "task_example",
    "task_status": "queued",
    "retrieval_path": "/v1/responses/resp_example"
  }
}
```

**分别保存 `id` 和 `metadata.task_id`。** `id` 用于 Responses 查询，`metadata.task_id` 用于通用任务与结果文件接口；不要混用，也不要自行替换 ID 前缀。

**第二步：轮询任务。** 将下面两个占位值替换为本次提交响应中的实际值：

```bash
export RESPONSE_ID='<ID_FROM_CREATE_RESPONSE>'
export TASK_ID='<METADATA_TASK_ID_FROM_CREATE_RESPONSE>'

curl --fail-with-body "$PLATFORM_API_URL/v1/responses/$RESPONSE_ID" \
  -H "Authorization: Bearer $PLATFORM_API_KEY"
```

`status` 为 `queued` 或 `in_progress` 时继续等待；建议每 3–5 秒查询一次，并设置客户端总等待期限。`completed` 表示成功；`failed` 表示失败，查看 `error`。其他状态不能当作成功。也可以使用提交响应中的 `metadata.retrieval_path` 作为查询路径。

万相插件完成后的 `output[].content[]` 包含带图片链接的 `output_text`，不是 Images API 的 `data[].b64_json`。程序下载图片建议使用下一步的结果文件接口。

**第三步：列出并下载图片。** 任务完成后，使用 `TASK_ID` 列出文件：

```bash
curl --fail-with-body "$PLATFORM_API_URL/v1/tasks/$TASK_ID/artifacts" \
  -H "Authorization: Bearer $PLATFORM_API_KEY"
```

从 `artifacts[]` 中选择 `type: "image"` 的条目，复制它的 `key`（例如 `image-1`），然后下载：

```bash
export ARTIFACT_KEY='<IMAGE_KEY_FROM_ARTIFACTS_RESPONSE>'

curl --fail-with-body \
  "$PLATFORM_API_URL/v1/tasks/$TASK_ID/artifacts/$ARTIFACT_KEY/content" \
  -H "Authorization: Bearer $PLATFORM_API_KEY" \
  --output async-image.png
```

多张图片需逐一下载；文件扩展名按实际图片格式调整。查询和下载均使用有权访问原任务的账号令牌。

`background: true` 在上游提交完成、任务保存后才返回，并不会提前结束同步上游的生成过程。当前 `alibaba` 插件中的 Qwen-Image、Z-Image 使用同步上游，即使通过 Responses 设置该参数，提交阶段仍需等待出图。`gpt-image-2` 的 Images 调用目前也没有“提交即返回任务 ID”的平台封装；需要这种效果时，应选择支持任务模式的模型，或由自己的服务端队列管理 Images 请求。

### 6.6 万相原生异步接口

需要使用阿里原生请求结构时，可以直接调用平台提供的 `/ali/...` 路径。与 6.5 的 Responses 方式二选一即可；不要为了查询同一张图片再提交一次。

以下同样以 `wan2.6-t2i` 为例。此接口使用 `input.messages` 和 `parameters`，客户端不需要额外发送 `X-DashScope-Async`，平台会按该异步路径设置上游请求：

```bash
curl --fail-with-body \
  "$PLATFORM_API_URL/ali/api/v1/services/aigc/image-generation/generation" \
  -H "Authorization: Bearer $PLATFORM_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "wan2.6-t2i",
    "input": {
      "messages": [{
        "role": "user",
        "content": [{"text": "一只戴眼镜的橘猫在书店读书，水彩插画"}]
      }]
    },
    "parameters": {"n": 1, "size": "1024*1024"}
  }'
```

提交响应的 `output.task_id` 是平台公开任务 ID，`output.task_status` 为 `PENDING`。保存该 ID 后查询：

```bash
export TASK_ID='<OUTPUT_TASK_ID_FROM_CREATE_RESPONSE>'

curl --fail-with-body "$PLATFORM_API_URL/ali/api/v1/tasks/$TASK_ID" \
  -H "Authorization: Bearer $PLATFORM_API_KEY"
```

读取 `output.task_status`：`PENDING`、`RUNNING` 继续等待，`SUCCEEDED` 表示完成，`FAILED`、`CANCELED` 表示失败或取消；`UNKNOWN` 不能作为成功。错误说明可能位于 `message` 或 `output.message`。

本例成功后的图片 URL 位于 `output.choices[].message.content[].image`。也可直接沿用 6.5 的 `GET /v1/tasks/$TASK_ID/artifacts` 和下载步骤。若改用通用查询 `GET /v1/tasks/$TASK_ID`，状态字段变为顶层 `status`，取值为 `SUCCESS`、`FAILURE` 等，见 [9.2 通用任务查询](#tasks-9-2)。

不同万相模型使用的原生异步提交路径如下，不能只替换模型名而保留错误的请求结构：

| 模型 | 原生异步提交路径 | 输入要点 |
| --- | --- | --- |
| `wan2.6-t2i`、`wan2.6-image`、`wan2.7-image`、`wan2.7-image-pro` | `/ali/api/v1/services/aigc/image-generation/generation` | `input.messages`；普通图生图在 `content` 中同时提供 `image` URL 和 `text`，`wan2.6-t2i` 仅支持文生图 |
| `wan2.2-t2i-flash`、`wan2.5-t2i-preview`、`wanx2.1-t2i-plus` 等 | `/ali/api/v1/services/aigc/text2image/image-synthesis` | `input.prompt`，成功图片通常位于 `output.results[].url` |
| `wan2.5-i2i-preview`、`wanx2.1-imageedit` | `/ali/api/v1/services/aigc/image2image/image-synthesis` | 前者使用 `input.images`，后者使用 `input.base_image_url` 和 `input.function` |

上述模型均可通过 `/ali/api/v1/tasks/<TASK_ID>` 查询。`/ali/api/v1/services/aigc/multimodal-generation/generation` 是同步图片路径，不用于先返回任务 ID 的调用。

## 7. 向量与重排序

### 7.1 文本向量 Embeddings

```bash
curl --fail-with-body "$PLATFORM_API_URL/v1/embeddings" \
  -H "Authorization: Bearer $PLATFORM_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "<EMBEDDING_MODEL>",
    "input": ["如何接入模型 API？", "如何进行图片编辑？"]
  }'
```

从 `data[].embedding` 读取向量，用 `data[].index` 对应输入。建库和检索应使用相同模型与维度；`dimensions` 只在模型支持时设置。

### 7.2 文档重排序 Rerank

```bash
curl --fail-with-body "$PLATFORM_API_URL/v1/rerank" \
  -H "Authorization: Bearer $PLATFORM_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "<RERANK_MODEL>",
    "query": "如何编辑已有图片？",
    "documents": [
      "通过 images/edits 上传原图并描述修改要求。",
      "通过 embeddings 将文本转换为向量。"
    ],
    "top_n": 2
  }'
```

从 `results[]` 读取 `index` 和 `relevance_score`。这里使用 `/v1/rerank`；不要直接沿用其他服务的 `/rerank` 地址。

## 8. 语音识别与合成

### 8.1 音频转文字

准备 `speech.mp3` 并替换模型 ID：

```bash
curl --fail-with-body "$PLATFORM_API_URL/v1/audio/transcriptions" \
  -H "Authorization: Bearer $PLATFORM_API_KEY" \
  -F 'model=<TRANSCRIPTION_MODEL>' \
  -F 'file=@speech.mp3;type=audio/mpeg' \
  -F 'response_format=json'
```

通常从 `text` 读取识别结果。文件格式、大小及时间戳选项按模型说明设置。支持音频翻译的模型可使用 `/v1/audio/translations`；目标语言和能力由模型决定。

### 8.2 文字转语音

`<VOICE>` 需替换为该语音模型支持的音色：

```bash
curl --fail-with-body "$PLATFORM_API_URL/v1/audio/speech" \
  -H "Authorization: Bearer $PLATFORM_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "<TTS_MODEL>",
    "input": "欢迎使用聚合模型平台。",
    "voice": "<VOICE>",
    "response_format": "mp3"
  }' \
  --output speech-output.mp3
```

成功响应是音频二进制，不要调用 JSON 解析。下载失败时检查 HTTP 状态与错误正文，避免把错误 JSON 当成音频播放。

### 8.3 实时语音

平台开放对应模型时，可通过 `wss://api.flystarai.com/v1/realtime?model=<REALTIME_MODEL>` 建立 WebSocket，并在服务端握手中携带平台 Bearer 令牌。会话设置、音频编码和消息事件遵循该模型的 Realtime 协议；普通 HTTP POST 或 SSE 客户端不能代替 WebSocket 客户端。

## 9. 视频、音乐等异步模型

这类模型通常遵循“提交 → 查询进度 → 获取结果”的过程。提交成功只代表任务被接收，生成是否成功要看终态。

### 9.1 OpenAI Video 兼容模型

仅对模型说明明确提供 `/v1/videos` 的模型使用。以下 `4` 秒和 `720x1280` 是请求示例，需按所选模型支持的时长、尺寸调整：

```bash
curl --fail-with-body "$PLATFORM_API_URL/v1/videos" \
  -H "Authorization: Bearer $PLATFORM_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "<VIDEO_MODEL>",
    "prompt": "一只小猫在草地上奔跑，镜头平稳跟随，柔和日光",
    "seconds": "4",
    "size": "720x1280"
  }'
```

记录响应中的 `id`，查询时使用平台返回的 ID：

```bash
export VIDEO_ID='<ID_FROM_CREATE_RESPONSE>'

curl --fail-with-body "$PLATFORM_API_URL/v1/videos/$VIDEO_ID" \
  -H "Authorization: Bearer $PLATFORM_API_KEY"
```

常见状态为 `queued`、`in_progress`、`completed`、`failed`。建议间隔数秒查询，并给客户端设置总等待期限。成功后下载：

```bash
curl --fail-with-body "$PLATFORM_API_URL/v1/videos/$VIDEO_ID/content" \
  -H "Authorization: Bearer $PLATFORM_API_KEY" \
  --output video.mp4
```

图生视频的参考文件字段通常为 `input_reference`，需按该模型说明使用 multipart 上传。不要把其他厂商的请求格式原样套入 `/v1/videos`。

### 9.2 厂商专用模型与通用任务查询

音乐、特定视频和部分图像模型可能使用专用提交路径。平台会提供该模型的提交地址、请求字段及可用模型 ID；这些路径可能带平台前缀，与厂商官方域名下的路径不同。

图片异步任务的完整示例见 [6.5 Responses 调用](#images-6-5) 和 [6.6 万相原生调用](#images-6-6)。Responses 使用响应中的 `metadata.task_id`，万相原生接口使用 `output.task_id`，作为下面通用接口的 `TASK_ID`。

通用任务提交入口为 `POST /v1/tasks/<PLUGIN_KEY>`，但 `<PLUGIN_KEY>` 和提交体由对应模型的接入说明确定，不能统一假定只需要 `model` 和 `prompt`。优先使用该模型已公开的原生或兼容接口示例。

对于平台返回的通用任务 ID，可按下列方式查询：

```bash
export TASK_ID='<PUBLIC_TASK_ID>'

curl --fail-with-body "$PLATFORM_API_URL/v1/tasks/$TASK_ID" \
  -H "Authorization: Bearer $PLATFORM_API_KEY"
```

通用任务状态与 OpenAI Video 不同：`NOT_START`、`SUBMITTED`、`QUEUED`、`IN_PROGRESS` 表示尚未完成，`SUCCESS` 表示成功，`FAILURE` 表示失败。失败原因位于 `fail_reason`。未知状态不可当作成功，应结合任务记录排查。

成功后列出结果文件：

```bash
curl --fail-with-body "$PLATFORM_API_URL/v1/tasks/$TASK_ID/artifacts" \
  -H "Authorization: Bearer $PLATFORM_API_KEY"
```

响应的 `artifacts[]` 包含 `key`、`type`、`mime_type` 和 `content_url`。按返回的类型保存图片、音频或视频；也可使用以下路径获取指定文件：

```bash
export ARTIFACT_KEY='<KEY_FROM_ARTIFACTS_RESPONSE>'

curl --fail-with-body \
  "$PLATFORM_API_URL/v1/tasks/$TASK_ID/artifacts/$ARTIFACT_KEY/content" \
  -H "Authorization: Bearer $PLATFORM_API_KEY" \
  --output result.bin
```

查询使用有权访问原任务的账号令牌。同步图片接口会直接返回图片，不要依赖它一定提供可再次查询的任务 ID。

## 10. 错误排查与重试

先读取 HTTP 状态码及返回的错误正文。OpenAI 兼容接口通常返回 `error.message`，其他原生协议的错误结构可能不同。

| 现象 | 优先检查 |
| --- | --- |
| `401` | 是否使用平台模型令牌、令牌是否完整且有效、鉴权头是否正确 |
| `403` | 账号与令牌权限、模型限制、分组限制及 IP 白名单 |
| `400` | 请求体、模型参数、图片文件字段、尺寸和上下文限制 |
| `404` | API 根地址、重复 `/v1`、接口路径以及任务 ID |
| 模型不存在或无可用渠道 | 模型 ID 拼写、所选分组、令牌限制、平台模型当前可用性 |
| 额度不足 | 账号余额和令牌自身的剩余额度 |
| `429` | 账号或模型速率限制、并发限制、上游限流 |
| `5xx` 或超时 | 平台/上游状态、客户端等待时间，以及是否已产生任务 |
| 图片响应中没有 `url` | 是否返回了 `data[].b64_json` |
| 图片添加 `async: true` 后仍在等待 | Images API 没有统一异步开关；支持任务模式的模型应按 6.5 或 6.6 提交 |
| 异步图片查询返回 `404` | 是否把 Responses 的 `id` 和 `metadata.task_id` 混用，或用了其他账号无权访问的任务 ID |
| SSE 收到 HTTP 200 后失败 | 后续事件中是否出现错误，是否收到了正常结束事件 |
| 视频提交成功但没有结果 | 是否仍在排队/生成，是否已经查询终态和结果文件 |

对限流和短暂故障使用有限次数的指数退避，并在响应提供 `Retry-After` 时遵循它。文本生成、图片生成和任务提交可能已经开始执行；超时后先检查记录，已有任务 ID 时优先查询任务，不要无条件重新提交。除非平台明确提供保证，不要假定接口支持幂等提交。

提交排障信息时附上请求时间、模型 ID、接口路径、HTTP 状态、错误正文、平台返回的请求 ID（若有）和任务 ID。不要附上完整 API Key。

## 11. 当前接入边界

平台提供多种兼容协议，但不是任意厂商 SDK 全部接口的替代品。当前实现中，`/v1/files`、`/v1/images/variations`、旧版 fine-tunes 路由以及模型 token-count 专用接口未提供完整实现；不要把它们作为本文示例的前置依赖。

图片编辑直接上传文件即可，不需要先调用 `/v1/files`。某个模型需要厂商专有参数或专用接口时，以平台为该模型提供的单独说明为准。

---

文档核对日期：2026-11-30。本文按当前 new-api 项目路由和协议实现编写，未代替实际部署环境的逐模型连通性验证。

参考资料：

- [OpenAI Images API 指南](https://developers.openai.com/api/docs/guides/image-generation)
- [OpenAI GPT Image 2 模型说明](https://developers.openai.com/api/docs/models/gpt-image-2)
- 项目路由：`router/relay-router.go`、`router/task-plugin-protocol-router.go`、`router/task-router.go`
- 项目任务协议：`docs/plugin-api/v1.md`
- 图片任务实现：`controller/plugin_protocol_image.go`、`controller/plugin_protocol.go`、`plugins/tasks/alibaba/plugin.js`
