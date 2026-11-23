/**
 * Seedance Video Relay Task Plugin
 *
 * 面向上游 /v1/videos 接口：请求体按白名单重建（generate_audio/prompt_extend 为真布尔、
 * seconds/size 翻译为 duration/resolution、图片合并为 reference_images），对外仍只暴露
 * doubao-seedance-2-* 模型名，计费统一使用 tokens（秒数 × 分辨率像素 × 24 / 1024）。
 *
 * 与通用插件 openai-seedance 的区别：本插件绑定上游字段语义（布尔、时长/分辨率命名），不能替代原样透传的通用插件。
 */

// 客户模型名 → 上游模型名，以及该模型实际支持的分辨率档位。
const MODELS = {
  "doubao-seedance-2-0": { upstream: "seedance-2.0", resolutions: ["480p", "720p", "1080p", "4k"], videoInput: true },
  "doubao-seedance-2-0-fast": { upstream: "seedance-2.0-fast", resolutions: ["480p", "720p"], videoInput: true },
  "doubao-seedance-2-0-mini": { upstream: "seedance-2.0-mini", resolutions: ["480p", "720p"], videoInput: true },
  "doubao-seedance-2-5": { upstream: "seedance-2.5", resolutions: ["480p", "720p", "1080p"], videoInput: true },
};

// 渠道映射到未声明的上游模型名时，按该模型声明的全部档位处理。
const DEFAULT_VIDEO_PROFILE = { resolutions: ["480p", "720p", "1080p", "4k"], videoInput: true };
const ASPECT_RATIOS = ["16:9", "9:16", "1:1", "4:3", "3:4", "21:9"];
const MIN_DURATION = 4;
const MAX_DURATION = 15;
const MAX_PROMPT_LENGTH = 3000;
const MAX_IMAGES = 9;
const MAX_VIDEOS = 3;
const MAX_AUDIOS = 3;
const MAX_MEDIA = 12;
const MAX_REFERENCE_IMAGE_BYTES = 30 * 1024 * 1024;

function trimmed(value) {
  return String(value === undefined || value === null ? "" : value).trim();
}

function objectValue(value) {
  return value && typeof value === "object" && !Array.isArray(value) ? value : {};
}

// 客户端模型名 → 声明表项。渠道映射改写的上游名不参与这一步。
function clientProfile(ctx) {
  const name = trimmed(ctx && ctx.model);
  return Object.prototype.hasOwnProperty.call(MODELS, name) ? MODELS[name] : null;
}

function profileForUpstreamName(name) {
  for (const key of Object.keys(MODELS)) {
    if (MODELS[key].upstream === name) return MODELS[key];
  }
  return null;
}

// 上游模型名：已翻译过的名字保持不变；运营配置的映射优先于内置表。
function upstreamModelName(ctx, declaredModel) {
  const declared = trimmed(declaredModel);
  if (profileForUpstreamName(declared)) return declared;
  const client = clientProfile(ctx);
  const mapped = trimmed(ctx && ctx.upstreamModel);
  if (mapped && (!client || mapped !== trimmed(ctx && ctx.model))) return mapped;
  return client ? client.upstream : declared;
}

function capabilityFor(ctx, declaredModel) {
  for (const name of [trimmed(declaredModel), trimmed(ctx && ctx.upstreamModel)]) {
    const profile = profileForUpstreamName(name);
    if (profile) return profile;
  }
  return clientProfile(ctx) || DEFAULT_VIDEO_PROFILE;
}

function normalizeResolution(value) {
  const raw = trimmed(value).toLowerCase();
  if (["480p", "720p", "1080p", "4k"].includes(raw)) return raw;
  const parts = raw.replace("*", "x").split("x");
  if (parts.length !== 2 || !Number(parts[0]) || !Number(parts[1])) return "";
  const max = Math.max(Number(parts[0]), Number(parts[1]));
  if (max >= 3840) return "4k";
  if (max >= 1920) return "1080p";
  if (max >= 1280) return "720p";
  return "480p";
}

