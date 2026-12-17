import logging

from app.config import (
    BROWSER_TOOLS_BASE_URL,
    BROWSER_PROJECT_ID,
    BROWSER_SESSION_TIMEOUT_MINUTES,
)

from app.tools.browser_tools_client import (
    BrowserToolsClient,
    BrowserToolsError,
)
from app.tools.browser_deps import BrowserDeps


logger = logging.getLogger(__name__)
from app.agent.planner import Planner
from app.agent.executor import Executor

from app.models.decision import (
    DecisionType,
    PlannerDecision,
)
from app.models.report import (
    ExecutionReport,
    ExecutionStatus,
)
from app.models.subgoal import (
    SubGoal,
    SubGoalStatus,
)
from app.models.task_state import (
    TaskState,
    TaskStatus,
)
from app.services.task_graph_validator import (
    TaskGraphValidator,
)


class Orchestrator:

    def __init__(self):
        self._planner = Planner()
        self._executor = Executor()
        self._validator = TaskGraphValidator()

        # 暂时使用内存保存任务状态
        self._task_states: dict[str, TaskState] = {}

    
    async def run(
        self,
        run_id: str,
        goal: str,
        start_url: str,
        max_rounds: int = 50,
    ):
        # 1. 创建当前 Run 独立的 HTTP Client
        client = BrowserToolsClient(
            base_url=BROWSER_TOOLS_BASE_URL,
        )

        session_id = None

        try:
            # 2. 创建 Browser Session
            session = await client.create_session(
                payload={
                    "client_request_id": run_id,
                    "run_id": run_id,
                    "project_id": BROWSER_PROJECT_ID,
                    "timeout_minutes": BROWSER_SESSION_TIMEOUT_MINUTES,
                    "viewport": {
                        "w": 1440,
                        "h": 900,
                        "dpr": 1,
                    },
                    "start_url": start_url,
                }
            )

            session_id = session.get("session_id")

            if not session_id:
                raise BrowserToolsError(
                    message="Browser API 创建 Session 成功，但没有返回 session_id",
                    code="INVALID_RESPONSE",
                )

            # 3. 创建本次 Run 共享的依赖对象
            deps = BrowserDeps(
                client=client,
                run_id=run_id,
                session_id=session_id,
            )

            # 4. 初始化任务状态
            task_state = TaskState(
                run_id=run_id,
                goal=goal,
                start_url=start_url,
            )

            await self._save_task_state(task_state)

            report = None

            # 5. 执行原有 Agent 调度循环
            for _ in range(max_rounds):

                # Planner 观察页面并作出决策
                decision = await self._call_planner(
                    task_state=task_state,
                    report=report,
                    deps=deps,
                )

                # 验证并应用决策
                result = await self._apply_decision(
                    decision=decision,
                    task_state=task_state,
                )

                if not result["accepted"]:
                    return {
                        "status": "decision_rejected",
                        "reason": result["reason"],
                        "task_state": task_state,
                    }

                # 检查任务是否结束
                if result["terminal"]:
                    return {
                        "status": task_state.status.value,
                        "task_state": task_state,
                    }

                # 获取当前需要执行的 SubGoal
                subgoal = result["subgoal"]

                if subgoal is None:
                    task_state.status = TaskStatus.BLOCKED

                    await self._save_task_state(task_state)

                    return {
                        "status": task_state.status.value,
                        "reason": result["reason"],
                        "task_state": task_state,
                    }

                # Executor 执行 SubGoal
                report = await self._dispatch_executor(
                    subgoal=subgoal,
                    task_state=task_state,
                    deps=deps,
                )

                # 更新任务状态
                await self._handle_execution_report(
                    report=report,
                    task_state=task_state,
                )

            return {
                "status": "max_rounds_reached",
                "task_state": task_state,
            }

        finally:
            # 6. 无论任务成功、失败还是异常，都尝试释放资源

            if session_id is not None:
                try:
                    await client.stop_session(session_id)
                except Exception:
                    logger.exception(
                        "Failed to stop Browser Session: %s",
                        session_id,
                    )

            try:
                await client.close()
            except Exception:
                logger.exception(
                    "Failed to close BrowserToolsClient for run: %s",
                    run_id,
                )


    async def _call_planner(
        self,
        task_state: TaskState,
        deps: BrowserDeps,
        report: ExecutionReport | None = None,
    ) -> PlannerDecision:

        return await self._planner.plan(
            task_state=task_state,
            deps=deps,
            execution_report=report,
        )

    async def _apply_decision(
        self,
        decision: PlannerDecision,
        task_state: TaskState,
    ) -> dict:

        if decision.decision == DecisionType.START:

            if task_state.subgoals:
                return self._rejected(
                    "START is only allowed when TaskState has no SubGoals"
                )

            try:
                self._validator.validate(decision.subgoals)
            except ValueError as exc:
                return self._rejected(str(exc))

            task_state.subgoals = decision.subgoals

            await self._save_task_state(task_state)

            subgoal = self._select_ready_subgoal(task_state)

            if subgoal is None:
                return self._rejected(
                    "No executable SubGoal is available after START"
                )

            return self._accepted(subgoal)

        # CONTINUE：追加一个新 SubGoal
                # CONTINUE：在现有任务图基础上追加 SubGoal
        if decision.decision == DecisionType.CONTINUE:

            # 1. 合并现有任务和 Planner 新生成的任务
            candidate_subgoals = [
                *task_state.subgoals,
                *(decision.subgoals or []),
            ]

            # 2. 校验合并后的完整任务图
            try:
                self._validator.validate(candidate_subgoals)
            except ValueError as exc:
                return self._rejected(str(exc))

            # 3. 校验通过，更新并保存 TaskState
            task_state.subgoals = candidate_subgoals

            await self._save_task_state(task_state)

            # 4. 选择当前可以执行的任务
            subgoal = self._select_ready_subgoal(task_state)

            if subgoal is None:
                return self._rejected(
                    "No executable SubGoal is available"
                )

            return self._accepted(subgoal)


        # REPLAN：保留已完成任务，替换未完成任务
        elif decision.decision == DecisionType.REPLAN:

            completed_subgoals = [
                subgoal
                for subgoal in task_state.subgoals
                if subgoal.status == SubGoalStatus.COMPLETED
            ]

            candidate_subgoals = [
                *completed_subgoals,
                *decision.subgoals,
            ]

            try:
                self._validator.validate(candidate_subgoals)
            except ValueError as exc:
                return self._rejected(str(exc))

            task_state.subgoals = candidate_subgoals
            task_state.current_subgoal_id = None

            await self._save_task_state(task_state)

            subgoal = self._select_ready_subgoal(task_state)

            if subgoal is None:
                return self._rejected(
                    "No executable SubGoal is available after REPLAN"
                )

            return self._accepted(subgoal)

        # RETRY：重试指定的已有 SubGoal
        elif decision.decision == DecisionType.RETRY:

            target = next(
                (
                    item
                    for item in task_state.subgoals
                    if item.subgoal_id == decision.subgoal_id
                ),
                None,
            )

            if target is None:
                return self._rejected(
                    f"Unknown SubGoal: {decision.subgoal_id}"
                )

            if target.status not in {
                SubGoalStatus.FAILED,
                SubGoalStatus.BLOCKED,
            }:
                return self._rejected(
                    "Only FAILED or BLOCKED SubGoals can be retried"
                )

            if not self._dependencies_completed(
                target,
                task_state,
            ):
                return self._rejected(
                    "SubGoal dependencies are not completed"
                )

            target.status = SubGoalStatus.PENDING

            await self._save_task_state(task_state)

            return self._accepted(target)

        # WAIT_HUMAN：等待人工介入
        elif decision.decision == DecisionType.WAIT_HUMAN:

            task_state.status = TaskStatus.BLOCKED

            await self._save_task_state(task_state)

            return {
                "accepted": True,
                "terminal": True,
                "subgoal": None,
                "reason": decision.reason,
            }

        # COMPLETE：标记整个任务完成
        elif decision.decision == DecisionType.COMPLETE:

            all_completed = (
                len(task_state.subgoals) > 0
                and all(
                    item.status == SubGoalStatus.COMPLETED
                    for item in task_state.subgoals
                )
            )

            if not all_completed:
                return self._rejected(
                    "Cannot complete task while SubGoals remain unfinished"
                )

            task_state.status = TaskStatus.COMPLETED

            await self._save_task_state(task_state)

            return {
                "accepted": True,
                "terminal": True,
                "subgoal": None,
                "reason": decision.reason,
            }

        # TERMINATE：终止整个任务
        elif decision.decision == DecisionType.TERMINATE:

            task_state.status = TaskStatus.FAILED

            await self._save_task_state(task_state)

            return {
                "accepted": True,
                "terminal": True,
                "subgoal": None,
                "reason": decision.reason,
            }

        return self._rejected("Unsupported decision")

    async def _dispatch_executor(
        self,
        subgoal: SubGoal,
        task_state: TaskState,
        deps: BrowserDeps,
    ) -> ExecutionReport:

        subgoal.status = SubGoalStatus.RUNNING
        task_state.current_subgoal_id = subgoal.subgoal_id

        await self._save_task_state(task_state)

        return await self._executor.execute(
            subgoal=subgoal,
            start_url=task_state.start_url,
            deps=deps,
        )

    async def _handle_execution_report(
        self,
        report: ExecutionReport,
        task_state: TaskState,
    ):

        target = next(
            (
                item
                for item in task_state.subgoals
                if item.subgoal_id == report.subgoal_id
            ),
            None,
        )

        if target is None:
            raise ValueError(
                f"ExecutionReport references unknown SubGoal: "
                f"{report.subgoal_id}"
            )

        if target.status != SubGoalStatus.RUNNING:
            raise ValueError(
                "ExecutionReport received for a SubGoal "
                "that is not RUNNING"
            )

        status_mapping = {
            ExecutionStatus.COMPLETED: SubGoalStatus.COMPLETED,
            ExecutionStatus.FAILED: SubGoalStatus.FAILED,
            ExecutionStatus.BLOCKED: SubGoalStatus.BLOCKED,
            ExecutionStatus.INTERRUPTED: SubGoalStatus.BLOCKED,
        }

        target.status = status_mapping[report.status]

        task_state.current_subgoal_id = None

        await self._save_task_state(task_state)

    def _select_ready_subgoal(
        self,
        task_state: TaskState,
    ) -> SubGoal | None:

        for subgoal in task_state.subgoals:

            if subgoal.status != SubGoalStatus.PENDING:
                continue

            if self._dependencies_completed(
                subgoal,
                task_state,
            ):
                return subgoal

        return None

    def _dependencies_completed(
        self,
        subgoal: SubGoal,
        task_state: TaskState,
    ) -> bool:

        status_map = {
            item.subgoal_id: item.status
            for item in task_state.subgoals
        }

        return all(
            status_map.get(dependency_id)
            == SubGoalStatus.COMPLETED
            for dependency_id in subgoal.depends_on
        )

    def _accepted(self, subgoal: SubGoal) -> dict:
        return {
            "accepted": True,
            "terminal": False,
            "subgoal": subgoal,
            "reason": "Decision accepted",
        }

    def _rejected(self, reason: str) -> dict:
        return {
            "accepted": False,
            "terminal": False,
            "subgoal": None,
            "reason": reason,
        }

    async def _save_task_state(
        self,
        task_state: TaskState,
    ) -> None:

        self._task_states[task_state.run_id] = task_state
