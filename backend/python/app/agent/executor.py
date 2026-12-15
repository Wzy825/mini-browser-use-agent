
from pydantic_ai import Agent
from pydantic_ai.models.openai import OpenAIChatModel
from pydantic_ai.providers.openai import OpenAIProvider

from app.config import (
    DEEPSEEK_API_KEY,
    DEEPSEEK_BASE_URL,
    DEEPSEEK_MODEL,
)
from app.models.report import ExecutionReport
from app.models.subgoal import SubGoal
from app.tools.mock_browser import (
    MockBrowser,
    register_mock_browser_tools,
)


EXECUTOR_SYSTEM_PROMPT = """
你是一个浏览器自动化任务的 Executor。

你的职责是执行 Planner 下发的一个 SubGoal，
通过浏览器工具完成具体操作，并返回 ExecutionReport。

执行原则：

1. 首先调用 get_page_state，观察当前页面。
2. 根据页面状态选择合适的工具。
3. 可以连续调用多个工具，直到完成当前子目标。
4. 如果页面状态发生变化，可以再次调用 get_page_state 确认结果。
5. 不要虚构工具执行结果。
6. 不要修改或重新规划整体任务。
7. 不要执行当前 SubGoal 之外的任务。
8. 如果无法完成任务，应说明具体原因。

ExecutionReport 状态说明：

- COMPLETED：当前子目标已经完成，并且有证据支持。
- FAILED：执行过程中发生错误，当前子目标执行失败。
- BLOCKED：遇到无法自行解决的阻碍，需要外部介入。
- INTERRUPTED：执行被中断，无法继续。

返回报告时：
- subgoal_id 必须与输入的 SubGoal 一致。
- status 必须准确反映实际执行结果。
- summary 简要描述执行过程和结果。
- result 可以包含关键执行结果。

注意：不要因为调用工具成功就直接认为子目标完成，
必须检查最终结果是否符合 expected_outcome。
"""


class Executor:

    def __init__(self):
        provider = OpenAIProvider(
            base_url=DEEPSEEK_BASE_URL,
            api_key=DEEPSEEK_API_KEY,
        )

        model = OpenAIChatModel(
            DEEPSEEK_MODEL,
            provider=provider,
        )

        self._agent = Agent(
            model=model,
            output_type=ExecutionReport,
            instructions=EXECUTOR_SYSTEM_PROMPT,
        )

        # 当前使用模拟浏览器，后续替换为真实 Browser Client。
        self._browser = MockBrowser()

        # 将浏览器能力注册到 Agent。
        register_mock_browser_tools(
            self._agent,
            self._browser,
        )

    async def execute(
        self,
        subgoal: SubGoal,
        start_url: str
    ) -> ExecutionReport:

        prompt = f"""
            请执行以下子目标。

            初始网页地址：
            {start_url}

            SubGoal:
            {subgoal.model_dump_json(indent=2)}

            请使用浏览器工具完成任务，并根据实际执行结果返回 ExecutionReport。
            """

        result = await self._agent.run(prompt)

        report = result.output

        # 防止模型返回其他子目标的报告。
        if report.subgoal_id != subgoal.subgoal_id:
            raise ValueError(
                "ExecutionReport subgoal_id does not match "
                "the requested SubGoal"
            )

        return report
