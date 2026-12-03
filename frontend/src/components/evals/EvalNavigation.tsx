import { Link } from "react-router-dom";

function EvalNavigation() {
  return (
    <div className="flex flex-wrap justify-between items-center gap-y-2 w-full py-3 px-4 bg-zinc-900 text-white">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <Link
          to="/evals"
          className="font-medium hover:text-blue-300 transition-colors"
        >
          评测首页
        </Link>
        
        <div className="text-gray-500">|</div>
        
        <Link
          to="/evals/run"
          className="hover:text-blue-300 transition-colors"
        >
          运行评测
        </Link>
        
        <Link
          to="/evals/best-of-n"
          className="hover:text-blue-300 transition-colors"
        >
          多方案择优
        </Link>
        
        <Link
          to="/evals/openai-input-compare"
          className="hover:text-blue-300 transition-colors"
        >
          输入对比
        </Link>

        <Link
          to="/evals/prompt-reports"
          className="hover:text-blue-300 transition-colors"
        >
          提示词报告
        </Link>

        <Link
          to="/evals/agent-runs"
          className="hover:text-blue-300 transition-colors"
        >
          运行记录
        </Link>

        <Link
          to="/evals/sessions"
          className="hover:text-blue-300 transition-colors"
        >
          会话
        </Link>

        <Link
          to="/evals/compare"
          className="hover:text-blue-300 transition-colors"
        >
          对比
        </Link>
      </div>
      
      <Link
        to="/"
        className="text-sm text-gray-300 hover:text-white transition-colors"
      >
        ← 返回工作台
      </Link>
    </div>
  );
}

export default EvalNavigation;
