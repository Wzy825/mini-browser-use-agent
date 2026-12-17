
from enum import Enum

from pydantic import BaseModel


class ExecutionStatus(str, Enum):
    COMPLETED = "completed"
    FAILED = "failed"
    BLOCKED = "blocked"
    INTERRUPTED = "interrupted"


class ExecutionReport(BaseModel):
    subgoal_id: str
    status: ExecutionStatus
    summary: str
    result: dict | None = None
