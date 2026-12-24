#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd -- "${SCRIPT_DIR}/.." && pwd)"

BINARY_PATH="${FLASHGATE_SMOKE_BINARY:-${REPO_ROOT}/build/flashgate-mcp}"
read_only=false
case "$#:${1:-}" in
  0:) ;;
  1:--read-only) read_only=true ;;
  *) printf '%s\n' 'Usage: smoke-jsonrpc.sh [--read-only]' >&2; exit 2 ;;
esac
STAMP="$-$(date +%s%N)"
REQUEST_PATH="${REPO_ROOT}/build/smoke-jsonrpc-${STAMP}-request.jsonl"
RESPONSE_PATH="${REPO_ROOT}/build/smoke-jsonrpc-${STAMP}-response.jsonl"
MOVE_SOURCE_RELATIVE="build/smoke-move-${STAMP}-source.txt"
MOVE_TARGET_RELATIVE="build/smoke-move-${STAMP}-target.txt"
MOVE_SOURCE_PATH="${REPO_ROOT}/${MOVE_SOURCE_RELATIVE}"
MOVE_TARGET_PATH="${REPO_ROOT}/${MOVE_TARGET_RELATIVE}"
READ_ONLY_WRITE_RELATIVE="build/smoke-readonly-${STAMP}-write.txt"
READ_ONLY_CREATE_RELATIVE="build/smoke-readonly-${STAMP}-directory"
READ_ONLY_DELETE_RELATIVE="build/smoke-readonly-${STAMP}-delete.txt"
READ_ONLY_COPY_SOURCE_RELATIVE="build/smoke-readonly-${STAMP}-copy-source.txt"
READ_ONLY_COPY_TARGET_RELATIVE="build/smoke-readonly-${STAMP}-copy-target.txt"
READ_ONLY_MOVE_SOURCE_RELATIVE="build/smoke-readonly-${STAMP}-move-source.txt"
READ_ONLY_MOVE_TARGET_RELATIVE="build/smoke-readonly-${STAMP}-move-target.txt"
READ_ONLY_WRITE_PATH="${REPO_ROOT}/${READ_ONLY_WRITE_RELATIVE}"
READ_ONLY_CREATE_PATH="${REPO_ROOT}/${READ_ONLY_CREATE_RELATIVE}"
READ_ONLY_DELETE_PATH="${REPO_ROOT}/${READ_ONLY_DELETE_RELATIVE}"
READ_ONLY_COPY_SOURCE_PATH="${REPO_ROOT}/${READ_ONLY_COPY_SOURCE_RELATIVE}"
READ_ONLY_COPY_TARGET_PATH="${REPO_ROOT}/${READ_ONLY_COPY_TARGET_RELATIVE}"
READ_ONLY_MOVE_SOURCE_PATH="${REPO_ROOT}/${READ_ONLY_MOVE_SOURCE_RELATIVE}"
READ_ONLY_MOVE_TARGET_PATH="${REPO_ROOT}/${READ_ONLY_MOVE_TARGET_RELATIVE}"

cleanup() {
  [[ -d "${CONFIG_DIR}" && ! -L "${CONFIG_DIR}" && -O "${CONFIG_DIR}" ]] || return 1
  rm -f "${CONFIG_PATH}" "${REQUEST_PATH}" "${RESPONSE_PATH}" "${MOVE_SOURCE_PATH}" "${MOVE_TARGET_PATH}" \
    "${READ_ONLY_WRITE_PATH}" "${READ_ONLY_DELETE_PATH}" "${READ_ONLY_COPY_SOURCE_PATH}" \
    "${READ_ONLY_COPY_TARGET_PATH}" "${READ_ONLY_MOVE_SOURCE_PATH}" "${READ_ONLY_MOVE_TARGET_PATH}"
  rm -rf "${READ_ONLY_CREATE_PATH}"
  rm -rf -- "${CONFIG_DIR:?}/audit"
  rmdir -- "${CONFIG_DIR}"
}
CONFIG_DIR="$(mktemp -d -- "${TMPDIR:-/tmp}/flashgate-config.XXXXXXXX")"
CONFIG_PATH="${CONFIG_DIR}/flashgate_config.toml"
trap cleanup EXIT

if [[ ! -x "${BINARY_PATH}" ]]; then
  echo "Binary not found or not executable: ${BINARY_PATH}" >&2
  echo "Run: go build -o build/flashgate-mcp ./cmd/server" >&2
  exit 1
fi

mkdir -p "${REPO_ROOT}/build"
(umask 077; python3 -c 'import json,sys; print("[files]\ndefault_root_id = \"work\"\n[files.work]\npath = " + json.dumps(sys.argv[1], ensure_ascii=False) + ("\nallowed_capabilities = [\"files.read\", \"files.write\"]\n[profiles]\nbase_profile_id = \"write\"" if sys.argv[2] == "false" else ""))' "${REPO_ROOT}" "$read_only" > "$CONFIG_PATH")

