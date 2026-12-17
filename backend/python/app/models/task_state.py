from enum import Enum

from pydantic import BaseModel, Field

from app.models.subgoal import SubGoal


class TaskStatus(str, Enum):
    RUNNING = "running"
    COMPLETED = "completed"
    FAILED = "failed"
    BLOCKED = "blocked"


class SubGoalOutput(BaseModel):
    subgoal_id: str
    summary: str
    result: dict | None = None


class TaskState(BaseModel):
    run_id: str
    goal: str
    start_url: str

    status: TaskStatus = TaskStatus.RUNNING

    subgoals: list[SubGoal] = Field(default_factory=list)
    current_subgoal_id: str | None = None

    # 保存每个 SubGoal 的实际执行结果
    outputs: list[SubGoalOutput] = Field(default_factory=list)