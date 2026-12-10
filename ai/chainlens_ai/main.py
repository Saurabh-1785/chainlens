import asyncio
import logging
import os
from contextlib import asynccontextmanager

import grpc
from fastapi import FastAPI

from . import chainlens_pb2_grpc as rpc
from .copilot import Copilot
from .gemini import Gemini
from .knowledge import Knowledge
from .tools import ToolRegistry

logger = logging.getLogger(__name__)


async def refresh_embeddings(knowledge, model):
    while True:
        try:
            await knowledge.embed_pending(model)
        except (RuntimeError, ValueError):
            logger.warning("Gemini embeddings are temporarily unavailable")
        except Exception:
            logger.warning("Knowledge embedding refresh did not complete")
        await asyncio.sleep(300)


@asynccontextmanager
async def lifespan(app: FastAPI):
    knowledge = Knowledge(os.environ.get("DATABASE_URL", "postgres://chainlens:chainlens@127.0.0.1:5432/chainlens?sslmode=disable"))
    key = os.environ.get("GEMINI_API_KEY")
    model = Gemini(
        key, os.environ.get("GEMINI_MODEL", "gemini-3.8-flash"),
        os.environ.get("GEMINI_EMBEDDING_MODEL", "gemini-embedding-001"),
        os.environ.get("GEMINI_URL", "https://generativelanguage.googleapis.com/v1beta"),
    ) if key else None
    address = os.environ.get("GO_TOOLS_TARGET", "127.0.0.1:9092")
    server = grpc.aio.server(options=[("grpc.max_receive_message_length", 65536)])
    async with grpc.aio.insecure_channel(address) as channel:
        try:
            await knowledge.open()
            rpc.add_CopilotServicer_to_server(Copilot(ToolRegistry(channel), knowledge, model), server)
            if not server.add_insecure_port(os.environ.get("AI_GRPC_ADDR", "127.0.0.1:9091")):
                raise RuntimeError("could not bind Copilot gRPC")
            await server.start()
            task = asyncio.create_task(refresh_embeddings(knowledge, model)) if model else None
            try:
                app.state.gemini_configured = model is not None
                yield
            finally:
                if task:
                    task.cancel()
                    await asyncio.gather(task, return_exceptions=True)
                await server.stop(2)
        finally:
            await knowledge.pool.close()
            if model:
                await model.client.aclose()


app = FastAPI(lifespan=lifespan)


@app.get("/health")
async def health():
    return {"status": "ok", "gemini_configured": app.state.gemini_configured}
