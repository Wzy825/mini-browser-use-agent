from pathlib import Path
import sqlite3
import json

class AgentExecutionRepository:
    def __init__(self, db_path: str = "data/agent_execution.db"):
        self.db_path = Path(db_path)

        self.db_path.parent.mkdir(
            parents=True,
            exist_ok=True,
        )

        self._initialize_database()

    def _get_connection(self):
        connection = sqlite3.connect(
            self.db_path,
            timeout=10,
        )
        connection.row_factory = sqlite3.Row
        return connection

    def _initialize_database(self):
        with self._get_connection() as connection:
            connection.execute("BEGIN IMMEDIATE")

            connection.execute(
                """
                CREATE TABLE IF NOT EXISTS agent_executions (
                    message_id TEXT PRIMARY KEY,
                    run_id TEXT NOT NULL,
                    status TEXT NOT NULL,
                    result_payload TEXT,
                    owner_token TEXT,
                    lease_until INTEGER,
                    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
                    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
                )
                """
            )

            connection.execute(
                """
                CREATE TABLE IF NOT EXISTS cancelled_runs (
                    run_id TEXT PRIMARY KEY,
                    cancelled_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
                )
                """
            )

            connection.execute(
                """CREATE TABLE IF NOT EXISTS stopped_runs (
                    run_id TEXT PRIMARY KEY,
                    stopped_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
                )"""
            )

            columns = {
                row["name"]
                for row in connection.execute("PRAGMA table_info(agent_executions)")
            }

            if "owner_token" not in columns:
                connection.execute(
                    "ALTER TABLE agent_executions ADD COLUMN owner_token TEXT"
                )

            if "lease_until" not in columns:
                connection.execute(
                    "ALTER TABLE agent_executions ADD COLUMN lease_until INTEGER"
                )

    def get_by_message_id(self, message_id: str):
        with self._get_connection() as connection:
            row = connection.execute(
                """
                SELECT *
                FROM agent_executions
                WHERE message_id = ?
                """,
                (message_id,),
            ).fetchone()

            return dict(row) if row else None

    def cancel_run(self, run_id: str) -> None:
        with self._get_connection() as connection:
            connection.execute("BEGIN IMMEDIATE")

            connection.execute(
                """
                INSERT OR IGNORE INTO cancelled_runs (run_id)
                VALUES (?)
                """,
                (run_id,),
            )

            connection.execute(
                "DELETE FROM agent_executions WHERE run_id = ?",
                (run_id,),
            )

    def is_cancelled(self, run_id: str) -> bool:
        with self._get_connection() as connection:
            row = connection.execute(
                "SELECT 1 FROM cancelled_runs WHERE run_id = ?",
                (run_id,),
            ).fetchone()
            return row is not None

    def request_stop(self, run_id: str) -> bool:
        with self._get_connection() as connection:
            connection.execute("BEGIN IMMEDIATE")
            finished = connection.execute(
                "SELECT 1 FROM agent_executions WHERE run_id=? AND status='finished'",
                (run_id,),
            ).fetchone()
            if finished is not None:
                return False
            connection.execute("INSERT OR IGNORE INTO stopped_runs(run_id) VALUES(?)", (run_id,))
            return True

    def is_stopped(self, run_id: str) -> bool:
        with self._get_connection() as connection:
            return connection.execute(
                "SELECT 1 FROM stopped_runs WHERE run_id=?", (run_id,)
            ).fetchone() is not None

    def claim_or_get(
            self,
            message_id: str,
            run_id: str,
            owner_token: str,
            interrupted_payload: str,
            lease_seconds: int,
        ):
        if lease_seconds <= 0:
            raise ValueError("lease_seconds must be positive")

        with self._get_connection() as connection:
            connection.execute("BEGIN IMMEDIATE")

            cancelled = connection.execute(
                "SELECT 1 FROM cancelled_runs WHERE run_id = ?",
                (run_id,),
            ).fetchone()
            if cancelled is not None:
                return "cancelled", None

            stopped = connection.execute(
                "SELECT 1 FROM stopped_runs WHERE run_id=?", (run_id,)
            ).fetchone()
            existing = connection.execute(
                "SELECT status FROM agent_executions WHERE message_id=?",
                (message_id,),
            ).fetchone()
            if stopped is not None and existing is None:
                return "stopped", None

            cursor = connection.execute(
                """
                INSERT INTO agent_executions (
                    message_id,
                    run_id,
                    status,
                    owner_token,
                    lease_until
                )
                VALUES (?, ?, 'processing',?,unixepoch('now') + ?)
                ON CONFLICT(message_id) DO NOTHING
                """,
                (message_id, run_id,owner_token,lease_seconds),
            )

            # 本次成功插入，说明是第一次领取。
            if cursor.rowcount == 1:
                return "started", None

            # 已经存在记录，查询之前的执行状态。
            row = connection.execute(
                """
                SELECT *
                FROM agent_executions
                WHERE message_id = ?
                """,
                (message_id,),
            ).fetchone()

            if row is None:
                raise RuntimeError(
                    f"Execution record not found: {message_id}"
                )

            execution = dict(row)

            # 同一个 message_id 不允许对应不同的 run_id。
            if execution["run_id"] != run_id:
                raise ValueError(
                    f"Message ID {message_id} belongs to another run"
                )

            if execution["status"] == "processing":
                now = connection.execute("SELECT unixepoch('now')").fetchone()[0]
                lease_until = execution["lease_until"]

                if lease_until is not None and lease_until > now:
                    return "processing", execution

                if stopped is not None:
                    recovered = json.loads(interrupted_payload)
                    recovered["status"] = "canceled"
                    recovered["error"] = "stopped"
                    interrupted_payload = json.dumps(recovered)
                cursor = connection.execute(
                    """
                    UPDATE agent_executions
                    SET status = "finished",
                        result_payload = ?,
                        updated_at = CURRENT_TIMESTAMP
                    WHERE message_id = ?
                        AND run_id = ?
                        AND status = 'processing'
                        AND (lease_until IS NULL OR lease_until <= unixepoch('now'))
                    """,
                    (interrupted_payload,message_id,run_id),
                )
                if cursor.rowcount != 1:
                    raise RuntimeError(f"Failed to recover execution: {message_id}")

                execution["status"] = "finished"
                execution["result_payload"] = interrupted_payload
                return "finished", execution

            if execution["status"] == "finished":
                if not execution["result_payload"]:
                    raise RuntimeError(
                        f"Finished execution has no result payload: {message_id}"
                    )

                return "finished", execution

            raise RuntimeError(
                f"Unknown execution status: {execution['status']}"
            )

    def mark_finished(
        self,
        message_id: str,
        run_id: str,
        owner_token:str,
        result_payload: str,
    ):
        with self._get_connection() as connection:
            connection.execute("BEGIN IMMEDIATE")
            stopped = connection.execute(
                "SELECT 1 FROM stopped_runs WHERE run_id=?", (run_id,)
            ).fetchone()
            if stopped is not None:
                payload = json.loads(result_payload)
                payload["status"] = "canceled"
                payload["error"] = "stopped"
                result_payload = json.dumps(payload)
            cursor = connection.execute(
                """
                UPDATE agent_executions
                SET
                    status = 'finished',
                    result_payload = ?,
                    updated_at = CURRENT_TIMESTAMP
                WHERE message_id = ?
                  AND run_id = ?
                  AND status = 'processing'
                  AND owner_token = ?
                  AND lease_until > unixepoch('now')
                """,
                (result_payload, message_id, run_id, owner_token),
            )

            if cursor.rowcount != 1:
                raise RuntimeError(
                    f"Failed to mark execution as finished: {message_id}"
                )
            return result_payload

    def renew_lease(
        self,
        message_id: str,
        run_id: str,
        owner_token: str,
        lease_seconds: int,
    ) -> bool:
        if lease_seconds <= 0:
            raise ValueError("lease_seconds must be positive")

        with self._get_connection() as connection:
            cursor = connection.execute(
                """
                UPDATE agent_executions
                SET lease_until = unixepoch('now') + ?,
                    updated_at = CURRENT_TIMESTAMP
                WHERE message_id = ?
                    AND run_id = ?
                    AND status = "processing"
                    AND owner_token = ?
                    AND lease_until > unixepoch('now')
                """,
                (lease_seconds, message_id, run_id, owner_token)
            )
            return cursor.rowcount == 1
