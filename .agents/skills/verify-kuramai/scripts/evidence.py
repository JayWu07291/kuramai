#!/usr/bin/env python3
from __future__ import annotations

import contextlib
import json
import os
import pathlib
import re
import secrets
import stat
import sys
from collections.abc import Iterator

SUPPORTS_DIR_FD_PINNING = (
    hasattr(os, "O_DIRECTORY")
    and hasattr(os, "O_NOFOLLOW")
    and {os.open, os.rename, os.unlink, os.stat, os.mkdir} <= os.supports_dir_fd
)
NEW_FILE_FLAGS = os.O_WRONLY | os.O_CREAT | os.O_EXCL | getattr(os, "O_NOFOLLOW", 0) | getattr(os, "O_BINARY", 0)
READ_FLAGS = os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0) | getattr(os, "O_BINARY", 0)
GUI_EVIDENCE = "gui"
SCREENSHOT_NAME = re.compile(r"[A-Za-z0-9_][A-Za-z0-9_.-]*\.png")
PNG_SIGNATURE = b"\x89PNG\r\n\x1a\n"
SOCKDIR_MARKER = ".kuramai-gui-sock"
SOCKDIR_SOCKET = "a.sock"


def reject_constant(name: str) -> None:
    raise ValueError(f"{name} is not JSON")


def parse_json(raw: bytes) -> object:
    try:
        return json.loads(raw.decode("utf-8"), parse_constant=reject_constant)
    except RecursionError as err:
        raise ValueError("JSON is nested too deeply") from err


def is_json(raw: bytes) -> bool:
    try:
        parse_json(raw)
    except ValueError:
        return False
    return True


def check_protocol(want: str) -> None:
    try:
        doc = parse_json(sys.stdin.buffer.read())
    except ValueError as err:
        raise SystemExit(f"not a single JSON document: {err}") from err
    version = doc.get("protocol_version") if type(doc) is dict else None
    if type(version) is not int or version != int(want):
        raise SystemExit(f"protocol_version is {version!r}, want the JSON integer {want}")


def stat_or_none(path: pathlib.Path) -> os.stat_result | None:
    try:
        return path.stat()
    except (FileNotFoundError, NotADirectoryError):
        return None


def check_isolated(run_dir: str, evidence_dir: str) -> None:
    run = pathlib.Path(os.path.realpath(run_dir))
    evidence = pathlib.Path(os.path.realpath(evidence_dir))
    run_stat = stat_or_none(run)
    for path in (evidence, *evidence.parents):
        path_stat = stat_or_none(path)
        same_inode = run_stat and path_stat and os.path.samestat(run_stat, path_stat)
        if path == run or same_inode:
            raise SystemExit(f"evidence directory {evidence_dir} resolves to {evidence}, inside run directory {run}")


def reject_symlinks(path: str) -> None:
    full = pathlib.Path(os.path.join(os.getcwd(), path))
    for part in (full, *full.parents):
        is_os_managed_root_entry = part.parent == pathlib.Path(full.anchor)
        if part.is_symlink() and not is_os_managed_root_entry:
            raise SystemExit(f"evidence directory goes through a symbolic link: {part}")


@contextlib.contextmanager
def opened_dir(path: str, parent_fd: int | None = None) -> Iterator[tuple[int | None, str]]:
    if not SUPPORTS_DIR_FD_PINNING:
        st = os.lstat(path)
        if not stat.S_ISDIR(st.st_mode):
            raise SystemExit(f"not a real directory: {path}")
        yield None, f"{st.st_dev}:{st.st_ino}"
        return
    dir_fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=parent_fd)
    try:
        st = os.fstat(dir_fd)
        yield dir_fd, f"{st.st_dev}:{st.st_ino}"
    finally:
        os.close(dir_fd)


@contextlib.contextmanager
def opened_evidence_dir(path: str, expected_dir_id: str) -> Iterator[int | None]:
    with opened_dir(path) as (dir_fd, dir_id):
        if dir_id != expected_dir_id:
            raise SystemExit(f"evidence directory was replaced: {path} is {dir_id}, want {expected_dir_id}")
        yield dir_fd


def check_evidence_dir(evidence_dir: str, expected_dir_id: str) -> None:
    with opened_evidence_dir(evidence_dir, expected_dir_id):
        pass


def prepare_evidence(run_dir: str, evidence_dir: str) -> None:
    check_isolated(run_dir, evidence_dir)
    reject_symlinks(evidence_dir)
    target = os.path.realpath(evidence_dir)
    os.umask(0o077)
    os.makedirs(target, mode=0o700, exist_ok=True)
    with opened_dir(target) as (_, dir_id):
        if os.path.realpath(target) != target:
            raise SystemExit(f"evidence directory changed while it was created: {target}")
        check_isolated(run_dir, target)
    sys.stdout.buffer.write(os.fsencode(f"{dir_id}\n{target}\n"))


def read_file(path: str, dir_fd: int | None = None) -> bytes:
    with os.fdopen(os.open(path, READ_FLAGS, dir_fd=dir_fd), "rb") as f:
        return f.read()


