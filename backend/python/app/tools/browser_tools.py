
from typing import Literal

from pydantic_ai import Agent, RunContext

from app.tools.browser_deps import BrowserDeps
from app.services.run_control import ReplanRequired


async def observe_page(
    ctx: RunContext[BrowserDeps],
) -> dict:
    """
    观察当前浏览器页面，获取页面内容和可交互元素。
    """

    return await refresh_page(ctx.deps)


async def refresh_page(deps):
    async with deps.control.tool_lock, deps.control.operation(deps.epoch):
        return await _observe(deps)


async def _observe(deps):
    step_no = deps.next_step_no()
    result = await deps.client.observe(
        session_id=deps.session_id,
        payload={
            "run_id": deps.run_id,
            "step_no": step_no,
            "include_frames": False,
        },
    )

    # 保存真实页面响应，供 Executor 提取最终结果。
    deps.latest_observation = result

    return result


async def act_on_page(
    ctx: RunContext[BrowserDeps],
    action_type: Literal["open", "click"],
    url: str | None = None,
    element_id: str | None = None,
) -> dict:
    """
    在当前浏览器页面执行操作。

    open：打开指定 URL。
    click：点击指定页面元素。
    """

    if action_type == "open" and not url:
        raise ValueError("open 操作必须提供 url")

    if action_type == "click" and not element_id:
        raise ValueError("click 操作必须提供 element_id")

    action = {
        "type": action_type,
    }

    if url is not None:
        action["url"] = url

    if element_id is not None:
        action["element_id"] = element_id

    deps = ctx.deps
    async with deps.control.tool_lock:
        await deps.control.checkpoint(deps.epoch)
        if action_type == "click":
            snapshot = deps.latest_observation or {}
            element = next((item for item in snapshot.get("elements") or []
                            if item.get("id") == element_id), None)
            if not element or not snapshot.get("url"):
                raise ReplanRequired("点击目标缺少页面观察，请重新观察")
            label = element.get("name", "").strip()
            names = {"submit", "提交", "确认提交", "delete", "删除", "pay", "支付", "send", "发送"}
            if deps.confirm_sensitive or label.casefold() in names:
                # IDs are scoped to an observation. Bind approval to the whole visible
                # form, including values, and refresh the observation after approval.
                key = (snapshot["url"], element.get("frame"), element.get("role"), label)
                await deps.control.require_approval(
                    key, f"{snapshot['url']} · 点击「{label}」", "click"
                )
                async with deps.control.operation(deps.epoch):
                    fresh = await _observe(deps)
                    if any(fresh.get(k) != snapshot.get(k)
                           for k in ("url", "title", "elements")):
                        raise ReplanRequired("审批期间页面或表单已变化，请重新规划")
                    return await _act(deps, action)
        async with deps.control.operation(deps.epoch):
            return await _act(deps, action)


async def _act(deps, action):
    step_no = deps.next_step_no()
    result = await deps.client.act(
        session_id=deps.session_id,
        payload={
            "run_id": deps.run_id,
            "step_no": step_no,
            "action": action,
        },
    )

    # 动作返回新观察结果时，更新缓存。
    # 没有新观察结果时，清除旧缓存，避免旧页面覆盖新页面。
    observed = (
        result.get("observed")
        if isinstance(result, dict)
        else None
    )

    deps.latest_observation = (
        observed
        if isinstance(observed, dict)
        else None
    )

    return result


def register_browser_tools(
    agent: Agent,
    allow_actions: bool = False,
) -> None:
    """
    注册真实浏览器工具。

    Planner：allow_actions=False，只能观察。
    Executor：allow_actions=True，可以观察和操作。
    """

    agent.tool(observe_page)

    if allow_actions:
        agent.tool(act_on_page)
