import json
from types import SimpleNamespace
from unittest.mock import AsyncMock, Mock

import pytest

from app.services.run_control import RunControlRegistry


@pytest.mark.asyncio
async def test_pause_and_resume_are_acknowledged_after_event(monkeypatch):
    monkeypatch.setenv("DEEPSEEK_API_KEY", "test-only")
    from app.messaging.rabbitmq_worker import RabbitMQWorker

    worker = RabbitMQWorker.__new__(RabbitMQWorker)
    worker._controls = RunControlRegistry()
    control = worker._controls.register("r1", None)
    worker._publish_result = AsyncMock()

    def message(action, message_id):
        return SimpleNamespace(
            body=json.dumps({"message_id": message_id, "run_id": "r1",
                             "action": action, "timestamp": "2026-01-01T00:00:00Z"}).encode(),
            ack=AsyncMock(), reject=AsyncMock(),
        )

    paused = message("pause", "m1")
    await worker._handle_control_message(None, paused)
    assert control.state == "paused"
    assert json.loads(worker._publish_result.await_args.args[1])["event"] == "paused"
    paused.ack.assert_awaited_once()

    resumed = message("resume", "m2")
    await worker._handle_control_message(None, resumed)
    assert control.state == "running"
    assert json.loads(worker._publish_result.await_args.args[1])["event"] == "resumed"
    resumed.ack.assert_awaited_once()


@pytest.mark.asyncio
async def test_stop_records_marker_and_stops_active_run(monkeypatch):
    monkeypatch.setenv("DEEPSEEK_API_KEY", "test-only")
    from app.messaging.rabbitmq_worker import RabbitMQWorker

    worker = RabbitMQWorker.__new__(RabbitMQWorker)
    worker._controls = RunControlRegistry()
    control = worker._controls.register("r1", None)
    worker._execution_repository = SimpleNamespace(request_stop=Mock(return_value=True))
    worker._publish_result = AsyncMock()
    message = SimpleNamespace(
        body=b'{"message_id":"m","run_id":"r1","action":"stop","timestamp":"2026-01-01T00:00:00Z"}',
        ack=AsyncMock(), reject=AsyncMock(),
    )
    await worker._handle_control_message(None, message)
    assert control.state == "stopped"
    worker._execution_repository.request_stop.assert_called_once_with("r1")
    assert json.loads(worker._publish_result.await_args.args[1])["event"] == "stopped"
