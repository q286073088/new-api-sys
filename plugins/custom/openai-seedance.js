/**
 * OpenAI Seedance Video Relay Task Plugin
 *
 * 采用官方 Seedance 计费维度（支持按分辨率 480p/720p/1080p/4k、计费 Token 及参考视频输入定价），
 * 并通过标准 OpenAI 视频协议（POST /v1/videos、GET /v1/videos/:task_id）与第三方上游中转商交互。
 */

const VIDEO_MODELS = {
  "doubao-seedance-2-0": { resolutions: ["480p", "720p", "1080p", "4k"], videoInput: true },
  "doubao-seedance-2-0-fast": { resolutions: ["480p", "720p"], videoInput: true },
  "doubao-seedance-2-0-mini": { resolutions: ["480p", "720p"], videoInput: true },
  "doubao-seedance-2-5": { resolutions: ["480p", "720p", "1080p"], videoInput: true },
  "doubao-seedance-2-5-flash-261115": { resolutions: ["480p", "720p"], videoInput: true },
};

const SEEDANCE_RESOLUTIONS = ["480p", "720p", "1080p", "4k"];
const DEFAULT_VIDEO_PROFILE = { resolutions: SEEDANCE_RESOLUTIONS, videoInput: true };

function trimmed(value) {
  return String(value || "").trim();
}

function videoUrls(body) {
  const metadata = body && body.metadata;
  const content = body && body.content;
  const firstData = body && Array.isArray(body.data) ? body.data[0] : undefined;
  return [
    content && content.video_url,
    body && body.video_url,
    firstData && firstData.url,
    firstData && firstData.result_url,
    body && body.url,
    body && body.result_url,
    metadata && metadata.url,
  ].map(trimmed).filter(Boolean);
}

