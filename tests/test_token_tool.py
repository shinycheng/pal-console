"""Local, disposable token-generator checks. No access to a game server."""
import importlib.util
import json
from pathlib import Path
import stat
import subprocess
import sys
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parents[1] / "scripts" / "create-pd-token.py"
spec = importlib.util.spec_from_file_location("pd_token", SCRIPT)
tool = importlib.util.module_from_spec(spec)
spec.loader.exec_module(tool)


class TokenTests(unittest.TestCase):
    def test_groups(self):
        read = tool.GROUPS["read"]
        self.assertEqual(len(set(read)), 10)
        self.assertTrue(all(k.startswith("REST.") and k.endswith(".Read") for k in read))
        self.assertEqual(tool.GROUPS["items"], ["REST.Items.Give"])
        self.assertEqual(len(set(tool.GROUPS["grant"])), 5)
        self.assertTrue(all(k.endswith(".Give") for k in tool.GROUPS["grant"]))
        self.assertFalse(set(read) & set(tool.GROUPS["grant"]))
        combined = read + tool.GROUPS["grant"] + tool.GROUPS["mod"]
        self.assertEqual(len(set(combined)), 34)
        self.assertTrue(all("*" not in value for value in combined))

    def test_no_replace_or_leak(self):
        with tempfile.TemporaryDirectory() as tmp:
            d = Path(tmp) / "RESTAPI" / "Tokens"
            d.mkdir(parents=True)
            keys = set()
            for group, name in tool.NAMES.items():
                cmd = [sys.executable, str(SCRIPT), group, "--dir", str(d)]
                first = subprocess.run(cmd, capture_output=True, text=True, check=True)
                path = d / (name + ".json")
                obj = json.loads(path.read_text())
                self.assertEqual(stat.S_IMODE(path.stat().st_mode), 0o600)
                self.assertEqual(obj["Permissions"], tool.GROUPS[group])
                self.assertEqual(len(obj["Token"]), 64)
                self.assertNotIn(obj["Token"], first.stdout + first.stderr)
                keys.add(obj["Token"])
                self.assertNotEqual(subprocess.run(cmd, capture_output=True).returncode, 0)
                self.assertTrue(json.loads(path.read_text()) == obj)
            self.assertEqual(len(keys), len(tool.NAMES))
            self.assertEqual(len(list(d.iterdir())), len(tool.NAMES))

    def test_relative_directories_and_final_symlink(self):
        with tempfile.TemporaryDirectory() as tmp:
            tokens = Path(tmp) / "RESTAPI" / "Tokens"
            tokens.mkdir(parents=True)
            for i, (cwd, folder) in enumerate([
                (tokens.parent, "Tokens"), (tokens.parent, "./Tokens"), (tokens, "."),
            ]):
                name = "Relative" + str(i)
                cmd = [sys.executable, str(SCRIPT), "read", "--dir", folder, "--name", name]
                result = subprocess.run(cmd, cwd=cwd, capture_output=True, text=True, check=True)
                data = json.loads((tokens / (name + ".json")).read_text())
                self.assertEqual(data["Permissions"], tool.GROUPS["read"])
                self.assertNotIn(data["Token"], result.stdout + result.stderr)
            alternative = Path(tmp) / "other" / "RESTAPI"
            alternative.mkdir(parents=True)
            (alternative / "Tokens").symlink_to(tokens, target_is_directory=True)
            cmd = [sys.executable, str(SCRIPT), "read", "--dir", "./Tokens", "--name", "Denied"]
            self.assertNotEqual(subprocess.run(cmd, cwd=alternative, capture_output=True).returncode, 0)
            self.assertFalse((tokens / "Denied.json").exists())

    def test_refuses_paths_and_examples(self):
        with tempfile.TemporaryDirectory() as tmp:
            d = Path(tmp) / "RESTAPI" / "Tokens"
            d.mkdir(parents=True)
            for label in ["../x", "test.json", "TokenExample", "/path", "a/b", ""]:
                with self.assertRaises(ValueError):
                    tool.create(d, label, tool.GROUPS["read"])
            with self.assertRaises(ValueError):
                tool.create(Path(tmp), "Reader", tool.GROUPS["read"])
            self.assertEqual(list(d.iterdir()), [])


if __name__ == "__main__":
    unittest.main()
