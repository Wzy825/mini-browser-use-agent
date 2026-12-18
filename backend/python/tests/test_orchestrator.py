
import pytest

import app.orchestrator.orchestrator as orchestrator_module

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
from app.tools.browser_deps import BrowserDeps


# ---------- 测试辅助对象 ----------

def make_subgoal(
    subgoal_id: str,
    depends_on: list[str] | None = None,
    status: SubGoalStatus = SubGoalStatus.PENDING,
) -> SubGoal:
    return SubGoal(
        subgoal_id=subgoal_id,
        description=f"执行任务 {subgoal_id}",
        expected_outcome=f"完成任务 {subgoal_id}",
        constraints=[],
        depends_on=depends_on or [],
        status=status,
    )


def make_report(
    subgoal_id: str,
    status: ExecutionStatus,
) -> ExecutionReport:
    return ExecutionReport(
        subgoal_id=subgoal_id,
        status=status,
        summary=f"任务 {subgoal_id} 的执行结果",
    )


class FakePlanner:
    def __init__(self):
        self.decisions = []
        self.received_reports = []
        self.received_deps = []

    async def plan(
        self,
        task_state,
        execution_report=None,
        deps=None,
        rejection_reason=None,
    ):
        self.received_reports.append(execution_report)
        self.received_deps.append(deps)

        if not self.decisions:
            raise AssertionError("No more fake decisions")

        return self.decisions.pop(0)


class FakeExecutor:
    def __init__(self):
        self.reports = []
        self.executed_subgoals = []
        self.received_start_urls = []
        self.received_deps = []

    async def execute(
        self,
        subgoal,
        start_url=None,
        deps=None,
    ):
        self.executed_subgoals.append(subgoal.subgoal_id)
        self.received_start_urls.append(start_url)
        self.received_deps.append(deps)

        if not self.reports:
            raise AssertionError("No more fake execution reports")

        return self.reports.pop(0)


class FakeBrowserToolsClient:
    instances = []

    def __init__(self, base_url):
        self.base_url = base_url
        self.created_payloads = []
        self.stopped_sessions = []
        self.closed = False

        self.__class__.instances.append(self)

    async def create_session(self, payload):
        self.created_payloads.append(payload)

        return {
            "session_id": "fake-session-001",
            "status": "running",
            "poll_after_ms": 100,
        }

    async def stop_session(self, session_id):
        self.stopped_sessions.append(session_id)
        return {"status": "stopped"}

    async def close(self):
        self.closed = True


@pytest.fixture
def orchestrator(monkeypatch):
    monkeypatch.setattr(
        orchestrator_module,
        "Planner",
        FakePlanner,
    )
    monkeypatch.setattr(
        orchestrator_module,
        "Executor",
        FakeExecutor,
    )
    monkeypatch.setattr(
        orchestrator_module,
        "BrowserToolsClient",
        FakeBrowserToolsClient,
    )

    FakeBrowserToolsClient.instances.clear()

    return orchestrator_module.Orchestrator()


@pytest.fixture
def task_state():
    return TaskState(
        run_id="test-run",
        goal="测试浏览器自动化任务",
        start_url="https://example.com",
    )


# ---------- CONTINUE ----------

@pytest.mark.asyncio
async def test_continue_adds_subgoal(orchestrator, task_state):
    subgoal = make_subgoal("A")

    decision = PlannerDecision(
        decision=DecisionType.CONTINUE,
        reason="需要执行新任务",
        subgoals=[subgoal],
    )

    result = await orchestrator._apply_decision(
        decision,
        task_state,
    )

    assert result["accepted"] is True
    assert result["subgoal"].subgoal_id == "A"
    assert len(task_state.subgoals) == 1
    assert task_state.subgoals[0].subgoal_id == "A"


@pytest.mark.asyncio
async def test_continue_rejects_duplicate_id(
    orchestrator,
    task_state,
):
    task_state.subgoals = [make_subgoal("A")]

    duplicate = make_subgoal("A")

    decision = PlannerDecision(
        decision=DecisionType.CONTINUE,
        reason="重复任务",
        subgoals=[duplicate],
    )

    result = await orchestrator._apply_decision(
        decision,
        task_state,
    )

    assert result["accepted"] is False
    assert len(task_state.subgoals) == 1


