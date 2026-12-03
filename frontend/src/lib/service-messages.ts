// Translate application-owned values only at display time. Saved events and model output stay intact.
const serviceLabels = new Map<string, string>([
  ["ok", "成功"], ["complete", "已完成"], ["completed", "已完成"],
  ["running", "运行中"], ["generating", "正在生成"], ["cancelled", "已取消"],
  ["pending", "等待中"], ["missing", "缺失"], ["error", "出错"], ["failed", "失败"],
  ["create", "创建"], ["update", "更新"], ["desktop", "桌面端"], ["mobile", "移动端"],
  ["eval", "评测"], ["websocket", "工作台"], ["match_input_image", "与输入图一致"],
  ["create_file", "创建文件"], ["edit_file", "编辑文件"], ["generate_images", "生成图片"],
  ["remove_backgrounds", "移除背景"], ["edit_images", "编辑图片"], ["retrieve_option", "读取方案"],
  ["save_assets", "保存素材"], ["extract_assets", "提取素材"], ["screenshot_preview", "截取预览图"],
]);

export function serviceLabel(value: string): string {
  return serviceLabels.get(value) ?? value;
}

// Match messages supplied by the service. Unknown provider text belongs in diagnostics.
const knownErrors: ReadonlyArray<readonly [RegExp, string]> = [
  [/No OpenAI, Anthropic, or Gemini API key found/i, "请在设置中填写模型 API 密钥，或在 backend/.env 中配置 OPENAI_API_KEY、ANTHROPIC_API_KEY 或 GEMINI_API_KEY，再重启后端。"],
  [/Incorrect OpenAI key/i, "OpenAI API 密钥无效，请在设置中检查密钥，或在 OpenAI 控制台创建新密钥。"],
  [/an OpenAI key with GPT vision access/i, "请确认 OpenAI API 密钥可以访问支持图像输入的模型。"],
  [/exceeded your current quota/i, "模型服务额度已用完，请检查套餐和账单。"],
  [/video mode requires a Gemini API key/i, "录屏生成需要 Gemini API 密钥，请在设置中填写或配置 GEMINI_API_KEY。"],
  [/missing (?:image generation|Replicate) API key/i, "缺少图片服务密钥，请检查 Replicate 配置。"],
  [/^Invalid generated code config:/, "所选技术栈无效，请重新选择。"],
  [/^Invalid input mode:/, "输入方式无效，请重新选择。"],
  [/^Invalid generation type:/, "生成请求类型无效，请重新发起请求。"],
  [/Error assembling prompt/i, "整理生成指令失败。如需帮助，请联系 support@getwhimsyworks.com。"],
  [/^Invalid (left|right) payload:/, "输入数据格式不符合要求，请检查请求结构和 JSON 语法。"],
  [/^Eval set not found:/, "找不到评测集，请重新选择。"],
  [/^Eval set .+ has no images$/, "评测集没有图片，请先添加输入图片。"],
  [/^Active session .+ is pinned to set /, "当前会话绑定了其他评测集，请为所选评测集创建新会话。"],
  [/^Invalid JSON tool arguments$/, "工具参数的 JSON 格式无效。"],
  [/^Image generation disabled$/, "图片生成已关闭，请在设置中启用。"],
  [/^No file to edit$/, "没有可编辑的文件。"],
  [/^Missing Gemini API key$/, "提取素材需要 Gemini API 密钥，请检查 GEMINI_API_KEY。"],
  [/^No input images$/, "没有可提取素材的输入图片。"],
  [/^Asset extraction failed/, "素材提取失败，请查看诊断详情。"],
  [/^Option index out of range$|^Invalid option_number$/, "方案编号无效，请选择已有方案。"],
  [/^Option code unavailable$/, "所选方案的代码不可用。"],
];

export function serviceErrorMessage(raw: unknown, fallback: string): string {
  const message = raw instanceof Error ? raw.message : raw;
  if (typeof message !== "string") return fallback;
  const invalidJson = /^Invalid (left|right) JSON:.*\(line (\d+), column (\d+)\)/.exec(message);
  if (invalidJson) {
    const side = invalidJson[1] === "left" ? "左" : "右";
    return `${side}侧 JSON 格式有误，请检查第 ${invalidJson[2]} 行第 ${invalidJson[3]} 列。`;
  }
  const match = knownErrors.find(([pattern]) => pattern.test(message));
  if (!match) return fallback;
  return message.includes("purchase code generation credits")
    ? match[1] + "你也可以在本站购买生成额度。"
    : match[1];
}
