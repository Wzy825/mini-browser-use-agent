import logging
from datetime import datetime, timezone
import uuid

import aio_pika
from aio_pika import DeliveryMode, ExchangeType, Message
from pydantic import ValidationError

from app.config import (
    RABBITMQ_URL,
    RABBITMQ_EXCHANGE,
    RABBITMQ_EXECUTE_QUEUE,
    RABBITMQ_RESULT_QUEUE,
    RABBITMQ_EXECUTE_ROUTING_KEY,
    RABBITMQ_RESULT_ROUTING_KEY,
)
from app.models.message import (
    AgentExecuteRequest,
    AgentExecuteResult,
    ExecuteStatus,
)
from app.orchestrator.orchestrator import Orchestrator


logger = logging.getLogger(__name__)


class RabbitMQWorker:

    def __init__(self):
        self._orchestrator = Orchestrator()

    async def start(self):
        # 建立 RabbitMQ 连接
        connection = await aio_pika.connect_robust(RABBITMQ_URL)

        async with connection:
            channel = await connection.channel(
                publisher_confirms=True
            )

            # 一次只处理一条消息
            await channel.set_qos(prefetch_count=1)

            # 声明交换机
            exchange = await channel.declare_exchange(
                RABBITMQ_EXCHANGE,
                ExchangeType.DIRECT,
                durable=True,
            )

            # 声明请求队列
            execute_queue = await channel.declare_queue(
                RABBITMQ_EXECUTE_QUEUE,
                durable=True,
            )

            # 声明结果队列
            await channel.declare_queue(
                RABBITMQ_RESULT_QUEUE,
                durable=True,
            )

            # 绑定请求队列
            await execute_queue.bind(
                exchange,
                routing_key=RABBITMQ_EXECUTE_ROUTING_KEY,
            )

            logger.info("Python Agent Worker started")

            # 持续消费 Go 发来的请求
            async with execute_queue.iterator() as queue_iterator:
                async for message in queue_iterator:
                    await self._handle_message(exchange, message)

    async def _handle_message(self, exchange, message):

        # 1. 解析 Go 发来的请求
        try:
            request = AgentExecuteRequest.model_validate_json(
                message.body
            )
        except ValidationError:
            logger.exception("Invalid AgentExecuteRequest")
            await message.reject(requeue=False)
            return

        logger.info(
            "Received request: message_id=%s, run_id=%s",
            request.message_id,
            request.run_id,
        )

        # 2. 构造 running 状态通知
        running_response = AgentExecuteResult(
            message_id=f"msg_{uuid.uuid4().hex}",
            run_id=request.run_id,
            status=ExecuteStatus.RUNNING,
            result="",
            error=None,
            timestamp=datetime.now(timezone.utc),
        )

        # 3. 先发布 running 通知
        try:
            await exchange.publish(
                Message(
                    body=running_response.model_dump_json().encode("utf-8"),
                    content_type="application/json",
                    delivery_mode=DeliveryMode.PERSISTENT,
                ),
                routing_key=RABBITMQ_RESULT_ROUTING_KEY,
                mandatory=True,
            )

            logger.info(
                "Published running status: run_id=%s",
                request.run_id,
            )

        except Exception:
            logger.exception("Failed to publish running status")
            await message.nack(requeue=True)
            raise

        # 5. 执行 Orchestrator
        try:
            output = await self._orchestrator.run(
                run_id=request.run_id,
                goal=request.goal,
                start_url=request.start_url,
            )

            agent_status = output.get("status", "failed")

            status_mapping = {
                "completed": ExecuteStatus.COMPLETED,
                "failed": ExecuteStatus.FAILED,
                "blocked": ExecuteStatus.BLOCKED,
            }

            status = status_mapping.get(
                agent_status,
                ExecuteStatus.FAILED,
            )

            task_state = output.get("task_state")

            if task_state is not None:
                result = task_state.model_dump_json()
            else:
                result = str(output.get("reason", agent_status))

            error = None

            if status != ExecuteStatus.COMPLETED:
                error = str(output.get("reason", agent_status))

        except Exception as exc:
            logger.exception("Agent execution failed")

            status = ExecuteStatus.FAILED
            result = ""
            error = str(exc)

        # 6. 构造最终执行结果
        response = AgentExecuteResult(
            message_id=f"msg_{uuid.uuid4().hex}",
            run_id=request.run_id,
            status=status,
            result=result,
            error=error,
            timestamp=datetime.now(timezone.utc),
        )

        # 7. 发布最终结果
        try:
            await exchange.publish(
                Message(
                    body=response.model_dump_json().encode("utf-8"),
                    content_type="application/json",
                    delivery_mode=DeliveryMode.PERSISTENT,
                ),
                routing_key=RABBITMQ_RESULT_ROUTING_KEY,
                mandatory=True,
            )

            logger.info(
                "Published final result: run_id=%s, status=%s",
                request.run_id,
                status.value,
            )

        except Exception:
            logger.exception("Failed to publish final AgentExecuteResult")

            # 终态结果没有成功发布，原始任务不能 ACK
            await message.nack(requeue=True)
            raise

        # 8. 终态结果发布成功后，ACK 原始请求
        await message.ack()

        logger.info(
            "ACKed execution request: message_id=%s, run_id=%s",
            request.message_id,
            request.run_id,
        )