import path from "path";
import { defineConfig, loadEnv } from "vite";
import checker from "vite-plugin-checker";
import react from "@vitejs/plugin-react";
import { createHtmlPlugin } from "vite-plugin-html";

const evalApiRoutes = [
  "models",
  "prompt-reports",
  "eval-sessions",
  "eval-sets",
  "agent-runs",
  "eval_input_files",
  "output_folders",
  "best-of-n-evals",
  "openai-input-compare",
  "run_evals_stream",
];

// https://vitejs.dev/config/
export default ({ command, mode }) => {
  process.env = { ...process.env, ...loadEnv(mode, process.cwd()) };
  const CODEGEN_BACKEND =
    process.env.PROXY_CODEGEN_BACKEND || "http://127.0.0.1:7001";
  const injectHead = process.env.VITE_IS_DEPLOYED
    ? '<script defer="" data-domain="screenshottocode.com" src="https://plausible.io/js/script.js"></script>'
    : "";

  return defineConfig({
    server: {
      // Listen on all interfaces so sandbox preview tunnels can reach the
      // dev server (default binding is loopback-only).
      host: true,
      // Route backend traffic through the frontend origin so the app works
      // via tunnels/preview URLs (no hardcoded localhost from the browser).
      proxy: {
        "/generate-code": { target: CODEGEN_BACKEND, ws: true },
        "/api": { target: CODEGEN_BACKEND },
        "/local-assets": { target: CODEGEN_BACKEND },
        [`^/(?:${evalApiRoutes.join("|")})(?:/|[?]|$)`]: { target: CODEGEN_BACKEND },
      },
    },
    plugins: [
      react(),
      checker({ 
        typescript: true
      }),
      command === "build"
        ? createHtmlPlugin({ inject: { data: { injectHead } } })
        : {
            name: "stc-dev-index-html",
            transformIndexHtml: {
              order: "pre",
              handler: (html) => html.replace("<%- injectHead %>", injectHead),
            },
          },
    ],
    resolve: {
      alias: {
        "@": path.resolve(__dirname, "./src"),
      },
    },
  });
};
