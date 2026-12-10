import os
from typing import Any

import grpc
from mcp.server.fastmcp import FastMCP
from mcp.types import ToolAnnotations
from pydantic import BaseModel

from .tools import ToolRegistry

mcp = FastMCP("ChainLens read-only blockchain tools")


class ToolEvidence(BaseModel):
    title: str
    url: str
    data: Any


async def read(tool, **args):
    async with grpc.aio.insecure_channel(os.environ.get("GO_TOOLS_TARGET", "127.0.0.1:9092")) as channel:
        payload, title, url = await ToolRegistry(channel).read(tool, args)
        return ToolEvidence(title=title, url=url, data=payload)


@mcp.tool(annotations=ToolAnnotations(readOnlyHint=True), structured_output=True)
async def transaction(chain: str, hash: str) -> ToolEvidence:
    """Decode the public transaction and return execution evidence."""
    return await read("transaction", chain=chain, hash=hash)


@mcp.tool(annotations=ToolAnnotations(readOnlyHint=True), structured_output=True)
async def balance(chain: str, address: str) -> ToolEvidence:
    """Read the native balance of a public address."""
    return await read("balance", chain=chain, address=address)


@mcp.tool(annotations=ToolAnnotations(readOnlyHint=True), structured_output=True)
async def realm_source(path: str) -> ToolEvidence:
    """Read public Gno source and static review notes."""
    return await read("realm_source", path=path)


if __name__ == "__main__":
    mcp.run(transport="stdio")
