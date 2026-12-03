import { execFileSync, spawn, type ChildProcess } from "node:child_process";
import { once } from "node:events";
import { existsSync, mkdtempSync, readFileSync, rmSync } from "node:fs";
import { createServer, type Server } from "node:http";
import { tmpdir } from "node:os";
import * as path from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import puppeteer, { type Browser } from "puppeteer";

const suite = process.env.RUN_GO_E2E === "true" ? describe : describe.skip;
const loopback = "127.0.0.1";

async function listen(server: Server) {
  server.listen(0, loopback);
  await once(server, "listening");
  const address = server.address();
  if (!address || typeof address === "string") throw Error("Missing test port");
  return address.port;
}

async function waitFor(check: () => boolean | Promise<boolean>, description: string) {
  const end = Date.now() + 40_000;
  do {
    if (await check()) return;
    await delay(100);
  } while (Date.now() < end);
  throw Error("Timed out waiting for " + description);
}

suite("screenshot generation with the Go server", () => {
  it("uploads a screenshot, edits the selected page and downloads its ZIP", async () => {
    const dir = mkdtempSync(path.join(tmpdir(), "stc-go-e2e-"));
    const backend = path.resolve("../backend");
    const fixture = path.resolve("src/tests/fixtures/simple_button.png");
    const png = readFileSync(fixture);
    const requests: {edit: boolean; followup: boolean}[] = [];
    const upstream = createServer(async (req, res) => {
      if (req.url !== "/v1/responses" || req.headers.authorization !== "Bearer replay-key") {
        res.writeHead(403).end(); return;
      }
      const chunks: Buffer[] = [];
      for await (const chunk of req) chunks.push(Buffer.from(chunk));
      const input = JSON.parse(Buffer.concat(chunks).toString()).input as { type?: string }[];
      const edit = JSON.stringify(input).includes("EDIT_REPLAY_BADGE");
      const followup = input.some(item => item.type === "function_call_output");
      requests.push({edit, followup});
      res.writeHead(200, {"Content-Type":"text/event-stream"});
      const event = (value: object) => res.write("data: " + JSON.stringify(value) + "\n\n");
      if (!followup) {
        const html = '<!DOCTYPE html><html><body><h1>' + (edit ? "Revised" : "Created") +
          '</h1><img src="data:image/png;base64,' + png.toString("base64") + '"></body></html>';
        const item = { type:"function_call", id:"item1", call_id:"call1", name:"create_file",
          arguments:JSON.stringify({path:"index.html",content:html}) };
        event({type:"response.output_item.added", output_index:0, item});
        event({type:"response.output_item.done", output_index:0, item});
      } else {
        event({type:"response.output_text.delta",delta:"Done"});
      }
      event({type:"response.completed",response:{usage:{input_tokens:10,output_tokens:10,total_tokens:20}}});
      res.end();
    });
    let browser: Browser | undefined;
    const children: ChildProcess[] = [];
    try {
      const modelPort = await listen(upstream);
      const binary = path.join(dir, "backend" + (process.platform === "win32" ? ".exe" : ""));
      execFileSync("go", ["build","-o",binary,"./cmd/server"], {cwd:backend});
      const server = spawn(binary, ["--port","0"], {cwd:dir, env:{
        PATH:process.env.PATH, HOME:dir, TMPDIR:dir, TEMP:dir, TMP:dir, SystemRoot:process.env.SystemRoot,
        SCREENSHOT_TO_CODE_DATA_DIR:dir, OPENAI_API_KEY:"replay-key",
        OPENAI_BASE_URL:"http://" + loopback + ":" + modelPort + "/v1",
        ANTHROPIC_API_KEY:"", GEMINI_API_KEY:"", REPLICATE_API_KEY:"",
      }});
      children.push(server);
      let log = "";
      server.stderr.on("data", chunk => { log += chunk.toString(); });
      const boundPort = /Listening on 127\.0\.0\.1:(\d+)/;
      await waitFor(() => boundPort.test(log), "Go listener");
      const match = log.match(boundPort);
      if (!match) throw Error("Missing bound port");
      const api = "http://" + loopback + ":" + match[1];
      const reservation = createServer();
      const port = await listen(reservation);
      await new Promise<void>(resolve => reservation.close(() => resolve()));
      const origin = "http://" + loopback + ":" + port;
      const vite = spawn(process.execPath, ["node_modules/vite/bin/vite.js","--host",loopback,"--port",String(port),"--strictPort"],
        {env:{...process.env, PROXY_CODEGEN_BACKEND:api, VITE_HTTP_BACKEND_URL:origin,
          VITE_WS_BACKEND_URL:origin.replace("http:","ws:"), VITE_IS_DEPLOYED:""},stdio:"ignore"});
      children.push(vite);
      await waitFor(async () => {
        try { return (await fetch(origin + "/api/capabilities")).ok; } catch { return false; }
      }, "Vite to proxy the Go capability endpoint");
      browser = await puppeteer.launch();
      const page = await browser.newPage();
      await page.setViewport({ width: 1280, height: 1024 });
      const cdp = await page.createCDPSession();
      await cdp.send("Page.setDownloadBehavior", {behavior:"allow",downloadPath:dir});
      await cdp.send("Network.enable");
      const counts: number[] = [];
      const completions: number[] = [];
      cdp.on("Network.webSocketFrameReceived", ({response}) => {
        if (!response.payloadData.startsWith("{")) return;
        const msg = JSON.parse(response.payloadData);
        if (msg.type === "variantCount") counts.push(Number(msg.value));
        if (msg.type === "variantComplete") completions.push(msg.variantIndex);
      });
      await page.evaluateOnNewDocument(() => localStorage.setItem("setting", JSON.stringify({
        generatedCodeConfig:"html_tailwind",isTermOfServiceAccepted:true,
        isImageGenerationEnabled:false,isAssetExtractionEnabled:false
      })));
      await page.goto(origin);
      const input = await page.waitForSelector("input[data-testid=upload-input]");
      if (!input) throw Error("Screenshot upload input missing");
      await (await input.toElement("input")).uploadFile(fixture);
      await page.waitForSelector("[data-testid=upload-generate]");
      await page.click("[data-testid=upload-generate]");
      await waitFor(() => completions.length === 4, "four generated candidates");
      expect([...completions].sort()).toEqual([0,1,2,3]);
      await page.waitForSelector('[data-testid=current-version][data-version="1"]');
      await page.locator('[data-testid="update-input"]')
        .setVisibility("visible")
        .fill("EDIT_REPLAY_BADGE");
      await page.locator("button.update-btn:enabled")
        .setVisibility("visible")
        .click();
      await waitFor(() => completions.length === 6, "two edited candidates");
      expect(completions.slice(4).sort()).toEqual([0,1]);
      expect(counts).toEqual([4,2]);
      await page.waitForSelector('[data-testid=current-version][data-version="2"]');
      await page.click("[data-testid=tab-code]");
      await page.click("[data-testid=download-code]");
      const archive = path.join(dir,"screenshot-to-code-export.zip");
      await waitFor(() => existsSync(archive), "ZIP download");
      const html = execFileSync("unzip",["-p",archive,"index.html"],{encoding:"utf8"});
      expect(html).toContain("<h1>Revised</h1>");
      const asset = html.match(/<img src="([^"]+)"/)?.[1];
      if (!asset || !asset.startsWith("assets/")) throw Error("Missing packaged image");
      expect(execFileSync("unzip",["-p",archive,asset])).toEqual(png);
      expect(requests.filter(x => x.edit && x.followup)).toHaveLength(2);
    } finally {
      await browser?.close();
      for (const child of children.reverse()) {
        if (child.exitCode === null && child.signalCode === null) {
          const exited = once(child,"exit");
          child.kill();
          await exited;
        }
      }
      upstream.closeAllConnections();
      await new Promise<void>(resolve => upstream.close(() => resolve()));
      rmSync(dir, {recursive:true,force:true});
    }
  }, 240_000);
});
