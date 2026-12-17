
import asyncio
import logging

from app.messaging.rabbitmq_worker import RabbitMQWorker


logging.basicConfig(
    level=logging.INFO,
    format="%(asctime)s [%(levelname)s] %(name)s: %(message)s",
)


async def main():
    worker = RabbitMQWorker()
    await worker.start()


if __name__ == "__main__":
    asyncio.run(main())
