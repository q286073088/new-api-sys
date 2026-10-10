// New API Task Plugin v1. Import this file through the plugin administration page.
// Protocol reference: https://doc.aixoras.com/jieruwendang/1-jiekouwendang.html
export const meta = {
  apiVersion: 1,
  key: "grok-video",
  name: "Grok Video",
  version: "1.1.0",
  author: { name: "Local integration (Codex-assisted)" },
  description: { en: "Grok video generation", zh: "Grok 视频生成" },
  icon: "XAI",
  baseUrl: "https://api.aixoras.com",
  models: ["grok-imagine-video", "grok-imagine-video-1.5"],
  fetchMode: "per_task",
  protocols: ["openai_video"],
  usageSchema: {
    seconds: { type: "number", unit: "second", description: { en: "Video generation unit price", zh: "视频生成单价" } },
    resolution: { enum: ["480p", "720p", "1080p"], description: { en: "Output video resolution", zh: "输出视频分辨率" } },
    input_images: { type: "number", unit: "count", unitLabel: { en: "image", zh: "张" }, description: { en: "Input image unit price", zh: "输入图片单价" } },
  },
};

function mediaUrl(value) {
  const url = typeof value === "string" ? value : value && value.url;
  if (typeof url !== "string" || !/^(https?:\/\/|data:)/i.test(url.trim())) throw new Error("Reference media must be an HTTP(S) URL or a data URL");
  return url.trim();
}

function generationRequest(req, model) {
  if (!meta.models.includes(model)) throw new Error("Unsupported Grok Video model: " + model);
  if (typeof req.prompt !== "string" || !req.prompt.trim()) throw new Error("prompt is required");
  // Keep the active xAI 1.0.1 generation duration defaults and bounds.
  const value = req.duration === undefined ? (req.seconds === undefined ? 8 : req.seconds) : req.duration;
  const duration = typeof value === "number" || typeof value === "string" ? Number(value) : NaN;
  if (!Number.isInteger(duration) || duration < 1 || duration > 15) throw new Error("duration must be an integer between 1 and 15 seconds");
  const resolution = req.resolution === undefined ? "480p" : req.resolution;
  const resolutions = model === "grok-imagine-video" ? ["480p", "720p"] : ["480p", "720p", "1080p"];
  if (!resolutions.includes(resolution)) throw new Error("Unsupported resolution for " + model);
  if (req.video || req.reference_videos || req.keyframes) throw new Error("This plugin supports video generation from images, not video editing or keyframes");
  const images = [];
  for (const name of ["image", "last_frame", "input_reference"]) {
    if (req[name] !== undefined && req[name] !== null) images.push(mediaUrl(req[name]));
  }
  for (const name of ["images", "reference_images"]) {
    if (req[name] !== undefined && !Array.isArray(req[name])) throw new Error(name + " must be an array");
    for (const image of req[name] || []) images.push(mediaUrl(image));
  }
  const body = { model, prompt: req.prompt, duration, resolution };
  if (images.length) body.images = Array.from(new Set(images));
  if (req.size !== undefined) {
    if (typeof req.size !== "string") throw new Error("size must be a string");
    body.size = req.size;
  }
  const source = req.metadata === undefined ? {} : req.metadata;
  if (!source || typeof source !== "object" || Array.isArray(source)) throw new Error("metadata must be an object");
  const metadata = {};
  // Do not pass arbitrary metadata: it could override validated billable fields.
  for (const key of Object.keys(source)) {
    if (!["aspect_ratio", "generate_audio", "watermark", "reference_audios"].includes(key)) throw new Error("Unsupported metadata field: " + key);
  }
  for (const key of ["generate_audio", "watermark"]) {
    const value = req[key] === undefined ? source[key] : req[key];
    if (value !== undefined) {
      if (typeof value !== "boolean") throw new Error(key + " must be a boolean");
      metadata[key] = value;
    }
  }
  const ratio = req.aspect_ratio === undefined ? source.aspect_ratio : req.aspect_ratio;
  if (ratio !== undefined) {
    if (typeof ratio !== "string") throw new Error("aspect_ratio must be a string");
    metadata.aspect_ratio = ratio;
  }
  const audios = req.reference_audios === undefined ? source.reference_audios : req.reference_audios;
  if (audios !== undefined) {
    if (!Array.isArray(audios)) throw new Error("reference_audios must be an array");
    metadata.reference_audios = audios.map(mediaUrl);
  }
  if (Object.keys(metadata).length) body.metadata = metadata;
  return body;
}

