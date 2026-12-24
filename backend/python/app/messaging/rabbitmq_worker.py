
import asyncio
import json
import logging
from datetime import datetime, timezone
import uuid

import aio_pika
from aio_pika import DeliveryMode, ExchangeType, Message
from pydantic import ValidationError

from app.config import (
    RABBITMQ_CANCEL_QUEUE,
    RABBITMQ_CANCEL_ROUTING_KEY,
    RABBITMQ_EXECUTE_RETRY_QUEUE,
    RABBITMQ_EXECUTE_RETRY_ROUTING_KEY,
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
from app.repositories.agent_execution_repository import (
    AgentExecutionRepository,
)


logger = logging.getLogger(__name__)
LEASE_SECONDS = 120
HEARTBEAT_SECONDS = 20

class LeaseLostError(RuntimeError):
    pass

class RabbitMQWorker:

    def __init__(self):
        self._orchestrator = Orchestrator()
        self._execution_repository = AgentExecutionRepository()

    async def start(self):
        # 建立 RabbitMQ 连接
        connection = await aio_pika.connect_robust(RABBITMQ_URL)

        async with connection:
            channel = await connection.channel(
                publisher_confirms=True
            )

            # 一次只处理一条未 ACK 的消息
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

            retry_queue = await channel.declare_queue(
                RABBITMQ_EXECUTE_RETRY_QUEUE,
                durable=True,
                arguments={
                    "x-message-ttl": 5000,
                    "x-dead-letter-exchange": RABBITMQ_EXCHANGE,
                    "x-dead-letter-routing-key": RABBITMQ_EXECUTE_ROUTING_KEY,
                },
            )
            await retry_queue.bind(
                exchange,
                routing_key=RABBITMQ_EXECUTE_RETRY_ROUTING_KEY,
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

            cancel_channel = await connection.channel()
            await cancel_channel.set_qos(prefetch_count=1)

            cancel_exchange = await cancel_channel.declare_exchange(
                RABBITMQ_EXCHANGE,
                ExchangeType.DIRECT,
                durable=True,
            )
            cancel_queue = await cancel_channel.declare_queue(
                RABBITMQ_CANCEL_QUEUE,
                durable=True,
            )
            await cancel_queue.bind(
                cancel_exchange,
                routing_key=RABBITMQ_CANCEL_ROUTING_KEY,
            )

            logger.info("Python Agent Worker started")

            consumer_tasks = (
                asyncio.create_task(self._consume_execute(exchange, execute_queue)),
                asyncio.create_task(self._consume_cancel(cancel_queue)),
            )
            try:
                await asyncio.gather(*consumer_tasks)
            finally:
                for task in consumer_tasks:
                    task.cancel()
                await asyncio.gather(*consumer_tasks, return_exceptions=True)

    async def _consume_execute(self, exchange, execute_queue):
        async with execute_queue.iterator() as iterator:
            async for message in iterator:
                await self._handle_message(exchange, message)

    async def _consume_cancel(self, cancel_queue):
        async with cancel_queue.iterator() as iterator:
            async for message in iterator:
                await self._handle_cancel_message(message)

    async def _handle_cancel_message(self, message):
        try:
            payload = json.loads(message.body)
            run_id = payload["run_id"]
            if not isinstance(run_id, str) or not run_id.strip():
                raise ValueError("run_id is required")
        except (UnicodeDecodeError, ValueError, KeyError, TypeError):
            logger.exception("Invalid agent.cancel message")
            await message.reject(requeue=False)
            return

        try:
            await asyncio.to_thread(self._execution_repository.cancel_run, run_id)
        except Exception:
            logger.exception("Failed to cancel agent execution: run_id=%s", run_id)
            raise

        await message.ack()
        logger.info("Cancelled agent execution: run_id=%s", run_id)

    async def _publish_result(self, exchange, payload: str):
        """
        发布已经序列化的结果消息。

        payload 可以是刚生成的结果，也可以是从 SQLite
        读取出来的历史结果。
        """
        await exchange.publish(
            Message(
                body=payload.encode("utf-8"),
                content_type="application/json",
                delivery_mode=DeliveryMode.PERSISTENT,
            ),
            routing_key=RABBITMQ_RESULT_ROUTING_KEY,
            mandatory=True,
        )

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

        owner_token = uuid.uuid4().hex
        interrupted_payload = AgentExecuteResult(
            message_id=f"msg_{uuid.uuid4().hex}",
            run_id=request.run_id,
            status=ExecuteStatus.FAILED,
            result="",
            error="Agent execution interrupted after lease expired",
            timestamp=datetime.now(timezone.utc),
        ).model_dump_json()

        # 2. 查询或领取任务
        try:
            execution_status, execution = (
                self._execution_repository.claim_or_get(
                    message_id=request.message_id,
                    run_id=request.run_id,
                    owner_token=owner_token,
                    interrupted_payload=interrupted_payload,
                    lease_seconds=LEASE_SECONDS,
                )
            )
        except Exception:
            logger.exception(
                "Failed to claim execution: message_id=%s",
                request.message_id,
            )
            await message.nack(requeue=True)
            raise

        if execution_status == "cancelled":
            logger.info("ACKed cancelled request: run_id=%s", request.run_id)
            await message.ack()
            return

        # 3. 已经完成：直接重新发布之前保存的结果
        if execution_status == "finished":
            logger.info(
                "Execution already finished, republishing saved result: "
                "message_id=%s, run_id=%s",
                request.message_id,
                request.run_id,
            )

            try:
                await self._publish_result(
                    exchange,
                    execution["result_payload"],
                )
            except Exception:
                logger.exception(
                    "Failed to republish saved result: run_id=%s",
                    request.run_id,
                )
                await message.nack(requeue=True)
                raise

            await message.ack()

            logger.info(
                "ACKed duplicate finished request: message_id=%s",
                request.message_id,
            )
            return

        # 4. 已经有 Worker 在执行：不能重复启动 AgentLoop
        if execution_status == "processing":
            try:
                await self._defer_request(exchange, message)
            except Exception:
                logger.exception("Failed to defer processing request: run_id=%s", request.run_id)
                await message.nack(requeue=True)
                raise
            return

        # 5. 只有首次领取成功，才允许继续执行
        if execution_status != "started":
            logger.error(
                "Unexpected execution status: %s",
                execution_status,
            )
            await message.reject(requeue=False)
            return

        logger.info(
            "Execution claimed successfully: message_id=%s, run_id=%s",
            request.message_id,
            request.run_id,
        )

        # 6. 发布 RUNNING 状态通知
        running_response = AgentExecuteResult(
            message_id=f"msg_{uuid.uuid4().hex}",
            run_id=request.run_id,
            status=ExecuteStatus.RUNNING,
            result="",
            error=None,
            timestamp=datetime.now(timezone.utc),
        )

        try:
            await self._publish_result(
                exchange,
                running_response.model_dump_json(),
            )

            logger.info(
                "Published running status: run_id=%s",
                request.run_id,
            )

        except Exception:
            logger.exception(
                "Failed to publish running status: run_id=%s",
                request.run_id,
            )
            await message.nack(requeue=True)
            raise

        # 7. 执行 Orchestrator
        try:
            output = await self._run_with_heartbeat(request, owner_token)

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
                result = str(
                    output.get("reason", agent_status)
                )

            error = None

            if status != ExecuteStatus.COMPLETED:
                error = str(
                    output.get("reason", agent_status)
                )
        except LeaseLostError:
            logger.warning("Stopped agent after losing lease: run_id=%s", request.run_id)
            if await asyncio.to_thread(self._execution_repository.is_cancelled, request.run_id):
                await message.ack()
            else:
                await message.nack(requeue=True)
            return


        except Exception as exc:
            logger.exception(
                "Agent execution failed: run_id=%s",
                request.run_id,
            )

            status = ExecuteStatus.FAILED
            result = ""
            error = str(exc)

        # 8. 构造最终执行结果
        response = AgentExecuteResult(
            message_id=f"msg_{uuid.uuid4().hex}",
            run_id=request.run_id,
            status=status,
            result=result,
            error=error,
            timestamp=datetime.now(timezone.utc),
        )

        # 序列化一次，后续持久化和发布都使用同一份内容
        result_payload = response.model_dump_json()

        # 9. 先持久化最终结果，再发布
        try:
            self._execution_repository.mark_finished(
                message_id=request.message_id,
                run_id=request.run_id,
                result_payload=result_payload,
                owner_token=owner_token
            )

            logger.info(
                "Persisted final result: message_id=%s, run_id=%s",
                request.message_id,
                request.run_id,
            )

        except Exception:
            if await asyncio.to_thread(self._execution_repository.is_cancelled, request.run_id):
                logger.info("Discarded final result for cancelled run: run_id=%s", request.run_id)
                await message.ack()
                return
            logger.exception(
                "Failed to persist final result: run_id=%s",
                request.run_id,
            )
            await message.nack(requeue=True)
            raise

        # 10. 发布最终结果
        try:
            await self._publish_result(
                exchange,
                result_payload,
            )

            logger.info(
                "Published final result: run_id=%s, status=%s",
                request.run_id,
                status.value,
            )

        except Exception:
            logger.exception(
                "Failed to publish final result: run_id=%s",
                request.run_id,
            )

            # 结果已经持久化，原始请求不能 ACK。
            # 重投后会进入 finished 分支，直接补发结果。
            await message.nack(requeue=True)
            raise

        # 11. 结果发布成功后，ACK 原始请求
        await message.ack()

        logger.info(
            "ACKed execution request: message_id=%s, run_id=%s",
            request.message_id,
            request.run_id,
        )

    async def _heartbeat(self, message_id: str, run_id: str, owner_token: str):
        while True:
            await asyncio.sleep(HEARTBEAT_SECONDS)
            renewed = await asyncio.to_thread(
                self._execution_repository.renew_lease,
                message_id,
                run_id,
                owner_token,
                LEASE_SECONDS,
            )
            if not renewed:
                raise LeaseLostError(f"Execution lease lost: {message_id}")

    async def _run_with_heartbeat(self, request, owner_token):
        agent_task = asyncio.create_task(
            self._orchestrator.run(
                run_id=request.run_id,
                goal=request.goal,
                start_url=request.start_url,
            )
        )

        heartbeat_task = asyncio.create_task(
            self._heartbeat(request.message_id, request.run_id, owner_token)
        )

        try:
            done, _ = await asyncio.wait(
                {agent_task, heartbeat_task},
                return_when=asyncio.FIRST_COMPLETED
            )

            if heartbeat_task in done:
                agent_task.cancel()
                await asyncio.gather(agent_task, return_exceptions=True)
                await heartbeat_task
                raise LeaseLostError("Heartbeat stopped unexpectedly")

            return await agent_task
        finally:
            for task in (agent_task, heartbeat_task):
                if not task.done():
                    task.cancel()
            await asyncio.gather(
                agent_task, heartbeat_task, return_exceptions=True
            )

    async def _defer_request(self, exchange, message):
        await exchange.publish(
            Message(
                body=message.body,
                content_type=message.content_type or "application/json",
                delivery_mode=DeliveryMode.PERSISTENT,
            ),
            routing_key=RABBITMQ_EXECUTE_RETRY_ROUTING_KEY,
            mandatory=True,
        )
        await message.ack()
