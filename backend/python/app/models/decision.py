
from enum import Enum

from pydantic import BaseModel, model_validator

from app.models.subgoal import SubGoal


class DecisionType(str, Enum):
    START = "start"
    CONTINUE = "continue"
    RETRY = "retry"
    REPLAN = "replan"
    WAIT_HUMAN = "wait_human"
    COMPLETE = "complete"
    TERMINATE = "terminate"


class PlannerDecision(BaseModel):
    decision: DecisionType
    reason: str
    subgoal_id: str | None = None
    subgoals: list[SubGoal] | None = None

    @model_validator(mode="after")
    def validate_decision(self):

        if self.decision == DecisionType.START:
            if self.subgoal_id is not None:
                raise ValueError("START does not accept subgoal_id")
            if not self.subgoals:
                raise ValueError("START requires at least one subgoal")

        elif self.decision == DecisionType.CONTINUE:
            if self.subgoal_id is not None:
                raise ValueError("CONTINUE does not accept subgoal_id")

        elif self.decision == DecisionType.RETRY:
            if not self.subgoal_id:
                raise ValueError("RETRY requires subgoal_id")
            if self.subgoals is not None:
                raise ValueError("RETRY does not accept subgoals")

        elif self.decision == DecisionType.REPLAN:
            if self.subgoal_id is not None:
                raise ValueError("REPLAN does not accept subgoal_id")
            if not self.subgoals:
                raise ValueError("REPLAN requires at least one subgoal")

        elif self.decision in {
            DecisionType.WAIT_HUMAN,
            DecisionType.COMPLETE,
            DecisionType.TERMINATE,
        }:
            if self.subgoal_id is not None or self.subgoals is not None:
                raise ValueError(
                    f"{self.decision.value} does not accept subgoal fields"
                )

        return self
