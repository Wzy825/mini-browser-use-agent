import asyncio
from types import SimpleNamespace
from unittest.mock import AsyncMock

import pytest

from app.services.run_control import ReplanRequired, RunControl, RunStoppedError
from app.tools.browser_deps import BrowserDeps
from app.tools.browser_tools import act_on_page


@pytest.mark.asyncio
@pytest.mark.parametrize("decision", ["approve", "reject", "changed", "stop"])
async def test_approval_guards_real_action_boundary(decision):
    announced = asyncio.Event()
    async def notify(*args):
        announced.set()

    control = RunControl(notify)
    before = {"url": "https://example.org", "elements": [
        {"id": "e1", "role": "button", "name": "Submit"}
    ]}
    after = dict(before, url="https://example.org/elsewhere") if decision == "changed" else before
    client = SimpleNamespace(observe=AsyncMock(return_value=after), act=AsyncMock(return_value={}))
    deps = BrowserDeps(client, "run", "session", control=control, latest_observation=before)
    task = asyncio.create_task(act_on_page(SimpleNamespace(deps=deps), "click", element_id="e1"))
    await asyncio.wait_for(announced.wait(), 1)
    client.act.assert_not_awaited()
    with pytest.raises(ValueError):
        await control.resume()
    if decision == "stop":
        await control.stop()
        with pytest.raises(RunStoppedError):
            await task
    else:
        approval = control.approval
        await control.decide(approval, decision != "reject")
        if decision == "approve":
            await task
            client.act.assert_awaited_once()
        else:
            with pytest.raises(ReplanRequired):
                await task
            client.act.assert_not_awaited()
        with pytest.raises(ValueError):
            await control.decide(approval, True)


@pytest.mark.asyncio
async def test_resume_waits_for_go_commit_before_browser_action():
    reached = asyncio.Event()
    committed = asyncio.Event()
    control = RunControl()

    async def confirm(current):
        assert current()
        reached.set()
        await committed.wait()

    control.confirm_running = confirm
    await control.pause()
    await control.resume()

    async def act():
        async with control.operation():
            assert committed.is_set()

    action = asyncio.create_task(act())
    await asyncio.wait_for(reached.wait(), 1)
    assert not action.done() and control.active == 0
    committed.set()
    await asyncio.wait_for(action, 1)


@pytest.mark.asyncio
async def test_human_wait_keeps_context_and_requires_ws_release():
    observed = asyncio.Event()
    async def notify(*args):
        observed.set()

    control = RunControl(notify)
    control.read_holder = AsyncMock(return_value="agent")
    waiting = asyncio.create_task(control.wait_for_human("login"))
    await asyncio.wait_for(observed.wait(), 1)
    await control.takeover()
    with pytest.raises(ValueError):
        await control.resume()
    control.read_holder.return_value = "human:u1"
    with pytest.raises(ValueError):
        await control.release()
    assert not waiting.done()
    control.read_holder.return_value = "agent"
    await control.release()
    await asyncio.wait_for(waiting, 1)
    with pytest.raises(ReplanRequired):
        await control.checkpoint(0)
