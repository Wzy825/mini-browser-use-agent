
from datetime import datetime
from enum import Enum

from pydantic import BaseModel


class ExecuteStatus(str, Enum):
    RUNNING = "running"
    COMPLETED = "completed"
    CANCELED = "canceled"
    FAILED = "failed"
    BLOCKED = "blocked"

class AgentExecuteRequest(BaseModel):
    message_id: str
    run_id: str
    goal: str
    profile_id: str = ""
    confirm_sensitive: bool = False
    start_url: str = ""
    timestamp: datetime

class AgentExecuteResult(BaseModel):
    message_id: str
    run_id: str
    status: ExecuteStatus
    result: str
    error: str | None = None
    timestamp: datetime

class ControlAction(str, Enum):
    PAUSE = "pause"
    RESUME = "resume"
    STOP = "stop"
    TAKEOVER = "takeover"
    RELEASE = "release"
    APPROVE = "approve"
    REJECT = "reject"

class AgentControlRequest(BaseModel):
    message_id: str
    run_id: str
    action: ControlAction
    approval_id: str | None = None
    reason: str | None = None
    timestamp: datetime

class ControlEventType(str, Enum):
    PAUSED = "paused"
    RESUMED = "resumed"
    STOPPED = "stopped"
    WAIT_HUMAN = "wait_human"
    APPROVAL_REQUIRED = "approval_required"
    CONTROL_REJECTED = "control_rejected"

class AgentControlEvent(BaseModel):
    message_type: str = "control_event"
    message_id: str
    run_id: str
    event: ControlEventType
    request_id: str | None = None
    approval_id: str | None = None
    action: str | None = None
    description: str | None = None
    reason: str | None = None
    timestamp: datetime
