
import json
from urllib.parse import quote_plus


class MockBrowser:
    """用于测试 Executor 的模拟浏览器。"""

    def __init__(self):
        self.url = "https://example.test"
        self.title = "模拟搜索页面"

        self.elements = {
            "search_input": {
                "type": "input",
                "description": "搜索输入框",
                "value": "",
            },
            "search_button": {
                "type": "button",
                "description": "搜索按钮",
            },
        }

        self.search_result = None

    def get_page_state(self) -> str:
        """获取当前页面状态。"""
        state = {
            "url": self.url,
            "title": self.title,
            "elements": self.elements,
            "search_result": self.search_result,
        }

        return json.dumps(state, ensure_ascii=False, indent=2)

    def input_text(self, element_id: str, text: str) -> str:
        """向指定输入框输入文本。"""
        element = self.elements.get(element_id)

        if element is None:
            return f"操作失败：找不到元素 {element_id}"

        if element["type"] != "input":
            return f"操作失败：元素 {element_id} 不是输入框"

        element["value"] = text

        return f"已向 {element_id} 输入内容：{text}"

    def click_element(self, element_id: str) -> str:
        """点击指定页面元素。"""
        element = self.elements.get(element_id)

        if element is None:
            return f"操作失败：找不到元素 {element_id}"

        if element["type"] != "button":
            return f"操作失败：元素 {element_id} 不是按钮"

        if element_id == "search_button":
            query = self.elements["search_input"]["value"]

            if not query:
                return "操作失败：搜索内容不能为空"

            self.url = (
                "https://example.test/search?q="
                + quote_plus(query)
            )
            self.title = f"{query} - 搜索结果"
            self.search_result = f"这是关于「{query}」的模拟搜索结果。"

            return f"搜索成功：{query}"

        return f"已点击元素：{element_id}"


def register_mock_browser_tools(agent, browser: MockBrowser):
    """将模拟浏览器能力注册到 Pydantic AI Agent。"""

    @agent.tool_plain
    def get_page_state() -> str:
        """获取当前浏览器页面的 URL、标题和页面元素。"""
        return browser.get_page_state()

    @agent.tool_plain
    def input_text(element_id: str, text: str) -> str:
        """向页面中指定的输入框输入文本。"""
        return browser.input_text(element_id, text)

    @agent.tool_plain
    def click_element(element_id: str) -> str:
        """点击页面中指定的按钮。"""
        return browser.click_element(element_id)
