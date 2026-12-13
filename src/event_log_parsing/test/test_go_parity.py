"""
Cross-language parity tests for the Go event_log_parser binary.

For each fixture log file, both the Python module and the compiled Go binary are
run with --json and their parsed outputs are deep-compared with float tolerance.
All parity is at the *parsed-value* level (json.loads), not at the byte level, so
formatting differences (e.g. "1" vs "1.0" in JSON) are accepted as long as the
numeric values agree.

Run with:
    PYTHONPATH=src pytest src/event_log_parsing/test/test_go_parity.py -v

Set RATS_GO_PARSER_BIN to override the binary path:
    RATS_GO_PARSER_BIN=/path/to/event_log_parser pytest ...
"""

import json
import math
import os
import subprocess
import sys
from pathlib import Path

import pytest

# ─── Paths ────────────────────────────────────────────────────────────────────

REPO_ROOT = Path(__file__).resolve().parents[3]  # .../RATS  (test/ → event_log_parsing/ → src/ → RATS)
TEST_LOGS_DIR = REPO_ROOT / "src" / "control_task_user_scripts" / "test" / "test_logs"
MULTI_SESSION_DIR = TEST_LOGS_DIR / "multi_session_logs"
GO_MODULE_DIR = REPO_ROOT / "event_log_parsing_go"
DEFAULT_BINARY = GO_MODULE_DIR / "build" / "event_log_parser"


# ─── Session-scoped fixture: build the Go binary once ─────────────────────────

@pytest.fixture(scope="session")
def go_binary(tmp_path_factory):
    """Return the path to the Go binary, building it if necessary."""
    # Allow explicit override via environment variable.
    if env_bin := os.environ.get("RATS_GO_PARSER_BIN"):
        path = Path(env_bin)
        if not path.is_file():
            pytest.skip(f"RATS_GO_PARSER_BIN={env_bin} does not exist")
        return str(path)

    # Check Go toolchain is available.
    if subprocess.run(["go", "version"], capture_output=True).returncode != 0:
        pytest.skip("Go toolchain not available; skipping parity tests")

    # Build the binary.
    result = subprocess.run(
        ["make", "-C", str(GO_MODULE_DIR), "build"],
        capture_output=True,
        text=True,
    )
    if result.returncode != 0:
        pytest.fail(
            f"Failed to build Go binary:\nstdout: {result.stdout}\nstderr: {result.stderr}"
        )
    return str(DEFAULT_BINARY)


# ─── Helpers ─────────────────────────────────────────────────────────────────

def run_python(log_files: list[str]) -> str:
    """Run the Python parser and return its JSON stdout."""
    result = subprocess.run(
        [sys.executable, "-m", "event_log_parsing.event_log_parsing", *log_files, "--json"],
        capture_output=True,
        text=True,
        cwd=str(REPO_ROOT / "src"),
    )
    assert result.returncode == 0, f"Python parser failed:\n{result.stderr}"
    return result.stdout


def run_go(binary: str, log_files: list[str]) -> str:
    """Run the Go parser and return its JSON stdout."""
    result = subprocess.run(
        [binary, *log_files, "--json"],
        capture_output=True,
        text=True,
    )
    assert result.returncode == 0, f"Go parser failed:\n{result.stderr}"
    return result.stdout


