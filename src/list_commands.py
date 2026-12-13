#!/usr/bin/env python3
"""Introspects main_box_control.py's argparse definition via AST (no imports)
and emits a JSON manifest describing available tasks, their flags, and
standalone scripts found in src/.

The Go server's GET /commands endpoint runs this script and parses stdout.
Running it directly is useful for debugging: python3 src/list_commands.py

No hardware imports are triggered; only the standard library is used.
"""
import ast
import json
import os
import sys

_THIS_DIR = os.path.dirname(os.path.abspath(__file__))

# Scripts that are not user-facing standalone tools.
_EXCLUDED_SCRIPTS = {
    "list_commands.py",
    "__init__.py",
}


# ---------------------------------------------------------------------------
# Low-level AST helpers
# ---------------------------------------------------------------------------

def _const(node) -> object:
    return node.value if isinstance(node, ast.Constant) else None


def _kwarg_node(call: ast.Call, name: str):
    for kw in call.keywords:
        if kw.arg == name:
            return kw.value
    return None


def _kwarg_str(call: ast.Call, name: str):
    node = _kwarg_node(call, name)
    return _const(node) if node is not None else None


def _node_value(node, extra_names=None):
    """Convert a simple AST expression to a Python value, or return None."""
    if isinstance(node, ast.Constant):
        return node.value
    if isinstance(node, ast.List):
        items = [_node_value(e, extra_names) for e in node.elts]
        return items if all(v is not None for v in items) else None
    # list(SOME_DICT.keys()) — common pattern for choices=
    if (
        isinstance(node, ast.Call)
        and isinstance(node.func, ast.Name)
        and node.func.id == "list"
        and len(node.args) == 1
        and isinstance(node.args[0], ast.Call)
        and isinstance(node.args[0].func, ast.Attribute)
        and node.args[0].func.attr == "keys"
        and isinstance(node.args[0].func.value, ast.Name)
        and extra_names is not None
    ):
        return extra_names.get(node.args[0].func.value.id)
    return None


# ---------------------------------------------------------------------------
# Module-level dict key extraction (for SCRIPT_CLASSES, etc.)
# ---------------------------------------------------------------------------

def _toplevel_dict_keys(tree: ast.Module, var_name: str):
    for node in ast.walk(tree):
        if (
            isinstance(node, ast.Assign)
            and len(node.targets) == 1
            and isinstance(node.targets[0], ast.Name)
            and node.targets[0].id == var_name
            and isinstance(node.value, ast.Dict)
        ):
            keys = [_const(k) for k in node.value.keys]
            if all(isinstance(k, str) for k in keys):
                return keys
    return None


# ---------------------------------------------------------------------------
# Task / flag extraction
# ---------------------------------------------------------------------------

def _dest_from_flag(flag_name: str) -> str:
    return flag_name.lstrip("-").replace("-", "_")


def _parse_add_argument(call: ast.Call, extra_names: dict):
    if not call.args:
        return None

    option_strings = [
        _const(a) for a in call.args
        if isinstance(a, ast.Constant) and isinstance(_const(a), str) and _const(a).startswith("-")
    ]
    if not option_strings:
        return None

    flag_name = max(option_strings, key=len)

    dest_node = _kwarg_node(call, "dest")
    dest = _const(dest_node) if dest_node is not None else _dest_from_flag(flag_name)

    action_node = _kwarg_node(call, "action")
    action = _const(action_node) if action_node is not None else "store"

    type_node = _kwarg_node(call, "type")
    if action in ("store_true", "store_false"):
        flag_type = "bool"
    elif type_node is not None and isinstance(type_node, ast.Name):
        flag_type = {"str": "string", "float": "float", "int": "int"}.get(type_node.id, "string")
    else:
        flag_type = "string"

    default_node = _kwarg_node(call, "default")
    default = _node_value(default_node, extra_names) if default_node is not None else None
    if flag_type == "bool" and default is None:
        default = (action == "store_true")

    choices_node = _kwarg_node(call, "choices")
    choices = _node_value(choices_node, extra_names) if choices_node is not None else None

    help_str = _kwarg_str(call, "help") or ""

    flag = {"name": flag_name, "type": flag_type, "description": help_str}
    if default is not None:
        flag["default"] = default
    if choices:
        flag["choices"] = choices
    flag["_dest"] = dest
    flag["_action"] = action
    return flag


