"""Chat room and the image hooks."""

import asyncio

from websockets.asyncio.server import serve

import hooks
import room

async def main():
    async with serve(room.handle, "0.0.0.0", 8080):
        await asyncio.Future()


if __name__ == "__main__":
    hooks.start()
    asyncio.run(main())
