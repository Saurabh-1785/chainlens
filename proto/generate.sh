#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
python -m grpc_tools.protoc -I proto \
  --go_out=backend/internal/rpc/chainlensv1 --go_opt=paths=source_relative \
  --go-grpc_out=backend/internal/rpc/chainlensv1 --go-grpc_opt=paths=source_relative \
  --python_out=ai/chainlens_ai --grpc_python_out=ai/chainlens_ai proto/chainlens.proto
# The Python generator emits a top-level import even when the stubs live in a package.
python - <<'PY'
from pathlib import Path
path = Path("ai/chainlens_ai/chainlens_pb2_grpc.py")
path.write_text(path.read_text().replace("import chainlens_pb2 as", "from . import chainlens_pb2 as"))
PY
