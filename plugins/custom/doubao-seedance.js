/**
 * Doubao Seedance video task plugin for the OpenAI-compatible /v1/videos API.
 * Converts workbench metadata.content references into the provider's top-level content array.
 */

const PROFILE_20 = { resolutions: ["480p", "720p", "1080p", "4k"], videoInput: true };
const PROFILE_20_LIMITED = { resolutions: ["480p", "720p"], videoInput: true };
const PROFILE_25 = { resolutions: ["480p", "720p", "1080p"], videoInput: true };
const MODEL_ALIASES = {
  "doubao-seedance-2-0": "millu-sd-x-2-0-260801",
  "doubao-seedance-2-0-260128": "millu-sd-x-2-0-260801",
  "doubao-seedance-2-0-fast": "doubao-seedance-2-0-fast-260128",
  "doubao-seedance-2-0-mini": "doubao-seedance-2-0-mini-260615",
  "doubao-seedance-2-5": "doubao-seedance-2-5-260628",
};
const MODELS = {
  "millu-sd-x-2-0-260801": PROFILE_20,
  "doubao-seedance-2-0-260128": PROFILE_20,
  "doubao-seedance-2-0-fast-260128": PROFILE_20_LIMITED,
  "doubao-seedance-2-0-mini-260615": PROFILE_20_LIMITED,
  "doubao-seedance-2-5-260628": PROFILE_25,
  "doubao-seedance-2-0": PROFILE_20,
  "doubao-seedance-2-0-fast": PROFILE_20_LIMITED,
  "doubao-seedance-2-0-mini": PROFILE_20_LIMITED,
  "doubao-seedance-2-5": PROFILE_25,
};

const ALL_RESOLUTIONS = ["480p", "720p", "1080p", "4k"];
const DEFAULT_PROFILE = { resolutions: ALL_RESOLUTIONS, videoInput: true };
const RATIOS = ["16:9", "9:16", "1:1", "4:3", "3:4", "21:9"];
const DEFAULT_SECONDS = 4;
const MIN_SECONDS = 1;
const MAX_SECONDS = 15;
const MAX_PROMPT_LENGTH = 3000;

function trimmed(value) {
  return String(value === undefined || value === null ? "" : value).trim();
}

function objectValue(value) {
  return value && typeof value === "object" && !Array.isArray(value) ? value : {};
}

function profileFor(ctx) {
  for (const name of [trimmed(ctx && ctx.model), trimmed(ctx && ctx.upstreamModel)]) {
    const model = MODEL_ALIASES[name] || name;
    if (Object.prototype.hasOwnProperty.call(MODELS, model)) return MODELS[model];
  }
  return DEFAULT_PROFILE;
}

function modelName(ctx, req) {
  const name = trimmed((ctx && ctx.upstreamModel) || (req && req.model) || (ctx && ctx.model));
  return MODEL_ALIASES[name] || name;
}

function normalizeResolution(value) {
  const raw = trimmed(value).toLowerCase();
  if (ALL_RESOLUTIONS.includes(raw)) return raw;
  if (["480", "720", "1080"].includes(raw)) return raw + "p";
  if (raw === "2160") return "4k";
  const parts = raw.replace("*", "x").split("x");
  if (parts.length !== 2 || !Number(parts[0]) || !Number(parts[1])) return "";
  const max = Math.max(Number(parts[0]), Number(parts[1]));
  if (max >= 3840) return "4k";
  if (max >= 1920) return "1080p";
  if (max >= 1280) return "720p";
  return "480p";
}

function resolutionValue(ctx, req) {
  const metadata = objectValue(req.metadata);
  const raw = req.resolution_name || metadata.resolution || req.resolution || req.size || metadata.size;
  const profile = profileFor(ctx);
  const resolution = raw ? normalizeResolution(raw) : profile.resolutions.includes("720p") ? "720p" : profile.resolutions[0];
  if (!profile.resolutions.includes(resolution)) {
    throw new Error("resolution must be one of " + profile.resolutions.join(", "));
  }
  return resolution;
}