def _extract_tasks(tree: ast.Module) -> list:
    # Collect top-level dict variables so choices=list(X.keys()) can be resolved.
    extra_names = {}
    for node in ast.walk(tree):
        if (
            isinstance(node, ast.Assign)
            and len(node.targets) == 1
            and isinstance(node.targets[0], ast.Name)
            and isinstance(node.value, ast.Dict)
        ):
            keys = _toplevel_dict_keys(tree, node.targets[0].id)
            if keys is not None:
                extra_names[node.targets[0].id] = keys

    func = next(
        (n for n in ast.walk(tree)
         if isinstance(n, ast.FunctionDef) and n.name == "create_arg_parser"),
        None,
    )
    if func is None:
        return []

    subparsers_var = None
    subparser_map = {}  # var_name -> task entry

    for stmt in func.body:
        if isinstance(stmt, ast.Assign) and len(stmt.targets) == 1:
            target = stmt.targets[0]
            if not isinstance(target, ast.Name):
                continue
            call = stmt.value
            if not isinstance(call, ast.Call) or not isinstance(call.func, ast.Attribute):
                continue

            method, caller = call.func.attr, call.func.value

            if method == "add_subparsers":
                subparsers_var = target.id

            elif (
                method == "add_parser"
                and subparsers_var is not None
                and isinstance(caller, ast.Name)
                and caller.id == subparsers_var
                and call.args
            ):
                task_name = _const(call.args[0])
                if isinstance(task_name, str):
                    subparser_map[target.id] = {
                        "name": task_name,
                        "description": _kwarg_str(call, "help") or "",
                        "flags": [],
                        "_seen_dests": set(),
                    }

        elif isinstance(stmt, ast.Expr) and isinstance(stmt.value, ast.Call):
            call = stmt.value
            if (
                not isinstance(call.func, ast.Attribute)
                or call.func.attr != "add_argument"
                or not isinstance(call.func.value, ast.Name)
                or call.func.value.id not in subparser_map
            ):
                continue

            task = subparser_map[call.func.value.id]
            flag = _parse_add_argument(call, extra_names)
            if flag is None:
                continue

            dest = flag.pop("_dest")
            action = flag.pop("_action")

            # Skip --no-X mirrors (store_false sharing a dest already recorded).
            if action == "store_false" and dest in task["_seen_dests"]:
                continue
            task["_seen_dests"].add(dest)
            task["flags"].append(flag)

    tasks = []
    for entry in subparser_map.values():
        entry.pop("_seen_dests", None)
        tasks.append(entry)
    return tasks


# ---------------------------------------------------------------------------
# Script discovery
# ---------------------------------------------------------------------------

def _module_docstring(path: str) -> str:
    try:
        with open(path, encoding="utf-8") as fh:
            source = fh.read()
        tree = ast.parse(source)
        if (
            tree.body
            and isinstance(tree.body[0], ast.Expr)
            and isinstance(tree.body[0].value, ast.Constant)
            and isinstance(tree.body[0].value.value, str)
        ):
            return tree.body[0].value.value.splitlines()[0].strip()
    except Exception:
        pass
    return ""


def _get_scripts(src_dir: str) -> list:
    scripts = []
    try:
        entries = sorted(os.listdir(src_dir))
    except OSError:
        return scripts
    for fname in entries:
        if not fname.endswith(".py") or fname in _EXCLUDED_SCRIPTS:
            continue
        full_path = os.path.join(src_dir, fname)
        if os.path.isfile(full_path):
            scripts.append({"name": fname, "description": _module_docstring(full_path)})
    return scripts


# ---------------------------------------------------------------------------
# Entry point
# ---------------------------------------------------------------------------

def main() -> None:
    main_path = os.path.join(_THIS_DIR, "main_box_control.py")
    with open(main_path, encoding="utf-8") as fh:
        source = fh.read()
    tree = ast.parse(source, filename=main_path)

    manifest = {
        "version": "1",
        "tasks": _extract_tasks(tree),
        "scripts": _get_scripts(_THIS_DIR),
    }
    print(json.dumps(manifest, indent=2))


if __name__ == "__main__":
    main()