cat > "${REQUEST_PATH}" <<'JSONRPC'
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"smoke-test","version":"dev"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_directory","arguments":{"root_id":"work","path":"."}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"read_file","arguments":{"root_id":"work","path":"scripts/testdata/smoke-read.txt"}}}
{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"get_path_info","arguments":{"root_id":"work","path":"scripts/testdata/smoke-read.txt"}}}
{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"get_path_info","arguments":{"root_id":"work","path":"smoke-missing-path"}}}
JSONRPC

if [[ "$read_only" != "true" ]]; then
  printf '%s' 'move-smoke' > "${MOVE_SOURCE_PATH}"
  printf '%s\n' "{\"jsonrpc\":\"2.0\",\"id\":7,\"method\":\"tools/call\",\"params\":{\"name\":\"move_path\",\"arguments\":{\"source_root_id\":\"work\",\"target_root_id\":\"work\",\"source\":\"${MOVE_SOURCE_RELATIVE}\",\"target\":\"${MOVE_TARGET_RELATIVE}\"}}}" >> "${REQUEST_PATH}"
else
  printf '%s' 'read-only-smoke-fixture' > "${READ_ONLY_DELETE_PATH}"
  printf '%s' 'read-only-smoke-fixture' > "${READ_ONLY_COPY_SOURCE_PATH}"
  printf '%s' 'read-only-smoke-fixture' > "${READ_ONLY_MOVE_SOURCE_PATH}"
  cat >> "${REQUEST_PATH}" <<JSONRPC
{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"write_file","arguments":{"root_id":"work","path":"${READ_ONLY_WRITE_RELATIVE}","content":"blocked"}}}
{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"create_directory","arguments":{"root_id":"work","path":"${READ_ONLY_CREATE_RELATIVE}"}}}
{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"delete_path","arguments":{"root_id":"work","path":"${READ_ONLY_DELETE_RELATIVE}"}}}
{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"copy_path","arguments":{"source_root_id":"work","target_root_id":"work","source":"${READ_ONLY_COPY_SOURCE_RELATIVE}","target":"${READ_ONLY_COPY_TARGET_RELATIVE}"}}}
{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"move_path","arguments":{"source_root_id":"work","target_root_id":"work","source":"${READ_ONLY_MOVE_SOURCE_RELATIVE}","target":"${READ_ONLY_MOVE_TARGET_RELATIVE}"}}}
JSONRPC
fi

"${BINARY_PATH}" --config "$CONFIG_PATH" < "${REQUEST_PATH}" > "${RESPONSE_PATH}"

python3 - "${RESPONSE_PATH}" "${MOVE_TARGET_PATH}" "$REPO_ROOT" "$read_only" <<'PY'
import json
import os
import sys

response_path = sys.argv[1]
move_target_path = sys.argv[2]

with open(response_path, "r", encoding="utf-8") as handle:
    responses = [json.loads(line) for line in handle if line.strip()]

expected_response_count = 11 if sys.argv[4] == "true" else 7
if len(responses) != expected_response_count:
    raise SystemExit(f"Expected {expected_response_count} JSON-RPC responses, got {len(responses)}. Response file: {response_path}")

initialize = responses[0]
tools_list = responses[1]
list_directory = responses[2]
read_file = responses[3]
existing_path_info = responses[4]
missing_path_info = responses[5]

if initialize.get("id") != 1:
    raise SystemExit(f"Expected initialize response id 1, got {initialize.get('id')}")

protocol_version = initialize.get("result", {}).get("protocolVersion")
if protocol_version != "2025-11-25":
    raise SystemExit("Initialize response did not negotiate MCP 2025-11-25")

server_name = initialize.get("result", {}).get("serverInfo", {}).get("name")
if server_name != "flashgate":
    raise SystemExit(f"Expected serverInfo.name flashgate, got {server_name!r}")

if tools_list.get("id") != 2:
    raise SystemExit(f"Expected tools/list response id 2, got {tools_list.get('id')}")

tools = tools_list.get("result", {}).get("tools")
if not tools:
    raise SystemExit("tools/list response does not contain tools")

tool_names = [tool.get("name") for tool in tools]

expected_tools = [
    "list_directory",
    "read_file",
    "get_path_info",
]

if sys.argv[4] != "true":
    expected_tools.extend([
        "write_file",
        "create_directory",
        "delete_path",
        "copy_path",
        "move_path",
    ])

expected_tools.extend(["list_roots", "get_root_info"])

for expected_tool in expected_tools:
    if expected_tool not in tool_names:
        raise SystemExit(
            f"Expected tool {expected_tool!r} was not listed. Actual tools: {', '.join(tool_names)}"
        )

for tool_name in tool_names:
    if tool_name not in expected_tools:
        raise SystemExit(
            f"Unexpected tool {tool_name!r} was listed. Expected tools: {', '.join(expected_tools)}"
        )