function secondsValue(req) {
  const metadata = objectValue(req.metadata);
  const raw = req.seconds !== undefined ? req.seconds
    : req.duration !== undefined ? req.duration
    : metadata.seconds !== undefined ? metadata.seconds
    : metadata.duration;
  const seconds = raw === undefined || raw === null || raw === "" ? DEFAULT_SECONDS : Number(raw);
  if (!Number.isInteger(seconds) || seconds < MIN_SECONDS || seconds > MAX_SECONDS) {
    throw new Error("seconds must be an integer between " + MIN_SECONDS + " and " + MAX_SECONDS);
  }
  return seconds;
}

function booleanValue(value, name, fallback) {
  if (value === undefined || value === null || value === "") return fallback;
  if (typeof value === "boolean") return value;
  if (value === 1 || value === "1" || trimmed(value).toLowerCase() === "true") return true;
  if (value === 0 || value === "0" || trimmed(value).toLowerCase() === "false") return false;
  throw new Error(name + " must be a boolean");
}

function mediaTypeForMime(mimeType) {
  const type = trimmed(mimeType).toLowerCase().split("/")[0];
  return type === "image" || type === "video" || type === "audio" ? type : "";
}

function mediaTypeForUrl(value) {
  const text = typeof value === "string" ? value : trimmed(objectValue(value).url);
  if (/^data:video\//i.test(text) || /\.(mp4|mov|webm|m4v)(?:[?#]|$)/i.test(text)) return "video";
  if (/^data:audio\//i.test(text) || /\.(mp3|wav|m4a|aac|ogg)(?:[?#]|$)/i.test(text)) return "audio";
  return "image";
}

function mediaUrl(value, name) {
  if (value && typeof value === "object" && !Array.isArray(value) && trimmed(value.__fileRef)) return value;
  const url = typeof value === "string" ? value : objectValue(value).url;
  if (url && typeof url === "object" && !Array.isArray(url) && trimmed(url.__fileRef)) return url;
  if (typeof url === "string" && trimmed(url)) return trimmed(url);
  throw new Error(name + " must contain a URL or uploaded file");
}

function contentItem(type, value, role) {
  const field = type + "_url";
  const url = mediaUrl(value, field);
  const defaultRole = "reference_" + type;
  const resolvedRole = trimmed(role) || defaultRole;
  const allowedRoles = type === "image"
    ? ["reference_image", "first_frame", "last_frame"]
    : [defaultRole];
  if (!allowedRoles.includes(resolvedRole)) throw new Error("invalid " + type + " role: " + resolvedRole);
  return { type: field, [field]: { url: url }, role: resolvedRole };
}

function contentReferences(req) {
  const metadata = objectValue(req.metadata);
  const result = [];
  const seen = new Set();
  const add = function (item) {
    const key = JSON.stringify(item);
    if (!seen.has(key)) {
      seen.add(key);
      result.push(item);
    }
  };
  const addValues = function (values, type, role) {
    for (const value of Array.isArray(values) ? values : values === undefined || values === null || values === "" ? [] : [values]) {
      add(contentItem(type, value, role));
    }
  };
  const addContent = function (values) {
    if (values === undefined || values === null || values === "") return;
    const items = Array.isArray(values) ? values : [values];
    for (const value of items) {
      const item = objectValue(value);
      const type = item.type === "image_url" || item.image_url !== undefined ? "image"
        : item.type === "video_url" || item.video_url !== undefined ? "video"
        : item.type === "audio_url" || item.audio_url !== undefined ? "audio"
        : "";
      if (!type) throw new Error("content items must be image_url, video_url, or audio_url");
      add(contentItem(type, item[type + "_url"], item.role));
    }
  };

  addContent(metadata.content);
  addContent(req.content);
  addValues(req.reference_images, "image");
  addValues(metadata.reference_images, "image");
  if (req.input_reference !== undefined) {
    const input = req.input_reference;
    if (objectValue(input).image_url !== undefined) addValues(objectValue(input).image_url, "image");
    else addValues(input, mediaTypeForMime(objectValue(input).mimeType) || mediaTypeForUrl(input));
  }
  addValues(req.image, "image");
  addValues(req.images, "image");
  addValues(req.first_frame, "image", "first_frame");
  addValues(req.first_frame_image, "image", "first_frame");
  addValues(req.last_frame, "image", "last_frame");
  addValues(req.last_frame_image, "image", "last_frame");
  addValues(req.reference_videos, "video");
  addValues(metadata.reference_videos, "video");
  addValues(req.reference_audios, "audio");
  addValues(metadata.reference_audios, "audio");

  const firstFrames = result.filter((item) => item.role === "first_frame").length;
  const lastFrames = result.filter((item) => item.role === "last_frame").length;
  const hasReference = result.some((item) => item.role.startsWith("reference_"));
  if (firstFrames > 1 || lastFrames > 1) throw new Error("first_frame and last_frame must each appear at most once");
  if (lastFrames && !firstFrames) throw new Error("last_frame requires first_frame");
  if (firstFrames && hasReference) throw new Error("first/last frame inputs cannot be mixed with reference media");
  return result;
}

function sizeForResolution(resolution) {
  return { "480p": "854x480", "720p": "1280x720", "1080p": "1920x1080", "4k": "3840x2160" }[resolution];
}

function generationRequest(ctx, req) {
  if (!req || typeof req !== "object" || Array.isArray(req)) throw new Error("request body must be an object");
  const metadata = objectValue(req.metadata);
  const prompt = typeof req.prompt === "string" ? req.prompt : trimmed(req.prompt);
  if (!trimmed(prompt)) throw new Error("prompt is required");
  if (prompt.length > MAX_PROMPT_LENGTH) throw new Error("prompt must be at most " + MAX_PROMPT_LENGTH + " characters");
  if (req.n !== undefined && Number(req.n) !== 1) throw new Error("n must be 1");

  const resolution = resolutionValue(ctx, req);
  const requestedSize = trimmed(req.size || metadata.size);
  const size = /^\d{3,4}p?$/i.test(requestedSize)
    ? sizeForResolution(normalizeResolution(requestedSize))
    : requestedSize || sizeForResolution(resolution);
  const supportedSizes = {
    "854x480": { resolution: "480p", ratio: "16:9" },
    "480x854": { resolution: "480p", ratio: "9:16" },
    "1280x720": { resolution: "720p", ratio: "16:9" },
    "720x1280": { resolution: "720p", ratio: "9:16" },
  };
  const sizeProfile = supportedSizes[size];
  if (!sizeProfile) throw new Error("size must be 854x480, 480x854, 1280x720, or 720x1280");
  if (resolution !== sizeProfile.resolution) throw new Error("resolution must be " + sizeProfile.resolution + " for size " + size);
  const ratio = trimmed(req.ratio || metadata.ratio || req.aspect_ratio || metadata.aspect_ratio);
  if (ratio && !RATIOS.includes(ratio)) throw new Error("ratio must be one of " + RATIOS.join(", "));
  const content = contentReferences(req);
  if (ratio && !content.some((item) => item.role === "first_frame") && ratio !== sizeProfile.ratio) {
    throw new Error("ratio does not match size " + size);
  }
  const generateAudio = booleanValue(req.generate_audio === undefined ? metadata.generate_audio : req.generate_audio, "generate_audio", true);
  const watermark = booleanValue(req.watermark === undefined ? metadata.watermark : req.watermark, "watermark", false);
  if (!generateAudio) throw new Error("generate_audio=false is not supported by the channel's documented OpenAI video API");
  if (watermark) throw new Error("watermark=true is not supported by the channel's documented OpenAI video API");
  if (req.prompt_extend !== undefined || metadata.prompt_extend !== undefined) {
    throw new Error("prompt_extend is not supported by the channel's documented OpenAI video API");
  }
  const body = {
    model: modelName(ctx, req),
    prompt: prompt,
    seconds: secondsValue(req),
    size: size,
    resolution_name: resolution,
    generate_audio: generateAudio,
    watermark: watermark,
  };
  if (ratio) body.ratio = ratio;
  if (content.length) body.content = content;
  return body;
}

function resolutionMaxPixels(resolution) {
  if (resolution === "480p") return [854, 480];
  if (resolution === "1080p") return [1920, 1080];
  if (resolution === "4k") return [3840, 2160];
  return [1280, 720];
}

function estimateTokens(seconds, resolution) {
  const dimensions = resolutionMaxPixels(resolution);
  return Math.round((seconds * dimensions[0] * dimensions[1] * 24) / 1024);
}

function usageSchema(profile) {
  const resolutionLabels = {};
  for (const resolution of profile.resolutions) resolutionLabels[resolution] = { en: resolution, zh: resolution };
  return {
    tokens: { type: "number", unit: "token", description: { en: "Video generation unit price", zh: "视频生成单价" } },
    resolution: { enum: profile.resolutions, enumLabels: resolutionLabels, description: { en: "Output video resolution", zh: "输出视频分辨率" } },
    video_input: {
      enum: ["none", "video"],
      enumLabels: { none: { en: "No reference video", zh: "无参考视频" }, video: { en: "With reference video", zh: "有参考视频" } },
      description: { en: "Reference video input", zh: "参考视频输入" },
    },
  };
}

function usageExamples(profile) {
  const specs = profile.resolutions.map((resolution) => ({ label: resolution + " · " + DEFAULT_SECONDS + "s", resolution: resolution, seconds: DEFAULT_SECONDS }));
  if (profile.videoInput) specs.push({ label: "720p · 4s (+4s 输入视频)", resolution: "720p", seconds: 8, video_input: "video" });
  return specs.map((spec) => ({
    label: spec.label,
    facts: {
      tokens: estimateTokens(spec.seconds, spec.resolution),
      resolution: spec.resolution,
      video_input: spec.video_input || "none",
    },
  }));
}

function usageProfiles() {
  const profiles = [];
  for (const model of Object.keys(MODELS)) {
    const profile = MODELS[model];
    const schema = usageSchema(profile);
    const examples = usageExamples(profile);
    const shape = JSON.stringify([schema, examples]);
    let entry = profiles.find((candidate) => candidate.shape === shape);
    if (!entry) {
      entry = { shape: shape, models: [], schema: schema, examples: examples };
      profiles.push(entry);
    }
    entry.models.push(model);
  }
  return profiles.map((entry) => ({ models: entry.models, schema: entry.schema, examples: entry.examples }));
}

export const meta = {
  apiVersion: 1,
  key: "doubao-seedance",
  name: "Doubao Seedance",
  description: {
    en: "Doubao Seedance video generation via the Millu OpenAI-compatible API with image, video, and audio references",
    zh: "通过 Millu OpenAI 兼容接口生成视频，支持图像、视频和音频参考素材",
  },
  version: "1.0.3",
  author: { name: "QuantumNous" },
  models: Object.keys(MODELS),
  fetchMode: "per_task",
  upstreams: ["vendor", "new_api"],
  usageSchema: usageSchema(DEFAULT_PROFILE),
  usageExamples: usageExamples(DEFAULT_PROFILE),
  usageProfiles: usageProfiles(),
  protocols: ["openai_video"],
};

function apiRoot(ctx) {
  return trimmed(ctx.baseUrl).replace(/\/+$/, "").replace(/\/v1$/, "");
}

function payload(body) {
  const value = objectValue(body);
  const data = value.data;
  return data && typeof data === "object" && !Array.isArray(data) ? data : value;
}

export function buildSubmitRequest(ctx) {
  const request = generationRequest(ctx, ctx.requestBody || {});
  const body = { model: request.model, prompt: request.prompt, seconds: String(request.seconds), size: request.size };
  if (request.content) body.content = request.content;
  return {
    url: apiRoot(ctx) + "/v1/videos",
    method: "POST",
    headers: { Authorization: "Bearer " + ctx.apiKey, "Content-Type": "application/json" },
    body: body,
  };
}

export function parseSubmitResponse(ctx, resp) {
  const body = payload(resp && resp.body);
  const taskId = trimmed(body.id || body.video_id || body.task_id);
  if (!taskId) throw new Error("upstream did not return a video task id");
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
  success: "SUCCESS",
  failed: "FAILURE",
  failure: "FAILURE",
  cancelled: "FAILURE",
  not_start: "QUEUED",
  submitted: "QUEUED",
};

function videoUrl(body) {
  const value = objectValue(body);
  const metadata = objectValue(value.metadata);
  const content = objectValue(value.content);
  const output = objectValue(value.output);
  const first = Array.isArray(value.data) ? objectValue(value.data[0]) : {};
  return trimmed(value.url || value.video_url || value.result_url || metadata.url || content.video_url || output.video_url || first.url || first.result_url);
}

export function parseTaskResult(ctx, body) {
  const value = payload(body);
  const rawStatus = trimmed(value.status).toLowerCase();
  const status = TASK_STATUSES[rawStatus];
  if (!status) return { status: "UNKNOWN", reason: "unrecognized status: " + rawStatus };
  const result = { status: status };
  const progress = Number(String(value.progress === undefined ? "" : value.progress).replace("%", ""));
  if (Number.isFinite(progress) && progress >= 0 && progress <= 100) result.progress = progress + "%";
  else if (status === "SUCCESS") result.progress = "100%";
  if (status === "SUCCESS") {
    const url = videoUrl(value);
    if (url) result.url = url;
  }
  if (status === "FAILURE") {
    result.progress = "100%";
    result.reason = trimmed(objectValue(value.error).message) || trimmed(value.fail_reason) || trimmed(value.message) || "video generation failed";
  }
  return result;
}

export function extractUsage(ctx) {
  if (ctx.usagePurpose === "billing_ratios") return null;
  const body = generationRequest(ctx, ctx.requestBody || {});
  return {
    tokens: estimateTokens(body.seconds, body.resolution_name),
    resolution: body.resolution_name,
    video_input: (body.content || []).some((item) => item.type === "video_url") ? "video" : "none",
  };
}

export function extractUsageOnComplete(task, taskResult, body) {
  const value = payload(body);
  if (!/^(succeeded|completed|success)$/i.test(trimmed(value.status))) return {};
  const usage = objectValue(value.usage);
  let tokens = Number(usage.completion_tokens);
  if (!Number.isFinite(tokens) || tokens <= 0) tokens = Number(usage.total_tokens);
  return Number.isFinite(tokens) && tokens > 0 ? { tokens: tokens } : {};
}

export function listArtifacts(task) {
  return task.status === "SUCCESS" ? [{ key: "video", type: "video", mimeType: "video/mp4" }] : [];
}

export function buildContentRequest(ctx) {
  if (ctx.artifactKey !== "video") throw new Error("artifact_not_found");
  const direct = videoUrl(payload(ctx.data));
  if (direct) return { url: direct, method: ctx.clientRequest.method, credentialless: true };
  return {
    url: apiRoot(ctx) + "/v1/videos/" + encodeURIComponent(ctx.upstreamTaskId) + "/content",
    method: ctx.clientRequest.method,
    headers: { Authorization: "Bearer " + ctx.apiKey },
  };
}

function parseObjectField(value, name) {
  if (typeof value === "string") {
    try {
      value = JSON.parse(value);
    } catch (error) {
      throw new Error(name + " must be valid JSON");
    }
  }
  if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error(name + " must be an object");
  return value;
}

function parseArrayField(value, name) {
  if (typeof value === "string") {
    try {
      value = JSON.parse(value);
    } catch (error) {
      throw new Error(name + " must be a JSON array");
    }
  }
  if (!Array.isArray(value)) throw new Error(name + " must be a JSON array");
  return value;
}

function fileType(file) {
  const byMime = mediaTypeForMime(file.mimeType);
  if (byMime) return byMime;
  const extension = trimmed(file.filename).split(".").pop().toLowerCase();
  if (["mp4", "mov", "webm", "m4v"].includes(extension)) return "video";
  if (["mp3", "wav", "m4a", "aac", "ogg"].includes(extension)) return "audio";
  if (["png", "jpg", "jpeg", "webp", "gif"].includes(extension)) return "image";
  return "";
}

function addMultipartFiles(req, files) {
  const content = Array.isArray(req.content) ? req.content.slice() : [];
  for (const file of files || []) {
    const field = trimmed(file.field).toLowerCase();
    const mimeType = trimmed(file.mimeType) || "application/octet-stream";
    let type = "";
    let role = "";
    if (field === "first_frame" || field === "last_frame") {
      type = "image";
      role = field;
    } else if (["image", "image[]", "images", "reference_images"].includes(field)) type = "image";
    else if (["video", "video[]", "reference_videos"].includes(field)) type = "video";
    else if (["audio", "audio[]", "reference_audios"].includes(field)) type = "audio";
    else if (field === "input_reference") type = fileType(file);
    if (!type) throw new Error("unsupported reference file field or media type: " + field);
    const url = { __fileRef: file.ref, encoding: "dataUrl", mimeType: mimeType };
    content.push(contentItem(type, url, role));
  }
  if (content.length) req.content = content;
}

export const protocols = {
  openai_video: {
    decodeRequest: function (ctx) {
      if (!ctx.body || (ctx.body.kind !== "json" && ctx.body.kind !== "multipart")) {
        throw new Error("JSON or multipart body required");
      }
      let req;
      if (ctx.body.kind === "json") {
        req = Object.assign({}, parseObjectField(ctx.body.value, "JSON body"));
      } else {
        req = {};
        const fields = ctx.body.fields || {};
        for (const name of Object.keys(fields)) {
          const values = fields[name] || [];
          if (!values.length) continue;
          if (["reference_images", "reference_videos", "reference_audios", "images"].includes(name)) req[name] = values.slice();
          else {
            if (values.length > 1) throw new Error(name + " must be provided once");
            req[name] = values[0];
          }
        }
        if (req.metadata !== undefined) req.metadata = parseObjectField(req.metadata, "metadata");
        if (req.content !== undefined) req.content = parseArrayField(req.content, "content");
        addMultipartFiles(req, ctx.body.files);
      }
      if (req.metadata !== undefined && typeof req.metadata === "string") req.metadata = parseObjectField(req.metadata, "metadata");
      const body = generationRequest(ctx, req);
      const hasVideoReference = body.content && body.content.some((item) => item.type === "video_url");
      const hasImageReference = body.content && body.content.some((item) => item.type === "image_url");
      return {
        kind: "submit",
        model: ctx.model,
        action: hasVideoReference ? "reference_to_video" : hasImageReference ? "image_to_video" : "text_to_video",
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
      const contentUrl = ctx.contentUrl || "/v1/videos/" + encodeURIComponent(task.task_id) + "/content";
      return {
        id: task.task_id,
        object: "video",
        model: (task.properties || {}).origin_model_name || "",
        status: statuses[task.status] || "unknown",
        progress: Number(String(task.progress || "0").replace("%", "")),
        created_at: Number(task.created_at || 0),
        completed_at: Number(task.finished_at || 0) || undefined,
        url: task.status === "SUCCESS" ? videoUrl(task.data || {}) || contentUrl : undefined,
      };
    },
  },
};
