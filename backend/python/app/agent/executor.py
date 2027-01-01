
from pydantic_ai import Agent
from pydantic_ai.models.openai import OpenAIChatModel
from pydantic_ai.providers.openai import OpenAIProvider

from app.config import (
    DEEPSEEK_API_KEY,
    DEEPSEEK_BASE_URL,
    DEEPSEEK_MODEL,
)
from app.models.report import ExecutionReport, ExecutionStatus
from app.models.subgoal import SubGoal
from app.tools.browser_deps import BrowserDeps
from app.tools.browser_tools import register_browser_tools
from app.tools.browser_tools_client import BrowserToolsError


EXECUTOR_SYSTEM_PROMPT = """
你是一个浏览器自动化任务的 Executor。

你的职责是执行 Planner 下发的一个 SubGoal，
通过浏览器工具完成具体操作，并返回 ExecutionReport。

执行原则：

1. 首先调用 observe_page，观察当前页面。
2. 根据页面状态选择合适的工具。
3. 可以连续调用多个工具，直到完成当前子目标。
4. 如果页面状态发生变化，可以再次调用 observe_page 确认结果。
5. 不要虚构工具执行结果。
6. 不要修改或重新规划整体任务。
7. 不要执行当前 SubGoal 之外的任务。
8. 如果无法完成任务，应说明具体原因。

浏览器工具说明：

- observe_page：观察当前页面，获取页面状态。
- act_on_page：执行浏览器操作，目前支持 open 和 click。

执行要求：

- open 操作必须提供 url。
- click 操作必须提供 element_id。
- 执行操作后，应再次观察页面，验证操作结果。
- 不要调用当前未支持的浏览器操作。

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
            deps_type=BrowserDeps,
        )

        # Executor 可以观察页面，也可以执行浏览器操作。
        register_browser_tools(
            self._agent,
            allow_actions=True,
        )

    async def execute(
        self,
        subgoal: SubGoal,
        start_url: str,
        deps: BrowserDeps,
    ) -> ExecutionReport:

        # 防止读取到 Planner 或上一个子目标留下的旧页面数据。
        deps.latest_observation = None

        prompt = f"""
            请执行以下子目标。

            任务最初的网页地址（仅作为历史参考）：
            {start_url}

            浏览器当前页面可能已经发生变化，
            请以 observe_page 的实际观察结果为准。
            如果当前 SubGoal 明确要求访问新的网址，
            应按照 SubGoal 的要求执行。

            SubGoal:
            {subgoal.model_dump_json(indent=2)}

            请使用浏览器工具完成任务，并根据实际执行结果返回 ExecutionReport。
        """

        try:
            result = await self._agent.run(
                prompt,
                deps=deps,
            )

        except BrowserToolsError as exc:
            if exc.code == "target_covered":
                return ExecutionReport(
                    subgoal_id=subgoal.subgoal_id,
                    status=ExecutionStatus.BLOCKED,
                    summary=str(exc),
                )

            raise

        report = result.output

        if report.subgoal_id != subgoal.subgoal_id:
            raise ValueError(
                "ExecutionReport subgoal_id does not match "
                "the requested SubGoal"
            )

        # 从真实浏览器 Observe 响应中提取页面信息。
        observation = deps.latest_observation

        if observation is not None:
            report_result = dict(report.result or {})

            page_result = {}

            if observation.get("title") is not None:
                page_result["title"] = observation["title"]

            if observation.get("url") is not None:
                page_result["url"] = observation["url"]

            if page_result:
                report_result["page"] = page_result
                report.result = report_result

        return report