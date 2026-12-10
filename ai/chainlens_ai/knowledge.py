import hashlib
import json
import math
from pathlib import Path

from psycopg.rows import dict_row
from psycopg_pool import AsyncConnectionPool


def chunks(text: str, size: int = 170, overlap: int = 30):
    words = text.split()
    for start in range(0, len(words), size - overlap):
        yield " ".join(words[start:start + size])
        if start + size >= len(words):
            break


def vector_literal(values: list[float]) -> str:
    if len(values) != 768 or not all(math.isfinite(value) for value in values) or not any(values):
        raise ValueError("invalid embedding")
    return "[" + ",".join(str(value) for value in values) + "]"


class Knowledge:
    def __init__(self, dsn: str):
        self.pool = AsyncConnectionPool(dsn, min_size=0, max_size=4, open=False, kwargs={"row_factory": dict_row})

    async def open(self):
        await self.pool.open()
        async with self.pool.connection() as conn:
            await conn.execute("SELECT pg_advisory_xact_lock(634529004)")
            await conn.execute("CREATE EXTENSION IF NOT EXISTS vector")
            await conn.execute("""
                CREATE TABLE IF NOT EXISTS copilot_chunks (
                    id text PRIMARY KEY, title text NOT NULL, url text NOT NULL, body text NOT NULL,
                    embedding vector(768), embedding_model text,
                    search tsvector GENERATED ALWAYS AS (to_tsvector('english', title || ' ' || body)) STORED
                )
                """)
            docs = json.loads(Path(__file__).with_name("documents.json").read_text())
            for doc in docs:
                for body in chunks(doc["text"]):
                    identifier = hashlib.sha256((doc["url"] + "\n" + body).encode()).hexdigest()[:20]
                    await conn.execute("""
                        INSERT INTO copilot_chunks(id,title,url,body) VALUES (%s,%s,%s,%s)
                        ON CONFLICT (id) DO UPDATE SET title=EXCLUDED.title
                        """, (identifier, doc["title"], doc["url"], body))

    async def embed_pending(self, model):
        async with self.pool.connection() as conn:
            cursor = await conn.execute(
                "SELECT id, body FROM copilot_chunks WHERE embedding_model IS DISTINCT FROM %s ORDER BY id LIMIT 32",
                (model.embedding_model,),
            )
            pending = await cursor.fetchall()
        for row in pending:
            vector = vector_literal(await model.embed(row["body"], "RETRIEVAL_DOCUMENT"))
            async with self.pool.connection() as conn:
                await conn.execute(
                    "UPDATE copilot_chunks SET embedding=%s::vector, embedding_model=%s WHERE id=%s",
                    (vector, model.embedding_model, row["id"]),
                )

    async def retrieve(self, question: str, model=None):
        if model:
            try:
                vector = vector_literal(await model.embed(question, "RETRIEVAL_QUERY"))
                async with self.pool.connection() as conn:
                    cursor = await conn.execute("""
                        SELECT id,title,url,body FROM copilot_chunks
                        WHERE embedding_model=%s AND embedding IS NOT NULL
                        ORDER BY embedding <=> %s::vector LIMIT 4
                        """, (model.embedding_model, vector))
                    result = await cursor.fetchall()
                    if result:
                        return result
            except (ValueError, RuntimeError):
                pass
        async with self.pool.connection() as conn:
            cursor = await conn.execute("""
                SELECT id,title,url,body FROM copilot_chunks
                WHERE search @@ plainto_tsquery('english', %s)
                ORDER BY ts_rank(search, plainto_tsquery('english', %s)) DESC,id LIMIT 4
                """, (question, question))
            result = await cursor.fetchall()
            if result:
                return result
            # Individual terms still give useful matches for questions written as full sentences.
            cursor = await conn.execute("""
                SELECT id,title,url,body FROM copilot_chunks
                WHERE search @@ to_tsquery('english', (
                    SELECT string_agg(quote_literal(term),' | ')
                    FROM unnest(tsvector_to_array(to_tsvector('english', %s))) AS term
                ))
                ORDER BY ts_rank(search, plainto_tsquery('english', %s)) DESC,id LIMIT 4
                """, (question, question))
            return await cursor.fetchall()
