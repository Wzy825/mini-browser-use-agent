import asyncio
from contextlib import asynccontextmanager
from uuid import uuid4


class RunStoppedError(Exception):
    pass


class ReplanRequired(Exception):
    pass


class RunControl:
    def __init__(self, notify=None):
        self.condition = asyncio.Condition()
        self.state = "running"
        self.active = 0
        self.epoch = 0
        self.notify = notify
        self.wait_kind = None
        self.read_holder = None
        self.keep_session = None
        self.confirm_running = None
        self.resume_barrier = None
        self.stopping = asyncio.Event()
        self.tool_lock = asyncio.Lock()
        self.event_lock = asyncio.Lock()
        self.approval = None
        self.decisions = {}
        self.denied = set()
        self.replies = {}

    async def checkpoint(self, epoch=None):
        while True:
            async with self.condition:
                await self._ready(epoch)
                barrier = self.resume_barrier
                if barrier is None:
                    return
            # The Go event consumer commits independently of RabbitMQ publisher confirms.
            # Do not hold the condition while waiting: stop must still drain operations.
            await barrier()
            async with self.condition:
                if self.resume_barrier is barrier:
                    self.resume_barrier = None

    async def _ready(self, epoch):
        await self.condition.wait_for(lambda: self.state != "paused")
        if self.state == "stopped":
            raise RunStoppedError()
        if epoch is not None and self.epoch != epoch:
            raise ReplanRequired("人工操作改变了页面，请重新观察")

    @asynccontextmanager
    async def operation(self, epoch=None):
        while True:
            await self.checkpoint(epoch)
            async with self.condition:
                if self.state == "running" and self.resume_barrier is None:
                    if epoch is not None and self.epoch != epoch:
                        raise ReplanRequired("页面已变化，请重新规划")
                    self.active += 1
                    break
        try:
            yield
        finally:
            async with self.condition:
                self.active -= 1
                self.condition.notify_all()

    async def pause(self, kind=None):
        async with self.condition:
            if self.state == "stopped":
                raise ValueError("run stopped")
            if self.wait_kind is not None and not (
                self.wait_kind == "human" and kind == "takeover"
            ):
                raise ValueError("run is already waiting for " + self.wait_kind)
            self.wait_kind = kind
            self.state = "paused"
            await self.condition.wait_for(lambda: self.active == 0)

    async def resume(self, *, released=False):
        async with self.condition:
            if self.state != "paused" or self.approval or (
                self.wait_kind != ("takeover" if released else None)
            ):
                raise ValueError("run cannot resume")
            self.wait_kind = None
            if released:
                self.epoch += 1
            if self.confirm_running:
                async def barrier():
                    await self.confirm_running(lambda: self.state == "running" and self.resume_barrier is barrier)
                self.resume_barrier = barrier
            self.state = "running"
            self.condition.notify_all()

    async def stop(self):
        async with self.condition:
            self.state = "stopped"
            self.stopping.set()
            self.condition.notify_all()
            await self.condition.wait_for(lambda: self.active == 0)

    @asynccontextmanager
    async def _running_event(self, epoch):
        # A user pause can win the race with a newly requested approval.
        # Wait outside event_lock so the resume handler can acquire it.
        while True:
            await self.checkpoint(epoch)
            async with self.event_lock:
                if self.state == "running" and self.epoch == epoch:
                    yield
                    return

    async def wait_for_human(self, description):
        async with self._running_event(self.epoch):
            await self.pause("human")
            await self.notify("wait_human", None, description, None)
        await self.checkpoint()

    async def takeover(self):
        if self.read_holder is None:
            raise ValueError("browser session is not ready")
        holder = await self.read_holder()
        if holder != "agent":
            raise ValueError("browser does not confirm agent lease")
        await self.pause("takeover")

    async def release(self):
        if self.read_holder is None or await self.read_holder() != "agent":
            raise ValueError("release the browser WebSocket lease first")
        await self.resume(released=True)

    async def require_approval(self, key, description, action):
        if key in self.denied:
            raise ReplanRequired("用户已驳回此操作")
        if self.approval:
            raise ReplanRequired("另一个操作正在等待审批")
        approval_id = uuid4().hex
        async with self._running_event(self.epoch):
            await self.pause("approval")
            self.approval = approval_id
            await self.notify("approval_required", approval_id, description, action)
        await self.checkpoint()
        if not self.decisions.pop(approval_id):
            self.denied.add(key)
            raise ReplanRequired("用户已驳回此操作")

    async def decide(self, approval_id, approved):
        if not approval_id or approval_id != self.approval:
            raise ValueError("approval mismatch")
        self.decisions[approval_id] = approved
        self.approval = None
        self.wait_kind = None
        await self.resume()


class RunControlRegistry(dict):
    def register(self, run_id, notify):
        if run_id in self:
            raise ValueError("run already registered")
        control = RunControl(notify)
        self[run_id] = control
        return control
