#!/usr/bin/env python3
"""Review a published skill's HTTP or browser permissions locally. Never dispatch a live run."""
from __future__ import annotations

import argparse
from datetime import datetime
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import sys
import tempfile
import time

if __name__ == "__main__":
    os.environ["ASSISTANT_NO_DOTENV"] = "1"
    sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

from server import config, loom, loom_browser, loom_client, loom_http, loom_http_skill, loom_repo as repo
from server import loom_runtime, policy, store


class Denied(Exception):
    pass


class Parser(argparse.ArgumentParser):
    def error(self, message):
        # argparse normally echoes unknown arguments, including accidental credentials.
        self.print_usage(sys.stderr)
        self.exit(2, "Проверьте аргументы команды. Справка — --help. Секреты в командной строке запрещены.\n")


def require(condition, message):
    if not condition:
        raise Denied(message)


def private_dir(path):
    info = path.lstat()
    require(path.is_absolute() and path.resolve(strict=True) == path and stat.S_ISDIR(info.st_mode)
            and info.st_uid == os.geteuid() and stat.S_IMODE(info.st_mode) == 0o700,
            "Нужен личный каталог владельца с правами 0700 без символических ссылок.")


def private_file(info):
    require(stat.S_ISREG(info.st_mode) and info.st_uid == os.geteuid() and info.st_nlink == 1
            and stat.S_IMODE(info.st_mode) == 0o600,
            "Требуется обычный файл владельца с правами 0600 без ссылок.")


def review_path(value, grants):
    path = Path(value).absolute()
    private_dir(path.parent)
    require(path.suffix == ".json" and not any(parent.samefile(grants) for parent in path.parents),
            "Храните входы, манифест и черновик в файлах .json вне каталога разрешений.")
    return path


def read_json(path):
    def unique(entries):
        result = dict(entries)
        require(len(result) == len(entries), "В JSON повторяются ключи.")
        return result

    def reject(_):
        raise Denied("В JSON допустимы только целые числа int64.")

    def integer(text):
        n = int(text)
        return n if -(2**63) <= n < 2**63 else reject(text)

    require(path.suffix == ".json", "Нужен файл .json.")
    private_file(path.lstat())
    with os.fdopen(os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK), "rb") as stream:
        private_file(os.fstat(stream.fileno()))
        raw = stream.read(loom_client.MAX_BYTES + 1)
    require(len(raw) <= loom_client.MAX_BYTES, "Слишком большой файл JSON.")
    data = json.loads(raw.decode(), object_pairs_hook=unique, parse_float=reject, parse_constant=reject, parse_int=integer)
    require(isinstance(data, dict), "Нужен объект JSON.")
    return data, hashlib.sha256(raw).hexdigest()


def publish(path, data):
    # Publish a complete file without replacing an existing grant, even if
    # two operators race. Until unlink, the host rejects the second link.
    raw = (json.dumps(data, ensure_ascii=False, indent=2, allow_nan=False) + "\n").encode()
    require(len(raw) <= loom_client.MAX_BYTES, "Файл превышает лимит AtomLoom.")
    private_dir(path.parent)
    fd, tmp = tempfile.mkstemp(dir=path.parent, prefix=".review-")
    try:
        with os.fdopen(fd, "wb") as stream:
            stream.write(raw)
            stream.flush()
            os.fsync(stream.fileno())
        os.link(tmp, path, follow_symlinks=False)
    finally:
        os.unlink(tmp)
    sync_dir(path.parent)
    return hashlib.sha256(raw).hexdigest()


def sync_dir(path):
    fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def initialize(grants):
    binary = loom_client.DEV / "bin" / "atomloom-host"
    private_dir(binary.parent.parent)
    private_dir(binary.parent)
    require(loom_runtime._private(binary) and os.access(binary, os.X_OK), "Проверьте установленный atomloom-host.")
    require(not os.path.lexists(grants), "Каталог уже существует. Журнал не переинициализирован.")
    subprocess.run([binary, "-init-http-ledger", "-http-grants", grants], check=True, timeout=10,
                   env={"PATH": "/usr/bin:/bin"}, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL)
    private_dir(grants)
    sync_dir(grants.parent)


