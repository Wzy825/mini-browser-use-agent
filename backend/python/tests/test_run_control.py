import asyncio

from app.services.run_control import RunControl, RunStoppedError


def test_pause_waits_for_active_operation_and_blocks_new_operations():
    async def scenario():
        control = RunControl()
        entered = asyncio.Event()
        release = asyncio.Event()
        second_entered = asyncio.Event()

        async def first():
            async with control.operation():
                entered.set()
                await release.wait()

        async def second():
            async with control.operation():
                second_entered.set()

        first_task = asyncio.create_task(first())
        await entered.wait()
        pause_task = asyncio.create_task(control.pause())
        await asyncio.sleep(0)
        second_task = asyncio.create_task(second())
        await asyncio.sleep(0)
        assert not pause_task.done()
        assert not second_entered.is_set()
        release.set()
        await pause_task
        assert not second_entered.is_set()
        await control.resume()
        await asyncio.gather(first_task, second_task)
        assert second_entered.is_set()

    asyncio.run(scenario())


def test_stop_wakes_paused_checkpoint():
    async def scenario():
        control = RunControl()
        await control.pause()
        waiting = asyncio.create_task(control.checkpoint())
        await asyncio.sleep(0)
        await control.stop()
        try:
            await waiting
        except RunStoppedError:
            return
        raise AssertionError("stopped checkpoint should raise")

    asyncio.run(scenario())
