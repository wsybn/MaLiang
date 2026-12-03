import * as fs from "fs";
import * as path from "path";
import { tmpdir } from "os";
import puppeteer, { Browser, BrowserContext, ElementHandle, Page } from "puppeteer";
import { Stack } from "../lib/stacks";
import { CodeGenerationModel } from "../lib/models";

declare global {
  interface Window {
    __qaGenerationError?: string;
    __qaDownloads: Array<string | null>;
    __qaFormSubmits: Array<string | null>;
    __qaClipboardCalls: string[];
    __qaCopiedText: string[];
  }
}

const RUN_E2E = process.env.RUN_E2E === "true";
const describeE2E = RUN_E2E ? describe : describe.skip;
const QA_BASE_URL = process.env.QA_BASE_URL ?? "http://localhost:5173";
const QA_DEV_URL = process.env.QA_DEV_URL ?? "http://localhost:5173";
const DEFAULT_BACKEND_URL = "http://127.0.0.1:7001";

const TESTS_ROOT_PATH =
  process.env.TEST_ROOT_PATH ?? path.resolve(process.cwd(), "src/tests");

// Fixtures
const FIXTURES_PATH = path.join(TESTS_ROOT_PATH, "fixtures");
const SIMPLE_SCREENSHOT = path.join(FIXTURES_PATH, "simple_button.png");
const SCREENSHOT_WITH_IMAGES = path.join(
  FIXTURES_PATH,
  "simple_ui_with_image.png"
);
const SIMPLE_HTML = path.join(FIXTURES_PATH, "simple_page.html");
const ENGLISH_BUTTON_HTML = '<!doctype html><html lang="en"><body><button>Buy now</button></body></html>';

// Results
const RESULTS_DIR = path.join(TESTS_ROOT_PATH, "results");

const defaultStacks = [Stack.HTML_TAILWIND];
const stacks = process.env.QA_STACKS
  ? process.env.QA_STACKS.split(",").map((stack) => stack.trim() as Stack)
  : defaultStacks;

const defaultModels = [CodeGenerationModel.GEMINI_3_FLASH_PREVIEW_MINIMAL];
const models = process.env.QA_MODELS
  ? process.env.QA_MODELS.split(",").map((model) => model.trim())
  : defaultModels;

