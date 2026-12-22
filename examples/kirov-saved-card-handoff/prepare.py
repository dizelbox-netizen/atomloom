"""Pack two explicitly saved local HTML cards into a pinned Studio workspace."""
import argparse
from hashlib import sha256
import json
import os
from pathlib import Path
import re
import secrets
import stat
import subprocess
import sys

TEMPLATE_SHA = "5ceb9431293adc97747f3c2bf7520ba4b611f10dc2c09e7513416b4144b42f26"
PLAN = "6cd8275790a80d7013ceda0c56d7e63a7fc2bbe3ea1c6d67171a5ae3fe67dbd6"
FORMAT = "atomloom.studio.workspace"
SOURCES = (
    ("m2", "m2bomber", re.compile(r"https://ru\.m2bomber\.com/obj/([0-9]{3,20})/view/house-sell/[a-z0-9-]+/[a-z0-9-]+/?")),
    ("mir", "mirkvartir", re.compile(r"https://dom\.mirkvartir\.ru/([0-9]{7,20})/")),
)
OUTPUT_NAME = re.compile(r"[a-zA-Z0-9][a-zA-Z0-9_.-]{0,95}\.json")


class Refused(Exception):
    pass


class Parser(argparse.ArgumentParser):
    def error(self, _message):
        raise Refused("invalid_arguments")


def digest(raw):
    return sha256(raw).hexdigest()


def read_regular(path, cap):
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(fd, "rb") as stream:
        before = os.fstat(fd)
        if not stat.S_ISREG(before.st_mode) or before.st_size > cap:
            raise Refused("input_not_regular_or_too_large")
        raw = stream.read(cap + 1)
        after = os.fstat(fd)
        if (len(raw) > cap or len(raw) != before.st_size or before.st_size != after.st_size
                or before.st_mtime_ns != after.st_mtime_ns or before.st_ctime_ns != after.st_ctime_ns):
            raise Refused("input_changed_or_too_large")
        return raw


def exact_int(raw):
    if len(raw) > 20 or raw == "-0":
        raise Refused("invalid_json_integer")
    n = int(raw)
    if not -(1 << 63) <= n <= (1 << 63) - 1:
        raise Refused("invalid_json_integer")
    return n


def reject_number(_raw):
    raise Refused("invalid_json_integer")


def exact_members(pairs):
    row = {}
    for k, v in pairs:
        if k in row:
            raise Refused("duplicate_json_member")
        row[k] = v
    return row


def decode(raw):
    return json.loads(raw.decode("utf-8"), object_pairs_hook=exact_members,
                      parse_int=exact_int, parse_float=reject_number, parse_constant=reject_number)


def encode(value):
    return json.dumps(value, ensure_ascii=False, separators=(",", ":"), allow_nan=False).encode("utf-8")


def parse_previous(raw):
    previous = decode(raw)
    if not isinstance(previous, list) or len(previous) > 256 or any(not isinstance(r, dict) for r in previous):
        raise Refused("invalid_previous")
    return previous


def parse_polygon(raw):
    polygon = decode(raw)
    if not isinstance(polygon, list) or len(polygon) < 3:
        raise Refused("invalid_polygon")
    for vertex in polygon:
        if (not isinstance(vertex, dict) or set(vertex) != {"lat_e6", "lon_e6"}
                or type(vertex["lat_e6"]) is not int or type(vertex["lon_e6"]) is not int):
            raise Refused("invalid_polygon")
    return polygon