if tool_names != expected_tools:
    raise SystemExit(
        f"Unexpected tool order. Expected: {', '.join(expected_tools)}. Actual: {', '.join(tool_names)}"
    )

def decode_call_tool_result(response, expected_id, expected_text=None):
    if response.get("id") != expected_id or "error" in response or not isinstance(response.get("result"), dict):
        raise SystemExit(f"Expected successful tools/call response id {expected_id}")
    result = response["result"]
    allowed_fields = {"content", "structuredContent", "isError"}
    unexpected = set(result) - allowed_fields
    if unexpected:
        raise SystemExit(f"tools/call result id {expected_id} has unexpected fields: {sorted(unexpected)}")
    content = result.get("content")
    if not isinstance(content, list) or len(content) != 1:
        raise SystemExit(f"tools/call result id {expected_id} content must contain exactly one block")
    block = content[0]
    if (not isinstance(block, dict) or set(block) != {"type", "text"} or
            block["type"] != "text" or not isinstance(block["text"], str)):
        raise SystemExit(f"tools/call result id {expected_id} contains an invalid text block")
    structured = result.get("structuredContent")
    if not isinstance(structured, dict):
        raise SystemExit(f"tools/call result id {expected_id} structuredContent must be an object")
    if expected_text is None:
        if json.loads(block["text"]) != structured:
            raise SystemExit(f"tools/call result id {expected_id} text and structuredContent differ")
    elif block["text"] != expected_text:
        raise SystemExit(f"tools/call result id {expected_id} does not contain the expected text payload")
    if result.get("isError", False) is not False:
        raise SystemExit(f"tools/call result id {expected_id} unexpectedly has isError=true")
    return structured

read_fixture = "scripts/testdata/smoke-read.txt"
with open(os.path.join(sys.argv[3], read_fixture), "rb") as handle:
    fixture_bytes = handle.read()
list_result = decode_call_tool_result(list_directory, 3, "See structuredContent for the result.")
read_result = decode_call_tool_result(read_file, 4, fixture_bytes.decode("utf-8"))
existing_result = decode_call_tool_result(existing_path_info, 5)
missing_result = decode_call_tool_result(missing_path_info, 6)
if not isinstance(list_result.get("entries"), list):
    raise SystemExit("list_directory did not return entries")
if read_result != {"size": len(fixture_bytes)}:
    raise SystemExit("read_file structuredContent must contain only the file size")
if existing_result.get("exists") is not True or existing_result.get("path") != read_fixture:
    raise SystemExit("get_path_info did not report the read fixture as existing")
if missing_result != {"path": "smoke-missing-path", "exists": False}:
    raise SystemExit("get_path_info did not report the missing path correctly")
if sys.argv[4] != "true":
    move_result = decode_call_tool_result(responses[6], 7)
    if move_result.get("moved") is not True:
        raise SystemExit("move_path did not return moved=true")
    if not os.path.isfile(move_target_path):
        raise SystemExit("move_path did not perform rename semantics")
else:
    for expected_id, response in enumerate(responses[6:11], start=7):
        error = response.get("error", {})
        if response.get("id") != expected_id or error.get("code") != -32602 or error.get("message") != "invalid params":
            raise SystemExit(f"Expected read-only-gated write tool id {expected_id} to return generic Invalid params")

print("JSON-RPC smoke test passed.")
print(f"Protocol version: {protocol_version}")
print(f"Tools: {', '.join(tool_names)}")
PY

if [[ "$read_only" == "true" ]]; then
  for expected_fixture in "${READ_ONLY_DELETE_PATH}" "${READ_ONLY_COPY_SOURCE_PATH}" "${READ_ONLY_MOVE_SOURCE_PATH}"; do
    if [[ ! -f "${expected_fixture}" ]]; then
      echo "Read-only smoke fixture was modified or removed: ${expected_fixture}" >&2
      exit 1
    fi
  done
  for unexpected_path in "${READ_ONLY_WRITE_PATH}" "${READ_ONLY_CREATE_PATH}" "${READ_ONLY_COPY_TARGET_PATH}" "${READ_ONLY_MOVE_TARGET_PATH}"; do
    if [[ -e "${unexpected_path}" ]]; then
      echo "Read-only smoke created an unexpected path: ${unexpected_path}" >&2
      exit 1
    fi
  done
fi

if [[ -n "${FLASHGATE_MCP_TEST_TARGET:-}" || -n "${FLASHGATE_MCP_TEST_OUTPUT:-}" ]]; then
  profile=write
  if [[ "$read_only" == true ]]; then
    profile=read
  fi
  python3 -I -B "$SCRIPT_DIR/mcp-stdio-matrix.py" --binary "$BINARY_PATH" --config "$CONFIG_PATH" \
    --profile "$profile" --target "${FLASHGATE_MCP_TEST_TARGET:?}" --output "${FLASHGATE_MCP_TEST_OUTPUT:?}"
fi
