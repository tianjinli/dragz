import { afterEach, describe, expect, it } from "vitest";
import i18n from "@/i18n";
import { allFieldPlaceholder } from "./placeholders";

afterEach(async () => {
  await i18n.changeLanguage("zh-CN");
});

describe("allFieldPlaceholder", () => {
  it("prefixes the field label with 全部", async () => {
    await i18n.changeLanguage("zh-CN");
    expect(allFieldPlaceholder("状态")).toBe("全部状态");
    expect(allFieldPlaceholder("类型")).toBe("全部类型");
  });

  it("uses All {name} in English", async () => {
    await i18n.changeLanguage("en-US");
    expect(allFieldPlaceholder("Status")).toBe("All Status");
  });
});
