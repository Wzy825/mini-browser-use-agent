import os
from pathlib import Path

from dotenv import load_dotenv


# 获取 backend/python 目录
BASE_DIR = Path(__file__).resolve().parent.parent

# 加载 backend/python/.env
load_dotenv(BASE_DIR / ".env")


DEEPSEEK_API_KEY = os.getenv("DEEPSEEK_API_KEY")
DEEPSEEK_BASE_URL = os.getenv(
    "DEEPSEEK_BASE_URL",
    "https://api.deepseek.com",
)
DEEPSEEK_MODEL = os.getenv(
    "DEEPSEEK_MODEL",
    "deepseek-flash",
)


if not DEEPSEEK_API_KEY:
    raise ValueError("DEEPSEEK_API_KEY is not configured")

# RabbitMQ 配置
RABBITMQ_URL = os.getenv(
    "RABBITMQ_URL",
    "amqp://agent:123456@127.0.0.1:5672/"
)

RABBITMQ_EXCHANGE = "agent.exchange"
RABBITMQ_EXECUTE_QUEUE = "agent.execute"
RABBITMQ_RESULT_QUEUE = "agent.result"

RABBITMQ_EXECUTE_ROUTING_KEY = "agent.execute"
RABBITMQ_RESULT_ROUTING_KEY = "agent.result"

RABBITMQ_EXECUTE_RETRY_QUEUE = "agent.execute.retry"
RABBITMQ_EXECUTE_RETRY_ROUTING_KEY = "agent.execute.retry"

RABBITMQ_CANCEL_QUEUE = "agent.cancel"
RABBITMQ_CANCEL_ROUTING_KEY = "agent.cancel"

RABBITMQ_CONTROL_QUEUE = "agent.control"
RABBITMQ_CONTROL_ROUTING_KEY = "agent.control"

# RABBITMQ_STARTED_QUEUE = "agent.started"
# RABBITMQ_STARTED_ROUTING_KEY = "agent.started"

# Browser Tools 配置
BROWSER_TOOLS_BASE_URL = os.getenv(
    "BROWSER_TOOLS_BASE_URL",
    "http://127.0.0.1:8080",
)

BROWSER_PROJECT_ID = os.getenv(
    "BROWSER_PROJECT_ID",
    "agent-project",
)

BROWSER_SESSION_TIMEOUT_MINUTES = int(
    os.getenv("BROWSER_SESSION_TIMEOUT_MINUTES", "30")
)