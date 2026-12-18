
from types import SimpleNamespace

import pytest

from app.agent.executor import Executor
from app.models.report import ExecutionReport, ExecutionStatus
from app.models.subgoal import SubGoal
from app.tools.browser_deps import BrowserDeps


class FakeBrowserClient:
    async def observe(self, session_id, payload):
        return {
            "title": "Home",
            "url": "https://example.com",
        }

    async def act(self, session_id, payload):
        return {
            "status": "succeeded",
            "observed": {
                "title": "Details",
                "url": "https://example.com/details",
            },
        }


class FakeAgent:
    async def run(self, prompt, deps):
        # 模拟 Agent 首先观察首页
        home = await deps.client.observe(
            session_id=deps.session_id,
            payload={},
        )
        deps.latest_observation = home

        # 模拟 Agent 执行动作，打开详情页
        action_result = await deps.client.act(
            session_id=deps.session_id,
            payload={},
        )

        # 模拟 act_on_page 的缓存更新逻辑
        observed = action_result.get("observed")
        deps.latest_observation = (
            observed if isinstance(observed, dict) else None
        )

        return SimpleNamespace(
            output=ExecutionReport(
                subgoal_id="subgoal_1",
                status=ExecutionStatus.COMPLETED,
                summary="成功打开详情页",
                result={},
            )
        )


@pytest.mark.asyncio
async def test_executor_report_uses_latest_page_observation():
    executor = Executor.__new__(Executor)
    executor._agent = FakeAgent()

    deps = BrowserDeps(
        client=FakeBrowserClient(),
        run_id="run_test",
        session_id="session_test",
    )

    # 模拟 Planner 或上一个子目标留下的旧页面
    deps.latest_observation = {
        "title": "Old Page",
        "url": "https://old.example.com",
    }

    subgoal = SubGoal(
        subgoal_id="subgoal_1",
        description="打开详情页",
        expected_outcome="进入详情页",
        constraints=[],
    )

    report = await executor.execute(
        subgoal=subgoal,
        start_url="https://example.com",
        deps=deps,
    )

    assert report.subgoal_id == "subgoal_1"
    assert report.status == ExecutionStatus.COMPLETED

    assert report.result["page"] == {
        "title": "Details",
        "url": "https://example.com/details",
    }

    assert report.result["page"]["title"] != "Home"
    assert report.result["page"]["title"] != "Old Page"
