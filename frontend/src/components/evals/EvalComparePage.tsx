import { useCallback, useEffect, useMemo, useState } from "react";
import toast from "react-hot-toast";
import { useSearchParams } from "react-router-dom";
import {
  BsBoxArrowUpRight,
  BsChevronDown,
  BsChevronLeft,
  BsChevronRight,
  BsChevronUp,
  BsPinAngleFill,
} from "react-icons/bs";

import { HTTP_BACKEND_URL } from "../../config";
import EvalNavigation from "./EvalNavigation";
import { formatCost, formatMs } from "./report-format";

interface EvalSession {
  session_id: string;
  name: string;
  eval_set: string;
  created_at: string;
  is_active: boolean;
}

interface MatrixRun {
  run_id: string;
  status: string;
  source: "eval" | "ui";
  total_duration_ms: number | null;
  total_cost_usd: number | null;
  created_at: string;
  is_stale: boolean;
}

interface MatrixCell {
  filename: string;
  model: string;
  runs: MatrixRun[];
}

interface MatrixRow {
  filename: string;
  sha256: string | null;
  image_url: string | null;
  title: string | null;
  brief: string | null;
}

interface SessionMatrix {
  session: EvalSession;
  eval_set: { name: string } | null;
  set_missing: boolean;
  rows: MatrixRow[];
  models: string[];
  model_notes: Record<string, string>;
  cells: MatrixCell[];
  unmatched_run_count: number;
  // The current production default set for this session's input kind.
  default_models: string[];
}

// Stable chip colors so a model keeps its hue as you toggle selections.
const MODEL_COLORS = [
  "border-sky-500 bg-sky-950/60 text-sky-200",
  "border-emerald-500 bg-emerald-950/60 text-emerald-200",
  "border-violet-500 bg-violet-950/60 text-violet-200",
  "border-amber-500 bg-amber-950/60 text-amber-200",
  "border-rose-500 bg-rose-950/60 text-rose-200",
  "border-cyan-500 bg-cyan-950/60 text-cyan-200",
  "border-lime-500 bg-lime-950/60 text-lime-200",
  "border-fuchsia-500 bg-fuchsia-950/60 text-fuchsia-200",
];

function shortModelName(model: string): string {
  return model
    .replace("-preview", "")
    .replace(" thinking)", ")")
    .replace(" effort)", ")");
}

const CONTROLS_COLLAPSED_KEY = "evalCompare.controlsCollapsed";

function readControlsCollapsed(): boolean {
  try {
    return window.localStorage.getItem(CONTROLS_COLLAPSED_KEY) === "1";
  } catch {
    return false;
  }
}

