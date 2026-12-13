
from enum import Enum

from pydantic import BaseModel, Field


class SubGoalStatus(str, Enum):
    PENDING = "pending"
    RUNNING = "running"
    COMPLETED = "completed"
    FAILED = "failed"
    BLOCKED = "blocked"


class SubGoal(BaseModel):
    subgoal_id: str
    description: str
    expected_outcome: str
    constraints: list[str]
    depends_on: list[str] = Field(default_factory=list)
    status: SubGoalStatus = SubGoalStatus.PENDING
