"""Exercise the built Packrat CLI through a Unix terminal and a temporary home."""

import errno
import os
from pathlib import Path
import pty
import select
import signal
import sys
import tempfile
import termios
import time
import tomllib


def smoke(binary, home):
    child, tty = pty.fork()
    if child == 0:
        termios.tcsetwinsize(0, (40, 110))
        os.chdir(home)
        env = {**os.environ, "HOME": str(home), "TERM": "xterm-256color"}
        os.execve(binary, [binary], env)

    pending = b""

    def expect(text):
        nonlocal pending
        needle = text.encode("utf-8")
        deadline = time.monotonic() + 10
        while needle not in pending:
            if not select.select([tty], [], [], max(0, deadline - time.monotonic()))[0]:
                raise AssertionError(f"waiting for {text!r}, received {pending[-2000:]!r}")
            try:
                chunk = os.read(tty, 65536)
            except OSError as exc:
                if exc.errno != errno.EIO:
                    raise
                chunk = b""
            if not chunk:
                raise AssertionError(f"terminal closed before {text!r}: {pending[-2000:]!r}")
            pending += chunk
        pending = pending.split(needle, 1)[1]

    def send(data):
        os.write(tty, data.encode("utf-8"))

    def paste(text):
        send("\x1b[200~" + text + "\x1b[201~")

    reaped = False
    try:
        expect("\x1b[?1049h")
        expect("P A C K R A T")
        send("\r")
        expect("Choose Archive Location")
        send("\x05\x15\r")  # Move to end, delete the default path, submit.
        expect("Path cannot be empty.")
        termios.tcsetwinsize(tty, (44, 84))
        paste("archive café")
        send("\r")
        expect("Ready to Archive")
        send("\r")
        expect("Automatic Sync")
        send(" ")  # The default option leaves scheduling off.
        expect("Repositories")
        send(" ")
        expect("No repositories configured yet.")
        send("a")
        expect("Add Repository")
        paste("https://example.org/packrat/smoke")
        send("\t")
        paste("main,")
        send(" ")
        paste("develop")
        send("\t \r")
        expect("example.org/packrat/smoke")
        send("\x03")
        expect("\x1b[?1049l")

        for _ in range(100):
            pid, status = os.waitpid(child, os.WNOHANG)
            if pid:
                reaped = True
                if os.waitstatus_to_exitcode(status) != 0:
                    raise AssertionError(f"Packrat exited with wait status {status}")
                break
            time.sleep(0.05)
        if not reaped:
            raise AssertionError("Packrat did not exit after Ctrl+C")
    finally:
        os.close(tty)
        if not reaped:
            try:
                os.kill(child, signal.SIGKILL)
            except ProcessLookupError:
                pass
            os.waitpid(child, 0)

    with (home / ".packrat" / "packrat.toml").open("rb") as file:
        mf = tomllib.load(file)
    storage = home / "archive café"
    assert Path(mf["settings"]["storage_base"]).resolve() == storage.resolve(), mf
    assert (storage / "mirrors").is_dir() and (storage / "snapshots").is_dir()
    repo, = mf["repos"]
    assert repo["url"] == "https://example.org/packrat/smoke", repo
    assert repo["branches"] == ["main", "develop"] and repo["lfs"], repo


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="packrat-pty-") as directory:
        smoke(Path(sys.argv[1]).resolve(), Path(directory).resolve())
    print("Packrat terminal smoke passed")
