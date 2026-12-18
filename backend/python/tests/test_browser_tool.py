
from types import SimpleNamespace

import pytest

from app.tools.browser_deps import BrowserDeps
from app.tools.browser_tools import act_on_page


class FakeBrowserClient:
    def __init__(self, act_result):
        self.act_result = act_result
        self.act_calls = []

    async def act(self, session_id, payload):
        self.act_calls.append({
            "session_id": session_id,
            "payload": payload,
        })
        return self.act_result


@pytest.mark.asyncio
async def test_act_on_page_updates_latest_observation():
    """动作返回新页面观察结果时，应覆盖旧缓存。"""

    old_observation = {
        "title": "Home",
        "url": "https://example.com",
    }

    new_observation = {
        "title": "Details",
        "url": "https://example.com/details",
    }

    client = FakeBrowserClient(
        act_result={
            "status": "succeeded",
            "observed": new_observation,
        }
    )

    deps = BrowserDeps(
        client=client,
        run_id="run_test",
        session_id="session_test",
    )

    deps.latest_observation = old_observation

    ctx = SimpleNamespace(deps=deps)

    result = await act_on_page(
        ctx=ctx,
        action_type="open",
        url="https://example.com/details",
    )

    assert result["status"] == "succeeded"
    assert deps.latest_observation == new_observation
    assert deps.latest_observation["title"] == "Details"
    assert deps.latest_observation["url"] == "https://example.com/details"

    assert deps.step_no == 1


@pytest.mark.asyncio
async def test_act_on_page_clears_old_observation_when_no_new_observation():
    """动作没有返回新观察结果时，应清除旧缓存。"""

    old_observation = {
        "title": "Home",
        "url": "https://example.com",
    }

    client = FakeBrowserClient(
        act_result={
            "status": "succeeded",
        }
    )

    deps = BrowserDeps(
        client=client,
        run_id="run_test",
        session_id="session_test",
    )

    deps.latest_observation = old_observation

    ctx = SimpleNamespace(deps=deps)

    result = await act_on_page(
        ctx=ctx,
        action_type="open",
        url="https://example.com/details",
    )

    assert result["status"] == "succeeded"
    assert deps.latest_observation is None

    assert deps.step_no == 1
