from types import SimpleNamespace
from unittest.mock import AsyncMock, Mock

import pytest


class FakeMessage:
    def __init__(self, body: bytes):
        self.body = body
        self.acks = 0
        self.rejects = []

    async def ack(self):
        self.acks += 1

    async def reject(self, *, requeue: bool):
        self.rejects.append(requeue)


@pytest.fixture
def worker(monkeypatch):
    monkeypatch.setenv("DEEPSEEK_API_KEY", "test-only")
    from app.messaging.rabbitmq_worker import RabbitMQWorker

    instance = RabbitMQWorker.__new__(RabbitMQWorker)
    from app.services.run_control import RunControlRegistry
    instance._controls = RunControlRegistry()
    instance._execution_repository = SimpleNamespace(cancel_run=Mock())
    return instance


@pytest.mark.asyncio
async def test_cancel_message_is_acked_after_database_write(worker):
    message = FakeMessage(b'{"run_id":"run_123"}')

    await worker._handle_cancel_message(message)

    worker._execution_repository.cancel_run.assert_called_once_with("run_123")
    assert message.acks == 1
    assert message.rejects == []


@pytest.mark.asyncio
@pytest.mark.parametrize("body", [b"not-json", b"{}", b'{"run_id":"  "}'])
async def test_invalid_cancel_message_is_rejected(worker, body):
    message = FakeMessage(body)

    await worker._handle_cancel_message(message)

    worker._execution_repository.cancel_run.assert_not_called()
    assert message.acks == 0
    assert message.rejects == [False]


@pytest.mark.asyncio
async def test_database_failure_does_not_ack_cancel_message(worker):
    worker._execution_repository.cancel_run.side_effect = RuntimeError("database unavailable")
    message = FakeMessage(b'{"run_id":"run_123"}')

    with pytest.raises(RuntimeError, match="database unavailable"):
        await worker._handle_cancel_message(message)

    assert message.acks == 0
    assert message.rejects == []


@pytest.mark.asyncio
async def test_agent_finishing_after_cancel_acks_old_execute_message(worker):
    worker._execution_repository.claim_or_get = Mock(return_value=("started", None))
    worker._execution_repository.mark_finished = Mock(
        side_effect=RuntimeError("execution row was deleted")
    )
    worker._execution_repository.is_cancelled = Mock(return_value=True)
    worker._publish_result = AsyncMock()
    worker._run_with_heartbeat = AsyncMock(return_value={"status": "completed"})
    message = FakeMessage(
        b'{"message_id":"msg_1","run_id":"run_123","goal":"test",'
        b'"start_url":"https://example.org","timestamp":"2026-01-01T00:00:00Z"}'
    )

    await worker._handle_message(None, message)

    assert message.acks == 1
    worker._execution_repository.is_cancelled.assert_called_once_with("run_123")