export function buildSubmitRequest(ctx) {
  return {
    url: ctx.baseUrl.replace(/\/+$/, "").replace(/\/v1$/, "") + "/v1/video/generations",
    method: "POST",
    headers: { Authorization: "Bearer " + ctx.apiKey, "Content-Type": "application/json" },
    body: generationRequest(ctx.requestBody || {}, ctx.upstreamModel || ctx.model),
  };
}

export function parseSubmitResponse(_ctx, resp) {
  const body = resp.body || {};
  const taskId = body.task_id || body.id;
  if (typeof taskId !== "string" || !taskId.trim()) throw new Error("Grok Video did not return a task_id or id");
  return { taskId: taskId.trim(), taskData: body };
}

export function extractUsage(ctx) {
  const body = generationRequest(ctx.requestBody || {}, ctx.upstreamModel || ctx.model);
  if (ctx.usagePurpose === "billing_ratios") return { seconds: body.duration };
  return { seconds: body.duration, resolution: body.resolution, input_images: (body.images || []).length };
}

export function buildQueryRequest(ctx) {
  return {
    url: ctx.baseUrl.replace(/\/+$/, "").replace(/\/v1$/, "") + "/v1/video/generations/" + encodeURIComponent(ctx.taskId),
    method: "GET",
    headers: { Authorization: "Bearer " + ctx.apiKey },
  };
}

export function parseTaskResult(_ctx, body) {
  const data = body || {};
  const status = { queued: "QUEUED", in_progress: "IN_PROGRESS", completed: "SUCCESS", failed: "FAILURE" }[data.status];
  if (!status) return { status: "UNKNOWN", reason: "Unrecognized Grok Video status: " + String(data.status || "") };
  if (status === "SUCCESS" && !videoUrl(data)) throw new Error("Grok Video completed without a video URL");
  const result = { status };
  if (status === "FAILURE") result.reason = data.error && data.error.message || "Grok Video generation failed";
  const progress = Number(data.progress);
  if (Number.isFinite(progress) && progress >= 0 && progress <= 100) result.progress = progress + "%";
  return result;
}

export function extractUsageOnComplete(task, _result, body) {
  if (!body || body.status !== "completed") return {};
  const seconds = typeof body.seconds === "number" || typeof body.seconds === "string" ? Number(body.seconds) : NaN;
  // The upstream reports output seconds. Invalid facts retain the reserved quantity.
  return Number.isInteger(seconds) && seconds >= 1 && seconds <= 15 ? { seconds } : {};
}

function videoUrl(data) {
  const url = data && data.metadata && data.metadata.url;
  return typeof url === "string" && /^https?:\/\//i.test(url) ? url : "";
}

export function listArtifacts(task) {
  return task.status === "SUCCESS" && videoUrl(task.data) ? [{ key: "video", type: "video", mimeType: "video/mp4" }] : [];
}

export function buildContentRequest(ctx) {
  const url = videoUrl(ctx.data);
  if (ctx.artifactKey !== "video" || !url) throw new Error("artifact_not_found");
  return { url, method: ctx.clientRequest.method, credentialless: true };
}

export const protocols = {
  openai_video: {
    decodeRequest: function (ctx) {
      if (!ctx.body || ctx.body.kind !== "json") throw new Error("Send reference URLs in a JSON request");
      const req = ctx.body.value;
      if (!req || typeof req !== "object" || Array.isArray(req)) throw new Error("JSON object required");
      const body = generationRequest(req, ctx.upstreamModel || ctx.model);
      return { kind: "submit", model: ctx.model, action: body.images && body.images.length ? "image_to_video" : "text_to_video", requestBody: body };
    },
    render: function (_ctx, task) {
      const output = Object.assign({}, task.data || {});
      const url = videoUrl(task.data);
      if (url) output.url = url;
      return output;
    },
  },
};