// 官方 Ark 公式 tokens = 秒数 × 宽 × 高 × 24 / 1024，比例按 16:9 最大像素取上限。
function resolutionMaxPixels(resolution) {
  if (resolution === "480p") return [854, 480];
  if (resolution === "1080p") return [1920, 1080];
  if (resolution === "4k") return [3840, 2160];
  return [1280, 720];
}

function estimateTokens(seconds, resolution) {
  const dims = resolutionMaxPixels(resolution);
  return Math.round((seconds * dims[0] * dims[1] * 24) / 1024);
}

function booleanValue(value, name, fallback) {
  if (value === undefined || value === null || value === "") return fallback;
  if (typeof value === "boolean") return value;
  if (typeof value === "number") {
    if (value === 1) return true;
    if (value === 0) return false;
    throw new Error(name + " must be a boolean");
  }
  const text = trimmed(value).toLowerCase();
  if (text === "true" || text === "1") return true;
  if (text === "false" || text === "0") return false;
  throw new Error(name + " must be a boolean");
}

function isFileRef(value) {
  return Boolean(value) && typeof value === "object" && !Array.isArray(value) && trimmed(value.__fileRef) !== "";
}

function mediaValue(value, name) {
  if (isFileRef(value)) return value;
  const url = typeof value === "string" ? value : objectValue(value).url;
  const text = trimmed(url);
  if (!text) throw new Error(name + " must be a URL, a data URI, or base64 data");
  return text;
}

// 单值或数组输入统一成去重后的媒体列表，兼容 reference_images 与外层的
// input_reference / image / images 等 OpenAI 视频字段写法。
function mediaList(input, name) {
  const list = [];
  for (const value of input) {
    if (value === undefined || value === null || value === "") continue;
    for (const item of Array.isArray(value) ? value : [value]) list.push(item);
  }
  const values = [];
  for (const item of list) {
    if (item === undefined || item === null || item === "") continue;
    const media = mediaValue(item, name);
    const key = isFileRef(media) ? trimmed(media.__fileRef) : media;
    if (!values.some((existing) => (isFileRef(existing) ? trimmed(existing.__fileRef) : existing) === key)) values.push(media);
  }
  return values;
}

function durationValue(req) {
  const raw = req.duration === undefined || req.duration === "" ? req.seconds : req.duration;
  if (raw === undefined || raw === null || raw === "") return 5;
  const seconds = Number(raw);
  if (!Number.isInteger(seconds) || seconds < MIN_DURATION || seconds > MAX_DURATION) {
    throw new Error("duration must be an integer between " + MIN_DURATION + " and " + MAX_DURATION + " seconds");
  }
  return seconds;
}

function resolutionValue(capability, req) {
  const metadata = objectValue(req.metadata);
  const raw = trimmed(req.resolution || req.size || metadata.resolution);
  if (!raw) return capability.resolutions.includes("720p") ? "720p" : capability.resolutions[0];
  const resolution = normalizeResolution(raw);
  if (!capability.resolutions.includes(resolution)) {
    throw new Error("resolution must be one of " + capability.resolutions.join(", "));
  }
  return resolution;
}