def current(skill, supplied, rule_id=None):
    require(isinstance(skill, str) and re.fullmatch("[a-zа-яё0-9-]{1,60}", skill)
            and store._safe_slug(skill) == skill and isinstance(supplied, dict),
            "Проверьте имя скила и его входные параметры.")
    folder = config.SKILLS / skill
    template = folder / "skill.md"
    require(folder.resolve(strict=True) == folder and stat.S_ISREG(template.lstat().st_mode)
            and not (folder / "runs.jsonl").is_symlink(), "Проверьте путь к скилу.")
    content = template.read_bytes()
    meta, _ = store._parse_frontmatter(content.decode())
    source = dict(meta, name=skill, enabled=meta.get("enabled", True), runner=meta.get("runner"),
                  settings=meta.get("settings") or {})
    binding = repo.get("skills", repo.key(skill))
    definition = repo.get("definitions", binding["name"])
    version = repo.version_of(definition, binding["version"])
    require(binding["skill"] == skill and repo.external_profile(version) and not config.EVAL_REPLAY
            and skill not in config.DEMO_FORMULA_SKILLS, "Нужен скил с подключённой HTTP-формулой или браузерной формулой.")
    if rule_id is not None or "inbox_link" in binding:
        from server import loom_inbox_browser
        require(rule_id and "inbox_link" in binding and not supplied,
                "Для входящих нужен --rule с ID включённого правила. Ручные входы здесь недоступны.")
        return loom_inbox_browser.rule_scope(binding, version, rule_id, hashlib.sha256(content).hexdigest()), version
    args = loom._resolve_inputs(binding, version, store._validated_skill_inputs(source, supplied))
    decision = loom.choose_execution(binding, definition, version, args, skill=source)
    require(decision["mode"] == "formula", "Проверьте активную публикацию, привязку и настройки скила.")
    scope = loom_http_skill.grant_scope(binding, args, hashlib.sha256(content).hexdigest())
    return scope, version


def validate(draft, snapshot=None):
    require(draft.keys() == {"grant", "skill_inputs"} and isinstance(draft["grant"], dict),
            "Нужен черновик, созданный командой prepare.")
    grant = draft["grant"]
    rule_id = grant["scope"].get("inbox", {}).get("rule_id")
    scope, version = snapshot or current(grant["scope"]["skill"], draft["skill_inputs"], rule_id)
    require(loom_http._canonical(scope) == loom_http._canonical(grant["scope"]),
            "Изменились скил, привязка, версия формулы или входы. Подготовьте новый черновик.")
    require(type(grant["expires"]) is int and time.time() < grant["expires"] < 2**63,
            "Срок доступа истёк или указан неверно.")
    browser = repo.external_profile(version) == "browser"
    fields = {"scope", "expires"}
    if browser:
        fields.update({"actions", "browser_scope"})
        if snapshot is not None:
            # Prepare derives the complete manifest. Installation derives it
            # again independently, even with a matching operator checksum.
            with loom_runtime.local_host():
                plan = loom_browser.inspect_saved(version, scope["input"], replay=False)
            grant.update(actions=plan["actions"], browser_scope=plan["scope_sha256"])
    else:
        fields.add("gets")
    if "credential" in grant:
        fields.add("credential")
        require(isinstance(grant["credential"], str) and repo.IDENTIFIER.fullmatch(grant["credential"]),
                "Укажите имя учётной записи без расширения .token.")
    write = "browser.click" in version["scope"] if browser else "post" in version["http"]
    if write:
        fields.add("operation")
        if not browser:
            fields.add("post")
        require(isinstance(grant.get("operation"), str) and re.fullmatch("[A-Za-z0-9._:-]{1,128}", grant["operation"]),
                "Для записи задайте постоянный идентификатор --operation. При повторе сохраните его.")
    require(grant.keys() == fields, "Поля разрешения не соответствуют опубликованной формуле.")
    require(not policy.secret_findings(loom_http._canonical(draft).decode()),
            "В данных найден возможный секрет. Используйте отдельный файл .token.")
    if browser:
        if snapshot is None:
            with loom_runtime.local_host():
                plan = loom_browser.inspect_saved(version, scope["input"], replay=False)
        require(plan["plan"]["hash"] == scope["hash"] and grant["browser_scope"] == plan["scope_sha256"]
                and grant["actions"] == plan["actions"], "Список действий или область доступа изменились.")
        if rule_id:
            from server import loom_inbox_browser
            loom_inbox_browser.check_ports(version, scope["inbox"]["mapping"], plan["actions"])
        require("credential" not in grant or any(a["op"] == "get" and a["url"].startswith("https://")
                                                for a in plan["actions"]), "Токен допустим только для GET по HTTPS.")
    else:
        # Only plan and replay are requested on a new private Unix socket. A
        # replay also compares computed URLs and JSON bodies with the manifest.
        manifest = {k: grant[k] for k in ("gets", "post") if k in grant}
        with loom_runtime.local_host():
            plan = loom_http.plan(dict(document=version["document"], input=scope["input"], **manifest))["plan"]
            require(plan["hash"] == scope["hash"], "Изменился план формулы.")
            reads = [dict(row, body=fixture["body"]) for row, fixture in
                     zip(grant["gets"], version["http"]["reads"], strict=True)]
            fixtures = dict(reads=reads, **({"post": grant["post"]} if write else {}))
            loom_http_skill.simulate(dict(version, http=fixtures), scope["input"])
    # The host is short-lived. Recheck after compilation and before publishing.
    latest, _ = current(scope["skill"], draft["skill_inputs"], rule_id)
    require(loom_http._canonical(latest) == loom_http._canonical(scope) and time.time() < grant["expires"],
            "За время проверки изменились условия доступа. Подготовьте новый черновик.")
    return loom_http_skill.grant_key(scope)


