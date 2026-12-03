import { VariantStatus } from "../commits/types";
import {
  formatCompletedGenerationDuration,
  formatDurationBetween,
  formatDurationMs,
} from "./generation-time";

describe("generation time formatting", () => {
  test("uses the concise formatting shared by live and completed timers", () => {
    expect(formatDurationMs(0)).toBe("1秒");
    expect(formatDurationMs(8_000)).toBe("8秒");
    expect(formatDurationMs(115_000)).toBe("1分55秒");
    expect(formatDurationMs(3_660_000)).toBe("1小时1分");
  });

  test("formats elapsed wall-clock time only when both timestamps exist", () => {
    expect(formatDurationBetween(1_000, 116_000)).toBe("1分55秒");
    expect(formatDurationBetween(undefined, 116_000)).toBe("");
    expect(formatDurationBetween(1_000, undefined)).toBe("");
  });

  test.each<VariantStatus>(["complete", "error", "cancelled"])(
    "shows a stable completed duration for %s variants",
    (status) => {
      expect(
        formatCompletedGenerationDuration(status, 1_000, 116_000)
      ).toBe("1分55秒");
    }
  );

  test("does not turn a live generation into a completed duration", () => {
    expect(
      formatCompletedGenerationDuration("generating", 1_000, 116_000)
    ).toBe("");
  });
});