describeE2E("qa e2e flows", () => {
  let browser: Browser;
  let page: Page;
  let failExport = false;

  const IS_HEADLESS = process.env.HEADLESS !== "false";

  beforeAll(async () => {
    fs.mkdirSync(RESULTS_DIR, { recursive: true });
    browser = await puppeteer.launch({
      headless: IS_HEADLESS,
      args: ["--lang=en-US", "--accept-lang=en-US"],
    });
    page = await browser.newPage();

    await installMockWebSocket(page);
    await installDomTestHooks(page);
    await setupRequestInterception(page, SCREENSHOT_WITH_IMAGES, () => failExport);

    await page.goto(QA_BASE_URL, { waitUntil: "networkidle0" });

    // Set screen size
    await page.setViewport({ width: 1280, height: 1024 });
  });

  afterAll(async () => {
    await browser.close();
  });

  // Create tests (every stack)
  models.forEach((model) => {
    stacks.forEach((stack) => {
      it(
        `create from screenshot: ${model} & ${stack}`,
        async () => {
          const app = new App(
            page,
            stack,
            model,
            `create_screenshot_${model}_${stack}`
          );
          await app.init();
          await app.uploadImage(SCREENSHOT_WITH_IMAGES);
          await app.resetTestHooks();
        },
        60 * 1000
      );

      it(
        `create from URL: ${model} & ${stack}`,
        async () => {
          const app = new App(
            page,
            stack,
            model,
            `create_url_${model}_${stack}`
          );
          await app.init();
          await app.generateFromUrl("https://example.com");
          await app.resetTestHooks();
        },
        60 * 1000
      );
    });
  });

  // Update tests - for every model (HTML Tailwind only)
  models.forEach((model) => {
    it(
      `update flow: ${model}`,
      async () => {
        const app = new App(
          page,
          Stack.HTML_TAILWIND,
          model,
          `update_${model}`
        );
        await app.init();

        await app.uploadImage(SIMPLE_SCREENSHOT);
        await app.regenerate();
        await app.edit("make the text underline", "v2");
        await app.edit("make the text italic", "v3");
        await app.clickVersion("v2");
        await app.edit("make the text yellow", "v4");
        await app.resetTestHooks();
      },
      90 * 1000
    );
  });

  // Start from code tests - for every model
  models.forEach((model) => {
    it(
      `start from code: ${model}`,
      async () => {
        const app = new App(
          page,
          Stack.HTML_TAILWIND,
          model,
          `start_from_code_${model}`
        );
        await app.init();
        await app.importFromCode(fs.readFileSync(SIMPLE_HTML, "utf8"));
        await app.edit("make the text underline", "v2");
        await app.edit("make the text italic", "v3");
        await app.clickVersion("v2");
        await app.edit("make the text yellow", "v4");
        await app.resetTestHooks();
      },
      90 * 1000
    );
  });

  // Start from text tests - for every model
  models.forEach((model) => {
    it(
      `start from text: ${model}`,
      async () => {
        const app = new App(
          page,
          Stack.HTML_TAILWIND,
          model,
          `start_from_text_${model}`
        );
        await app.init();
        await app.generateFromText("a simple button that says howdy");
        await app.edit("make the text underline", "v2");
        await app.edit("make the text italic", "v3");
        await app.clickVersion("v2");
        await app.edit("make the text yellow", "v4");
        await app.resetTestHooks();
      },
      90 * 1000
    );
  });

  it("shows four Chinese accessible names when the mobile tab labels are hidden", async () => {
    await page.reload({ waitUntil: "networkidle0" });
    await page.setViewport({ width: 390, height: 844 });
    try {
      expect(await page.evaluate(() => document.documentElement.lang)).toBe("zh-CN");
      for (const label of ["上传", "网址", "文本", "导入"]) {
        const tab = await page.waitForSelector(`[role="tab"][aria-label="${label}"]`, { visible: true });
        await tab?.click();
        expect(await tab?.evaluate((element) => element.getAttribute("aria-selected"))).toBe("true");
      }
    } finally {
      await page.setViewport({ width: 1280, height: 1024 });
    }
  });

  it.each([
    ["No OpenAI, Anthropic, or Gemini API key found.", "请在设置中填写模型 API 密钥"],
    ["Upstream rejected request abc-123", "生成未完成"],
  ])("shows a Chinese explanation and the original diagnostic for %s", async (raw, explanation) => {
    await page.reload({ waitUntil: "networkidle0" });
    await page.evaluate((value) => { window.__qaGenerationError = value; }, raw);
    await page.click('[data-testid="tab-text"]');
    await page.type('[data-testid="text-input"]', "一个按钮");
    await page.click('[data-testid="text-generate"]');
    await page.waitForFunction((text) => document.body.innerText.includes(text), {}, explanation);
    await page.click('[aria-label="查看生成错误的诊断详情"]');
    await page.waitForFunction((value) => document.body.innerText.includes(value), {}, raw);
  });

  it("keeps imported English HTML in the preview, editor and downloaded fallback file", async () => {
    const app = new App(page, Stack.HTML_TAILWIND, defaultModels[0], "zh_import");
    const code = ENGLISH_BUTTON_HTML;
    await app.init();
    await app.importFromCode(code);
    await page.waitForFunction(() =>
      document.querySelector<HTMLIFrameElement>('iframe[title="预览"]')?.contentDocument?.querySelector("button")?.textContent === "Buy now"
    );
    await page.click('[data-testid="tab-code"]');
    expect(await page.$eval('.cm-content', (element) => element.textContent)).toBe(code);

    await page.waitForSelector('aria/复制代码[role="button"]');
    await recordCopiedText(page);
    for (const key of ["Enter", "Space"] as const) {
      await page.focus('[data-testid="open-codepen"]');
      await page.keyboard.down("Shift");
      await page.keyboard.press("Tab");
      await page.keyboard.up("Shift");
      expect(await page.evaluate(() => document.activeElement?.getAttribute("data-testid"))).toBe("copy-code");
      await page.keyboard.press(key);
    }
    expect(await page.evaluate(() => window.__qaCopiedText)).toEqual([code, code]);

    const directory = await fs.promises.mkdtemp(path.join(tmpdir(), "stc-qa-"));
    const client = await browser.target().createCDPSession();
    try {
      failExport = true;
      await client.send("Browser.setDownloadBehavior", { behavior: "allow", downloadPath: directory, eventsEnabled: true });
      const downloaded = new Promise<void>((resolve, reject) => {
        const timeout = setTimeout(() => reject(new Error("下载未完成")), 10000);
        client.on("Browser.downloadProgress", ({ state }) => {
          if (state === "inProgress") return;
          clearTimeout(timeout);
          if (state === "completed") resolve();
          else reject(new Error("下载已取消"));
        });
      });
      await Promise.all([downloaded, page.click('[data-testid="download-code"]')]);
      expect(await fs.promises.readFile(path.join(directory, "index.html"), "utf8")).toBe(code);
    } finally {
      failExport = false;
      await client.send("Browser.setDownloadBehavior", { behavior: "default" });
      await client.detach();
      await fs.promises.rm(directory, { recursive: true, force: true });
    }
  });

  describe("默认开发配置的评测代理", () => {
    let ui: Page;

    beforeAll(async () => { ui = await browser.newPage(); });
    afterAll(async () => { await ui?.close(); });

    async function openEvalPage(route: string, endpoint: string) {
      const apiUrl = new URL(endpoint, QA_DEV_URL).href;
      const [fromPage, direct] = await Promise.all([
        ui.waitForResponse((response) =>
          response.url() === apiUrl && response.request().resourceType() === "fetch"
        ),
        fetch(new URL(endpoint, DEFAULT_BACKEND_URL)),
        ui.goto(new URL(route, QA_DEV_URL).href, { waitUntil: "domcontentloaded" }),
      ]);
      expect(fromPage.status()).toBe(200);
      expect(direct.status).toBe(200);
      expect(fromPage.headers()["content-type"]).toContain("application/json");
      const data = await fromPage.json();
      expect(data).toEqual(await direct.json());
      return data;
    }

    it("运行评测显示真实后端提供的模型", async () => {
      const { models, stacks }: { models: string[]; stacks: string[] } =
        await openEvalPage("/evals/run", "/models");
      expect(models).toEqual(expect.arrayContaining([expect.any(String)]));
      expect(stacks).toEqual(expect.arrayContaining([expect.any(String)]));
      await ui.waitForFunction((name: string) =>
        Array.from(document.querySelectorAll("span[title]")).some((el) => el.textContent === name),
        {}, models[0]
      );
    });

    it("提示词报告显示真实列表或空状态", async () => {
      const { reports } = await openEvalPage("/evals/prompt-reports", "/prompt-reports");
      expect(Array.isArray(reports)).toBe(true);
      const expected = reports.length ? `${reports.length} 轮对话` : "暂无报告。";
      await ui.waitForFunction((text) => document.body.innerText.includes(text), {}, expected);
    });

    it("评测会话显示真实列表或空状态", async () => {
      const { sessions }: { sessions: { name: string }[] } =
        await openEvalPage("/evals/sessions", "/eval-sessions");
      expect(Array.isArray(sessions)).toBe(true);
      const expected = sessions.length ? sessions[0].name : "暂无会话。";
      await ui.waitForFunction((text) => document.body.innerText.includes(text), {}, expected);
    });

    it("带查询串的接口仍可转发，名称相近的路径继续由前端处理", async () => {
      const endpoint = "/models?source=qa";
      const [proxied, direct, front] = await Promise.all([
        fetch(new URL(endpoint, QA_DEV_URL)),
        fetch(new URL(endpoint, DEFAULT_BACKEND_URL)),
        fetch(new URL("/models-extra", QA_DEV_URL)),
      ]);
      expect(proxied.status).toBe(200);
      expect(direct.status).toBe(200);
      expect(await proxied.json()).toEqual(await direct.json());
      expect(front.headers.get("content-type")).toContain("text/html");
    });

    it("转发报告详情的文件名查询参数", async () => {
      // 刻意传入无效文件名，FastAPI 能区分参数无效（400）和缺少参数（422）。
      const endpoint = "/prompt-reports/content?filename=invalid";
      const [proxied, direct] = await Promise.all([
        fetch(new URL(endpoint, QA_DEV_URL)), fetch(new URL(endpoint, DEFAULT_BACKEND_URL)),
      ]);
      expect(direct.status).toBe(400);
      expect(proxied.status).toBe(direct.status);
      expect(await proxied.json()).toEqual(await direct.json());
    });

    it("转发输入对比 POST 的方法与请求体", async () => {
      const init = {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ left_json: "[1,2]", right_json: "[1,3]" }),
      };
      const [proxied, direct] = await Promise.all([
        fetch(new URL("/openai-input-compare", QA_DEV_URL), init),
        fetch(new URL("/openai-input-compare", DEFAULT_BACKEND_URL), init),
      ]);
      expect(proxied.status).toBe(200);
      expect(direct.status).toBe(200);
      const data = await proxied.json();
      expect(data).toEqual(await direct.json());
      expect(data).toMatchObject({ common_prefix_items: 1, difference: { item_index: 1 } });
    });
  });

  describe("中文界面回归", () => {
    type ApiReply = { body: unknown; status?: number; waitFor?: Promise<void> };
    let context: BrowserContext;
    let ui: Page;
    let replies: Map<string, ApiReply | (() => ApiReply)>;
    let pageErrors: string[];

    beforeEach(async () => {
      context = await browser.createBrowserContext();
      ui = await context.newPage();
      pageErrors = [];
      ui.on("pageerror", (error) => pageErrors.push(error.message));
      replies = new Map<string, ApiReply | (() => ApiReply)>([
        ["/api/design-systems", { body: [] }],
        ["/models", { body: { models: [], stacks: [] } }],
        ["/eval_input_files", { body: [] }],
        ["/output_folders", { body: [] }],
        ["/eval-sets", { body: [] }],
        ["/eval-sessions", { body: { sessions: [] } }],
        ["/eval-sessions/active", { body: null }],
        ["/prompt-reports", { body: { reports: [], total_size_bytes: 0, reports_directory: "" } }],
        ["/agent-runs", { body: { runs: [], total_size_bytes: 0, runs_directory: "" } }],
      ]);
      await ui.setRequestInterception(true);
      ui.on("request", async (request) => {
        const match = request.resourceType() === "fetch"
          ? replies.get(new URL(request.url()).pathname)
          : undefined;
        if (!match) return request.continue();
        const reply = typeof match === "function" ? match() : match;
        await reply.waitFor;
        return request.respond({
          status: reply.status ?? 200,
          contentType: "application/json",
          headers: { "Access-Control-Allow-Origin": "*" },
          body: JSON.stringify(reply.body),
        });
      });
    });

    afterEach(async () => {
      await context.close();
      expect(pageErrors).toEqual([]);
    });

    const open = (pathname: string) =>
      ui.goto(new URL(pathname, QA_BASE_URL).href, { waitUntil: "domcontentloaded" });
    const waitForText = (text: string) =>
      ui.waitForFunction((label) => document.body.innerText.includes(label), {}, text);
    function delayReply() {
      let sendReply: () => void;
      const waitFor = new Promise<void>((resolve) => { sendReply = resolve; });
      return { waitFor, release: () => sendReply() };
    }

    describe.each([390, 1280])("设计系统列表返回 500（%i 像素）", (width) => {
      let sendFailure: () => void;
      const noticeSelector = '[data-rht-toaster] [role="status"]';

      beforeEach(async () => {
        // 在目标标签就绪后返回 500，使真实点击发生在通知的显示期间。
        replies.set("/api/design-systems", {
          status: 500,
          body: { detail: "Design systems unavailable" },
          waitFor: new Promise<void>((resolve) => { sendFailure = resolve; }),
        });
        await ui.setViewport({ width, height: 1024 });
        await installMockWebSocket(ui);
        await open("/");
        await ui.waitForSelector('[data-testid="tab-upload"]', { visible: true });
      });

      afterEach(() => { sendFailure(); });

      async function clickTabDuringError(selector: string) {
        await ui.waitForSelector(selector, { visible: true });
        sendFailure();
        await ui.waitForFunction((selector) => {
          const notice = document.querySelector(selector);
          const card = notice?.parentElement;
          return notice?.textContent === "无法从后端加载设计系统。" && card &&
            getComputedStyle(card).opacity === "1" &&
            card.getAnimations().every((animation) => animation.playState === "finished");
        }, {}, noticeSelector);

        await ui.click(selector);
        expect(await ui.$eval(selector, (tab) => tab.getAttribute("aria-selected"))).toBe("true");
        const notice = await ui.$eval(noticeSelector, (element) => {
          const rect = element.getBoundingClientRect();
          const hit = document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2);
          return {
            text: element.textContent,
            lowerHalf: rect.top > innerHeight / 2,
            clickThrough: hit !== null && !hit.closest("[data-rht-toaster]"),
          };
        });
        expect(notice).toEqual({ text: "无法从后端加载设计系统。", lowerHalf: true, clickThrough: true });
      }

      it("通知可见时可点击网址并输入", async () => {
        await clickTabDuringError('[data-testid="tab-url"]');
        const url = "https://example.com";
        await ui.type('[data-testid="url-input"]', url);
        expect(await ui.$eval('input[data-testid="url-input"]', (input) => input.value)).toBe(url);
      });

      it.each(["导入", "文本生成"])("%s后可在通知可见时打开代码并复制原文", async (source) => {
        const app = new App(ui, Stack.HTML_TAILWIND, defaultModels[0], `design_system_error_${width}`);
        if (source === "导入") {
          await app.importFromCode(ENGLISH_BUTTON_HTML);
        } else {
          await app.generateFromText("Create a button");
        }
        await clickTabDuringError('[data-testid="tab-code"]');
        await ui.waitForSelector(".cm-content", { visible: true });
        const code = await ui.$eval(".cm-content", (editor) => editor.textContent);
        if (source === "导入") {
          expect(code).toBe(ENGLISH_BUTTON_HTML);
        } else {
          expect(code).toContain("<button>create</button>");
        }
        await recordCopiedText(ui);
        await ui.click('[data-testid="copy-code"]');
        expect(await ui.evaluate(() => window.__qaCopiedText)).toEqual([code]);
      });
    });

    const brand = { id: "qa-brand", name: "Brand A", content: "" };
    const selectedBrand = 'aria/设计系统：Brand A[role="combobox"]';
    const designSystemsApi = "/api/design-systems";
    const storedSelection = () => JSON.parse(localStorage.getItem("setting") ?? "{}").selectedDesignSystemId;

    async function selectBrand(origin = QA_BASE_URL) {
      replies.set(designSystemsApi, { body: [brand] });
      await ui.goto(new URL("/", origin).href, { waitUntil: "domcontentloaded" });
      await ui.waitForSelector('[data-testid="tab-text"]');
      await ui.click('[data-testid="tab-text"]');
      const addSelector = 'aria/添加设计系统[role="combobox"]';
      await ui.waitForSelector(addSelector);
      await ui.click(addSelector);
      const option = 'aria/Brand A[role="option"]';
      await ui.waitForSelector(option);
      await ui.click(option);
      await ui.waitForSelector(selectedBrand);
      expect(await ui.evaluate(storedSelection)).toBe(brand.id);
    }

    it.each([390, 1280])("在 %i 像素下按读屏名称选择设计系统", async (width) => {
      await ui.setViewport({ width, height: 900 });
      await selectBrand();
      await ui.click('[data-testid="tab-url"]');
      await ui.waitForSelector(selectedBrand);
    });

    it("列表加载中和返回 500 时保留原选择，恢复后刷新显示原名称", async () => {
      await selectBrand();
      const requestArrived = delayReply();
      const allowFailure = delayReply();
      replies.set(designSystemsApi, () => {
        requestArrived.release();
        return { status: 500, body: {}, waitFor: allowFailure.waitFor };
      });
      try {
        await Promise.all([
          requestArrived.waitFor,
          ui.reload({ waitUntil: "domcontentloaded" }),
        ]);
        await ui.waitForSelector('[data-testid="tab-text"]');
        expect(await ui.evaluate(storedSelection)).toBe(brand.id);
      } finally {
        allowFailure.release();
      }
      await waitForText("无法从后端加载设计系统。");
      await ui.waitForNetworkIdle();
      expect(await ui.evaluate(storedSelection)).toBe(brand.id);

      replies.set(designSystemsApi, { body: [brand] });
      await ui.reload({ waitUntil: "domcontentloaded" });
      await ui.waitForSelector('[data-testid="tab-text"]');
      await ui.click('[data-testid="tab-text"]');
      await ui.waitForSelector(selectedBrand);
      expect(await ui.evaluate(storedSelection)).toBe(brand.id);
    });

    it.each([
      { list: "空列表", systems: [] },
      { list: "仅含其他记录的列表", systems: [{ ...brand, id: "other" }] },
    ])("成功读取$list时清除失效的选中 ID", async ({ systems }) => {
      await selectBrand();
      replies.set(designSystemsApi, { body: systems });
      await ui.reload({ waitUntil: "networkidle0" });
      expect(await ui.evaluate(storedSelection)).toBeNull();
    });

    it("开发模式下较早的空列表晚于新请求的 500 返回时保留选择", async () => {
      await selectBrand(QA_DEV_URL);
      await ui.setCacheEnabled(false);
      const delayed = delayReply();
      let calls = 0;
      replies.set(designSystemsApi, () => ++calls === 1
        ? { body: [], waitFor: delayed.waitFor }
        : { status: 500, body: {} }
      );
      try {
        // StrictMode 在开发入口挂载时会发起两次读取。
        await ui.reload({ waitUntil: "domcontentloaded" });
        await waitForText("无法从后端加载设计系统。");
        const delivered = ui.waitForResponse((response) =>
          new URL(response.url()).pathname === designSystemsApi && response.status() === 200
        );
        delayed.release();
        const older = await delivered;
        expect(await older.json()).toEqual([]);
      } finally {
        delayed.release();
      }
      await ui.waitForNetworkIdle();
      expect(await ui.evaluate(storedSelection)).toBe(brand.id);
    });

    it.each([
      ["", "评测总览"],
      ["run", "运行评测"],
      ["best-of-n", "配置模型对比"],
      ["openai-input-compare", "OpenAI 输入对比"],
      ["agent-runs", "助手运行记录"],
      ["prompt-reports", "提示词报告"],
      ["sessions", "评测会话"],
      ["compare", "对比"],
    ])("直接打开并刷新评测页面 %s", async (route, heading) => {
      const failedAssets: string[] = [];
      ui.on("response", (response) => {
        if (
          response.status() >= 400 &&
          new URL(response.url()).origin === new URL(ui.url()).origin &&
          ["script", "stylesheet"].includes(response.request().resourceType())
        ) {
          failedAssets.push(response.url());
        }
      });
      const waitForHeading = () => ui.waitForFunction(
        (label) => Array.from(document.querySelectorAll("h1,h2"))
          .some((el) => el.textContent?.trim() === label),
        {}, heading
      );
      for (const origin of new Set([QA_BASE_URL, QA_DEV_URL])) {
        const url = new URL(route ? `/evals/${route}` : "/evals", origin);
        await ui.goto(url.href, { waitUntil: "domcontentloaded" });
        await waitForHeading();
        await ui.reload({ waitUntil: "domcontentloaded" });
        await waitForHeading();
      }
      expect(failedAssets).toEqual([]);
    });

    it.each([
      ["prompt-reports", "/prompt-reports", "加载提示词报告失败。"],
      ["agent-runs", "/agent-runs", "加载助手运行记录失败。"],
      ["sessions", "/eval-sessions", "加载评测会话失败，正在重试…"],
      ["compare", "/eval-sessions", "加载评测会话失败，正在重试…"],
      ["sessions", "/eval-sets", "加载评测集失败，正在重试…"],
    ])("%s 在 %s 返回 500 时显示错误并保留导航", async (route, endpoint, error) => {
      replies.set(endpoint, { status: 500, body: { detail: "Upstream unavailable" } });
      await open(`/evals/${route}`);
      await waitForText(error);
      await ui.click('a[href="/evals"]');
      await waitForText("评测总览");
    });

    it("运行列表失败时仍可通过深链读取指定记录", async () => {
      replies.set("/agent-runs", { status: 500, body: { detail: "upstream" } });
      replies.set("/agent-runs/qa-run", { body: {
        run: {
          run_id: "qa-run", variant_index: 0, model: "QA model", stack: "html_tailwind",
          generation_type: "create", status: "completed", created_at: "2026-11-25T00:00:00Z",
          total_cost_usd: null, num_llm_calls: 1, num_tool_calls: 0,
        },
        events: [],
      } });
      await open("/evals/agent-runs?run=qa-run");
      await waitForText("加载助手运行记录失败。");
      await waitForText("QA model");
      await ui.waitForSelector('a[href$="/agent-runs/qa-run/output"]');
    });

    it("对比深链选中指定会话并显示矩阵空状态", async () => {
      const target = { session_id: "target", name: "指定会话", eval_set: "qa", is_active: false };
      replies.set("/eval-sessions", { body: { sessions: [
        { ...target, session_id: "active", is_active: true }, target,
      ] } });
      replies.set("/eval-sessions/target/matrix", { body: {
        session: target, models: [], default_models: [], rows: [], cells: [], model_notes: {},
      } });
      await open("/evals/compare?session=target");
      await waitForText("所选模型暂无已完成的运行记录");
      expect(await ui.$eval("select", (el) => el.value)).toBe("target");
    });

    it("200 响应缺少有效报告数组时显示中文错误", async () => {
      replies.set("/prompt-reports", { body: { reports: {} } });
      await open("/evals/prompt-reports");
      await waitForText("加载提示词报告失败。");
    });

    it.each(["会话先返回", "评测集先返回"])("会话请求失败后独立重试：%s", async (order) => {
      let release: () => void = () => {};
      const gate = new Promise<void>((resolve) => { release = resolve; });
      const sessionsFirst = order === "会话先返回";
      replies.set("/eval-sets", {
        body: [{ name: "qa", display_name: "回归评测集", image_count: 1 }],
        waitFor: sessionsFirst ? gate : undefined,
      });
      replies.set("/eval-sessions", {
        body: { detail: "upstream" }, status: 500, waitFor: sessionsFirst ? undefined : gate,
      });
      const error = "加载评测会话失败，正在重试…";
      try {
        await open("/evals/sessions");
        await waitForText(sessionsFirst ? error : "回归评测集");
      } finally {
        release();
      }
      await waitForText("回归评测集");
      await waitForText(error);
      replies.set("/eval-sessions", { body: { sessions: [] } });
      await waitForText("暂无会话");
      expect(await ui.$eval("body", (el) => el.innerText)).not.toContain(error);
    });

    it("对比页收到成功空列表后结束加载", async () => {
      let release: () => void = () => {};
      const gate = new Promise<void>((resolve) => { release = resolve; });
      replies.set("/eval-sessions", { body: { sessions: [] }, waitFor: gate });
      try {
        await open("/evals/compare");
        await waitForText("正在加载…");
      } finally {
        release();
      }
      await waitForText("暂无可对比的评测会话");
      expect(await ui.$eval("body", (el) => el.innerText)).not.toContain("正在加载…");
    });

    for (const [mode, origin] of [
      ["当前工作台", QA_BASE_URL],
      ["开发", process.env.QA_HOSTED_DEV_URL],
      ["生产预览", process.env.QA_HOSTED_PREVIEW_URL],
    ] as const) {
      (origin ? it : it.skip)(`${mode}提供完整的中文服务条款`, async () => {
        if (!origin) throw new Error("缺少测试地址");
        const termsUrl = new URL("/legal/terms-of-service.html", origin).href;
        let terms = ui;
        if (mode === "当前工作台") {
          await ui.goto(termsUrl, { waitUntil: "domcontentloaded" });
        } else {
          await ui.goto(origin, { waitUntil: "domcontentloaded" });
          const link = '[role="alertdialog"] a[href="/legal/terms-of-service.html"]';
          await ui.waitForSelector(link);
          expect(await ui.$$eval('script[data-domain="screenshottocode.com"]', (tags) => tags.length)).toBe(1);
          const [target] = await Promise.all([
            context.waitForTarget((item) => item.url() === termsUrl),
            ui.click(link),
          ]);
          const popup = await target.page();
          if (!popup) throw new Error("条款链接未打开页面");
          terms = popup;
        }
        await terms.waitForSelector("main h2");
        expect(await terms.evaluate(() => navigator.language)).toBe("en-US");
        expect(await terms.title()).toBe("WhimsyWorks, Inc. 服务条款");
        expect(await terms.$eval("html", (el) => el.lang)).toBe("zh-CN");
        expect(await terms.$$eval("main h2", (sections) => sections.length)).toBe(11);
        expect(await terms.$('a[href="mailto:support@getwhimsyworks.com"]')).not.toBeNull();
      });
    }
  });

  // Buttons (Download Code, Copy Code, Open in Codepen)
  models.forEach((model) => {
    it(
      `code action buttons: ${model}`,
      async () => {
        const app = new App(
          page,
          Stack.HTML_TAILWIND,
          model,
          `code_buttons_${model}`
        );
        await app.init();
        await app.generateFromText("a simple button that says howdy");
        await app.assertCodeActions();
        await app.resetTestHooks();
      },
      60 * 1000
    );
  });
});

