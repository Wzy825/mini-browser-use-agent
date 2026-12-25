import asyncio
from typing import Any

import httpx


class BrowserToolsError(Exception):
    def __init__(
            self,
            message:str,
            code: str = "UNKNOWN",
            retryable: bool = False,
            status_code: int | None = None,
            details: dict[str, Any] | None = None,
        ):
            super().__init__(message)
            self.code = code
            self.retryable = retryable
            self.status_code = status_code
            self.details = details or {}

    def __str__(self) -> str:
        return (
            f"BrowserToolsError("
            f"code={self.code}, "
            f"retryable={self.retryable}, "
            f"status_code={self.status_code}, "
            f"message={super().__str__()})"
        )
        

class BrowserToolsClient:

    def __init__(
        self,
        base_url: str = "http://127.0.0.1:8080",
        timeout: float = 30.0,
    ):
        self.base_url = base_url.rstrip("/")
        self._client = httpx.AsyncClient(
            base_url = self.base_url,
            timeout = httpx.Timeout(timeout)
        )

    async def create_session(
        self,
        payload: dict[str, Any],
    ) -> dict[str, Any]:
        return await self._request(
            method="POST",
            path="/api/v1/sessions",
            json=payload,
        )

    async def get_session(
        self,
        session_id: str,
    ) -> dict[str, Any]:
        return await self._request(
            method="GET",
            path=f"/api/v1/sessions/{session_id}",
    )

    async def observe(
        self,
        session_id: str,
        payload: dict[str, Any],
    ) -> dict[str, Any]:

        data = await self._request(
            method="POST",
            path=f"/api/v1/sessions/{session_id}/observe",
            json=payload,
        )

        error = data.get("error")

        if isinstance(error, dict):
            raise BrowserToolsError(
                message=error.get(
                    "message",
                    "Browser page observation failed",
                ),
                code=error.get("code", "OBSERVE_FAILED"),
                retryable=error.get("retryable", False),
                status_code=200,
                details=error,
            )

        elif error is not None:
            raise BrowserToolsError(
                message=str(error),
                code="OBSERVE_FAILED",
                status_code=200,
                details={"raw_error": error},
            )

        return data

    async def act(
        self,
        session_id: str,
        payload: dict[str, Any],
    ) -> dict[str, Any]:

        data = await self._request(
            method="POST",
            path=f"/api/v1/sessions/{session_id}/act",
            json=payload,
        )

        if data.get("status") == "failed":
            error = data.get("error")

            if isinstance(error, dict):
                raise BrowserToolsError(
                    message=error.get(
                        "message",
                        "Browser action failed",
                    ),
                    code=error.get("code", "ACTION_FAILED"),
                    retryable=error.get("retryable", False),
                    status_code=200,
                    details=error,
                )

            raise BrowserToolsError(
                message=str(error or "Browser action failed"),
                code="ACTION_FAILED",
                status_code=200,
                details={"raw_error": error},
            )

        return data

    async def wait_run_running(self, run_id: str, current):
        async with asyncio.timeout(30):
            while current():
                details = await self._request("GET", f"/runs/{run_id}")
                if details.get("status") == "running":
                    return
                if details.get("status") not in {"paused", "blocked"}:
                    raise BrowserToolsError("run cannot resume", code="INVALID_RUN_STATE")
                await asyncio.sleep(0.15)

    async def keep_run_session(self, run_id: str, session_id: str):
        return await self._request("POST", f"/runs/{run_id}/sessions/{session_id}/heartbeat")

    async def stop_session(
        self,
        session_id: str,
    ) -> dict[str, Any]:
        return await self._request(
            method="PATCH",
            path=f"/api/v1/sessions/{session_id}",
        )

    async def _request(
            self,
            method: str,
            path: str,
            **kwargs,
    ) -> dict[str, Any]:

        try:
            response = await self._client.request(
                method=method,
                url = path,
                **kwargs,
            )

        except httpx.TimeoutException as exc:
            raise BrowserToolsError(
                message=f"Browser API 请求超时: {exc}",
                code="REQUEST_TIMEOUT",
                retryable=True,
            ) from exc

        except httpx.RequestError as exc:
            raise BrowserToolsError(
                message=f"无法连接 Browser API: {exc}",
                code="CONNECTION_ERROR",
                retryable=True,
            ) from exc

        try:
            data = response.json()

        except ValueError as exc:
            raise BrowserToolsError(
                message="Browser API 返回了无效 JSON",
                code="INVALID_RESPONSE",
                status_code=response.status_code,
            ) from exc

        if isinstance(data, dict):
            error = data.get("error")

            if isinstance(error, dict):
                raise BrowserToolsError(
                    message=error.get(
                        "message",
                        "Browser API 请求失败",
                    ),
                    code = error.get("code","UNKNOWN"),
                    retryable=error.get("retryable", False),
                    status_code=response.status_code,
                    details=error,
            )

            elif error is not None:
                raise BrowserToolsError(
                    message=str(error),
                    code="UNKNOWN",
                    status_code=response.status_code,
                    details={"raw_error": error},
                )

        if not isinstance(data, dict):
            raise BrowserToolsError(
                message="Browser API 返回的数据不是 JSON 对象",
                code="INVALID_RESPONSE",
                status_code=response.status_code,
            )

        if response.is_error:
            raise BrowserToolsError(
                message=f"HTTP 请求失败: {response.status_code}",
                code="HTTP_ERROR",
                retryable=response.status_code >= 500,
                status_code=response.status_code,
            )

        return data

    async def close(self):
        await self._client.aclose()
