import pytest

from app.repositories.agent_execution_repository import AgentExecutionRepository


def claim(repo, message_id="m1", run_id="r1", owner="owner-a"):
    return repo.claim_or_get(message_id, run_id, owner, "interrupted", 60)


def test_cancel_before_execute_prevents_claim(tmp_path):
    repo = AgentExecutionRepository(str(tmp_path / "executions.db"))

    # 取消事件可能比原始执行消息先到达。
    repo.cancel_run("r1")
    assert repo.is_cancelled("r1")
    assert claim(repo)[0] == "cancelled"
    assert repo.get_by_message_id("m1") is None


def test_cancel_active_execution_removes_row_and_fences_old_worker(tmp_path):
    repo = AgentExecutionRepository(str(tmp_path / "executions.db"))
    assert claim(repo)[0] == "started"

    # 取消标记必须先于执行记录清理持久化；重复取消应当安全。
    repo.cancel_run("r1")
    repo.cancel_run("r1")
    assert repo.is_cancelled("r1")
    assert repo.get_by_message_id("m1") is None
    assert not repo.renew_lease("m1", "r1", "owner-a", 60)
    with pytest.raises(RuntimeError):
        repo.mark_finished("m1", "r1", "owner-a", "late result")

    # RabbitMQ 以后再次投递旧请求，也不能重新启动 Agent。
    assert claim(repo)[0] == "cancelled"
    assert repo.get_by_message_id("m1") is None
