#!/usr/bin/env python3
"""Record a program running in a pseudo-terminal, with scripted key presses.

    record.py --out scene.jsonl --cols 100 --rows 30 \\
        --type "govideo2terminal demo" --keys '[[3, "f"], [6, "q"]]' --end 8 \\
        -- govideo2terminal demo

The program runs for real, in a real terminal of the size given, so what is
recorded is exactly what it writes. Before it starts, the command is "typed"
after a shell prompt, so the picture shows how it was run. At the times given
in --keys (seconds after the program starts) the key strings are sent to it.
At --end seconds, if it is still running, "q" is sent.

The recording is a JSON-lines file: a header line, then {"t": seconds, "b":
base64 of the bytes written to the terminal}.

Standard library only, so it runs wherever Python 3 does.
"""
import argparse
import base64
import fcntl
import json
import os
import pty
import select
import signal
import struct
import sys
import termios
import time

TYPING_DELAY = 0.045  # seconds between typed characters


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--out", required=True, help="where to write the recording")
    ap.add_argument("--cols", type=int, default=100)
    ap.add_argument("--rows", type=int, default=30)
    ap.add_argument("--prompt", default="$ ", help="the shell prompt shown before the typed command")
    ap.add_argument("--type", dest="typed", default="", help="the command text to show being typed")
    ap.add_argument("--keys", default="[]", help='JSON list of [seconds, "keys"] to send, e.g. [[3,"f"]]')
    ap.add_argument("--end", type=float, default=10.0, help="seconds after the program starts at which q is sent")
    ap.add_argument("cmd", nargs=argparse.REMAINDER, help="-- then the command to run")
    args = ap.parse_args()

    cmd = args.cmd[1:] if args.cmd[:1] == ["--"] else args.cmd
    if not cmd:
        ap.error("give the command to run after --")
    keys = sorted((float(t), k) for t, k in json.loads(args.keys))

    events = []
    clock = time.monotonic()

    def emit(data):
        events.append({"t": round(time.monotonic() - clock, 4), "b": base64.b64encode(data).decode()})

    # Show the prompt and the command being typed. This is drawn by the
    # recorder, not by a shell, so it needs no shell to look the same everywhere.
    emit(args.prompt.encode())
    for ch in args.typed:
        time.sleep(TYPING_DELAY)
        emit(ch.encode())
    time.sleep(0.3)
    emit(b"\r\n")

    pid, fd = pty.fork()
    if pid == 0:  # the child: the program, with the terminal's size set
        fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", args.rows, args.cols, 0, 0))
        env = dict(os.environ, TERM="xterm-256color", COLORTERM="truecolor")
        os.execvpe(cmd[0], cmd, env)
    fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", args.rows, args.cols, 0, 0))

    started = time.monotonic()
    sent_quit = False
    pending = list(keys)
    deadline = None
    status = None
    while True:
        elapsed = time.monotonic() - started
        while pending and elapsed >= pending[0][0]:
            os.write(fd, pending.pop(0)[1].encode())
        if not sent_quit and elapsed >= args.end:
            os.write(fd, b"q")
            sent_quit = True
            deadline = time.monotonic() + 5
        if deadline and time.monotonic() > deadline:
            os.kill(pid, signal.SIGTERM)
            deadline = None
        ready, _, _ = select.select([fd], [], [], 0.01)
        if ready:
            try:
                data = os.read(fd, 65536)
            except OSError:  # the program closed the terminal
                data = b""
            if not data:
                break
            emit(data)
        done, status = os.waitpid(pid, os.WNOHANG)
        if done:
            # Collect whatever the program wrote last.
            while select.select([fd], [], [], 0.05)[0]:
                try:
                    data = os.read(fd, 65536)
                except OSError:
                    break
                if not data:
                    break
                emit(data)
            break

    with open(args.out, "w") as f:
        f.write(json.dumps({"cols": args.cols, "rows": args.rows, "cmd": cmd, "typed": args.typed}) + "\n")
        for e in events:
            f.write(json.dumps(e) + "\n")
    code = os.WEXITSTATUS(status) if status is not None and os.WIFEXITED(status) else -1
    print(f"recorded {len(events)} writes over {events[-1]['t']:.1f}s to {args.out}; the program exited {code}", file=sys.stderr)
    return 0 if code == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