class App {
  private screenshotPathPrefix: string;
  private page: Page;
  private stack: Stack;
  private model: string;

  constructor(page: Page, stack: Stack, model: string, testId: string) {
    this.page = page;
    this.stack = stack;
    this.model = model;
    this.screenshotPathPrefix = `${RESULTS_DIR}/${testId}`;
  }

  async init() {
    await this.setupLocalStorage();
    await this.resetTestHooks();
  }

  async setupLocalStorage() {
    const setting = {
      openAiApiKey: "test-openai-key",
      openAiBaseURL: null,
      anthropicApiKey: "test-anthropic-key",
      screenshotOneApiKey: "test-screenshotone-key",
      isImageGenerationEnabled: true,
      editorTheme: "cobalt",
      generatedCodeConfig: this.stack,
      codeGenerationModel: this.model,
      isTermOfServiceAccepted: true,
      accessCode: null,
    };

    await this.page.evaluate((nextSetting) => {
      localStorage.setItem("setting", JSON.stringify(nextSetting));
    }, setting);

    await this.page.reload({ waitUntil: "networkidle0" });
  }

  async resetTestHooks() {
    await this.page.evaluate(() => {
      window.__qaDownloads = [];
      window.__qaFormSubmits = [];
      window.__qaClipboardCalls = [];
    });
  }