def replace_files(base: str, dir_fd: int | None, contents: dict[str, bytes]) -> None:
    staged = {}
    try:
        for name, content in contents.items():
            tmp_path = os.path.join(base, f".drive.{secrets.token_hex(8)}")
            fd = os.open(tmp_path, NEW_FILE_FLAGS, 0o600, dir_fd=dir_fd)
            staged[name] = tmp_path
            with os.fdopen(fd, "wb") as f:
                f.write(content)
        for name in contents:
            os.replace(staged[name], os.path.join(base, name), src_dir_fd=dir_fd, dst_dir_fd=dir_fd)
            del staged[name]
    finally:
        for leftover in staged.values():
            with contextlib.suppress(FileNotFoundError):
                os.unlink(leftover, dir_fd=dir_fd)


def write_transcript(
    evidence_dir: str, expected_dir_id: str, label: str, stdout_path: str, stderr_path: str
) -> None:
    header = sys.stdin.buffer.read()
    stdout = pathlib.Path(stdout_path).read_bytes()
    stderr = pathlib.Path(stderr_path).read_bytes()
    json_name = f"{label}.json"
    contents = {f"{label}.txt": header + b"--- stdout ---\n" + stdout + b"--- stderr ---\n" + stderr}
    if is_json(stdout):
        contents[json_name] = stdout

    with opened_evidence_dir(evidence_dir, expected_dir_id) as dir_fd:
        base = evidence_dir if dir_fd is None else ""
        replace_files(base, dir_fd, contents)
        if json_name not in contents:
            with contextlib.suppress(FileNotFoundError):
                os.unlink(os.path.join(base, json_name), dir_fd=dir_fd)


def publish_screenshot(evidence_dir: str, expected_dir_id: str, name: str, source: str) -> None:
    if not SCREENSHOT_NAME.fullmatch(name) or ".." in name:
        raise SystemExit(f"not a screenshot file name: {name!r}")
    png = read_file(source)
    if not png.startswith(PNG_SIGNATURE):
        raise SystemExit(f"the captured screenshot is not a PNG: {source}")
    with opened_evidence_dir(evidence_dir, expected_dir_id) as evidence_fd:
        gui_path = GUI_EVIDENCE if evidence_fd is not None else os.path.join(evidence_dir, GUI_EVIDENCE)
        with contextlib.suppress(FileExistsError):
            os.mkdir(gui_path, 0o700, dir_fd=evidence_fd)
        with opened_dir(gui_path, evidence_fd) as (gui_fd, _):
            base = gui_path if gui_fd is None else ""
            with contextlib.suppress(FileNotFoundError):
                target = os.stat(os.path.join(base, name), dir_fd=gui_fd, follow_symlinks=False)
                if not stat.S_ISREG(target.st_mode):
                    raise SystemExit(f"refusing to replace a symbolic link or a special file: {GUI_EVIDENCE}/{name}")
            replace_files(base, gui_fd, {name: png})


def mark_sockdir(path: str, nonce: str) -> None:
    with opened_dir(path) as (dir_fd, dir_id):
        marker = os.path.join(path if dir_fd is None else "", SOCKDIR_MARKER)
        with os.fdopen(os.open(marker, NEW_FILE_FLAGS, 0o600, dir_fd=dir_fd), "wb") as f:
            f.write(os.fsencode(nonce))
    print(dir_id)


def remove_sockdir(path: str, expected_dir_id: str, nonce: str) -> None:
    with opened_dir(path) as (dir_fd, dir_id):
        if dir_id != expected_dir_id:
            raise SystemExit(f"GUI socket directory was replaced: {path} is {dir_id}, want {expected_dir_id or 'a recorded identity'}")
        base = path if dir_fd is None else ""
        try:
            marker = read_file(os.path.join(base, SOCKDIR_MARKER), dir_fd)
        except FileNotFoundError:
            raise SystemExit(f"GUI socket directory has no {SOCKDIR_MARKER}: {path}") from None
        if not nonce or marker != os.fsencode(nonce):
            raise SystemExit(f"GUI socket directory belongs to another run: {path}")
        unexpected = sorted(set(os.listdir(path if dir_fd is None else dir_fd)) - {SOCKDIR_MARKER, SOCKDIR_SOCKET})
        if unexpected:
            raise SystemExit(f"GUI socket directory has unexpected files, so nothing was removed: {path}: {unexpected}")
        with contextlib.suppress(FileNotFoundError):
            os.unlink(os.path.join(base, SOCKDIR_SOCKET), dir_fd=dir_fd)
        os.unlink(os.path.join(base, SOCKDIR_MARKER), dir_fd=dir_fd)
    os.rmdir(path)


def rename_without_nesting(source: str, target: str) -> None:
    os.rename(source, target)


COMMANDS = {
    "check-protocol": check_protocol,
    "check-isolated": check_isolated,
    "check-evidence-dir": check_evidence_dir,
    "prepare-evidence": prepare_evidence,
    "write-transcript": write_transcript,
    "publish-screenshot": publish_screenshot,
    "mark-sockdir": mark_sockdir,
    "remove-sockdir": remove_sockdir,
    "rename-dir": rename_without_nesting,
}

if __name__ == "__main__":
    try:
        COMMANDS[sys.argv[1]](*sys.argv[2:])
    except OSError as err:
        raise SystemExit(str(err)) from err
