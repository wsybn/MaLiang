import { serviceErrorMessage, serviceLabel } from "./service-messages";

describe("service messages", () => {
  it("retains actionable configuration details for a missing key", () => {
    const message = serviceErrorMessage(
      "No OpenAI, Anthropic, or Gemini API key found. Please add the environment variable ...",
      "生成失败。",
    );
    expect(message).toContain("设置");
    expect(message).toContain("GEMINI_API_KEY");
    expect(message).toContain("重启后端");
  });

  it("reports the side and position of invalid JSON without translating the input", () => {
    const raw = "Invalid right JSON: Expecting value (line 2, column 5)";
    expect(serviceErrorMessage(raw, "输入对比失败。")).toBe("右侧 JSON 格式有误，请检查第 2 行第 5 列。");
  });

  it("uses the operation-specific Chinese message for an unknown provider error", () => {
    const raw = new Error("Upstream rejected request abc-123");
    expect(serviceErrorMessage(raw, "评测请求失败。")).toBe("评测请求失败。");
    expect(raw.message).toBe("Upstream rejected request abc-123");
  });

  it("renders known historical statuses and leaves unknown technical identifiers intact", () => {
    expect(serviceLabel("completed")).toBe("已完成");
    expect(serviceLabel("custom_tool_v2")).toBe("custom_tool_v2");
  });
});