@pytest.mark.asyncio
async def test_continue_rejects_unknown_dependency(
    orchestrator,
    task_state,
):
    subgoal = make_subgoal(
        "A",
        depends_on=["UNKNOWN"],
    )

    decision = PlannerDecision(
        decision=DecisionType.CONTINUE,
        reason="依赖不存在",
        subgoals=[subgoal],
    )

    result = await orchestrator._apply_decision(
        decision,
        task_state,
    )

    assert result["accepted"] is False
    assert task_state.subgoals == []


# ---------- REPLAN ----------

@pytest.mark.asyncio
async def test_replan_preserves_completed_subgoals(
    orchestrator,
    task_state,
):
    completed = make_subgoal(
        "A",
        status=SubGoalStatus.COMPLETED,
    )
    old_pending = make_subgoal("B")

    task_state.subgoals = [
        completed,
        old_pending,
    ]

    new_subgoal = make_subgoal(
        "C",
        depends_on=["A"],
    )

    decision = PlannerDecision(
        decision=DecisionType.REPLAN,
        reason="原计划需要调整",
        subgoals=[new_subgoal],
    )

    result = await orchestrator._apply_decision(
        decision,
        task_state,
    )

    assert result["accepted"] is True

    ids = [item.subgoal_id for item in task_state.subgoals]

    assert ids == ["A", "C"]
    assert task_state.subgoals[0].status == SubGoalStatus.COMPLETED
    assert task_state.current_subgoal_id is None


@pytest.mark.asyncio
async def test_replan_rejects_invalid_graph(
    orchestrator,
    task_state,
):
    task_state.subgoals = [
        make_subgoal(
            "A",
            status=SubGoalStatus.COMPLETED,
        )
    ]

    invalid_subgoal = make_subgoal(
        "B",
        depends_on=["UNKNOWN"],
    )

    decision = PlannerDecision(
        decision=DecisionType.REPLAN,
        reason="测试非法依赖",
        subgoals=[invalid_subgoal],
    )

    result = await orchestrator._apply_decision(
        decision,
        task_state,
    )

    assert result["accepted"] is False

    assert len(task_state.subgoals) == 1
    assert task_state.subgoals[0].subgoal_id == "A"


# ---------- RETRY ----------

@pytest.mark.asyncio
async def test_retry_failed_subgoal(
    orchestrator,
    task_state,
):
    target = make_subgoal(
        "A",
        status=SubGoalStatus.FAILED,
    )
    task_state.subgoals = [target]

    decision = PlannerDecision(
        decision=DecisionType.RETRY,
        reason="允许重试",
        subgoal_id="A",
    )

    result = await orchestrator._apply_decision(
        decision,
        task_state,
    )

    assert result["accepted"] is True
    assert result["subgoal"].status == SubGoalStatus.PENDING


@pytest.mark.asyncio
async def test_retry_rejects_pending_subgoal(
    orchestrator,
    task_state,
):
    task_state.subgoals = [make_subgoal("A")]

    decision = PlannerDecision(
        decision=DecisionType.RETRY,
        reason="测试不允许重试",
        subgoal_id="A",
    )

    result = await orchestrator._apply_decision(
        decision,
        task_state,
    )

    assert result["accepted"] is False


@pytest.mark.asyncio
async def test_retry_rejects_unknown_subgoal(
    orchestrator,
    task_state,
):
    decision = PlannerDecision(
        decision=DecisionType.RETRY,
        reason="目标不存在",
        subgoal_id="UNKNOWN",
    )

    result = await orchestrator._apply_decision(
        decision,
        task_state,
    )

    assert result["accepted"] is False


@pytest.mark.asyncio
async def test_retry_requires_completed_dependencies(
    orchestrator,
    task_state,
):
    dependency = make_subgoal("A")
    target = make_subgoal(
        "B",
        depends_on=["A"],
        status=SubGoalStatus.FAILED,
    )

    task_state.subgoals = [
        dependency,
        target,
    ]

    decision = PlannerDecision(
        decision=DecisionType.RETRY,
        reason="依赖尚未完成",
        subgoal_id="B",
    )

    result = await orchestrator._apply_decision(
        decision,
        task_state,
    )

    assert result["accepted"] is False
    assert target.status == SubGoalStatus.FAILED


