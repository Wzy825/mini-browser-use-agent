from enum import Enum

from pydantic import BaseModel, Field

from app.models.subgoal import SubGoal

class TaskStatus(str, Enum):
    RUNNING = "running"
    COMPLETED = "completed"
    FAILED = "failed"
    BLOCKED = "blocked"

class TaskState(BaseModel):
    run_id: str
    goal: str
    start_url: str
    status: TaskStatus = TaskStatus.RUNNING
    subgoals: list[SubGoal] = Field(default_factory=list)
    current_subgoal_id: str | None = None