def prepare(args):
    if not OUTPUT_NAME.fullmatch(args.name):
        raise Refused("invalid_output_name")
    template = read_regular(args.template, 1 << 20)
    if digest(template) != TEMPLATE_SHA:
        raise Refused("template_mismatch")
    formula = decode(template)["formula"]
    cards, info = [], []
    for key, source, pattern in SOURCES:
        url, identity = getattr(args, key + "_url"), getattr(args, key + "_id")
        match = pattern.fullmatch(url) if len(url) <= 256 else None
        if not match or identity != source + ":" + match[1]:
            raise Refused("invalid_card_identity")
        raw = read_regular(getattr(args, key + "_html"), 32 << 10)
        html = raw.decode("utf-8")
        if not html.strip() or "\x00" in html or html.startswith("\ufeff"):
            raise Refused("invalid_html_text")
        cards.append(dict(id=identity, source=source, url=url, html=html))
        info.append(dict(source=source, id=identity, bytes=len(raw), sha256=digest(raw)))

    previous = [] if args.initial else parse_previous(read_regular(args.previous, 256 << 10))
    polygon = parse_polygon(read_regular(args.polygon, 16 << 10))
    inputs = encode(dict(cards=cards, previous=previous, polygon=polygon))
    if len(inputs) > 512 << 10:
        raise Refused("workspace_input_limit")
    workspace = encode(dict(format=FORMAT, version=1, formula=formula, inputs=inputs.decode("utf-8")))
    if len(workspace) > 1 << 20:
        raise Refused("workspace_limit")
    cleanup = save_checked(args, workspace)
    return dict(staging_cleanup=cleanup, status="prepared_not_run", coverage="partial_saved_cards", plan_sha256=PLAN,
                workspace_sha256=digest(workspace), captures=info)


def save_checked(args, raw):
    # Trust premise: this explicitly selected directory and its path ancestry
    # are controlled by the operator, not by concurrent writers under their UID.
    directory = Path(os.path.abspath(args.directory))
    dirfd = os.open(directory, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    tmp = ".atomloom-stage-" + secrets.token_hex(16)
    exists = False
    committed = False
    cleaned = True
    try:
        st = os.fstat(dirfd)
        if not stat.S_ISDIR(st.st_mode) or st.st_uid != os.geteuid() or st.st_mode & 0o077:
            raise Refused("output_directory_not_private")
        try:
            os.stat(args.name, dir_fd=dirfd, follow_symlinks=False)
        except FileNotFoundError:
            pass
        else:
            raise Refused("output_exists")
        fd = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600, dir_fd=dirfd)
        exists = True
        with os.fdopen(fd, "wb") as stream:
            stream.write(raw)
            stream.flush()
            os.fsync(stream.fileno())
        # Payload is a bounded local file; stdout is only the trusted native
        # pure contract and never passed to user output or diagnostics.
        executable = Path(os.path.abspath(args.binary))
        outcome = subprocess.run([executable, "check-workspace", directory/tmp,
                                  "--expect-workspace", digest(raw)], cwd=directory,
                                 stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                                 stderr=subprocess.DEVNULL, timeout=12, check=False)
        if outcome.returncode or len(outcome.stdout) > 32 << 10 or decode(outcome.stdout).get("plan_hash") != PLAN:
            raise Refused("native_contract_refused")
        try:
            os.link(tmp, args.name, src_dir_fd=dirfd, dst_dir_fd=dirfd, follow_symlinks=False)
        except FileExistsError:
            raise Refused("output_exists") from None
        committed = True
    finally:
        try:
            if exists:
                try:
                    os.unlink(tmp, dir_fd=dirfd)
                except OSError:
                    if not committed:
                        raise
                    cleaned = False
        finally:
            os.close(dirfd)
    return "complete" if cleaned else "private_temporary_file_may_remain"


def main():
    p = Parser(description=__doc__)
    for name in ("binary","template","m2-html","m2-id","m2-url","mir-html","mir-id","mir-url","polygon","directory","name"):
        p.add_argument("--" + name, required=True)
    prior = p.add_mutually_exclusive_group(required=True)
    prior.add_argument("--previous")
    prior.add_argument("--initial", action="store_true")
    try:
        out = prepare(p.parse_args())
    except Refused as e:
        print(json.dumps({"error": str(e)}), file=sys.stderr)
        return 1
    except (OSError, ValueError, RecursionError, subprocess.SubprocessError, AttributeError, KeyError):
        print('{"error":"local_input_or_check_failed"}', file=sys.stderr)
        return 1
    print(encode(out).decode("utf-8"))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
