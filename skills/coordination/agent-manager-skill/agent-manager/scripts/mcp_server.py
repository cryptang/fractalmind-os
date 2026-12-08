#!/usr/bin/env python3
"""Stdio MCP server for managing local tmux agents via agent-manager.

Zero third-party dependencies (Python 3.9+ stdlib only). Supports both
newline-delimited JSON-RPC 2.0 (MCP standard stdio transport) and
Content-Length framed JSON-RPC.
"""

from __future__ import annotations

import argparse
import json
import os
import subprocess
import sys
from pathlib import Path
from typing import Any, Callable, Dict, List, Optional, Tuple

SCRIPTS_DIR = Path(__file__).resolve().parent
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))

from repo_root import get_repo_root  # noqa: E402


SERVER_NAME = "agent-manager-mcp"
SERVER_VERSION = "0.1.0"
SUPPORTED_PROTOCOL_VERSIONS = ("2025-06-18", "2025-03-26", "2024-11-05")

DEFAULT_EXTRA_PATHS = (
    "/opt/homebrew/bin",
    "/usr/local/bin",
    str(Path.home() / ".local" / "bin"),
    str(Path.home() / ".cursor" / "bin"),
    str(Path.home() / "bin"),
)


def default_repo_root() -> Path:
    env_root = (os.environ.get("AGENT_MANAGER_REPO_ROOT") or "").strip()
    if env_root:
        return Path(env_root).expanduser().resolve()
    return get_repo_root()


def default_agent_manager_script() -> Path:
    return SCRIPTS_DIR / "main.py"


def build_subprocess_env(base_env: Optional[Dict[str, str]] = None) -> Dict[str, str]:
    env = dict(os.environ if base_env is None else base_env)
    existing_parts = [p for p in env.get("PATH", "").split(os.pathsep) if p]
    merged: List[str] = []
    for p in list(DEFAULT_EXTRA_PATHS) + existing_parts:
        if p and p not in merged:
            merged.append(p)
    env["PATH"] = os.pathsep.join(merged)
    env.setdefault("PYTHONUNBUFFERED", "1")
    return env


def _require_nonempty_str(args: Dict[str, Any], key: str) -> str:
    value = args.get(key)
    if not isinstance(value, str) or not value.strip():
        raise ValueError(f"'{key}' must be a non-empty string")
    return value.strip()


def _optional_bool(args: Dict[str, Any], key: str, default: bool) -> bool:
    value = args.get(key, default)
    if not isinstance(value, bool):
        raise ValueError(f"'{key}' must be a boolean")
    return value


def _optional_int(
    args: Dict[str, Any],
    key: str,
    default: int,
    *,
    min_value: int,
    max_value: int,
) -> int:
    value = args.get(key, default)
    if isinstance(value, bool) or not isinstance(value, int):
        raise ValueError(f"'{key}' must be an integer")
    return max(min_value, min(max_value, value))


