# 飞心 API 接入指南

本指南面向应用开发者，介绍如何通过同一个平台地址和 API Key 调用文本、视觉、图片、语音、向量、重排序及异步图片、视频模型，并提供常用 AI 编程工具、桌面客户端与自动化平台的配置示例。

**API 地址：`https://api.flystarai.com`。`<CHAT_MODEL>` 等占位符须替换为平台中的实际模型 ID，API Key 使用你在平台创建的令牌。** `gpt-image-2` 是图片调用示例，使用前也需确认当前令牌可访问该模型。

模型是否开放、支持哪些参数以及使用价格，以平台当前的模型说明和账号权限为准。下文覆盖平台的接口类型，不代表每个账号或每个模型都开放全部能力。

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

示例显式关闭 SDK 自动重试，便于在首次接入时看清一次请求的结果；生产重试策略见第 13 节。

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

## 10. AI 编程与终端工具

飞心同时兼容 OpenAI Chat Completions、OpenAI Responses、Anthropic Messages 和 Gemini 原生接口。不同工具对 Base URL 的拼接方式不同，先按下表确定地址，再为每个应用填写自己的 API Key 和模型 ID。

| 应用如何拼接路径 | Base URL |
| --- | --- |
| 自动追加 `/chat/completions`、`/responses` 或 `/models` | `https://api.flystarai.com/v1` |
| 应用自己追加 `/v1/...` | `https://api.flystarai.com` |
| Anthropic 协议（`ANTHROPIC_BASE_URL`、Anthropic SDK） | `https://api.flystarai.com` |
| Gemini 原生协议 | `https://api.flystarai.com` |
| 需要完整接口地址 | `https://api.flystarai.com/v1/chat/completions` |

地址末尾不要加 `/`。需要 `/v1` 的字段漏掉 `/v1` 会被重定向或返回 404；不需要 `/v1` 的协议补上 `/v1` 会拼成 `/v1/v1/...`。下文中的 `<MODEL_ID>`、`<CLAUDE_MODEL>` 等占位符必须替换为模型广场中当前账户可用的准确模型 ID，不要填写展示名称或自行缩写。

所有应用都使用飞心控制台创建的令牌。建议为每个应用单独创建令牌，便于限制额度、分组和随时吊销；不要把完整密钥写入代码仓库、截图、聊天记录或公开日志。

### 10.1 Claude Code

Claude Code 使用 Anthropic Messages 协议。安装并确认版本：

```bash
curl -fsSL https://claude.ai/install.sh | bash
claude --version
```

在终端或 `~/.claude/settings.json` 中配置以下两项。Windows 的配置文件位于 `%USERPROFILE%\.claude\settings.json`：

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

`ANTHROPIC_BASE_URL` 不要带 `/v1`，Claude Code 会自行请求 `/v1/messages`。同时不要设置 `ANTHROPIC_API_KEY`：该变量会优先生成 `x-api-key` 请求头，旧密钥会导致 401。`settings.json` 中的值优先于终端环境变量，保存后重新运行 `claude`，输入 `/status` 确认 Anthropic base URL 显示为 `https://api.flystarai.com`。

VS Code 的 Claude Code 扩展在登录检查时不读取 `~/.claude/settings.json`。在 VS Code 用户设置 JSON 中加入以下内容并重启编辑器：

```json
"claudeCode.environmentVariables": [
  { "name": "ANTHROPIC_BASE_URL", "value": "https://api.flystarai.com" },
  { "name": "ANTHROPIC_AUTH_TOKEN", "value": "sk-你的飞心密钥" }
]
```

### 10.2 Codex CLI 与 Codex 客户端

Codex CLI、Codex 桌面客户端和读取本机 `~/.codex` 的 IDE 插件使用同一份配置。安装 CLI：

```bash
npm i -g @openai/codex
codex --version
```

编辑 `~/.codex/config.toml`。Windows 原生环境为 `%USERPROFILE%\.codex\config.toml`；使用 WSL 时写入 WSL 用户目录，而不是 Windows 用户目录：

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

`base_url` 必须保留 `/v1`：Codex 只会在后面追加 `/responses`，不会自动补 `/v1`。`wire_api` 填 `responses`；如果目标模型不支持 Responses 协议，请改用支持 Chat Completions 的客户端或模型。不要把密钥写进 `auth.json`，新版 Codex 从当前 Provider 的 `experimental_bearer_token` 读取鉴权信息。修改后完全退出并重新打开 Codex 或 IDE，在飞心控制台的使用日志中确认请求。桌面版模型选择器显示 Custom 属于自定义 Provider 的显示问题，实际模型以 `config.toml` 中的 `model` 为准。

