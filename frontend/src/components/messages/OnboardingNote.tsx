export function OnboardingNote() {
  return (
    <div className="flex flex-col space-y-4 bg-green-700 p-2 rounded text-stone-200 text-sm">
      <span>
        如需使用截图转代码，你可以{" "}
        <a
          className="inline underline hover:opacity-70"
          href="https://buy.stripe.com/8wM6sre70gBW1nqaEE"
          target="_blank"
        >
          购买生成额度（36 美元可生成 100 次）
        </a>{" "}
        ，也可以使用具有 GPT-4 视觉访问权限的 OpenAI API 密钥。{" "}
        <a
          href="https://github.com/abi/screenshot-to-code/blob/main/Troubleshooting.md"
          className="inline underline hover:opacity-70"
          target="_blank"
        >
          查看密钥获取说明
        </a>{" "}
        ，然后将密钥粘贴到设置中。密钥仅保存在你的浏览器内。
      </span>
    </div>
  );
}
