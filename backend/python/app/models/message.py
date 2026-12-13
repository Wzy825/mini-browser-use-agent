
from datetime import datetime
from enum import Enum

from pydantic import BaseModel


class ExecuteStatus(str, Enum):
    COMPLETED = "completed"
    FAILED = "failed"
    BLOCKED = "blocked"

class AgentExecuteRequest(BaseModel):
    message_id: str
    run_id: str
    goal: str
    timestamp: datetime

class AgentExecuteResult(BaseModel):
    message_id: str
    run_id: str
    status: ExecuteStatus
    result: str
    error: str | None = None
    timestamp: datetime

