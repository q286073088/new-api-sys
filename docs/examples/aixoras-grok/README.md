# Grok Video 接入步骤

此目录提供可上传到 New API 的独立任务插件 `grok-video`。它只适配 `grok-imagine-video`、`grok-imagine-video-1.5` 的视频生成，不修改原生 xAI 插件或火山插件。源码放在示例目录，不会因编译项目自动启用。

协议依据：[Grok Video 文档第 8、9 节](https://doc.aixoras.com/jieruwendang/1-jiekouwendang.html#_8-视频生成)。

## 1. 上传插件

1. 打开本地 New API 的 `/task-plugins` 页面，例如 `http://127.0.0.1:3180/task-plugins`。
2. 点击「上传插件」，选择本目录的 `plugin.js`，点击上传。
3. 如果显示「插件已保存，待激活」，点击「立即激活」。确认插件 `Grok Video` 的版本 `1.1.0` 已激活并启用。

上传的是新插件，不要替换 `xai` 的源码。无需重新构建或重启 Docker。

## 2. 修改调用 Grok Video 的渠道

在「渠道」中编辑当前失败的渠道 #4。点击编辑弹窗顶部、标题旁显示 xAI 的「更换提供商」按钮，进入提供商选择页；切换到「插件」分类，搜索 `grok-video`，选择 `Grok Video`。界面会设置类型为「任务插件」（61），并绑定 `grok-video`。

当前 xAI 类型（48）下面的「插件扩展」区域只展示绑定到类型 48 的 xAI 插件，不是切换任意插件的入口。如果刚上传的插件未显示，关闭编辑弹窗、刷新页面后再打开「更换提供商」。

xAI 1.1.0 仍使用复数 `/v1/videos/generations`、`request_id` 和 `done` 状态，不能直接适配 Grok Video；升级该版本不能替代此处的提供商切换。

| 配置 | 值 |
| --- | --- |
| 插件 | `Grok Video` / `grok-video` |
| Base URL / API 地址 | `https://api.aixoras.com` |
| Key | 原来那把 Grok Video API Key |
| 模型 | `grok-imagine-video`、`grok-imagine-video-1.5` |
| 分组 | 保持原渠道中令牌可用的分组 |

务必手动核对 Base URL：选择插件时，已有的 `https://aixoras.com` 不一定会被默认值覆盖。保存并确认渠道启用。

此插件直接面向 Grok Video 服务，应选择它对应的「任务插件」类型；类型「New API」用于另一台装有相同插件的 New API 网关，并不是通用第三方协议兼容开关。

## 3. 确认价格配置

在模型定价设置中找到上述模型的 `grok-video` 供应商配置。插件提供 `seconds`（秒数）、`resolution`（分辨率）和 `input_images`（参考图数量），不写入任何价格。

若现有模型级表达式兼容这三个字段，可沿用；若提示未配置或 `model_price_error`，为该供应商保存匹配的价格配置。其供应商表达式键分别是 `grok-video::grok-imagine-video` 和 `grok-video::grok-imagine-video-1.5`。价格填写你为 Grok Video 配置的实际售卖价格；不要照搬含有 `moderated` 或 `input_video_seconds` 的原生 xAI 表达式。这两个用量字段不在本插件内。

当前 duration 默认 8 秒，接受 1–15 的整数，沿用当前 xAI 插件生成接口的默认值和范围。`grok-imagine-video` 支持 480p / 720p，1.5 另支持 1080p。提交前校验秒数及分辨率，提交计费与上游请求使用相同的值；完成时仅采纳范围内的有效秒数，异常用量保留原预扣数量。失败任务交由宿主现有机制处理退款。

## 4. 从画布重试

画布继续使用本地 New API 地址、令牌和原模型名，不改成直接请求 Grok Video。现有 Grok 图片压缩和 JSON 修复继续生效。保存过旧 OpenAI 视频调用脚本时，清空脚本使用内置请求，或重新插入新版模板。

预期链路：

```text
画布 POST http://127.0.0.1:3180/v1/videos
  → grok-video 插件
  → POST https://api.aixoras.com/v1/video/generations
  → task_id / id
  → GET https://api.aixoras.com/v1/video/generations/{task_id}
  → completed + metadata.url
  → 画布显示结果，或通过本地 /v1/videos/{id}/content 下载
```

首帧、尾帧和多图输入会转为字符串 `images` 数组，配音布尔值转入 `metadata.generate_audio`。下载视频时不向结果文件域名发送 API Key。视频编辑、关键帧和未经文档确认的任意 metadata 参数不在此插件的适配范围。

本插件会原样转发已压缩图片的 Data URL。上游公开文档只明确展示公网 URL，Data URL 是否受该服务支持仍需实际生成确认；如返回媒体地址不支持，应再处理公网 URL 上传，不能据此认定压缩或路径修复未生效。

## 验证记录

已使用正在运行的 `new-api-feature-preview-app` 中的 `/new-api plugin test` 执行 `fixture.json`：30/30 通过。测试覆盖真实宿主的插件加载、提交与查询路径、首尾帧和多图参数、Data URL 字符串保留、任务 ID、完成状态、下载不携带 Key、模型映射、计费用量和无效输入。

测试没有向上游创建付费任务，也没有安装插件、修改数据库中的渠道或价格。需按以上步骤安装后，再验证真实上游任务完成及画质。

复测命令（在插件和 fixture 所在目录）：

```sh
new-api plugin test plugin.js --fixture fixture.json
```