// 把 OpenAI 视频请求翻译成上游视频生成请求体。白名单重建，避免透传 size、n、
// metadata 等上游不识别或会覆盖计费字段的键；重复调用结果不变。
function generationRequest(ctx, req) {
  if (!req || typeof req !== "object" || Array.isArray(req)) throw new Error("request body must be an object");
  const prompt = typeof req.prompt === "string" ? req.prompt : trimmed(req.prompt);
  if (!trimmed(prompt)) throw new Error("prompt is required");
  if (prompt.length > MAX_PROMPT_LENGTH) throw new Error("prompt must be at most " + MAX_PROMPT_LENGTH + " characters");
  if (req.first_frame_image !== undefined || req.first_frame !== undefined) {
    throw new Error("this model does not support first frame input; send the image as a reference image");
  }
  if (req.n !== undefined && Number(req.n) !== 1) throw new Error("n must be 1");

  const metadata = objectValue(req.metadata);
  const capability = capabilityFor(ctx, req.model);
  const resolution = resolutionValue(capability, req);
  const images = mediaList([req.reference_images, req.input_reference, req.image, req.images, req.last_frame, metadata.reference_images], "reference_images");
  const videos = mediaList([req.reference_videos, metadata.reference_videos], "reference_videos");
  const audios = mediaList([req.reference_audios, metadata.reference_audios], "reference_audios");
  if (images.length > MAX_IMAGES) throw new Error("reference_images must contain at most " + MAX_IMAGES + " items");
  if (videos.length > MAX_VIDEOS) throw new Error("reference_videos must contain at most " + MAX_VIDEOS + " items");
  if (audios.length > MAX_AUDIOS) throw new Error("reference_audios must contain at most " + MAX_AUDIOS + " items");
  if (images.length + videos.length + audios.length > MAX_MEDIA) throw new Error("reference media must contain at most " + MAX_MEDIA + " items");
  if (audios.length && !images.length && !videos.length) throw new Error("reference_audios requires at least one reference image or video");

  const body = {
    model: upstreamModelName(ctx, req.model),
    prompt: prompt,
    duration: durationValue(req),
    resolution: resolution,
    generate_audio: booleanValue(req.generate_audio === undefined ? metadata.generate_audio : req.generate_audio, "generate_audio", true),
    prompt_extend: booleanValue(req.prompt_extend === undefined ? metadata.prompt_extend : req.prompt_extend, "prompt_extend", false),
  };
  const aspectRatio = trimmed(req.aspect_ratio === undefined ? metadata.aspect_ratio : req.aspect_ratio);
  if (aspectRatio) {
    if (!ASPECT_RATIOS.includes(aspectRatio)) throw new Error("aspect_ratio must be one of " + ASPECT_RATIOS.join(", "));
    body.aspect_ratio = aspectRatio;
  }
  if (images.length) body.reference_images = images;
  if (videos.length) body.reference_videos = videos;
  if (audios.length) body.reference_audios = audios;
  return body;
}

function usageSchema(profile) {
  const resolutionLabels = {};
  for (const resolution of profile.resolutions) {
    resolutionLabels[resolution] = { en: resolution, zh: resolution };
  }
  const schema = {
    tokens: { type: "number", unit: "token", description: { en: "Billing token unit price", zh: "计费 Token 单价" } },
    resolution: {
      enum: profile.resolutions,
      enumLabels: resolutionLabels,
      description: { en: "Output video resolution", zh: "输出视频分辨率" },
    },
  };
  if (profile.videoInput) {
    schema.video_input = {
      enum: ["none", "video"],
      enumLabels: { none: { en: "No reference video", zh: "无参考视频" }, video: { en: "With reference video", zh: "有参考视频" } },
      description: { en: "Reference video input", zh: "参考视频输入" },
    };
  }
  return schema;
}

function usageExamples(profile) {
  const specs = profile.resolutions.map((resolution) => ({ label: resolution + " · 5s", resolution: resolution, seconds: 5 }));
  if (profile.videoInput) specs.push({ label: "720p · 5s (+4s 输入视频)", resolution: "720p", seconds: 9, video_input: "video" });
  return specs.map((spec) => {
    const facts = { tokens: estimateTokens(spec.seconds, spec.resolution), resolution: spec.resolution };
    if (profile.videoInput) facts.video_input = spec.video_input || "none";
    return { label: spec.label, facts: facts };
  });
}

function usageProfiles() {
  const profiles = [];
  for (const model of Object.keys(MODELS)) {
    const profile = MODELS[model];
    const shape = JSON.stringify([usageSchema(profile), usageExamples(profile)]);
    let entry = profiles.find((candidate) => candidate.shape === shape);
    if (!entry) {
      entry = { shape: shape, models: [], schema: usageSchema(profile), examples: usageExamples(profile) };
      profiles.push(entry);
    }
    entry.models.push(model);
  }
  return profiles.map((entry) => ({ models: entry.models, schema: entry.schema, examples: entry.examples }));
}