  async takeScreenshot(step: string) {
    await this.page.screenshot({
      path: `${this.screenshotPathPrefix}_${step}.png`,
    });
  }

  async waitUntilVersionIsReady(version: string) {
    await this.page.waitForSelector(`[data-testid="current-version"][data-version="${version.slice(1)}"]`);
    await this.page.waitForSelector('[data-testid="update-input"]', {
      timeout: 30000,
    });
  }

  async switchToTab(testId: string) {
    await this.page.click(`[data-testid="${testId}"]`);
  }

  async generateFromUrl(url: string) {
    await this.switchToTab("tab-url");
    await this.page.type('[data-testid="url-input"]', url);
    await this.takeScreenshot("typed_url");
    await this.page.click('[data-testid="url-capture"]');
    await this.waitUntilVersionIsReady("v1");
    await this.takeScreenshot("url_result");
  }

  async generateFromText(prompt: string) {
    await this.switchToTab("tab-text");
    await this.page.type('[data-testid="text-input"]', prompt);
    await this.takeScreenshot("typed_text");
    await this.page.click('[data-testid="text-generate"]');
    await this.waitUntilVersionIsReady("v1");
    await this.takeScreenshot("text_result");
  }

  async uploadImage(screenshotPath: string) {
    await this.switchToTab("tab-upload");
    const fileInput = (await this.page.$(
      '[data-testid="upload-input"]'
    )) as ElementHandle<HTMLInputElement>;
    if (!fileInput) {
      throw new Error("Upload input element not found");
    }
    await fileInput.uploadFile(screenshotPath);
    await this.page.waitForSelector('[data-testid="upload-generate"]');
    await this.takeScreenshot("image_uploaded");

    await this.page.click('[data-testid="upload-generate"]');
    await this.waitUntilVersionIsReady("v1");
    await this.takeScreenshot("image_results");
  }