# ---------- WAIT_HUMAN / COMPLETE / TERMINATE ----------

@pytest.mark.asyncio
async def test_wait_human_blocks_task(
    orchestrator,
    task_state,
):
    decision = PlannerDecision(
        decision=DecisionType.WAIT_HUMAN,
        reason="需要用户确认",
    )

    result = await orchestrator._apply_decision(
        decision,
        task_state,
    )

    assert result["accepted"] is True
    assert result["terminal"] is True
    assert task_state.status == TaskStatus.BLOCKED


@pytest.mark.asyncio
async def test_complete_when_all_subgoals_completed(
    orchestrator,
    task_state,
):
    task_state.subgoals = [
        make_subgoal(
            "A",
            status=SubGoalStatus.COMPLETED,
        ),
        make_subgoal(
            "B",
            status=SubGoalStatus.COMPLETED,
        ),
    ]

    decision = PlannerDecision(
        decision=DecisionType.COMPLETE,
        reason="整体目标已经完成",
    )

    result = await orchestrator._apply_decision(
        decision,
        task_state,
    )

    assert result["accepted"] is True
    assert result["terminal"] is True
    assert task_state.status == TaskStatus.COMPLETED


@pytest.mark.asyncio
async def test_complete_rejects_unfinished_subgoals(
    orchestrator,
    task_state,
):
    task_state.subgoals = [
        make_subgoal(
            "A",
            status=SubGoalStatus.COMPLETED,
        ),
        make_subgoal("B"),
    ]

    decision = PlannerDecision(
        decision=DecisionType.COMPLETE,
        reason="尝试提前完成",
    )

    result = await orchestrator._apply_decision(
        decision,
        task_state,
    )

    assert result["accepted"] is False
    assert task_state.status == TaskStatus.RUNNING


@pytest.mark.asyncio
async def test_terminate_marks_task_failed(
    orchestrator,
    task_state,
):
    decision = PlannerDecision(
        decision=DecisionType.TERMINATE,
        reason="任务无法继续",
    )

    result = await orchestrator._apply_decision(
        decision,
        task_state,
    )

    assert result["accepted"] is True
    assert result["terminal"] is True
    assert task_state.status == TaskStatus.FAILED


# ---------- Executor 派发 ----------

@pytest.mark.asyncio
async def test_dispatch_executor_updates_state(
    orchestrator,
    task_state,
):
    subgoal = make_subgoal("A")
    task_state.subgoals = [subgoal]

    expected_report = make_report(
        "A",
        ExecutionStatus.COMPLETED,
    )
    orchestrator._executor.reports = [expected_report]

    deps = BrowserDeps(
        client=FakeBrowserToolsClient(
            base_url="http://127.0.0.1:8080"
        ),
        run_id=task_state.run_id,
        session_id="fake-session-001",
    )

    report = await orchestrator._dispatch_executor(
        subgoal,
        task_state,
        deps,
    )

    assert report == expected_report
    assert subgoal.status == SubGoalStatus.RUNNING
    assert task_state.current_subgoal_id == "A"

    assert orchestrator._executor.executed_subgoals == ["A"]
    assert orchestrator._executor.received_start_urls == [
        "https://example.com"
    ]
    assert orchestrator._executor.received_deps == [deps]


# ---------- ExecutionReport 处理 ----------

@pytest.mark.asyncio
@pytest.mark.parametrize(
    "execution_status, expected_status",
    [
        (
            ExecutionStatus.COMPLETED,
            SubGoalStatus.COMPLETED,
        ),
        (
            ExecutionStatus.FAILED,
            SubGoalStatus.FAILED,
        ),
        (
            ExecutionStatus.BLOCKED,
            SubGoalStatus.BLOCKED,
        ),
        (
            ExecutionStatus.INTERRUPTED,
            SubGoalStatus.BLOCKED,
        ),
    ],
)
async def test_handle_execution_report_status_mapping(
    orchestrator,
    task_state,
    execution_status,
    expected_status,
):
    subgoal = make_subgoal(
        "A",
        status=SubGoalStatus.RUNNING,
    )
    task_state.subgoals = [subgoal]
    task_state.current_subgoal_id = "A"

    report = make_report("A", execution_status)

    await orchestrator._handle_execution_report(
        report,
        task_state,
    )

    assert subgoal.status == expected_status
    assert task_state.current_subgoal_id is None