export const meta = {
  apiVersion: 1,
  key: "seedance-video",
  name: "Seedance Video",
  description: {
    en: "Relay Seedance 2.x video tasks with normalized typed bodies and token billing",
    zh: "转发 Seedance 2.x 视频任务，统一类型化请求体并按 Token 计费",
  },
  version: "1.0.1",
  author: { name: "QuantumNous" },
  models: Object.keys(MODELS),
  fetchMode: "per_task",
  upstreams: ["vendor", "new_api"],
  usageSchema: usageSchema(DEFAULT_VIDEO_PROFILE),
  usageExamples: usageExamples(DEFAULT_VIDEO_PROFILE),
  usageProfiles: usageProfiles(),
  protocols: ["openai_video"],
};

// 渠道 Base URL 可能带 /v1，统一去掉后按上游路径拼接。
function apiRoot(ctx) {
  return trimmed(ctx.baseUrl).replace(/\/+$/, "").replace(/\/v1$/, "");
}

// 上游可能直接返回任务对象，也可能返回 New API 的 {code, data} 包装。
function payload(body) {
  const value = objectValue(body);
  const data = value.data;
  return data && typeof data === "object" && !Array.isArray(data) ? data : value;
}

export function buildSubmitRequest(ctx) {
  return {
    url: apiRoot(ctx) + "/v1/videos",
    method: "POST",
    headers: { Authorization: "Bearer " + ctx.apiKey, "Content-Type": "application/json" },
    body: generationRequest(ctx, ctx.requestBody || {}),
  };
}

export function parseSubmitResponse(ctx, resp) {
  const body = payload(resp && resp.body);
  const taskId = trimmed(body.id || body.task_id);
  if (!taskId) throw new Error("upstream did not return a task id");
  return { taskId: taskId, taskData: body };
}

export function buildQueryRequest(ctx) {
  return {
    url: apiRoot(ctx) + "/v1/videos/" + encodeURIComponent(ctx.taskId),
    method: "GET",
    headers: { Authorization: "Bearer " + ctx.apiKey, Accept: "application/json" },
  };
}

const TASK_STATUSES = {
  queued: "QUEUED",
  pending: "QUEUED",
  processing: "IN_PROGRESS",
  in_progress: "IN_PROGRESS",
  completed: "SUCCESS",
  succeeded: "SUCCESS",
  failed: "FAILURE",
  cancelled: "FAILURE",
  // New API 网关风格的状态值
  success: "SUCCESS",
  failure: "FAILURE",
  not_start: "QUEUED",
  submitted: "QUEUED",
};

function videoUrl(body) {
  const metadata = objectValue(body.metadata);
  const first = Array.isArray(body.data) ? objectValue(body.data[0]) : {};
  return trimmed(body.url || body.result_url || metadata.url || objectValue(body.content).video_url || body.video_url || first.url || first.result_url);
}

export function parseTaskResult(ctx, body) {
  const value = payload(body);
  const mapped = TASK_STATUSES[trimmed(value.status).toLowerCase()];
  if (!mapped) return { status: "UNKNOWN", reason: "unrecognized status: " + trimmed(value.status) };
  const result = { status: mapped };
  const progress = Number(String(value.progress === undefined ? "" : value.progress).replace("%", ""));
  if (Number.isFinite(progress) && progress >= 0 && progress <= 100) result.progress = progress + "%";
  else if (mapped === "SUCCESS") result.progress = "100%";
  if (mapped === "SUCCESS") {
    const url = videoUrl(value);
    if (url) result.url = url;
  }
  if (mapped === "FAILURE") {
    result.progress = "100%";
    result.reason = trimmed(objectValue(value.error).message) || trimmed(value.fail_reason) || "task failed";
  }
  return result;
}

// 预估用量：秒数与分辨率已在上游请求体中确定，按 Token 估算。
export function extractUsage(ctx) {
  if (ctx.usagePurpose === "billing_ratios") return null;
  const body = generationRequest(ctx, ctx.requestBody || {});
  return {
    tokens: estimateTokens(body.duration, body.resolution),
    resolution: body.resolution,
    video_input: Array.isArray(body.reference_videos) && body.reference_videos.length ? "video" : "none",
  };
}