  async importFromCode(code: string) {
    await this.switchToTab("tab-import");
    await this.page.type('[data-testid="import-input"]', code);
    await this.page.click('[data-testid="stack-select"]');
    await this.page.waitForSelector('[role="option"]', { timeout: 5000 });
    await this.page.evaluate(() => {
      const options = Array.from(
        document.querySelectorAll('[role="option"]')
      ) as HTMLElement[];
      const target = options.find((option) =>
        option.textContent?.includes("HTML + Tailwind")
      );
      target?.click();
    });
    await this.takeScreenshot("typed_code");
    await this.page.click('[data-testid="import-submit"]');
    await this.waitUntilVersionIsReady("v1");
  }

  async edit(edit: string, version: string) {
    await this.page.type('[data-testid="update-input"]', edit);
    await this.takeScreenshot(`typed_${version}`);
    await this.page.click(".update-btn");
    await this.waitUntilVersionIsReady(version);
    await this.takeScreenshot(`done_${version}`);
  }

  async clickVersion(version: string) {
    await this.page.click('[data-testid="current-version"]');
    await this.page.click(`[data-testid="history-version-${version.slice(1)}"]`);
    await this.page.click('[title="编辑器"]');
  }

  async regenerate() {
    await this.page.click(".regenerate-btn");
    await this.waitUntilVersionIsReady("v1");
    await this.takeScreenshot("regenerate_results");
  }

