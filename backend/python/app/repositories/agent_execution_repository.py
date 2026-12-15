
from pathlib import Path
import sqlite3


class AgentExecutionRepository:
    def __init__(self, db_path: str="data/agent_execution.db"):
        self.db_path = Path(db_path)

        self.db_path.parent.mkdir(
            parents=True,
            exist_ok=True,
        )

    def _get_connection(self):
        connection = sqlite3.connect(
            self.db_path,
            timeout=10,
        )

        connection.row_factory = sqlite3.Row
        return connection

    def _initialze_database(self):
        with self._get_connection() as connection:
            connection.execute(
                
            )