function isVolcengineVideoUrl(value) {
  const raw = trimmed(value);
  if (!raw || /[\s\\#]/.test(raw)) return false;
  const match = /^https?:\/\/([^/?#]+)(?:[/?#]|$)/i.exec(raw);
  if (!match) return false;
  // Match Volcengine TOS media hosts, not API hosts on the same parent domain.
  return /^(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)*tos-[a-z0-9-]+\.volces\.com$/i.test(match[1]);
}

function volcengineVideoUrl(body) {
  return videoUrls(body).find(isVolcengineVideoUrl) || "";
}

function normalizeResolution(value) {
  const raw = trimmed(value).toLowerCase();
  if (["480p", "720p", "1080p", "4k"].includes(raw)) return raw;
  const parts = raw.replace("*", "x").split("x");
  if (parts.length !== 2) return "720p";
  const max = Math.max(Number(parts[0]), Number(parts[1]));
  if (max >= 3840) return "4k";
  if (max >= 1920) return "1080p";
  if (max >= 1280) return "720p";
  return "480p";
}

function resolutionMaxPixels(resolution) {
  if (resolution === "480p") return [854, 480];
  if (resolution === "1080p") return [1920, 1080];
  if (resolution === "4k") return [3840, 2160];
  return [1280, 720];
}

function estimateTokens(seconds, resolution) {
  const dims = resolutionMaxPixels(resolution);
  return (seconds * dims[0] * dims[1] * 24) / 1024;
}

function hasVideo(content) {
  if (!content) return false;
  if (typeof content === "string") return false;
  if (Array.isArray(content)) {
    return content.some((item) => item && (item.type === "video_url" || Object.prototype.hasOwnProperty.call(item, "video_url")));
  }
  return false;
}

function videoProfile(ctx) {
  for (const model of [ctx && ctx.upstreamModel, ctx && ctx.model].map(trimmed)) {
    if (Object.prototype.hasOwnProperty.call(VIDEO_MODELS, model)) return VIDEO_MODELS[model];
  }
  return DEFAULT_VIDEO_PROFILE;
}

function videoResolution(ctx) {
  const req = (ctx && ctx.requestBody) || {};
  const metadata = req.metadata || {};
  const profile = videoProfile(ctx);
  const raw = trimmed(metadata.resolution || req.resolution || req.size).toLowerCase();
  const recognized = SEEDANCE_RESOLUTIONS.includes(raw) || raw.replace("*", "x").split("x").length === 2;
  if (!recognized) return profile.resolutions.includes("1080p") ? "1080p" : profile.resolutions[profile.resolutions.length - 1];
  const resolution = normalizeResolution(raw);
  if (!profile.resolutions.includes(resolution)) {
    throw new Error(trimmed(ctx.upstreamModel || ctx.model) + " resolution must be one of " + profile.resolutions.join(", "));
  }
  return resolution;
}

function seedanceUsageSchema(profile) {
  const resolutionLabels = {};
  for (const resolution of profile.resolutions) {
    resolutionLabels[resolution] = { en: resolution, zh: resolution };
  }
  const schema = {
    tokens: {
      type: "number",
      unit: "token",
      description: { en: "Billing token unit price", zh: "计费 Token 单价" },
    },
    resolution: {
      enum: profile.resolutions,
      enumLabels: resolutionLabels,
      description: { en: "Output video resolution", zh: "输出视频分辨率" },
    },
  };
  if (profile.videoInput) {
    schema.video_input = {
      enum: ["none", "video"],
      enumLabels: {
        none: { en: "No reference video", zh: "无参考视频" },
        video: { en: "With reference video", zh: "有参考视频" },
      },
      description: { en: "Reference video input", zh: "参考视频输入" },
    };
  }
  return schema;
}

function seedanceUsageExamples(profile) {
  const specs = profile.resolutions.map((resolution) => ({
    label: resolution + " · 5s",
    resolution: resolution,
    seconds: 5,
  }));
  if (profile.videoInput) {
    specs.push({
      label: "720p · 5s (+4s 输入视频)",
      resolution: "720p",
      seconds: 9,
      video_input: "video",
    });
  }
  return specs.map((spec) => {
    const facts = {
      tokens: Math.round(estimateTokens(spec.seconds, spec.resolution)),
      resolution: spec.resolution,
    };
    if (profile.videoInput) facts.video_input = spec.video_input || "none";
    return { label: spec.label, facts: facts };
  });
}

function capabilityUsageProfiles(models, usageSchema, usageExamples) {
  const profiles = [];
  for (const model of Object.keys(models)) {
    const schema = usageSchema(models[model]);
    const examples = usageExamples(models[model]);
    const shape = JSON.stringify([schema, examples]);
    let profile = profiles.find((entry) => entry.shape === shape);
    if (!profile) {
      profile = { shape: shape, models: [], schema: schema, examples: examples };
      profiles.push(profile);
    }
    profile.models.push(model);
  }
  return profiles.map((profile) => ({
    models: profile.models,
    schema: profile.schema,
    examples: profile.examples,
  }));
}

export const meta = {
  apiVersion: 1,
  key: "openai-seedance",
  name: "OpenAI Seedance Video",
  description: {
    en: "Relay Seedance video tasks via standard /v1/videos protocol with official resolution pricing",
    zh: "通过标准 /v1/videos 协议转发 Seedance 视频生成任务，支持官方分辨率阶梯定价",
  },
  version: "1.0.2",
  author: { name: "QuantumNous" },
  models: Object.keys(VIDEO_MODELS),
  fetchMode: "per_task",
  upstreams: ["vendor", "new_api"],
  usageSchema: seedanceUsageSchema(DEFAULT_VIDEO_PROFILE),
  usageExamples: seedanceUsageExamples(DEFAULT_VIDEO_PROFILE),
  usageProfiles: capabilityUsageProfiles(VIDEO_MODELS, seedanceUsageSchema, seedanceUsageExamples),
  protocols: ["openai_video"],
};

// 1. 构建向上游提交任务的请求 (POST /v1/videos)
export function buildSubmitRequest(ctx) {
  const req = ctx.requestBody || {};
  if (!trimmed(req.prompt)) {
    throw new Error("field prompt is required");
  }

  // 校验并确认输出分辨率
  videoResolution(ctx);

  const headers = {
    Authorization: "Bearer " + ctx.apiKey,
    "Content-Type": "application/json",
  };

  const body = Object.assign({}, req);
  // 关键：优先取渠道映射后的上游模型名称
  body.model = ctx.upstreamModel || body.model;

  return {
    url: ctx.baseUrl + "/v1/videos",
    method: "POST",
    headers: headers,
    body: body,
  };
}

// 2. 解析上游提交响应，提取任务 ID
export function parseSubmitResponse(ctx, resp) {
  const body = resp.body || {};
  const taskId = body.id || body.task_id;
  if (!taskId) {
    throw new Error("task_id is empty from upstream response");
  }
  return { taskId: taskId, taskData: body };
}

// 3. 构建向上游轮询任务进度的请求 (GET /v1/videos/:task_id)
export function buildQueryRequest(ctx) {
  return {
    url: ctx.baseUrl + "/v1/videos/" + ctx.taskId,
    method: "GET",
    headers: {
      Authorization: "Bearer " + ctx.apiKey,
      Accept: "application/json",
    },
  };
}

// 4. 解析上游轮询返回的状态并归一化
export function parseTaskResult(ctx, body) {
  const statuses = {
    queued: "QUEUED",
    pending: "QUEUED",
    processing: "IN_PROGRESS",
    in_progress: "IN_PROGRESS",
    completed: "SUCCESS",
    succeeded: "SUCCESS",
    failed: "FAILURE",
    cancelled: "FAILURE",
  };

  const rawStatus = String((body && body.status) || "").toLowerCase();
  const mapped = statuses[rawStatus] || "UNKNOWN";

  const result = {
    status: mapped,
    progress:
      body && body.progress
        ? String(body.progress).replace("%", "") + "%"
        : mapped === "SUCCESS"
        ? "100%"
        : "50%",
    url: mapped === "SUCCESS" ? volcengineVideoUrl(body) : "",
  };

  const usage = (body && body.usage) || {};
  const completionTokens = Number(usage.completion_tokens || 0);
  const totalTokens = Number(usage.total_tokens || 0);
  if (Number.isFinite(completionTokens) && completionTokens > 0) result.completionTokens = completionTokens;
  if (Number.isFinite(totalTokens) && totalTokens > 0) result.totalTokens = totalTokens;

  if (mapped === "FAILURE") {
    result.reason =
      (body && body.error && body.error.message) ||
      (body && body.fail_reason) ||
      "task failed";
  }
  return result;
}

// 5. 任务预估用量（依据分辨率和秒数估算计费 Token，供阶梯表达式预扣）
export function extractUsage(ctx) {
  const req = ctx.requestBody || {};
  const metadata = req.metadata || {};

  let seconds = Number(req.seconds || req.duration || metadata.duration || 0);
  if (!Number.isFinite(seconds) || seconds <= 0) {
    const frames = Number(metadata.frames);
    seconds = Number.isFinite(frames) && frames > 0 ? Math.floor(frames / 24) : 15;
  }
  if (seconds <= 0) seconds = 5;
  seconds = Math.min(seconds, 3600);

  const resolution = videoResolution(ctx);
  const facts = {
    tokens: Math.round(estimateTokens(seconds, resolution)),
    resolution: resolution,
    video_input: hasVideo(metadata.content) || hasVideo(req.content) || hasVideo(req.input_reference) ? "video" : "none",
  };
  return facts;
}

// 6. 任务完成后的实际用量结算
export function extractUsageOnComplete(task, taskResult, body) {
  if (!body || (body.status !== "succeeded" && body.status !== "completed" && body.status !== "SUCCESS")) return {};
  const facts = {};
  const usage = body.usage || {};
  let tokens = Number(usage.completion_tokens);
  if (!Number.isFinite(tokens) || tokens <= 0) tokens = Number(usage.total_tokens);
  if (Number.isFinite(tokens) && tokens > 0) facts.tokens = tokens;

  const content = body.content || {};
  const resolution = trimmed(content.resolution || body.resolution || (task.requestBody && (task.requestBody.resolution || task.requestBody.size))).toLowerCase();
  const normalized = normalizeResolution(resolution);
  if (videoProfile(task).resolutions.includes(normalized)) {
    facts.resolution = normalized;
  }
  return facts;
}

// 7. 媒体产物与视频代理流 (支持 /v1/videos/:task_id/content)
export function listArtifacts(task) {
  return task.status === "SUCCESS" ? [{ key: "video", type: "video" }] : [];
}

export function buildContentRequest(ctx) {
  if (ctx.artifactKey !== "video") throw new Error("artifact_not_found");
  const direct = volcengineVideoUrl(ctx.data || {});
  if (direct) return { url: direct, method: ctx.clientRequest.method, credentialless: true };
  return {
    url: ctx.baseUrl + "/v1/videos/" + encodeURIComponent(ctx.upstreamTaskId) + "/content",
    method: ctx.clientRequest.method,
    headers: { Authorization: "Bearer " + ctx.apiKey },
  };
}

// 8. 声明 openai_video 协议的请求解码与响应渲染器
export const protocols = {
  openai_video: {
    decodeRequest: function (ctx) {
      if (!ctx.body || (ctx.body.kind !== "json" && ctx.body.kind !== "multipart")) {
        throw new Error("JSON or multipart body required");
      }
      if (ctx.body.kind === "json") {
        if (!ctx.body.value || Array.isArray(ctx.body.value)) throw new Error("JSON object required");
        const req = ctx.body.value;
        const seconds = req.seconds === undefined ? req.duration : req.seconds;
        if (
          seconds !== undefined &&
          (!Number.isFinite(Number(seconds)) || Number(seconds) <= 0 || Number(seconds) > 3600)
        ) {
          throw new Error("seconds must be between 1 and 3600");
        }
        return {
          kind: "submit",
          model: ctx.model,
          action: req.input_reference || req.image ? "image_to_video" : "text_to_video",
          requestBody: Object.assign({}, req, { model: ctx.model }),
        };
      }
      const first = function (name) {
        const values = (ctx.body.fields || {})[name] || [];
        if (values.length > 1) throw new Error(name + " must be provided once");
        return values[0];
      };
      const req = {};
      const fields = ctx.body.fields || {};
      for (const name of Object.keys(fields)) {
        req[name] = first(name);
      }
      let hasInputReferenceFile = false;
      for (const file of ctx.body.files || []) {
        if (file.field !== "input_reference") throw new Error("unexpected file field: " + file.field);
        if (hasInputReferenceFile) throw new Error("input_reference must be provided once");
        hasInputReferenceFile = true;
      }
      if (req.metadata !== undefined) {
        let parsed;
        try {
          parsed = JSON.parse(req.metadata);
        } catch (e) {
          throw new Error("metadata must be a JSON object string");
        }
        if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
          throw new Error("metadata must be a JSON object string");
        }
        req.metadata = parsed;
      }
      if (req.seconds !== undefined) req.seconds = Number(req.seconds);
      else if (req.duration !== undefined) req.seconds = Number(req.duration);
      const seconds = req.seconds === undefined ? req.duration : req.seconds;
      if (
        seconds !== undefined &&
        (!Number.isFinite(Number(seconds)) || Number(seconds) <= 0 || Number(seconds) > 3600)
      ) {
        throw new Error("seconds must be between 1 and 3600");
      }
      return {
        kind: "submit",
        model: ctx.model,
        action:
          hasInputReferenceFile || req.input_reference || req.image ? "image_to_video" : "text_to_video",
        requestBody: Object.assign({}, req, { model: ctx.model }),
      };
    },
    render: function (ctx, task) {
      const statuses = {
        NOT_START: "queued",
        SUBMITTED: "queued",
        QUEUED: "queued",
        IN_PROGRESS: "in_progress",
        SUCCESS: "completed",
        FAILURE: "failed",
      };
      const direct = task.status === "SUCCESS" ? volcengineVideoUrl(task.data || {}) : "";
      const contentUrl =
        ctx.contentUrl || "/v1/videos/" + encodeURIComponent(task.task_id) + "/content";
      return {
        id: task.task_id,
        object: "video",
        model: (task.properties || {}).origin_model_name || "",
        status: statuses[task.status] || "unknown",
        progress: Number(String(task.progress || "0").replace("%", "")),
        created_at: Number(task.created_at || 0),
        completed_at: Number(task.finished_at || 0) || undefined,
        url: task.status === "SUCCESS" ? direct || contentUrl : undefined,
      };
    },
  },
};