  async assertCodeActions() {
    await this.page.click('[data-testid="tab-code"]');
    await this.page.waitForSelector('[data-testid="copy-code"]', {
      timeout: 10000,
    });
    await this.page.click('[data-testid="copy-code"]');
    await this.page.click('[data-testid="open-codepen"]');
    await this.page.click('[data-testid="download-code"]');

    await this.page.waitForFunction(() => window.__qaDownloads.length > 0);
    const results = await this.page.evaluate(() => ({
      downloads: window.__qaDownloads,
      submits: window.__qaFormSubmits,
      clipboard: window.__qaClipboardCalls,
    }));

    expect(results.downloads).toContain("screenshot-to-code-export.zip");
    expect(results.submits).toContain("https://codepen.io/pen/define");
    expect(results.clipboard).toContain("copy");
  }
}

async function setupRequestInterception(
  page: Page,
  screenshotFixturePath: string,
  shouldFailExport: () => boolean
) {
  const screenshotBuffer = fs.readFileSync(screenshotFixturePath);
  const screenshotDataUrl = `data:image/png;base64,${screenshotBuffer.toString(
    "base64"
  )}`;

  await page.setRequestInterception(true);
  page.on("request", (request) => {
    const url = request.url();
    if (url.endsWith("/api/screenshot")) {
      request.respond({
        status: 200,
        contentType: "application/json",
        headers: {
          "Access-Control-Allow-Origin": "*",
          "Access-Control-Allow-Headers": "*",
        },
        body: JSON.stringify({ url: screenshotDataUrl }),
      });
      return;
    }
    if (url.endsWith("/api/export")) {
      if (shouldFailExport()) {
        void request.respond({ status: 503, body: "Export unavailable" });
        return;
      }
      request.respond({
        status: 200,
        contentType: "application/zip",
        headers: {
          "Access-Control-Allow-Origin": "*",
          "Access-Control-Allow-Headers": "*",
          "Content-Disposition":
            'attachment; filename="screenshot-to-code-export.zip"',
        },
        body: "mock export",
      });
      return;
    }
    request.continue();
  });
}

