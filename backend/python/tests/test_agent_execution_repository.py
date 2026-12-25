import sqlite3
import json

import pytest

from app.repositories.agent_execution_repository import AgentExecutionRepository


def test_existing_database_gains_lease_columns(tmp_path):
    db_path = tmp_path / "executions.db"
    with sqlite3.connect(db_path) as connection:
        connection.execute("""
            CREATE TABLE agent_executions (
                message_id TEXT PRIMARY KEY,
                run_id TEXT NOT NULL,
                status TEXT NOT NULL,
                result_payload TEXT,
                created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
                updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
            )
        """)

    AgentExecutionRepository(str(db_path))
    AgentExecutionRepository(str(db_path))
    with sqlite3.connect(db_path) as connection:
        columns = {row[1] for row in connection.execute("PRAGMA table_info(agent_executions)")}
    assert {"owner_token", "lease_until"} <= columns


def test_live_claim_is_not_reclaimed_and_expired_claim_becomes_failed(tmp_path):
    db_path = tmp_path / "executions.db"
    repo = AgentExecutionRepository(str(db_path))
    interrupted_payload = '{"status":"failed","error":"worker interrupted"}'

    status, _ = repo.claim_or_get("m1", "r1", "owner-a", interrupted_payload, 60)
    assert status == "started"
    status, _ = repo.claim_or_get("m1", "r1", "owner-b", interrupted_payload, 60)
    assert status == "processing"

    # 模拟 Worker 长时间失联，避免测试真的等待租约到期。
    with sqlite3.connect(db_path) as connection:
        connection.execute("UPDATE agent_executions SET lease_until = 0 WHERE message_id = 'm1'")

    status, execution = repo.claim_or_get("m1", "r1", "owner-b", interrupted_payload, 60)
    assert status == "finished"
    assert execution["result_payload"] == interrupted_payload
    assert repo.get_by_message_id("m1")["result_payload"] == interrupted_payload

    # 老 Worker 恢复后不能覆盖已保存的中断结果。
    with pytest.raises(RuntimeError):
        repo.mark_finished("m1", "r1", "owner-a", '{"status":"completed"}')


def test_only_current_owner_can_renew_and_finish(tmp_path):
    repo = AgentExecutionRepository(str(tmp_path / "executions.db"))
    repo.claim_or_get("m1", "r1", "owner-a", "interrupted", 60)

    assert repo.renew_lease("m1", "r1", "owner-a", 60)
    assert not repo.renew_lease("m1", "r1", "owner-b", 60)
    with pytest.raises(RuntimeError):
        repo.mark_finished("m1", "r1", "owner-b", "wrong result")

    repo.mark_finished("m1", "r1", "owner-a", "correct result")
    status, execution = repo.claim_or_get("m1", "r1", "owner-c", "interrupted", 60)
    assert status == "finished"
    assert execution["result_payload"] == "correct result"


def test_stop_wins_before_finish_and_saved_result_is_replayed(tmp_path):
    repo = AgentExecutionRepository(str(tmp_path / "executions.db"))
    interrupted = json.dumps({"status": "failed", "error": "interrupted"})
    assert repo.claim_or_get("m1", "r1", "owner", interrupted, 60)[0] == "started"
    assert repo.request_stop("r1")
    payload = repo.mark_finished("m1", "r1", "owner", json.dumps({"status": "completed"}))
    assert json.loads(payload)["status"] == "canceled"
    status, execution = repo.claim_or_get("m1", "r1", "other", interrupted, 60)
    assert status == "finished"
    assert execution["result_payload"] == payload
    assert not repo.request_stop("r1")


def test_stopped_pending_run_cannot_be_claimed(tmp_path):
    repo = AgentExecutionRepository(str(tmp_path / "executions.db"))
    assert repo.request_stop("r1")
    assert repo.claim_or_get("m1", "r1", "owner", "interrupted", 60)[0] == "stopped"