@pytest.mark.asyncio
async def test_handle_report_rejects_unknown_subgoal(
    orchestrator,
    task_state,
):
    report = make_report(
        "UNKNOWN",
        ExecutionStatus.COMPLETED,
    )

    with pytest.raises(ValueError):
        await orchestrator._handle_execution_report(
            report,
            task_state,
        )


@pytest.mark.asyncio
async def test_handle_report_rejects_non_running_subgoal(
    orchestrator,
    task_state,
):
    task_state.subgoals = [make_subgoal("A")]

    report = make_report(
        "A",
        ExecutionStatus.COMPLETED,
    )

    with pytest.raises(ValueError):
        await orchestrator._handle_execution_report(
            report,
            task_state,
        )


# ---------- 就绪任务选择 ----------

def test_select_ready_subgoal(orchestrator, task_state):
    dependency = make_subgoal(
        "A",
        status=SubGoalStatus.COMPLETED,
    )
    ready = make_subgoal(
        "B",
        depends_on=["A"],
    )
    waiting = make_subgoal(
        "C",
        depends_on=["B"],
    )

    task_state.subgoals = [
        dependency,
        ready,
        waiting,
    ]

    selected = orchestrator._select_ready_subgoal(task_state)

    assert selected.subgoal_id == "B"


def test_select_ready_subgoal_returns_none(
    orchestrator,
    task_state,
):
    dependency = make_subgoal(
        "A",
        status=SubGoalStatus.RUNNING,
    )
    waiting = make_subgoal(
        "B",
        depends_on=["A"],
    )

    task_state.subgoals = [
        dependency,
        waiting,
    ]

    selected = orchestrator._select_ready_subgoal(task_state)

    assert selected is None


# ---------- 完整调度流程 ----------

@pytest.mark.asyncio
async def test_run_complete_workflow(orchestrator):
    subgoal = make_subgoal("A")

    orchestrator._planner.decisions = [
        PlannerDecision(
            decision=DecisionType.CONTINUE,
            reason="首次规划",
            subgoals=[subgoal],
        ),
        PlannerDecision(
            decision=DecisionType.COMPLETE,
            reason="目标完成",
        ),
    ]

    orchestrator._executor.reports = [
        make_report(
            "A",
            ExecutionStatus.COMPLETED,
        )
    ]

    result = await orchestrator.run(
        run_id="integration-test",
        goal="完成一个简单任务",
        start_url="https://example.com",
    )

    assert result["status"] == "completed"

    state = result["task_state"]

    assert state.status == TaskStatus.COMPLETED
    assert state.subgoals[0].status == SubGoalStatus.COMPLETED

    assert orchestrator._executor.executed_subgoals == ["A"]
    assert orchestrator._executor.received_start_urls == [
        "https://example.com"
    ]

    # 第一次规划没有执行报告，第二次规划收到上一次报告
    assert orchestrator._planner.received_reports[0] is None
    assert (
        orchestrator._planner.received_reports[1].status
        == ExecutionStatus.COMPLETED
    )

    # Planner 和 Executor 使用同一个 BrowserDeps
    planner_deps = orchestrator._planner.received_deps
    executor_deps = orchestrator._executor.received_deps

    assert len(planner_deps) == 2
    assert len(executor_deps) == 1

    assert planner_deps[0] is planner_deps[1]
    assert planner_deps[0] is executor_deps[0]

    # 验证 Session 创建参数
    client = FakeBrowserToolsClient.instances[-1]

    assert len(client.created_payloads) == 1

    payload = client.created_payloads[0]

    assert payload["client_request_id"] == "integration-test"
    assert payload["run_id"] == "integration-test"
    assert payload["project_id"] == "agent-project"
    assert payload["timeout_minutes"] == 30
    assert payload["start_url"] == "https://example.com"

    # 验证 Run 结束后释放资源
    assert client.stopped_sessions == ["fake-session-001"]
    assert client.closed is True