// 完成结算：上游回传计费 Token 时以它为准，否则保留预扣。
export function extractUsageOnComplete(task, taskResult, body) {
  const value = payload(body);
  const status = trimmed(value.status).toLowerCase();
  if (!["succeeded", "completed", "success"].includes(status)) return {};
  const usage = objectValue(value.usage);
  let tokens = Number(usage.completion_tokens);
  if (!Number.isFinite(tokens) || tokens <= 0) tokens = Number(usage.total_tokens);
  return Number.isFinite(tokens) && tokens > 0 ? { tokens: tokens } : {};
}

export function listArtifacts(task) {
  return task.status === "SUCCESS" ? [{ key: "video", type: "video", mimeType: "video/mp4" }] : [];
}

// Provider responses may put an authenticated /v1/videos/.../content endpoint in
// url. Rebuild that request against this channel and use its upstream task ID.
function isUpstreamContentURL(url) {
  return /^https?:\/\/[^/]+\/v1\/videos\/[^/?#]+\/content\/?(?:[?#].*)?$/i.test(trimmed(url));
}

export function buildContentRequest(ctx) {
  if (ctx.artifactKey !== "video") throw new Error("artifact_not_found");
  const direct = videoUrl(objectValue(ctx.data));
  if (direct && !isUpstreamContentURL(direct)) {
    return { url: direct, method: ctx.clientRequest.method, credentialless: true };
  }
  const upstreamTaskId = trimmed(ctx.upstreamTaskId);
  if (!upstreamTaskId) throw new Error("artifact_gone");
  return {
    url: apiRoot(ctx) + "/v1/videos/" + encodeURIComponent(upstreamTaskId) + "/content",
    method: ctx.clientRequest.method,
    headers: { Authorization: "Bearer " + ctx.apiKey },
  };
}
export const protocols = {
  openai_video: {
    decodeRequest: function (ctx) {
      if (!ctx.body || (ctx.body.kind !== "json" && ctx.body.kind !== "multipart")) {
        throw new Error("JSON or multipart body required");
      }
      let req = {};
      if (ctx.body.kind === "json") {
        if (!ctx.body.value || Array.isArray(ctx.body.value)) throw new Error("JSON object required");
        req = Object.assign({}, ctx.body.value);
      } else {
        const fields = ctx.body.fields || {};
        for (const name of Object.keys(fields)) {
          const values = fields[name] || [];
          if (!values.length) continue;
          if (["images", "reference_images", "reference_videos", "reference_audios"].includes(name)) req[name] = values.slice();
          else {
            if (values.length > 1) throw new Error(name + " must be provided once");
            req[name] = values[0];
          }
        }
        for (const file of ctx.body.files || []) {
          if (file.field !== "input_reference") throw new Error("unexpected file field: " + file.field);
          if (req.input_reference !== undefined) throw new Error("input_reference must be provided once");
          req.input_reference = { __fileRef: file.ref, encoding: "dataUrl", maxBytes: MAX_REFERENCE_IMAGE_BYTES };
        }
        if (req.metadata !== undefined) {
          let parsed;
          try {
            parsed = JSON.parse(req.metadata);
          } catch (error) {
            throw new Error("metadata must be a JSON object string");
          }
          if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) throw new Error("metadata must be a JSON object string");
          req.metadata = parsed;
        }
      }
      const body = generationRequest(ctx, req);
      return {
        kind: "submit",
        model: ctx.model,
        action: Array.isArray(body.reference_images) || Array.isArray(body.reference_videos) ? "image_to_video" : "text_to_video",
        requestBody: body,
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
      return {
        id: task.task_id,
        object: "video",
        model: (task.properties || {}).origin_model_name || "",
        status: statuses[task.status] || "unknown",
        progress: Number(String(task.progress || "0").replace("%", "")),
        created_at: Number(task.created_at || 0),
        completed_at: Number(task.finished_at || 0) || undefined,
      };
    },
  },
};





