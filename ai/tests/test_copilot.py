import json
import os
import unittest
from datetime import datetime, timedelta, timezone

import grpc
import httpx

from chainlens_ai import chainlens_pb2 as pb, chainlens_pb2_grpc as rpc
from chainlens_ai.copilot import Copilot
from chainlens_ai.gemini import Gemini
from chainlens_ai.knowledge import Knowledge, chunks
from chainlens_ai.tools import ToolRegistry


class TestTools(rpc.BlockchainToolsServicer):
    async def Read(self, request, context):
        if request.name != "balance":
            await context.abort(grpc.StatusCode.INVALID_ARGUMENT, "only balance in this fixture")
        return pb.ToolResponse(title="Native balance evidence", payload_json=b'{"amount":"40000","currency":"GNOT"}')


class TestKnowledge:
    async def retrieve(self, question, model):
        return [{"id": "protocol", "title": "Gno transaction docs", "url": "https://docs.gno.land/", "body": "Testnet wallets authorize payments."}]


class CopilotTests(unittest.IsolatedAsyncioTestCase):
    def test_chunking(self):
        self.assertEqual(list(chunks("a b c d e f", size=4, overlap=2)), ["a b c d", "c d e f"])

    async def test_structured_draft_and_role_tool_permissions(self):
        checked = {"planning": False, "answer": False}
        model = Gemini("fixture-key", "gemini-3.8-flash", "gemini-embedding-001", "https://gemini.invalid/v1beta")
        await model.client.aclose()
        async def provider(request):
            self.assertEqual(request.headers["x-goog-api-key"], "fixture-key")
            self.assertTrue(request.url.path.endswith(":generateContent"))
            body = json.loads(request.content)
            if "tools" in body:
                self.assertEqual([d["name"] for d in body["tools"][0]["functionDeclarations"]], ["balance"])
                checked["planning"] = True
                return httpx.Response(200, json={"candidates": [{"content": {"parts": [
                    {"functionCall": {"name": "incidents", "args": {}}},
                    {"functionCall": {"name": "balance", "args": {"chain": "gno", "address": "watch"}}},
                ]}}]})
            self.assertIn("responseJsonSchema", body["generationConfig"])
            evidence = json.loads(body["contents"][0]["parts"][0]["text"])["evidence"]
            self.assertEqual(len(evidence), 2)
            self.assertIn("Native balance evidence", [item["title"] for item in evidence])
            checked["answer"] = True
            proposal = dict(recipient="g1pjgrt39grq2qf7nflwr7eht5d7kwa64x66pctv", amount_ugnot="10",
                            max_ugnot="20", total_ugnot="200", interval_seconds="60",
                            expires_at=str(int((datetime.now(timezone.utc)+timedelta(hours=1)).timestamp())))
            answer = json.dumps(dict(answer="Review the proposed schedule.", citations=["doc-protocol", "unknown"], proposal=proposal))
            return httpx.Response(200, json={"candidates": [{"content": {"parts": [{"text": answer}]}}]})
        model.client = httpx.AsyncClient(base_url="https://gemini.invalid/v1beta/", headers={"x-goog-api-key": "fixture-key"},
                                         transport=httpx.MockTransport(provider))
        server = grpc.aio.server()
        rpc.add_BlockchainToolsServicer_to_server(TestTools(), server)
        port = server.add_insecure_port("127.0.0.1:0")
        await server.start()
        try:
            async with grpc.aio.insecure_channel(f"127.0.0.1:{port}") as channel:
                service = Copilot(ToolRegistry(channel), TestKnowledge(), model)
                result = await service.Ask(pb.AskRequest(role="automation", question="Draft a payment"), None)
            self.assertEqual(result.mode, "gemini")
            self.assertEqual(result.proposal.amount_ugnot, "10")
            self.assertEqual([item.id for item in result.evidence], ["doc-protocol"])
            self.assertTrue(all(checked.values()))
        finally:
            await server.stop(0)
            await model.client.aclose()

    @unittest.skipUnless(os.getenv("CHAINLENS_VECTOR_TEST_DSN"), "requires PostgreSQL with pgvector")
    async def test_real_vector_persistence_and_ranking(self):
        knowledge = Knowledge(os.environ["CHAINLENS_VECTOR_TEST_DSN"])
        model = Gemini("fixture-key", "gemini-3.8-flash", "gemini-embedding-001", "https://gemini.invalid/v1beta")
        await model.client.aclose()
        async def embeddings(request):
            body = json.loads(request.content)
            self.assertEqual(body["outputDimensionality"], 768)
            task = body["taskType"]
            text = body["content"]["parts"][0]["text"]
            index = 0 if task == "RETRIEVAL_QUERY" or "TransferFrom" in text else 1
            out = [0.0] * 768
            out[index] = 1
            return httpx.Response(200, json={"embedding": {"values": out}})
        model.client = httpx.AsyncClient(base_url="https://gemini.invalid/v1beta/", transport=httpx.MockTransport(embeddings))
        try:
            await knowledge.open()
            await knowledge.embed_pending(model)
            docs = await knowledge.retrieve("allowance", model)
            self.assertIn("ERC-20", docs[0]["title"])
            keyword = await knowledge.retrieve("What is Ethereum and gas and why is a receipt useful?")
            self.assertTrue(keyword)
        finally:
            await knowledge.pool.close()
            await model.client.aclose()