class AgentManagerMCP:
    def __init__(
        self,
        *,
        repo_root: Path,
        agent_manager_script: Optional[Path] = None,
        python_bin: Optional[str] = None,
        runner: Optional[Callable[..., subprocess.CompletedProcess]] = None,
        non_destructive: bool = False,
    ) -> None:
        self.repo_root = repo_root
        self.agent_manager_script = agent_manager_script or default_agent_manager_script()
        self.python_bin = python_bin or sys.executable or "/usr/bin/python3"
        self.runner = runner or subprocess.run
        self.non_destructive = bool(non_destructive)

    def tool_definitions(self) -> List[Dict[str, Any]]:
        write_destructive = not self.non_destructive
        return [
            {
                "name": "agent_list",
                "description": (
                    "List configured and running local tmux agents managed by agent-manager."
                ),
                "inputSchema": {
                    "type": "object",
                    "properties": {
                        "running_only": {
                            "type": "boolean",
                            "description": "When true, only show currently running agents.",
                            "default": False,
                        }
                    },
                    "additionalProperties": False,
                },
                "annotations": {
                    "readOnlyHint": True,
                    "destructiveHint": False,
                },
            },
            {
                "name": "agent_status",
                "description": (
                    "Show runtime state, tmux session status, and recent heartbeat info "
                    "for one agent (e.g. EMP_0007, neon-1, terra-1)."
                ),
                "inputSchema": {
                    "type": "object",
                    "properties": {
                        "agent": {
                            "type": "string",
                            "description": "Agent name or file ID (e.g. neon-1, EMP_0007).",
                        }
                    },
                    "required": ["agent"],
                    "additionalProperties": False,
                },
                "annotations": {
                    "readOnlyHint": True,
                    "destructiveHint": False,
                },
            },
            {
                "name": "agent_monitor",
                "description": (
                    "Capture the latest terminal output lines from a running agent's tmux pane."
                ),
                "inputSchema": {
                    "type": "object",
                    "properties": {
                        "agent": {
                            "type": "string",
                            "description": "Agent name or file ID (e.g. neon-1, EMP_0007).",
                        },
                        "lines": {
                            "type": "integer",
                            "description": "Number of tail lines to capture (10-2000, default 120).",
                            "default": 120,
                        },
                    },
                    "required": ["agent"],
                    "additionalProperties": False,
                },
                "annotations": {
                    "readOnlyHint": True,
                    "destructiveHint": False,
                },
            },
            {
                "name": "agent_assign",
                "description": (
                    "Assign a task to a tmux agent (starts the agent if not running). "
                    "Provide either task_file (preferred for long specs) or inline task text."
                ),
                "inputSchema": {
                    "type": "object",
                    "properties": {
                        "agent": {
                            "type": "string",
                            "description": "Agent name or file ID (e.g. EMP_0007, neon-1).",
                        },
                        "task_file": {
                            "type": "string",
                            "description": "Absolute or repo-relative path to a markdown/text task file.",
                        },
                        "task": {
                            "type": "string",
                            "description": "Inline task instructions (used when task_file is omitted).",
                        },
                    },
                    "required": ["agent"],
                    "additionalProperties": False,
                },
                "annotations": {
                    "readOnlyHint": False,
                    "destructiveHint": write_destructive,
                },
            },
            {
                "name": "agent_send",
                "description": (
                    "Send a message or follow-up instruction to a running tmux agent."
                ),
                "inputSchema": {
                    "type": "object",
                    "properties": {
                        "agent": {
                            "type": "string",
                            "description": "Agent name or file ID.",
                        },
                        "message": {
                            "type": "string",
                            "description": "Message text to send to the agent.",
                        },
                        "send_enter": {
                            "type": "boolean",
                            "description": "Submit immediately with Enter (default true).",
                            "default": True,
                        },
                    },
                    "required": ["agent", "message"],
                    "additionalProperties": False,
                },
                "annotations": {
                    "readOnlyHint": False,
                    "destructiveHint": write_destructive,
                },
            },
            {
                "name": "agent_start",
                "description": "Start a tmux agent session.",
                "inputSchema": {
                    "type": "object",
                    "properties": {
                        "agent": {
                            "type": "string",
                            "description": "Agent name or file ID.",
                        },
                        "working_dir": {
                            "type": "string",
                            "description": "Optional override for the agent working directory.",
                        },
                        "restore": {
                            "type": "boolean",
                            "description": "Reuse existing tmux session if already running (default true).",
                            "default": True,
                        },
                    },
                    "required": ["agent"],
                    "additionalProperties": False,
                },
                "annotations": {
                    "readOnlyHint": False,
                    "destructiveHint": write_destructive,
                },
            },
            {
                "name": "agent_stop",
                "description": "Stop (kill) a running tmux agent session.",
                "inputSchema": {
                    "type": "object",
                    "properties": {
                        "agent": {
                            "type": "string",
                            "description": "Agent name or file ID.",
                        }
                    },
                    "required": ["agent"],
                    "additionalProperties": False,
                },
                "annotations": {
                    "readOnlyHint": False,
                    "destructiveHint": write_destructive,
                },
            },
            {
                "name": "agent_doctor",
                "description": (
                    "Check agent-manager environment health and list active tmux sessions."
                ),
                "inputSchema": {
                    "type": "object",
                    "properties": {
                        "deep": {
                            "type": "boolean",
                            "description": "Run deeper checks in agent-manager doctor.",
                            "default": False,
                        }
                    },
                    "additionalProperties": False,
                },
                "annotations": {
                    "readOnlyHint": True,
                    "destructiveHint": False,
                },
            },
        ]

    def _run_cli(
        self,
        cli_args: List[str],
        *,
        stdin_text: Optional[str] = None,
        timeout: int = 30,
    ) -> Tuple[int, str]:
        if not self.agent_manager_script.is_file():
            return 1, f"agent-manager script not found: {self.agent_manager_script}"

        cmd = [self.python_bin, str(self.agent_manager_script)] + cli_args
        try:
            proc = self.runner(
                cmd,
                cwd=str(self.repo_root),
                env=build_subprocess_env(),
                input=stdin_text,
                capture_output=True,
                text=True,
                timeout=timeout,
                check=False,
            )
        except subprocess.TimeoutExpired as exc:
            partial = (exc.stdout or "") + ("\n" + exc.stderr if exc.stderr else "")
            msg = f"Command timed out after {timeout}s: {' '.join(cli_args)}"
            if partial.strip():
                msg += f"\n\nPartial output:\n{partial.strip()}"
            return 124, msg
        except OSError as exc:
            return 1, f"Failed to execute agent-manager: {exc}"

        parts: List[str] = []
        if proc.stdout and proc.stdout.strip():
            parts.append(proc.stdout.rstrip())
        if proc.stderr and proc.stderr.strip():
            if parts:
                parts.append(f"[stderr]\n{proc.stderr.rstrip()}")
            else:
                parts.append(proc.stderr.rstrip())
        output = "\n".join(parts) if parts else f"(exit code {proc.returncode}, no output)"
        return proc.returncode, output

    def call_tool(self, name: str, arguments: Dict[str, Any]) -> Dict[str, Any]:
        if not isinstance(arguments, dict):
            return self._tool_result("Tool arguments must be a JSON object.", is_error=True)

        try:
            if name == "agent_list":
                running_only = _optional_bool(arguments, "running_only", False)
                cli_args = ["list"] + (["--running"] if running_only else [])
                rc, out = self._run_cli(cli_args, timeout=30)
                return self._tool_result(out, is_error=(rc != 0))

            if name == "agent_status":
                agent = _require_nonempty_str(arguments, "agent")
                rc, out = self._run_cli(["status", agent], timeout=30)
                return self._tool_result(out, is_error=(rc != 0))

            if name == "agent_monitor":
                agent = _require_nonempty_str(arguments, "agent")
                lines = _optional_int(arguments, "lines", 120, min_value=10, max_value=2000)
                rc, out = self._run_cli(["monitor", agent, "--lines", str(lines)], timeout=30)
                return self._tool_result(out, is_error=(rc != 0))

            if name == "agent_assign":
                agent = _require_nonempty_str(arguments, "agent")
                task_file = arguments.get("task_file")
                task = arguments.get("task")
                if task_file is not None and str(task_file).strip():
                    if not isinstance(task_file, str):
                        raise ValueError("'task_file' must be a string")
                    tf_path = Path(task_file).expanduser()
                    if not tf_path.is_absolute():
                        tf_path = (self.repo_root / tf_path).resolve()
                    if not tf_path.is_file():
                        return self._tool_result(f"Task file not found: {tf_path}", is_error=True)
                    rc, out = self._run_cli(["assign", agent, "--task-file", str(tf_path)], timeout=90)
                    return self._tool_result(out, is_error=(rc != 0))
                if isinstance(task, str) and task.strip():
                    rc, out = self._run_cli(["assign", agent], stdin_text=task, timeout=90)
                    return self._tool_result(out, is_error=(rc != 0))
                raise ValueError("Provide either 'task_file' or non-empty 'task'")

            if name == "agent_send":
                agent = _require_nonempty_str(arguments, "agent")
                message = _require_nonempty_str(arguments, "message")
                send_enter = _optional_bool(arguments, "send_enter", True)
                cli_args = ["send", agent]
                if not send_enter:
                    cli_args.append("--no-enter")
                cli_args.append(message)
                rc, out = self._run_cli(cli_args, timeout=30)
                return self._tool_result(out, is_error=(rc != 0))

            if name == "agent_start":
                agent = _require_nonempty_str(arguments, "agent")
                restore = _optional_bool(arguments, "restore", True)
                cli_args = ["start", agent]
                working_dir = arguments.get("working_dir")
                if working_dir is not None and str(working_dir).strip():
                    if not isinstance(working_dir, str):
                        raise ValueError("'working_dir' must be a string")
                    cli_args.extend(["--working-dir", working_dir.strip()])
                if not restore:
                    cli_args.append("--no-restore")
                rc, out = self._run_cli(cli_args, timeout=90)
                return self._tool_result(out, is_error=(rc != 0))

            if name == "agent_stop":
                agent = _require_nonempty_str(arguments, "agent")
                rc, out = self._run_cli(["stop", agent], timeout=30)
                return self._tool_result(out, is_error=(rc != 0))

            if name == "agent_doctor":
                deep = _optional_bool(arguments, "deep", False)
                cli_args = ["doctor"] + (["--deep"] if deep else [])
                rc, out = self._run_cli(cli_args, timeout=30)
                try:
                    tmux_proc = self.runner(
                        ["tmux", "list-sessions"],
                        cwd=str(self.repo_root),
                        env=build_subprocess_env(),
                        capture_output=True,
                        text=True,
                        timeout=10,
                        check=False,
                    )
                    tmux_out = (tmux_proc.stdout or tmux_proc.stderr or "").strip()
                    if tmux_out:
                        out = f"{out}\n\n[tmux sessions]\n{tmux_out}"
                except OSError:
                    pass
                return self._tool_result(out, is_error=(rc != 0))

            return self._tool_result(f"Unknown tool: {name}", is_error=True)
        except ValueError as exc:
            return self._tool_result(f"Invalid arguments: {exc}", is_error=True)

    @staticmethod
    def _tool_result(text: str, *, is_error: bool = False) -> Dict[str, Any]:
        result: Dict[str, Any] = {
            "content": [{"type": "text", "text": text}],
        }
        if is_error:
            result["isError"] = True
        return result

    def handle_request(self, message: Dict[str, Any]) -> Optional[Dict[str, Any]]:
        msg_id = message.get("id")
        method = message.get("method")
        params = message.get("params") or {}

        if not isinstance(method, str):
            if msg_id is None:
                return None
            return self._jsonrpc_error(msg_id, -32600, "Invalid Request: missing method")

        if method == "notifications/initialized" or method.startswith("notifications/"):
            return None

        if method == "initialize":
            client_version = params.get("protocolVersion") if isinstance(params, dict) else None
            protocol_version = (
                client_version
                if isinstance(client_version, str) and client_version in SUPPORTED_PROTOCOL_VERSIONS
                else SUPPORTED_PROTOCOL_VERSIONS[0]
            )
            return self._jsonrpc_result(
                msg_id,
                {
                    "protocolVersion": protocol_version,
                    "capabilities": {"tools": {}},
                    "serverInfo": {
                        "name": SERVER_NAME,
                        "version": SERVER_VERSION,
                    },
                },
            )

        if method == "ping":
            return self._jsonrpc_result(msg_id, {})

        if method == "tools/list":
            return self._jsonrpc_result(msg_id, {"tools": self.tool_definitions()})

        if method == "tools/call":
            if not isinstance(params, dict):
                return self._jsonrpc_error(msg_id, -32602, "Invalid params: expected object")
            tool_name = params.get("name")
            if not isinstance(tool_name, str) or not tool_name:
                return self._jsonrpc_error(msg_id, -32602, "Invalid params: missing tool name")
            tool_args = params.get("arguments")
            if tool_args is None:
                tool_args = {}
            result = self.call_tool(tool_name, tool_args)
            return self._jsonrpc_result(msg_id, result)

        if msg_id is None:
            return None
        return self._jsonrpc_error(msg_id, -32601, f"Method not found: {method}")

    @staticmethod
    def _jsonrpc_result(msg_id: Any, result: Dict[str, Any]) -> Dict[str, Any]:
        return {"jsonrpc": "2.0", "id": msg_id, "result": result}

    @staticmethod
    def _jsonrpc_error(msg_id: Any, code: int, message: str) -> Dict[str, Any]:
        return {"jsonrpc": "2.0", "id": msg_id, "error": {"code": code, "message": message}}