### 10.3 CC Switch

CC Switch 可以统一管理 Claude Code、Codex、Gemini CLI、OpenCode 等工具的供应商配置。选择“添加供应商”或“创建自定义供应商”，按工具分别填写：

| 工具 | API 地址 | 协议 |
| --- | --- | --- |
| Claude Code | `https://api.flystarai.com` | Anthropic Messages |
| Codex | `https://api.flystarai.com/v1` | Responses |
| Gemini CLI | `https://api.flystarai.com` | Gemini 原生 |
| 其他 OpenAI 兼容工具 | `https://api.flystarai.com/v1` | Chat Completions |

粘贴 API Key，模型 ID 从飞心模型广场复制，保存后启用该供应商。Claude Code 通常立即生效；Codex 和 Gemini CLI 需要重启对应 CLI，Codex 桌面版需要完全退出后重新打开。当前 CC Switch 版本如果没有飞心预设，按上表手动填写即可，不要沿用其他服务商的预设。

### 10.4 Cline

在 VS Code 中安装 Cline 扩展后，打开设置并填写：

| Cline 配置项 | 填写内容 |
| --- | --- |
| API Provider | `OpenAI Compatible` |
| Base URL | `https://api.flystarai.com/v1` |
| API Key | 飞心 API Key |
| Model ID | 模型广场中的准确模型 ID |

必须选择 `OpenAI Compatible`，不要选择普通的 OpenAI 固定地址。填好 Base URL 和 API Key 后，Cline 会请求 `/v1/models`；列表加载成功后可以直接选择模型，加载失败时手动填写完整模型 ID。`Base URL` 只填到 `/v1`，不要填写 `/v1/chat/completions`。首次测试先发送只读消息，例如“请只回复连接成功，不要修改文件”，再在飞心使用日志中确认请求。

### 10.5 Continue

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

### 10.6 Aider

Aider 通过 OpenAI 兼容接口连接飞心。安装后，在用户主目录的 `.env`（Windows 为 `%USERPROFILE%\.env`）中追加：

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

### 10.7 VS Code REST Client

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

### 10.8 TRAE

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

### 10.9 ZCode

在“设置 → 模型设置 → 添加供应商 → 创建自定义供应商”中按 API 格式分别创建供应商。ZCode 不会自动去掉或补全路径，Base URL 必须与格式匹配：

| API 格式 | Base URL | 实际请求地址 |
| --- | --- | --- |
| Anthropic Messages | `https://api.flystarai.com` | `https://api.flystarai.com/v1/messages` |
| Responses | `https://api.flystarai.com/v1` | `https://api.flystarai.com/v1/responses` |
| Chat Completions | `https://api.flystarai.com/v1` | `https://api.flystarai.com/v1/chat/completions` |

不要在 Base URL 后面再写 `/chat/completions`、`/responses` 或 `/v1/messages`，否则会拼出重复路径。每个供应商分别填写 API Key，点击“添加模型”手动填写模型 ID 和上下文窗口，打开启用开关。用只读任务测试后，在飞心使用日志中核对模型和请求时间。

### 10.10 WorkBuddy

在 WorkBuddy 的“设置 → 模型 → 自定义模型 → 添加模型”中选择“自定义”供应商：

| WorkBuddy 配置项 | 填写内容 |
| --- | --- |
| 供应商 | `自定义` |
| 接口地址 | `https://api.flystarai.com/v1` |
| API Key | 飞心 API Key |
| 模型名称 | 模型广场中的准确模型 ID |

WorkBuddy 的自定义模型只支持 OpenAI 兼容协议，接口地址必须带 `/v1`，不要填写 `/v1/messages`。高级配置中勾选“工具调用”；“图片输入”和“思考模式”只在模型支持时勾选；“仅思考模式”和“自定义协议”不要勾选。点击“测试连接”通过后保存，在对话模型选择器中选中该模型并发送测试消息。

### 10.11 DeepSeek Harness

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

## 11. 桌面客户端与聊天界面

这类客户端通常提供图形化的服务商配置。先确认它填写的是 API 根地址、带 `/v1` 的 Base URL，还是完整接口 URL，再按界面实际拼接方式填写。