def execute(args):
    grants = config.STATE / "atomloom" / "http-host"
    private_dir(grants.parent)
    if args.command == "init":
        initialize(grants)
        print("Создан журнал внешних операций. Разрешений пока нет.")
        return
    private_dir(grants)
    if args.command == "revoke":
        require(re.fullmatch("[0-9a-f]{64}", args.key), "Нужен ключ доступа из команды install.")
        path = grants / (args.key + ".json")
        private_file(path.lstat())
        path.unlink()
        sync_dir(grants)
        print("Доступ отозван. Журнал операций и учётные данные сохранены.")
        return
    if args.command == "prepare":
        inputs = read_json(review_path(args.inputs, grants))[0] if args.inputs is not None else {}
        snapshot = current(args.skill, inputs, args.rule)
        if repo.external_profile(snapshot[1]) == "browser":
            require(args.manifest is None, "Сервис сам соберёт список действий браузера из формулы. Уберите --manifest.")
            manifest = {}
        else:
            require(args.manifest, "Для HTTP-формулы нужен --manifest.")
            manifest, _ = read_json(review_path(args.manifest, grants))
            require(manifest.keys() in ({"schema", "gets"}, {"schema", "gets", "post"})
                    and type(manifest["schema"]) is int and manifest["schema"] == 1,
                    "В манифесте нужны schema 1, список gets и при необходимости post.")
            del manifest["schema"]
        expiry = datetime.fromisoformat(args.expires.replace("Z", "+00:00"))
        require(expiry.tzinfo is not None, "Укажите срок с часовым поясом, например 2027-01-01T12:00:00+03:00.")
        grant = dict(manifest, scope=snapshot[0], expires=int(expiry.timestamp()))
        if args.operation is not None:
            grant["operation"] = args.operation
        if args.credential is not None:
            grant["credential"] = args.credential
        draft = dict(skill_inputs=inputs, grant=grant)
        key = validate(draft, snapshot)
        checksum = publish(review_path(args.out, grants), draft)
        print("Черновик готов. Проверьте его содержимое перед установкой. Доступ пока не выдан.")
        print("SHA256", checksum)
    else:
        draft, checksum = read_json(review_path(args.draft, grants))
        require(checksum == args.sha256, "Хеш черновика изменился. Заново проверьте файл.")
        key = validate(draft)
        grant = draft["grant"]
        if "credential" in grant:
            # Only the Go host may open the credential.
            token = (grants / (grant["credential"] + ".token")).lstat()
            private_file(token)
            require(0 < token.st_size <= 8192, "Для токена требуется от 1 до 8192 байт.")
        ledger = grants / "ledger"
        private_dir(ledger)
        for name in ("state.json", "store.lock"):
            private_file((ledger / name).lstat())
        require((ledger / "state.json").lstat().st_size, "Журнал пуст. Восстановите прежний журнал.")
        publish(grants / (key + ".json"), grant)
        if "inbox" in grant["scope"]:
            print("Разрешение установлено для этой редакции правила. Запуск возможен по новому сообщению.")
        else:
            print("Разрешение установлено. Для запуска откройте скил в ассистенте.")
    print("Ключ доступа", key)


def main(argv=None):
    parser = Parser(description="Управление доступом скила к HTTP и браузеру без выполнения действий.")
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("init", help="Создать новый журнал один раз")
    prepare = commands.add_parser("prepare", help="Проверить входы и сохранить черновик вне каталога разрешений")
    prepare.add_argument("skill", help="Имя скила")
    source = prepare.add_mutually_exclusive_group(required=True)
    source.add_argument("--inputs", help="JSON с параметрами ручного запуска скила")
    source.add_argument("--rule", help="ID включённого правила входящих для браузерной формулы")
    prepare.add_argument("--manifest", help="Только для HTTP. Для браузера список действий вычисляется из формулы.")
    prepare.add_argument("--out", required=True, help="Новый файл черновика .json")
    prepare.add_argument("--expires", required=True, help="Срок доступа в формате ISO 8601 с часовым поясом")
    prepare.add_argument("--operation", help="Постоянный ID операции, обязателен для POST или нажатия кнопки")
    prepare.add_argument("--credential", help="Имя учётной записи без .token")
    install = commands.add_parser("install", help="Явно разрешить проверенный черновик")
    install.add_argument("draft", help="Файл черновика")
    install.add_argument("--sha256", required=True, help="Хеш проверенного черновика из prepare")
    commands.add_parser("revoke", help="Отозвать только это разрешение").add_argument("key", help="Ключ доступа")
    args = parser.parse_args(argv)
    try:
        execute(args)
        return 0
    except Denied as exc:
        message = str(exc)
    except FileExistsError:
        message = "Файл уже существует. Выберите новый черновик или явно отзовите прежний доступ."
    except (OSError, subprocess.SubprocessError):
        message = "Проверьте пути, права доступа, установленный хост и наличие журнала."
    except (ValueError, TypeError, KeyError, AttributeError, OverflowError, RecursionError, loom_client.LoomError):
        message = "Не удалось сверить формулу, входы и манифест. Проверьте версию, шаги, адреса и тело запроса."
    print(message, file=sys.stderr)
    return 1


if __name__ == "__main__":
    sys.exit(main())
