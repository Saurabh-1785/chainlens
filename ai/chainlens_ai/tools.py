import json

import grpc

from . import chainlens_pb2 as pb, chainlens_pb2_grpc as rpc


TOOLS = {
    "transaction": ("Decode a committed or pending blockchain transaction by chain and hash.", ("chain", "hash")),
    "balance": ("Read the native balance of a public wallet address on a supported chain.", ("chain", "address")),
    "portfolio": ("Read aggregate holdings and valuation of the watchlist.", ()),
    "incidents": ("Read recent watchlist security findings.", ()),
    "realm_source": ("Read a Gno realm's public files and existing static review notes.", ("path",)),
}


class ToolRegistry:
    def __init__(self, channel):
        self.remote = rpc.BlockchainToolsStub(channel)

    def declarations(self, names):
        return [
            {"name": name, "description": TOOLS[name][0], "parameters": {
                "type": "OBJECT", "properties": {arg: {"type": "STRING"} for arg in TOOLS[name][1]},
                "required": list(TOOLS[name][1]),
            }} for name in names
        ]

    async def read(self, name: str, arguments: dict):
        spec = TOOLS.get(name)
        if not spec or set(arguments) != set(spec[1]) or any(
            not isinstance(value, str) or not 1 <= len(value) <= 220 for value in arguments.values()
        ):
            raise ValueError("unsupported tool or arguments")
        try:
            response = await self.remote.Read(pb.ToolRequest(name=name, arguments=arguments), timeout=8)
            return json.loads(response.payload_json), response.title, response.url
        except (grpc.RpcError, ValueError) as failure:
            raise RuntimeError("blockchain evidence unavailable") from failure