### 11.1 Cherry Studio

在“设置 → 模型服务”中启用内置的 `New API` 服务商，或添加 OpenAI 兼容服务商：

| 配置项 | 填写内容 |
| --- | --- |
| API 密钥 | 飞心 API Key |
| API 地址 | `https://api.flystarai.com` |
| 模型 | 从飞心同步后选择准确模型 ID |

Cherry Studio 的 New API 服务商会按协议自动补 `/v1` 或 `/v1beta`，因此 API 地址填根地址即可；如果使用普通 OpenAI 兼容服务商，则按界面要求填写 `https://api.flystarai.com/v1`。不要以 `#` 结尾，也不要粘贴 `/chat/completions`。添加后在模型列表点击“同步模型”，逐个添加需要的模型，返回聊天页面选择该模型。使用图片生成模型时，按模型实际协议选择正确的服务商和模型类型；只支持 Gemini 原生调用的图片模型不能通过 OpenAI 生图接口调用。

### 11.2 Chatbox

在“设置 → 模型提供方 → 添加自定义提供商”中填写：

| Chatbox 配置项 | 填写内容 |
| --- | --- |
| API 模式 | `OpenAI API 兼容` |
| API 密钥 | 飞心 API Key |
| API 主机 | `https://api.flystarai.com/v1` |
| API 路径 | 留空 |
| 模型 ID | 模型广场中的准确模型 ID |

`API 主机` 和 `API 路径` 是两个独立字段。主机填到 `/v1`，路径留空，Chatbox 会使用默认的 `/chat/completions`；不要把完整地址同时写入两个字段。点击“检查”并选择刚添加的模型，显示连接成功后回到对话页面测试。视觉、推理、工具使用等能力开关只在模型确实支持时勾选。

### 11.3 NextChat

NextChat 会在接口地址后自动拼接 `v1/chat/completions`，因此接口地址填写根地址：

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

### 11.4 LobeHub

LobeHub 的新版本内置 `New API` 服务商，飞心兼容该接口：

| LobeHub 配置项 | 填写内容 |
| --- | --- |
| 启用 New API | 开启 |
| API Key | 飞心 API Key |
| API 地址 | `https://api.flystarai.com` |
| 模型列表 | 获取后打开需要的模型 |
| 使用 Responses API 规范 | 默认关闭 |

API 地址不要带 `/v1`，LobeHub 会按模型类型自动补充路径。填写后点击“获取模型列表”，再在“连通性检查”中选择一个飞心模型测试；默认的 `gpt-4o-mini` 可能不在账户模型列表中，直接检查会失败。普通聊天保持 Responses 规范关闭，只有模型明确支持 Responses 时再开启。模型需要识图时，在模型设置中勾选“支持视觉识别”后才能上传图片。

### 11.5 Open WebUI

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

## 12. 自动化与应用平台

工作流和自托管平台通常允许配置 OpenAI 兼容供应商。先验证普通 Chat Completions，再按模型能力开启 Responses、工具调用、视觉或知识库能力。

### 12.1 Dify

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

### 12.2 n8n

在 n8n 中新建 Workflow，连接 `Chat Trigger → AI Agent`，在 AI Agent 的 Chat Model 端口添加 `OpenAI Chat Model` 子节点。创建 OpenAI 凭据：

| n8n 凭据字段 | 填写内容 |
| --- | --- |
| API Key | 飞心 API Key |
| Organization ID | 留空 |
| Base URL | `https://api.flystarai.com/v1` |
| Add Custom Header | 关闭 |

n8n 的凭据测试会请求 `GET https://api.flystarai.com/v1/models`，测试失败时先检查 Base URL、API Key 和 `/v1/models` 是否可访问。回到 OpenAI Chat Model 节点，在 Model 中选择返回的模型，或切换到 ID 模式手动填写准确模型 ID。`Use Responses API` 默认开启，只有目标模型明确支持 `/v1/responses` 时才保留开启；否则关闭，让请求走 `/v1/chat/completions`。不要把 Base URL 写成完整聊天接口地址。保存 Workflow 后发送测试消息，并检查执行日志和飞心使用日志。n8n 的 OpenAI 应用节点包含图片、视频、文件等多种操作，凭据测试通过不代表这些操作都兼容，需按实际接口单独验证。

### 12.3 OpenClaw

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

## 13. 错误排查与重试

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

## 14. 当前接入边界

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
