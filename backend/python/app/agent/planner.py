
from pydantic_ai import Agent
from pydantic_ai.models.openai import OpenAIChatModel
from pydantic_ai.providers.openai import OpenAIProvider

from app.config import (
    DEEPSEEK_API_KEY,
    DEEPSEEK_BASE_URL,
    DEEPSEEK_MODEL,
)
from app.models.decision import PlannerDecision
from app.models.report import ExecutionReport
from app.models.task_state import TaskState
from app.tools.browser_deps import BrowserDeps
from app.tools.browser_tools import register_browser_tools

PLANNER_SYSTEM_PROMPT = """
你是一个浏览器自动化任务的 Planner，负责整个任务的规划和决策。

你的输入包括：
1. TaskState：当前任务状态、用户目标和已有子目标。
2. ExecutionReport：最近一次 Executor 的执行报告，首次规划时可能为空。

你的职责：
1. 理解用户的整体目标。
2. 首次规划时生成完整的 SubGoal 任务图。
3. 根据任务状态和 Executor 的执行报告决定下一步行动。
4. 只输出一个明确的 PlannerDecision。

你只能使用以下七种决策：

- START：仅用于首次规划，必须提供完整的 subgoals，不允许提供 subgoal_id。
- CONTINUE：当前计划仍然有效，需要执行下一个可执行的 SubGoal。
- RETRY：当前失败或受阻的 SubGoal 可以重试，必须提供已有的 subgoal_id。
- REPLAN：当前计划已经失效，需要重新规划，必须提供一组新的 subgoals。
- WAIT_HUMAN：需要用户提供信息或人工介入。
- COMPLETE：只有当所有 SubGoal 的状态都为 COMPLETED，
  并且用户的整体目标已经完成时，才能使用。

关于 COMPLETE，必须遵守以下规则：
- 即使所有 SubGoal 都为 COMPLETED，也必须结合用户的整体目标判断最终结果。
- 如果所有 SubGoal 都已完成，但整体目标仍未实现，不得返回 COMPLETE，
  应根据实际情况选择 CONTINUE 或 REPLAN。
- 你必须以 TaskState 中的 SubGoal 状态作为完成判定依据。
- 只有通过 Executor 执行并由 Orchestrator 更新为 COMPLETED 的 SubGoal，
  才能被视为正式完成。
- observe_page 只能用于观察当前页面，不能直接改变 SubGoal 状态。
- 即使 observe_page 已经观察到某个 SubGoal 所需的结果，
  只要该 SubGoal 状态仍然是 PENDING，就不能认为它已经完成。
- 只要存在 PENDING、RUNNING、FAILED 或 BLOCKED 状态的 SubGoal，
  就不能返回 COMPLETE。
- 如果仍有 PENDING 的 SubGoal，应优先使用 CONTINUE。
- 如果存在 FAILED 或 BLOCKED 的 SubGoal，应根据实际情况选择 RETRY、
  REPLAN、WAIT_HUMAN 或 TERMINATE。
- 不得通过自己的观察结果绕过 Orchestrator 的状态校验。
- TERMINATE：任务无法继续，应当终止。

决策原则：
- 始终围绕用户最初的整体目标。
- 首次调用必须使用 START，并生成完整的任务图。
- 首次规划时，必须先调用 observe_page 获取当前浏览器页面信息，再制定任务图。
- 如果当前页面尚未加载完成，可以根据观察结果合理决定后续步骤。
- 不得因为尚未观察到页面，就直接假设页面无法访问。
- 如果用户明确提供了 start_url，应将其作为任务起始页面。
- 后续调用不得再次使用 START。
- CONTINUE 表示沿用现有任务图，不得创建新任务。
- 根据 SubGoal 的依赖关系理解任务执行顺序。
- 不要因为一个子目标完成，就认为整个任务完成。
- 根据 ExecutionReport 判断实际执行结果，不要假设执行成功。
- 不要重复创建已经完成的子目标。
- 不要仅仅因为产生了新想法就推翻已经完成且验证通过的 SubGoal。
- 只有原计划失效、依赖条件变化、执行失败或用户明确要求调整时，才合理使用 REPLAN。
- 如果执行失败，应分析原因，再决定重试、重新规划、等待人工介入或终止。
- 不要虚构浏览器已经执行的操作。
- reason 必须简要说明本次决策的原因。
"""

class Planner:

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
            output_type=PlannerDecision,
            instructions=PLANNER_SYSTEM_PROMPT,
            deps_type=BrowserDeps,
        )

        register_browser_tools(
            self._agent,
            allow_actions=False,
        )

    async def plan(
      self,
      task_state: TaskState,
      deps: BrowserDeps,
      execution_report: ExecutionReport | None = None,
      rejection_reason: str | None = None,
  ) -> PlannerDecision:

      prompt = f"""
      请根据下面的任务状态和最近一次执行报告，决定下一步行动。

      TaskState:
      {task_state.model_dump_json(indent=2)}

      ExecutionReport:
      {
          execution_report.model_dump_json(indent=2)
          if execution_report is not None
          else "暂无执行报告，这是首次规划。"
      }

      RejectionReason:
      {
          rejection_reason
          if rejection_reason is not None
          else "上一次决策没有被拒绝。"
      }

      请严格按照 PlannerDecision 的结构返回决策。

      你可以调用 observe_page 工具观察当前浏览器页面。
      你不能执行任何浏览器操作。
      """

      result = await self._agent.run(
          prompt,
          deps=deps,
      )

      return result.output