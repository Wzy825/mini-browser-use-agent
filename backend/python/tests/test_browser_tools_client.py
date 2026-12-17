import pytest
import httpx

from app.tools.browser_tools_client import (
    BrowserToolsClient,
    BrowserToolsError,
)


@pytest.mark.asyncio
async def test_observe_returns_error():
    def mock_handler(request: httpx.Request) -> httpx.Response:
        return httpx.Response(
            200,
            json={
                "session_id": "session_123",
                "url": "",
                "title": "",
                "elements": [],
                "error": {
                    "code": "PAGE_NOT_ACCESSIBLE",
                    "message": "无法读取当前页面",
                    "retryable": True,
                },
            },
        )

    transport = httpx.MockTransport(mock_handler)

    client = BrowserToolsClient()
    await client._client.aclose()

    client._client = httpx.AsyncClient(
        transport=transport,
        base_url=client.base_url,
    )

    try:
        with pytest.raises(BrowserToolsError) as exc_info:
            await client.observe(
                session_id="session_123",
                payload={},
            )

        error = exc_info.value

        assert error.code == "PAGE_NOT_ACCESSIBLE"
        assert error.retryable is True
        assert error.status_code == 200
        assert error.details["message"] == "无法读取当前页面"

    finally:
        await client.close()

@pytest.mark.asyncio
async def test_act_returns_error():
    def mock_handler(request: httpx.Request) -> httpx.Response:
        return httpx.Response(
            200,
            json={
                "run_id": "run_123",
                "session_id": "session_123",
                "step_no": 1,
                "status": "failed",
                "error": {
                    "code": "ELEMENT_NOT_FOUND",
                    "message": "element not found",
                    "retryable": False,
                },
            },
        )

    transport = httpx.MockTransport(mock_handler)

    client = BrowserToolsClient()
    await client._client.aclose()

    client._client = httpx.AsyncClient(
        transport=transport,
        base_url=client.base_url,
    )

    try:
        with pytest.raises(BrowserToolsError) as exc_info:
            await client.act(
                session_id="session_123",
                payload={"action": "click"},
            )

        error = exc_info.value

        assert error.code == "ELEMENT_NOT_FOUND"
        assert error.retryable is False
        assert error.status_code == 200
        assert error.details["message"] == "element not found"

    finally:
        await client.close()

@pytest.mark.asyncio
async def test_http_500_error():
    def mock_handler(request: httpx.Request) -> httpx.Response:
        return httpx.Response(
            500,
            json={"message": "Internal Server Error"},
        )

    transport = httpx.MockTransport(mock_handler)

    client = BrowserToolsClient()
    await client._client.aclose()

    client._client = httpx.AsyncClient(
        transport=transport,
        base_url=client.base_url,
    )

    try:
        with pytest.raises(BrowserToolsError) as exc_info:
            await client.get_session("session_123")

        error = exc_info.value

        assert error.code == "HTTP_ERROR"
        assert error.status_code == 500
        assert error.retryable is True

    finally:
        await client.close()

@pytest.mark.asyncio
async def test_invalid_json_response():
    def mock_handler(request: httpx.Request) -> httpx.Response:
        return httpx.Response(
            200,
            text="This is not valid JSON",
        )

    transport = httpx.MockTransport(mock_handler)

    client = BrowserToolsClient()
    await client._client.aclose()

    client._client = httpx.AsyncClient(
        transport=transport,
        base_url=client.base_url,
    )

    try:
        with pytest.raises(BrowserToolsError) as exc_info:
            await client.get_session("session_123")

        error = exc_info.value

        assert error.code == "INVALID_RESPONSE"
        assert error.status_code == 200

    finally:
        await client.close()

@pytest.mark.asyncio
async def test_request_timeout():
    def mock_handler(request: httpx.Request) -> httpx.Response:
        raise httpx.ReadTimeout("Request timed out")

    transport = httpx.MockTransport(mock_handler)

    client = BrowserToolsClient()
    await client._client.aclose()

    client._client = httpx.AsyncClient(
        transport=transport,
        base_url=client.base_url,
    )

    try:
        with pytest.raises(BrowserToolsError) as exc_info:
            await client.get_session("session_123")

        error = exc_info.value

        assert error.code == "REQUEST_TIMEOUT"
        assert error.retryable is True

    finally:
        await client.close()

@pytest.mark.asyncio
async def test_connection_error():
    def mock_handler(request: httpx.Request) -> httpx.Response:
        raise httpx.ConnectError("Connection refused")

    transport = httpx.MockTransport(mock_handler)

    client = BrowserToolsClient()
    await client._client.aclose()

    client._client = httpx.AsyncClient(
        transport=transport,
        base_url=client.base_url,
    )

    try:
        with pytest.raises(BrowserToolsError) as exc_info:
            await client.get_session("session_123")

        error = exc_info.value

        assert error.code == "CONNECTION_ERROR"
        assert error.retryable is True

    finally:
        await client.close()