def deep_compare(py_val, go_val, path: str = "") -> list[str]:
    """
    Recursively compare two parsed-JSON values.

    Returns a list of mismatch descriptions (empty == equal).

    Rules:
    - float vs float / int: math.isclose with rel_tol=1e-9, abs_tol=1e-12.
      NaN == NaN (same sign), Inf == Inf (same sign).
    - dict: keys must match; recurse on values.
    - list: lengths must match; recurse pairwise.
    - everything else: ==.
    """
    mismatches = []

    # Both None
    if py_val is None and go_val is None:
        return []

    # One None, other not
    if py_val is None or go_val is None:
        mismatches.append(f"{path}: {py_val!r} != {go_val!r}")
        return mismatches

    # Numeric comparison (float or int on either side)
    if isinstance(py_val, (int, float)) and isinstance(go_val, (int, float)):
        pf, gf = float(py_val), float(go_val)
        # Handle special floats
        if math.isnan(pf) and math.isnan(gf):
            return []
        if math.isinf(pf) and math.isinf(gf) and math.copysign(1, pf) == math.copysign(1, gf):
            return []
        if not math.isclose(pf, gf, rel_tol=1e-9, abs_tol=1e-12):
            mismatches.append(f"{path}: {py_val!r} != {go_val!r} (numeric mismatch)")
        return mismatches

    # Dict comparison
    if isinstance(py_val, dict) and isinstance(go_val, dict):
        py_keys = set(py_val.keys())
        go_keys = set(go_val.keys())
        if py_keys != go_keys:
            extra_py = py_keys - go_keys
            extra_go = go_keys - py_keys
            if extra_py:
                mismatches.append(f"{path}: keys only in Python: {sorted(extra_py)}")
            if extra_go:
                mismatches.append(f"{path}: keys only in Go: {sorted(extra_go)}")
        for key in py_keys & go_keys:
            child_path = f"{path}.{key}" if path else key
            mismatches.extend(deep_compare(py_val[key], go_val[key], child_path))
        return mismatches

    # List comparison
    if isinstance(py_val, list) and isinstance(go_val, list):
        if len(py_val) != len(go_val):
            mismatches.append(f"{path}: list length {len(py_val)} != {len(go_val)}")
            # Still compare the common prefix for better diagnostics
            for i, (pv, gv) in enumerate(zip(py_val, go_val)):
                mismatches.extend(deep_compare(pv, gv, f"{path}[{i}]"))
            return mismatches
        for i, (pv, gv) in enumerate(zip(py_val, go_val)):
            mismatches.extend(deep_compare(pv, gv, f"{path}[{i}]"))
        return mismatches

    # Type mismatch (not numeric)
    if type(py_val) != type(go_val):
        mismatches.append(f"{path}: type {type(py_val).__name__} != {type(go_val).__name__} ({py_val!r} vs {go_val!r})")
        return mismatches

    # Scalar equality (bool, str)
    if py_val != go_val:
        mismatches.append(f"{path}: {py_val!r} != {go_val!r}")

    return mismatches


# ─── Collect fixtures ─────────────────────────────────────────────────────────

def single_log_fixtures() -> list[str]:
    """All single-file *.log fixtures."""
    return sorted(str(p) for p in TEST_LOGS_DIR.glob("*.log"))


def multi_session_fixtures() -> list[str]:
    """All *.log fixtures inside multi_session_logs/."""
    return sorted(str(p) for p in MULTI_SESSION_DIR.glob("*.log"))


# ─── Single-file parity tests ─────────────────────────────────────────────────

@pytest.mark.parametrize("log_file", single_log_fixtures(), ids=lambda p: Path(p).name)
def test_single_file_parity(log_file, go_binary):
    """JSON output for a single log file matches between Python and Go."""
    py_output = run_python([log_file])
    go_output = run_go(go_binary, [log_file])

    py_data = json.loads(py_output)
    go_data = json.loads(go_output)

    mismatches = deep_compare(py_data, go_data)
    if mismatches:
        report = "\n  ".join(mismatches)
        pytest.fail(
            f"Parity failure for {Path(log_file).name}:\n  {report}\n\n"
            f"Python output:\n{py_output[:2000]}\n\n"
            f"Go output:\n{go_output[:2000]}"
        )


# ─── Multi-file parity test ───────────────────────────────────────────────────

def test_multi_file_parity(go_binary):
    """
    Multi-file invocation: both parsers receive all single-file fixtures at once
    and return a filename-keyed JSON object. Tests the multi-file code path.
    """
    log_files = single_log_fixtures()
    if not log_files:
        pytest.skip("No log fixtures found")

    py_output = run_python(log_files)
    go_output = run_go(go_binary, log_files)

    py_data = json.loads(py_output)
    go_data = json.loads(go_output)

    # Both should be dicts keyed by filename
    assert isinstance(py_data, dict), "Python multi-file output should be a dict"
    assert isinstance(go_data, dict), "Go multi-file output should be a dict"

    mismatches = deep_compare(py_data, go_data)
    if mismatches:
        report = "\n  ".join(mismatches)
        pytest.fail(f"Multi-file parity failure:\n  {report}")


def test_multi_session_logs_parity(go_binary):
    """
    Multi-file parity for the multi_session_logs/ fixtures.
    """
    log_files = multi_session_fixtures()
    if not log_files:
        pytest.skip("No multi-session log fixtures found")

    if len(log_files) == 1:
        # Single result — Python returns bare stats object
        py_output = run_python(log_files)
        go_output = run_go(go_binary, log_files)
        py_data = json.loads(py_output)
        go_data = json.loads(go_output)
    else:
        py_output = run_python(log_files)
        go_output = run_go(go_binary, log_files)
        py_data = json.loads(py_output)
        go_data = json.loads(go_output)

    mismatches = deep_compare(py_data, go_data)
    if mismatches:
        report = "\n  ".join(mismatches)
        pytest.fail(f"Multi-session parity failure:\n  {report}")