async function recordCopiedText(page: Page) {
  await page.evaluate(() => {
    window.__qaCopiedText = [];
    document.addEventListener("copy", (event) => {
      window.__qaCopiedText.push(document.getSelection()?.toString() ?? "");
      event.preventDefault();
    }, true);
  });
}

async function installDomTestHooks(page: Page) {
  await page.evaluateOnNewDocument(() => {
    window.__qaDownloads = [];
    window.__qaFormSubmits = [];
    window.__qaClipboardCalls = [];

    const originalAnchorClick = HTMLAnchorElement.prototype.click;
    HTMLAnchorElement.prototype.click = function (...args) {
      window.__qaDownloads.push(this.getAttribute("download"));
      return originalAnchorClick.apply(this, args);
    };

    HTMLFormElement.prototype.submit = function () {
      window.__qaFormSubmits.push(this.getAttribute("action"));
    };

    const originalExecCommand = document.execCommand?.bind(document);
    document.execCommand = (command) => {
      window.__qaClipboardCalls.push(command);
      if (!originalExecCommand) {
        return true;
      }
      return originalExecCommand(command);
    };
  });
}

async function installMockWebSocket(page: Page) {
  await page.evaluateOnNewDocument(() => {
    class MockWebSocket {
      static CONNECTING = 0;
      static OPEN = 1;
      static CLOSING = 2;
      static CLOSED = 3;

      readyState = MockWebSocket.CONNECTING;
      url: string;
      listeners: Record<string, Array<(event: unknown) => void>> = {};

      constructor(url: string) {
        this.url = url;
        window.setTimeout(() => {
          this.readyState = MockWebSocket.OPEN;
          this.emit("open", {});
        }, 10);
      }

      addEventListener(type: string, listener: (event: unknown) => void) {
        if (!this.listeners[type]) {
          this.listeners[type] = [];
        }
        this.listeners[type].push(listener);
      }

      removeEventListener(type: string, listener: (event: unknown) => void) {
        if (!this.listeners[type]) return;
        this.listeners[type] = this.listeners[type].filter(
          (existing) => existing !== listener
        );
      }

      send(data: string) {
        const params = JSON.parse(data);
        if (window.__qaGenerationError) {
          this.emit("message", { data: JSON.stringify({ type: "error", value: window.__qaGenerationError }) });
          this.close(4332, "");
          return;
        }
        const code = [
          "<!doctype html>",
          "<html>",
          "<head><title>QA</title></head>",
          "<body>",
          `<button>${params.generationType ?? "create"}</button>`,
          "</body>",
          "</html>",
        ].join("");

        const events = [
          { type: "variantCount", value: "1", variantIndex: 0 },
          { type: "status", value: "Generating", variantIndex: 0 },
          { type: "setCode", value: code, variantIndex: 0 },
          { type: "variantComplete", value: "", variantIndex: 0 },
        ];

        events.forEach((payload, index) => {
          window.setTimeout(() => {
            this.emit("message", { data: JSON.stringify(payload) });
          }, 20 * (index + 1));
        });

        window.setTimeout(() => {
          this.close(1000, "OK");
        }, 120);
      }

      close(code = 1000, reason = "") {
        this.readyState = MockWebSocket.CLOSED;
        this.emit("close", { code, reason });
      }

      emit(type: string, event: unknown) {
        (this.listeners[type] || []).forEach((listener) => {
          listener(event);
        });
      }
    }

    window.WebSocket = new Proxy(window.WebSocket, {
      construct(target, args: ConstructorParameters<typeof WebSocket>, newTarget) {
        const url = new URL(args[0], document.baseURI);
        if (url.pathname.endsWith("/generate-code")) {
          return new MockWebSocket(url.href);
        }
        return Reflect.construct(target, args, newTarget);
      },
    });
  });
}
