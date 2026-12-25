from dataclasses import dataclass, field
from typing import Any
from app.services.run_control import RunControl

from app.tools.browser_tools_client import BrowserToolsClient


@dataclass
class BrowserDeps:
    """
    单次 Run 的浏览器依赖。

    Planner 和 Executor 共享同一个 BrowserDeps，
    因此共享同一个 Browser Session 和 step_no。
    """

    client: BrowserToolsClient
    run_id: str
    session_id: str

    step_no: int = field(default=0)
    control: RunControl = field(default_factory=RunControl)
    epoch: int = 0
    confirm_sensitive: bool = False

    # 保存最近一次真实 Observe 响应。
    latest_observation: dict[str, Any] | None = None

    def next_step_no(self) -> int:
        """获取当前 Run 的下一个操作序号。"""
        self.step_no += 1
        return self.step_no
