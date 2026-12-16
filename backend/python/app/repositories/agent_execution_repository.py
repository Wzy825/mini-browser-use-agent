
from pathlib import Path
import sqlite3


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
            connection.execute(
                """
                CREATE TABLE IF NOT EXISTS agent_executions (
                    message_id TEXT PRIMARY KEY,
                    run_id TEXT NOT NULL,
                    status TEXT NOT NULL,
                    result_payload TEXT,
                    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
                    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
                )
                """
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

    def claim_or_get(self, message_id: str, run_id: str):
        """
        原子地尝试领取任务，并识别重复任务状态。

        started:
            首次领取成功，可以启动 AgentLoop。

        processing:
            任务已经被领取，但尚未完成。

        finished:
            任务已经完成，可以直接重新发布之前保存的结果。
        """
        with self._get_connection() as connection:
            cursor = connection.execute(
                """
                INSERT INTO agent_executions (
                    message_id,
                    run_id,
                    status
                )
                VALUES (?, ?, 'processing')
                ON CONFLICT(message_id) DO NOTHING
                """,
                (message_id, run_id),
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
                return "processing", execution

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
        result_payload: str,
    ):
        with self._get_connection() as connection:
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
                """,
                (result_payload, message_id, run_id),
            )

            if cursor.rowcount != 1:
                raise RuntimeError(
                    f"Failed to mark execution as finished: {message_id}"
                )
