import re

import httpx


class Gemini:
    def __init__(self, key: str, model: str, embedding_model: str, base_url: str):
        if not all(re.fullmatch(r"[a-zA-Z0-9_.-]+", value) for value in (model, embedding_model)):
            raise ValueError("invalid Gemini model name")
        self.client = httpx.AsyncClient(
            base_url=base_url.rstrip("/") + "/", headers={"x-goog-api-key": key},
            timeout=httpx.Timeout(10.0), follow_redirects=False,
        )
        self.model = model
        self.embedding_model = embedding_model

    async def _post(self, model: str, action: str, body: dict):
        try:
            reply = await self.client.post(f"models/{model}:{action}", json=body)
            reply.raise_for_status()
            return reply.json()
        except (httpx.HTTPError, ValueError) as failure:
            raise RuntimeError("Gemini request did not complete") from failure

    async def embed(self, text: str, task: str):
        body = {
            "model": f"models/{self.embedding_model}", "content": {"parts": [{"text": text}]},
            "taskType": task, "outputDimensionality": 768,
        }
        reply = await self._post(self.embedding_model, "embedContent", body)
        try:
            return reply["embedding"]["values"]
        except (KeyError, TypeError) as failure:
            raise RuntimeError("Gemini did not return an embedding") from failure

    async def generate(self, instruction: str, contents: list[dict], **extra):
        body = {
            "systemInstruction": {"parts": [{"text": instruction}]},
            "contents": contents, **extra,
        }
        reply = await self._post(self.model, "generateContent", body)
        try:
            return reply["candidates"][0]["content"]
        except (KeyError, IndexError, TypeError) as failure:
            raise RuntimeError("Gemini did not return a response") from failure
