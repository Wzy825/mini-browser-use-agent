
import asyncio
from urllib.parse import urlsplit
from ddgs.exceptions import DDGSException

from ddgs import DDGS
from langsmith import BaseModel
from pydantic import Field
from pydantic_ai import Agent


class SearchResult(BaseModel):
    title: str
    url: str
    snippet: str = ""

class SearchResponse(BaseModel):
    query: str
    results: list[SearchResult] = Field(default_factory=list)

    success: bool = True
    error: str | None = None

def _search_sync(
        query: str,
        max_results: int,
) -> SearchResponse:
    print(f"[SearchTools] query={query!r}, max_results={max_results}")
    
    try:
        raw_results = DDGS(timeout=10).text(
            query,
            max_results=max_results,
            backend="auto",
        )

    except DDGSException as e:
        return SearchResponse(
            query=query,
            success=False,
            error=f"Search failed: {e}",
        )
    

    results: list[SearchResult] = []
    seen_urls: set[str] = set()

    for item in raw_results:
        url = item.get("href","").strip()

        try:
            parsed_url = urlsplit(url=url)

            if (
                parsed_url.scheme not in {"http","https"}
                or not parsed_url.hostname
            ):
                continue

        except ValueError:
            continue

        if url in seen_urls:
            continue

        seen_urls.add(url)

        results.append(
            SearchResult(
                title= item.get("title",""),
                url=url,
                snippet=item.get("body","")
            )
        )

    return SearchResponse(
        query=query,
        results=results,
    )

async def search_web(
    query: str,
    max_results: int = 5,
) -> SearchResponse:
    """
    根据搜索关键词获取候选网站。

    返回网站标题、URL 和摘要。
    技术类网站优先使用准确的英文关键词。
    """

    query = query.strip()

    if not query:
        raise ValueError("Search query cannot be empty")

    if not 1 <= max_results <= 10:
        raise ValueError("max_results must be between 1 and 10")

    try:
        return await asyncio.wait_for(
            asyncio.to_thread(
                _search_sync,
                query,
                max_results,
            ),
            timeout=25,
        )

    except TimeoutError:
        return SearchResponse(
            query=query,
            success=False,
            error="Search timed out",
        )

def register_search_tools(agent: Agent) -> None:
    agent.tool_plain(search_web)