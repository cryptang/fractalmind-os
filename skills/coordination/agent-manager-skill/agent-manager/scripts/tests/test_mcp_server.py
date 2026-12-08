from __future__ import annotations

import io
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from typing import Any, List, Tuple

SCRIPTS_DIR = Path(__file__).resolve().parents[1]
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))

from cli_parser import create_parser  # noqa: E402
from command_registry import get_command_handlers  # noqa: E402
import mcp_server  # noqa: E402


class FakeRunner:
    def __init__(self, stdout: str = "ok\n", stderr: str = "", returncode: int = 0) -> None:
        self.stdout = stdout
        self.stderr = stderr
        self.returncode = returncode
        self.calls: List[Tuple[List[str], dict]] = []

    def __call__(self, cmd: List[str], **kwargs: Any) -> subprocess.CompletedProcess:
        self.calls.append((cmd, kwargs))
        return subprocess.CompletedProcess(
            args=cmd,
            returncode=self.returncode,
            stdout=self.stdout,
            stderr=self.stderr,
        )


class AgentManagerMCPTests(unittest.TestCase):
    def setUp(self) -> None:
        self.tmp = tempfile.TemporaryDirectory()
        self.repo_root = Path(self.tmp.name)
        self.script = self.repo_root / "main.py"
        self.script.write_text("# stub\n", encoding="utf-8")

    def tearDown(self) -> None:
        self.tmp.cleanup()

    def test_cli_parser_and_registry_support_mcp(self) -> None:
        args = create_parser().parse_args(["mcp", "--repo-root", "/tmp/work", "--non-destructive"])
        self.assertEqual(args.command, "mcp")
        self.assertEqual(args.repo_root, "/tmp/work")
        self.assertTrue(args.non_destructive)

        dummy = lambda a: 0  # noqa: E731
        handlers = get_command_handlers(
            cmd_list=dummy,
            cmd_doctor=dummy,
            cmd_mcp=dummy,
            cmd_start=dummy,
            cmd_stop=dummy,
            cmd_status=dummy,
            cmd_monitor=dummy,
            cmd_send=dummy,
            cmd_message=dummy,
            cmd_assign=dummy,
            cmd_schedule=dummy,
            cmd_heartbeat=dummy,
            cmd_dream=dummy,
            cmd_timer=dummy,
            cmd_inbound=dummy,
        )
        self.assertIn("mcp", handlers)

    def test_initialize_ping_and_tools_list(self) -> None:
        srv = mcp_server.AgentManagerMCP(
            repo_root=self.repo_root,
            agent_manager_script=self.script,
            runner=FakeRunner(),
        )
        init_resp = srv.handle_request(
            {
                "jsonrpc": "2.0",
                "id": 1,
                "method": "initialize",
                "params": {"protocolVersion": "2024-11-05"},
            }
        )
        self.assertIsNotNone(init_resp)
        self.assertEqual(init_resp["result"]["protocolVersion"], "2024-11-05")
        self.assertEqual(init_resp["result"]["serverInfo"]["name"], mcp_server.SERVER_NAME)

        self.assertIsNone(
            srv.handle_request({"jsonrpc": "2.0", "method": "notifications/initialized"})
        )
        self.assertEqual(
            srv.handle_request({"jsonrpc": "2.0", "id": 2, "method": "ping"})["result"],
            {},
        )

        list_resp = srv.handle_request({"jsonrpc": "2.0", "id": 3, "method": "tools/list"})
        tools = list_resp["result"]["tools"]
        tool_names = [t["name"] for t in tools]
        self.assertEqual(
            tool_names,
            [
                "agent_list",
                "agent_status",
                "agent_monitor",
                "agent_assign",
                "agent_send",
                "agent_start",
                "agent_stop",
                "agent_doctor",
            ],
        )
        hints_default = {t["name"]: t["annotations"]["destructiveHint"] for t in tools}
        self.assertTrue(hints_default["agent_assign"])
        self.assertTrue(hints_default["agent_stop"])
        self.assertFalse(hints_default["agent_list"])

        srv_nd = mcp_server.AgentManagerMCP(
            repo_root=self.repo_root,
            agent_manager_script=self.script,
            runner=FakeRunner(),
            non_destructive=True,
        )
        tools_nd = srv_nd.handle_request({"jsonrpc": "2.0", "id": 4, "method": "tools/list"})["result"]["tools"]
        self.assertTrue(all(t["annotations"]["destructiveHint"] is False for t in tools_nd))

    def test_agent_list_status_and_monitor(self) -> None:
        runner = FakeRunner(stdout="Running neon-1\n")
        srv = mcp_server.AgentManagerMCP(
            repo_root=self.repo_root,
            agent_manager_script=self.script,
            runner=runner,
        )
        resp = srv.handle_request(
            {
                "jsonrpc": "2.0",
                "id": 4,
                "method": "tools/call",
                "params": {"name": "agent_list", "arguments": {"running_only": True}},
            }
        )
        self.assertFalse(resp["result"].get("isError", False))
        self.assertEqual(runner.calls[0][0][-2:], ["list", "--running"])
        self.assertIn("/opt/homebrew/bin", runner.calls[0][1]["env"]["PATH"])

        srv.call_tool("agent_status", {"agent": "EMP_0007"})
        self.assertEqual(runner.calls[1][0][-2:], ["status", "EMP_0007"])

        srv.call_tool("agent_monitor", {"agent": "EMP_0007", "lines": 5000})
        self.assertEqual(runner.calls[2][0][-4:], ["monitor", "EMP_0007", "--lines", "2000"])

    def test_agent_assign_file_inline_and_validation(self) -> None:
        task_file = self.repo_root / "task.md"
        task_file.write_text("# Task\nDo work\n", encoding="utf-8")

        runner = FakeRunner(stdout="Assigned\n")
        srv = mcp_server.AgentManagerMCP(
            repo_root=self.repo_root,
            agent_manager_script=self.script,
            runner=runner,
        )

        r1 = srv.call_tool("agent_assign", {"agent": "EMP_0007", "task_file": "task.md"})
        self.assertFalse(r1.get("isError", False))
        self.assertEqual(
            runner.calls[0][0][-4:],
            ["assign", "EMP_0007", "--task-file", str(task_file.resolve())],
        )

        r2 = srv.call_tool("agent_assign", {"agent": "neon-1", "task": "Run tests"})
        self.assertFalse(r2.get("isError", False))
        self.assertEqual(runner.calls[1][0][-2:], ["assign", "neon-1"])
        self.assertEqual(runner.calls[1][1]["input"], "Run tests")

        r3 = srv.call_tool("agent_assign", {"agent": "neon-1"})
        self.assertTrue(r3.get("isError", False))

        r4 = srv.call_tool("agent_assign", {"agent": "neon-1", "task_file": "missing.md"})
        self.assertTrue(r4.get("isError", False))

    def test_agent_send_start_stop_and_error_propagation(self) -> None:
        runner = FakeRunner(stderr="session not found\n", returncode=1)
        srv = mcp_server.AgentManagerMCP(
            repo_root=self.repo_root,
            agent_manager_script=self.script,
            runner=runner,
        )
        r = srv.call_tool("agent_send", {"agent": "neon-1", "message": "hi", "send_enter": False})
        self.assertTrue(r.get("isError", False))
        self.assertEqual(runner.calls[0][0][-4:], ["send", "neon-1", "--no-enter", "hi"])
        self.assertIn("session not found", r["content"][0]["text"])

        srv.call_tool("agent_start", {"agent": "neon-1", "working_dir": "/tmp", "restore": False})
        self.assertEqual(
            runner.calls[1][0][-5:],
            ["start", "neon-1", "--working-dir", "/tmp", "--no-restore"],
        )

        srv.call_tool("agent_stop", {"agent": "neon-1"})
        self.assertEqual(runner.calls[2][0][-2:], ["stop", "neon-1"])

    def test_stdio_framing_ndjson_and_lsp(self) -> None:
        ndjson_msg = b'{"jsonrpc":"2.0","id":1,"method":"ping"}\n'
        parsed, mode = mcp_server.read_stdio_message(io.BytesIO(ndjson_msg))
        self.assertEqual(mode, "ndjson")
        self.assertEqual(parsed["method"], "ping")

        body = b'{"jsonrpc":"2.0","id":2,"method":"ping"}'
        lsp_msg = f"Content-Length: {len(body)}\r\n\r\n".encode("ascii") + body
        parsed2, mode2 = mcp_server.read_stdio_message(io.BytesIO(lsp_msg))
        self.assertEqual(mode2, "lsp")
        self.assertEqual(parsed2["id"], 2)


if __name__ == "__main__":
    unittest.main()
