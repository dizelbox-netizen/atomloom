"""Open the registered macOS sandbox on its one loopback listener."""
import argparse
from datetime import datetime
from hashlib import sha256
from http.client import HTTPConnection, HTTPException
import json
import os
from pathlib import Path
import plistlib
import re
import subprocess
import time
from zoneinfo import ZoneInfo

ROOT = Path(__file__).resolve().parents[2]
SANDBOX = ROOT / 'data/sandbox-tests/SFB1'
RELEASE = SANDBOX / 'pilot-20261118/dashboard-release'
LABEL = 'org.tradertip.watchlist-sandbox'
PLIST = Path.home() / 'Library/LaunchAgents' / (LABEL + '.plist')
GUARD = SANDBOX / 'watchlist-calendar/sandboxguard-r1'
GUARD_HASH = '928abb10129086d6e13927d961715a74e4ae7726d492b6789514cc966870cee5'
HOST, PORT = '127.0.0.1', 18080
ORIGIN = f'http://{HOST}:{PORT}'


class Starting(OSError):
    """The service is responding while the broker connection is warming up."""


def require(ok, message):
    if not ok:
        raise ValueError(message)


def verify_file(path, expected):
    require(path.resolve(strict=True) == path and sha256(path.read_bytes()).hexdigest() == expected,
            f'Контрольная сумма файла {path.name} не совпала с ожидаемой.')


def service(expected):
    job = plistlib.loads(PLIST.read_bytes())
    args = job['ProgramArguments']
    revision = args[-1]
    require(re.fullmatch(r'r[1-9][0-9]*', revision) and (not expected or revision == expected),
            'В службе указана другая версия TraderTip.')
    launcher = RELEASE / f'launcher-{revision}.py'
    require(job['Label'] == LABEL and args == [
        str(GUARD), '--public-market', '--local-formulas', '--', '/usr/bin/python3', '-I', '-B',
        str(launcher), '--universe', 'configured', '--technical-pilot', '--release', revision],
        'Параметры службы не совпадают с профилем песочницы.')
    build = json.loads((ROOT / 'research/early-sandbox-2026-11-18' / f'dashboard-{revision}-build.json').read_bytes())
    require(build['release'] == revision, 'Версия выпуска не совпала с манифестом.')
    verify_file(GUARD, GUARD_HASH)
    verify_file(launcher, build['releaseLauncherSHA256'])
    verify_file(RELEASE / f'tradertip-{revision}', build['binarySHA256'])
    return build


def fetch(path):
    client = HTTPConnection(HOST, PORT, timeout=8)
    try:
        client.request('GET', path)
        response = client.getresponse()
        if response.status in (502, 503, 504):
            raise Starting()
        require(response.status == 200, f'Панель вернула HTTP {response.status} для {path}.')
        return response.read(4 << 20)
    finally:
        client.close()


def describe_status(status):
    """The aggregate BLOCKED flag also covers restrictions on individual stocks."""
    lines = [status['status']]
    reasons = {
        'AFTER_LOSS_COOLDOWN_ACTIVE': 'пауза после убытка',
        'ENTRY_ATTEMPT_INTERVAL_ACTIVE': 'пауза между попытками входа',
        'ACCOUNTING_RECONCILIATION': 'требуется сверка с брокером',
    }
    for row in status.get('restrictions', []):
        scope, code = row['scope'], row['code']
        require(re.fullmatch(r'\*|[A-Z0-9._-]{1,32}', scope) and re.fullmatch(r'[A-Z0-9_]+', code),
                'Не удалось прочитать ограничение входа.')
        label = {'*': 'Весь счёт', 'UNKNOWN': 'Бумага не определена'}.get(scope, scope)
        line = f"{label} · {reasons.get(code, code)}"
        if row.get('until'):
            # Go emits variable precision UTC timestamps. Python 3.9 accepts
            # only 3 or 6 fractional digits, so display whole seconds.
            stamp = re.sub(r'\.\d+Z$', 'Z', row['until'])
            end = datetime.strptime(stamp, '%Y-%m-%dT%H:%M:%S%z')
            line += f" до {end.astimezone(ZoneInfo('Europe/Moscow')):%d.%m %H:%M:%S} МСК"
        lines.append(line)
    if status.get('truncated'):
        lines.append('Показана только часть ограничений.')
    return '\n'.join(lines)


def check(build):
    status = json.loads(fetch('/api/execution/status'))
    require(status.get('environment') == 'SANDBOX' and status.get('engineAvailable') is True
            and status.get('sourceSHA256') == build['sourceSHA256'],
            'На порту 18080 не удалось подтвердить установленную песочницу.')
    delivery = json.loads((ROOT / 'research/sandbox-functional-bootstrap-2026-11-16/DELIVERY.json').read_bytes())
    account = json.loads(fetch('/api/broker?poll=1&evidence=1'))
    require(account.get('accountVerified') is True and account.get('accountSHA256') == delivery['accountSHA256'],
            'Брокер не подтвердил выбранный счёт песочницы.')
    configured = json.loads((ROOT / 'config.json').read_bytes())
    if isinstance(configured, dict):
        configured = configured['stocks']
    symbols = sorted(x['ticker'] if isinstance(x, dict) else x for x in configured)
    require(symbols and sorted(x['ticker'] for x in json.loads(fetch('/api/stocks'))) == symbols,
            'Список акций отличается от настроек панели.')
    require(b'<title>SANDBOX' in fetch('/'), 'На странице отсутствует отметка SANDBOX.')
    return describe_status(status)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--check', action='store_true', help='проверить сервер без запуска и открытия браузера')
    parser.add_argument('--charts-only', action='store_true')
    parser.add_argument('--release', help='ожидаемая версия службы')
    args = parser.parse_args()
    build = service(args.release)
    deadline = time.monotonic() + 60
    requested = False
    while True:
        try:
            status = check(build)
            break
        except (ConnectionRefusedError, Starting) as error:
            if args.check or time.monotonic() >= deadline:
                raise
            if isinstance(error, ConnectionRefusedError) and not requested:
                subprocess.run(['/bin/launchctl', 'kickstart', f'gui/{os.getuid()}/{LABEL}'], check=True, timeout=15)
                requested = True
            time.sleep(1)
    url = ORIGIN + ('/?ticker=FESH#mapSec' if args.charts_only else '/')
    print(f"TraderTip {build['release']} · SANDBOX · {url}\n{status}")
    if not args.check:
        subprocess.run(['/usr/bin/open', url], check=True)


if __name__ == '__main__':
    try:
        main()
    except ValueError as error:
        raise SystemExit(str(error))
    except (OSError, KeyError, IndexError, TypeError, HTTPException, plistlib.InvalidFileException, subprocess.SubprocessError):
        raise SystemExit(f'Не удалось проверить песочницу на {ORIGIN}. Проверьте службу {LABEL}.')