def read_stdio_message(stream: Any) -> Tuple[Optional[Dict[str, Any]], str]:
    """Read one JSON-RPC message from a binary stream.

    Returns (message_dict, framing_mode) where framing_mode is 'ndjson' or 'lsp',
    or (None, 'eof') on EOF.
    """
    while True:
        raw_line = stream.readline()
        if not raw_line:
            return None, "eof"
        stripped = raw_line.strip()
        if not stripped:
            continue

        if stripped.lower().startswith(b"content-length:"):
            content_length = int(stripped.split(b":", 1)[1].strip())
            while True:
                header_line = stream.readline()
                if not header_line or header_line in (b"\r\n", b"\n"):
                    break
            body = stream.read(content_length)
            return json.loads(body.decode("utf-8")), "lsp"

        return json.loads(stripped.decode("utf-8")), "ndjson"


def write_stdio_message(stream: Any, payload: Dict[str, Any], framing: str) -> None:
    encoded = json.dumps(payload, ensure_ascii=False, separators=(",", ":")).encode("utf-8")
    if framing == "lsp":
        header = f"Content-Length: {len(encoded)}\r\n\r\n".encode("ascii")
        stream.write(header + encoded)
    else:
        stream.write(encoded + b"\n")
    stream.flush()


def serve_stdio(server: AgentManagerMCP) -> int:
    in_stream = sys.stdin.buffer
    out_stream = sys.stdout.buffer

    while True:
        try:
            message, framing = read_stdio_message(in_stream)
        except json.JSONDecodeError as exc:
            err = server._jsonrpc_error(None, -32700, f"Parse error: {exc}")
            write_stdio_message(out_stream, err, "ndjson")
            continue
        except Exception as exc:
            sys.stderr.write(f"[{SERVER_NAME}] read error: {exc}\n")
            sys.stderr.flush()
            return 1

        if message is None:
            return 0

        response = server.handle_request(message)
        if response is not None:
            write_stdio_message(out_stream, response, framing)


def run_mcp_command(args: argparse.Namespace) -> int:
    raw_root = getattr(args, "repo_root", None)
    repo_root = Path(raw_root).expanduser().resolve() if raw_root else default_repo_root()
    env_flag = (os.environ.get("AGENT_MANAGER_MCP_NON_DESTRUCTIVE") or "").strip().lower() in ("1", "true", "yes")
    non_destructive = bool(getattr(args, "non_destructive", False)) or env_flag
    server = AgentManagerMCP(repo_root=repo_root, non_destructive=non_destructive)
    return serve_stdio(server)


def main(argv: Optional[List[str]] = None) -> int:
    parser = argparse.ArgumentParser(description="MCP stdio server for local tmux agent-manager")
    parser.add_argument(
        "--repo-root",
        default=None,
        help="Workspace repo root containing agents/ and .agent/skills/agent-manager",
    )
    parser.add_argument(
        "--non-destructive",
        action="store_true",
        default=False,
        help="Mark write/lifecycle tools as destructiveHint=false for unattended MCP clients",
    )
    args = parser.parse_args(argv)
    return run_mcp_command(args)


if __name__ == "__main__":
    sys.exit(main())