function EvalComparePage() {
  const [searchParams, setSearchParams] = useSearchParams();
  const [sessions, setSessions] = useState<EvalSession[] | null>(null);
  const [matrix, setMatrix] = useState<SessionMatrix | null>(null);
  const [selectedModels, setSelectedModels] = useState<string[]>([]);
  const [imageIndex, setImageIndex] = useState(0);
  // 0 = source screenshot, 1..N = selected models in order.
  const [paneIndex, setPaneIndex] = useState(1);
  const [sessionFailures, setSessionFailures] = useState(0);
  // Collapsing hides the eval nav and model chips so the output fills the screen.
  const [controlsCollapsed, setControlsCollapsed] = useState(
    readControlsCollapsed
  );

  const toggleControls = useCallback(() => {
    setControlsCollapsed((current) => {
      const next = !current;
      try {
        window.localStorage.setItem(CONTROLS_COLLAPSED_KEY, next ? "1" : "0");
      } catch {
        // Storage unavailable; the toggle still works for this page view.
      }
      return next;
    });
  }, []);

  const sessionId = searchParams.get("session");
  const targetSessionId = (
    sessions?.find((session) => session.session_id === sessionId) ??
    sessions?.find((session) => session.is_active) ??
    sessions?.[0]
  )?.session_id;

  const bestRunFor = useCallback(
    (filename: string, model: string): MatrixRun | null => {
      if (!matrix) return null;
      const cell = matrix.cells.find(
        (c) => c.filename === filename && c.model === model
      );
      if (!cell) return null;
      // Only completed runs have viewable output; failed/running panes
      // would just render the API's 404 JSON.
      return cell.runs.find((run) => run.status === "completed") ?? null;
    },
    [matrix]
  );

  // Images that have at least one completed run among selected models,
  // in matrix (coverage-sorted upstream: filename) order.
  const images = useMemo(() => {
    if (!matrix) return [];
    return matrix.rows.filter((row) =>
      selectedModels.some(
        (model) => bestRunFor(row.filename, model)?.status === "completed"
      )
    );
  }, [matrix, selectedModels, bestRunFor]);

  const currentImage = images[Math.min(imageIndex, images.length - 1)] ?? null;

  // Panes for the current image: source + one per selected model with a run.
  const panes = useMemo(() => {
    if (!currentImage || !matrix) return [];
    const modelPanes = selectedModels
      .map((model) => ({
        model,
        run: bestRunFor(currentImage.filename, model),
      }))
      .filter((pane) => pane.run !== null);
    return [
      { model: "__source__", run: null as MatrixRun | null },
      ...modelPanes,
    ];
  }, [currentImage, matrix, selectedModels, bestRunFor]);

  const fetchSessions = useCallback(async () => {
    try {
      const response = await fetch(`${HTTP_BACKEND_URL}/eval-sessions`);
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      const data: { sessions: EvalSession[] } = await response.json();
      if (!Array.isArray(data?.sessions)) throw new Error("sessions 应为数组");
      setSessions(data.sessions);
      setSessionFailures(0);
    } catch (error) {
      console.error("Error fetching sessions", error);
      setSessionFailures((count) => count + 1);
    }
  }, []);

  useEffect(() => {
    fetchSessions();
  }, [fetchSessions]);

  useEffect(() => {
    if (!sessionFailures) return;
    const timer = window.setTimeout(fetchSessions, 2500);
    return () => window.clearTimeout(timer);
  }, [sessionFailures, fetchSessions]);

  useEffect(() => {
    if (targetSessionId && targetSessionId !== sessionId) {
      setSearchParams({ session: targetSessionId }, { replace: true });
    }
  }, [sessionId, targetSessionId, setSearchParams]);

  useEffect(() => {
    setMatrix(null);
    if (!targetSessionId) return;
    const controller = new AbortController();
    const loadMatrix = async (id: string) => {
      try {
        const response = await fetch(
          `${HTTP_BACKEND_URL}/eval-sessions/${encodeURIComponent(id)}/matrix`,
          { signal: controller.signal }
        );
        if (!response.ok) throw new Error("请求失败");
        const data: SessionMatrix = await response.json();
        if (controller.signal.aborted) return;
        setMatrix(data);
        // Start from the production defaults; after that the selection is
        // the user's. With no defaults in the session, fall back to the first
        // two models that actually have runs.
        const defaults = data.default_models.filter((m) =>
          data.models.includes(m)
        );
        setSelectedModels((current) => {
          const kept = current.filter((m) => data.models.includes(m));
          if (kept.length > 0) return kept;
          return defaults.length > 0 ? defaults : data.models.slice(0, 2);
        });
        setImageIndex(0);
        setPaneIndex(1);
      } catch (error) {
        if (controller.signal.aborted) return;
        console.error("Error loading matrix", error);
        toast.error("加载会话数据失败。");
      }
    };
    loadMatrix(targetSessionId);
    return () => controller.abort();
  }, [targetSessionId]);

  const switchSession = (id: string) => {
    setSearchParams({ session: id }, { replace: true });
  };

  const isDefaultModel = useCallback(
    (model: string) => matrix?.default_models.includes(model) ?? false,
    [matrix]
  );

  const toggleModel = (model: string) => {
    setSelectedModels((current) =>
      current.includes(model)
        ? current.filter((m) => m !== model)
        : [...current, model]
    );
    setPaneIndex(1);
  };

  const stepImage = useCallback(
    (delta: number) => {
      if (images.length === 0) return;
      setImageIndex((current) =>
        (current + delta + images.length) % images.length
      );
      setPaneIndex((current) => Math.min(current, 1));
    },
    [images.length]
  );

  const stepPane = useCallback(
    (delta: number) => {
      if (panes.length === 0) return;
      setPaneIndex((current) => (current + delta + panes.length) % panes.length);
    },
    [panes.length]
  );

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (
        e.target instanceof HTMLInputElement ||
        e.target instanceof HTMLSelectElement ||
        e.target instanceof HTMLTextAreaElement
      ) {
        return;
      }
      if (e.key === "ArrowRight") stepPane(1);
      else if (e.key === "ArrowLeft") stepPane(-1);
      else if (e.key === "ArrowDown" || e.key === "]") stepImage(1);
      else if (e.key === "ArrowUp" || e.key === "[") stepImage(-1);
      else if (e.key === "s" || e.key === "0") setPaneIndex(0);
      else if (e.key === "c") toggleControls();
      else if (/^[1-9]$/.test(e.key)) {
        const target = parseInt(e.key, 10);
        if (target < panes.length) setPaneIndex(target);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [stepPane, stepImage, panes.length, toggleControls]);

  const activePane = panes[Math.min(paneIndex, panes.length - 1)] ?? null;

  return (
    <div className="flex h-screen flex-col overflow-hidden bg-zinc-950 text-white">
      {!controlsCollapsed && (
        <div className="shrink-0">
          <EvalNavigation />
        </div>
      )}
      <div className="flex min-h-0 flex-1 flex-col gap-2 px-4 py-2">
        <div className="flex shrink-0 flex-wrap items-center gap-2 rounded-xl border border-zinc-800 bg-zinc-900/80 px-3 py-2 text-xs">
          <h1 className="text-sm font-semibold tracking-tight">对比</h1>
          <select
            value={matrix?.session.session_id ?? ""}
            onChange={(e) => switchSession(e.target.value)}
            className="rounded-md border border-zinc-700 bg-zinc-950 px-2 py-1 text-zinc-200"
          >
            {sessions?.map((session) => (
              <option key={session.session_id} value={session.session_id}>
                {session.name} · {session.eval_set}
              </option>
            ))}
          </select>
          <div className="mx-1 h-4 w-px bg-zinc-800" />
          {controlsCollapsed && (
            <span className="text-[11px] text-zinc-500">
              {selectedModels.length} 个模型已选
            </span>
          )}
          {!controlsCollapsed && matrix?.models.map((model, index) => (
            <button
              key={model}
              onClick={() => toggleModel(model)}
              title={
                isDefaultModel(model)
                  ? `当前默认模型，已自动选中。${matrix.model_notes[model] || model}`
                  : matrix.model_notes[model] || model
              }
              className={`flex items-center gap-1 rounded-full border px-2 py-0.5 font-mono text-[11px] transition-colors ${
                selectedModels.includes(model)
                  ? MODEL_COLORS[index % MODEL_COLORS.length]
                  : "border-zinc-700 text-zinc-500 hover:text-zinc-300"
              }`}
            >
              {isDefaultModel(model) && (
                <BsPinAngleFill className="text-[9px] opacity-80" />
              )}
              {shortModelName(model)}
            </button>
          ))}
          <div className="ml-auto" />
          {!controlsCollapsed && (
            <span className="hidden text-[11px] text-zinc-600 lg:inline">
              ←/→ 切换输出 · ↑/↓ 切换图片 · S 查看原图 · C 折叠
            </span>
          )}
          <button
            onClick={toggleControls}
            title={controlsCollapsed ? "显示模型和导航（C）" : "折叠（C）"}
            className="flex items-center gap-1 rounded-md border border-zinc-700 px-2 py-1 text-[11px] text-zinc-300 hover:bg-zinc-800"
          >
            {controlsCollapsed ? <BsChevronDown /> : <BsChevronUp />}
            {controlsCollapsed ? "展开" : "折叠"}
          </button>
        </div>

        {currentImage && (
          <div className="flex shrink-0 items-center gap-2 text-xs">
            <button
              onClick={() => stepImage(-1)}
              className="rounded-md border border-zinc-700 p-1.5 text-zinc-300 hover:bg-zinc-800"
              title="上一张图（↑）"
            >
              <BsChevronLeft />
            </button>
            <button
              onClick={() => stepImage(1)}
              className="rounded-md border border-zinc-700 p-1.5 text-zinc-300 hover:bg-zinc-800"
              title="下一张图（↓）"
            >
              <BsChevronRight />
            </button>
            <span className="font-mono text-zinc-300">
              {currentImage.filename}
            </span>
            <span className="text-zinc-600">
              {images.indexOf(currentImage) + 1} / {images.length}
            </span>

            <div className="mx-2 h-4 w-px bg-zinc-800" />

            {panes.map((pane, index) => {
              const isActive = index === Math.min(paneIndex, panes.length - 1);
              const label =
                pane.model === "__source__"
                  ? currentImage?.image_url
                    ? "原图"
                    : "需求说明"
                  : shortModelName(pane.model);
              const colorClass =
                pane.model === "__source__"
                  ? "border-zinc-400 bg-zinc-800 text-zinc-100"
                  : MODEL_COLORS[
                      (matrix?.models.indexOf(pane.model) ?? 0) %
                        MODEL_COLORS.length
                    ];
              return (
                <button
                  key={pane.model}
                  onClick={() => setPaneIndex(index)}
                  className={`flex items-center gap-1.5 rounded-md border px-2 py-1 font-mono text-[11px] transition-all ${
                    isActive
                      ? colorClass
                      : "border-zinc-800 text-zinc-500 hover:text-zinc-300"
                  }`}
                >
                  {label}
                  {pane.run && (
                    <span className="text-[10px] opacity-70">
                      {formatMs(pane.run.total_duration_ms)} ·{" "}
                      {formatCost(pane.run.total_cost_usd)}
                    </span>
                  )}
                </button>
              );
            })}

            {activePane?.run && (
              <span className="ml-auto flex items-center gap-2">
                <a
                  href={`/evals/agent-runs?run=${encodeURIComponent(
                    activePane.run.run_id
                  )}`}
                  target="_blank"
                  rel="noreferrer"
                  className="rounded-md border border-zinc-700 px-2 py-1 text-zinc-300 hover:bg-zinc-800"
                >
                  运行详情
                </a>
                <a
                  href={`${HTTP_BACKEND_URL}/agent-runs/${encodeURIComponent(
                    activePane.run.run_id
                  )}/output`}
                  target="_blank"
                  rel="noreferrer"
                  className="rounded-md border border-zinc-700 p-1.5 text-zinc-300 hover:bg-zinc-800"
                  title="在新标签页打开输出"
                >
                  <BsBoxArrowUpRight />
                </a>
              </span>
            )}
          </div>
        )}

        <div className="relative min-h-0 flex-1 overflow-hidden rounded-xl border border-zinc-800 bg-white">
          {sessionFailures > 0 && (
            <p role="alert" className="py-8 text-center text-sm text-zinc-500">
              加载评测会话失败，正在重试…
            </p>
          )}
          {!matrix && sessionFailures === 0 && (
            <p className="py-8 text-center text-sm text-zinc-500">
              {sessions?.length === 0
                ? "暂无可对比的评测会话"
                : "正在加载…"}
            </p>
          )}
          {matrix && images.length === 0 && (
            <p className="py-8 text-center text-sm text-zinc-500">
              所选模型暂无已完成的运行记录。请在上方切换模型。
            </p>
          )}
          {/* All panes stay mounted; switching just flips visibility, so
              flipping is instant and each pane keeps its scroll position. */}
          {currentImage &&
            panes.map((pane, index) => {
              const isActive = index === Math.min(paneIndex, panes.length - 1);
              if (pane.model === "__source__") {
                return (
                  <div
                    key="__source__"
                    className={`absolute inset-0 overflow-auto bg-white ${
                      isActive ? "visible" : "invisible"
                    }`}
                  >
                    {currentImage.image_url ? (
                      <img
                        src={`${HTTP_BACKEND_URL}${currentImage.image_url}`}
                        alt={currentImage.filename}
                        className="w-full"
                      />
                    ) : (
                      <div className="mx-auto max-w-2xl px-8 py-12 text-zinc-900">
                        <div className="text-xs font-medium uppercase tracking-wide text-zinc-400">
                          需求说明
                        </div>
                        <h2 className="mt-1 text-2xl font-semibold">
                          {currentImage.title ?? currentImage.filename}
                        </h2>
                        <p className="mt-4 text-base leading-7">
                          {currentImage.brief}
                        </p>
                      </div>
                    )}
                  </div>
                );
              }
              return (
                <iframe
                  key={pane.run!.run_id}
                  title={`${pane.model} 的输出`}
                  src={`${HTTP_BACKEND_URL}/agent-runs/${encodeURIComponent(
                    pane.run!.run_id
                  )}/output`}
                  className={`absolute inset-0 h-full w-full bg-white ${
                    isActive ? "visible" : "invisible"
                  }`}
                />
              );
            })}
        </div>
      </div>
    </div>
  );
}

export default EvalComparePage;
