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