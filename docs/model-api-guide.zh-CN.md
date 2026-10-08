# Flystar Global API 接入指南

本指南面向应用开发者，介绍如何通过同一个平台地址和 API Key 调用文本、视觉、图片、语音、向量、重排序及异步视频模型。

**API 地址：`https://api.flystarglobal.com`。`<CHAT_MODEL>` 等占位符须替换为平台中的实际模型 ID，API Key 使用你在平台创建的令牌。** `gpt-image-2` 是图片调用示例，使用前也需确认当前令牌可访问该模型。

模型是否开放、支持哪些参数以及使用价格，以平台当前的模型说明和账号权限为准。下文覆盖平台的接口类型，不代表每个账号或每个模型都开放全部能力。

## 1. 开始前准备

1. 登录平台，在“令牌”页面创建用于模型调用的 API Key。
2. 确认账号余额、令牌额度、所选分组和模型权限。
3. 在模型广场找到目标模型，复制**模型 ID**，确认对应的 API 路径。不要用展示名称代替模型 ID。
4. 将平台地址和 API Key 配置到自己的服务端环境。

以下命令适用于 macOS、Linux 或 WSL 的 Bash / Zsh。替换占位值后，在同一个终端执行后续示例：

```bash
export PLATFORM_API_URL='https://api.flystarglobal.com'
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
| 本指南的 `PLATFORM_API_URL` | `https://api.flystarglobal.com` |
| OpenAI Python SDK 的 `base_url` | `https://api.flystarglobal.com/v1` |
| OpenAI JavaScript SDK 的 `baseURL` | `https://api.flystarglobal.com/v1` |
| 要求完整聊天接口 URL 的客户端 | `https://api.flystarglobal.com/v1/chat/completions` |
| Anthropic SDK 的 `base_url` | API 根地址，由 SDK 拼接 `/v1/messages` |
| Gemini 原生 HTTP 接口 | `https://api.flystarglobal.com/v1beta/models/<MODEL>:generateContent` |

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

示例显式关闭 SDK 自动重试，便于在首次接入时看清一次请求的结果；生产重试策略见第 11 节。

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

## 6. 图片生成与编辑：以 gpt-image-2 为例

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

平台开放对应模型时，可通过 `wss://api.flystarglobal.com/v1/realtime?model=<REALTIME_MODEL>` 建立 WebSocket，并在服务端握手中携带平台 Bearer 令牌。会话设置、音频编码和消息事件遵循该模型的 Realtime 协议；普通 HTTP POST 或 SSE 客户端不能代替 WebSocket 客户端。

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

## 10. 第三方客户端如何配置

选择“OpenAI 兼容”服务商时，通常填写：

- **API Key**：平台的模型调用令牌。
- **Base URL**：通常是 `https://api.flystarglobal.com/v1`，具体以客户端如何拼接路径为准。
- **模型名称**：平台中的模型 ID。
- **接口类型**：与模型匹配的 Chat Completions、Responses 或 Images。

只实现 Chat Completions 的客户端不能仅靠修改模型名就调用图片编辑、视频或 Claude 原生功能。图片编辑客户端必须能够发送 `/v1/images/edits` 并上传文件；Responses 模型则需要客户端实现 Responses 协议。

## 11. 错误排查与重试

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
| SSE 收到 HTTP 200 后失败 | 后续事件中是否出现错误，是否收到了正常结束事件 |
| 视频提交成功但没有结果 | 是否仍在排队/生成，是否已经查询终态和结果文件 |

对限流和短暂故障使用有限次数的指数退避，并在响应提供 `Retry-After` 时遵循它。文本生成、图片生成和任务提交可能已经开始执行；超时后先检查记录，已有任务 ID 时优先查询任务，不要无条件重新提交。除非平台明确提供保证，不要假定接口支持幂等提交。

提交排障信息时附上请求时间、模型 ID、接口路径、HTTP 状态、错误正文、平台返回的请求 ID（若有）和任务 ID。不要附上完整 API Key。

## 12. 当前接入边界

平台提供多种兼容协议，但不是任意厂商 SDK 全部接口的替代品。当前实现中，`/v1/files`、`/v1/images/variations`、旧版 fine-tunes 路由以及模型 token-count 专用接口未提供完整实现；不要把它们作为本文示例的前置依赖。

图片编辑直接上传文件即可，不需要先调用 `/v1/files`。某个模型需要厂商专有参数或专用接口时，以平台为该模型提供的单独说明为准。

---

文档核对日期：2026-10-08。本文按当前 new-api 项目路由和协议实现编写，未代替实际部署环境的逐模型连通性验证。

参考资料：

- [OpenAI Images API 指南](https://developers.openai.com/api/docs/guides/image-generation)
- [OpenAI GPT Image 2 模型说明](https://developers.openai.com/api/docs/models/gpt-image-2)
- 项目路由：`router/relay-router.go`、`router/task-plugin-protocol-router.go`、`router/task-router.go`
- 项目任务协议：`docs/plugin-api/v1.md`
