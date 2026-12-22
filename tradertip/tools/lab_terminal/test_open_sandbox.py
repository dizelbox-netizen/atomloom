import os
import unittest
from unittest.mock import patch

from tools.lab_terminal import open_sandbox as app


class OpenSandboxTest(unittest.TestCase):
    def test_cooldown_is_scoped_to_its_ticker(self):
        result = app.describe_status({'status': 'BLOCKED', 'restrictions': [
            {'scope': 'OZON', 'code': 'AFTER_LOSS_COOLDOWN_ACTIVE', 'until': '2026-12-20T09:00:25.441557123Z'},
        ]})
        self.assertEqual(result, 'BLOCKED\nOZON · пауза после убытка до 20.12 12:00:25 МСК')

    def test_global_and_unknown_restrictions_remain_visible(self):
        result = app.describe_status({'status': 'BLOCKED', 'truncated': True, 'restrictions': [
            {'scope': '*', 'code': 'ACCOUNTING_RECONCILIATION'},
            {'scope': 'UNKNOWN', 'code': 'OTHER_HOLD'},
        ]})
        self.assertIn('Весь счёт · требуется сверка с брокером', result)
        self.assertIn('OTHER_HOLD', result)
        self.assertIn('часть ограничений', result)
        self.assertEqual(app.describe_status({'status': 'PRECHECK_REQUIRED', 'restrictions': []}), 'PRECHECK_REQUIRED')

    def invoke(self, outcomes, *args):
        with patch('sys.argv', ['open_sandbox', *args]), patch.object(app, 'service', return_value={'release': 'r807'}), \
                patch.object(app, 'check', side_effect=outcomes), patch.object(app.time, 'sleep'), \
                patch.object(app.subprocess, 'run') as command, patch('builtins.print'):
            self.command = command
            app.main()
            return [call.args[0] for call in command.call_args_list]

    def test_read_only(self):
        self.assertEqual(self.invoke(['PRECHECK_REQUIRED'], '--check'), [])
        with self.assertRaises(ConnectionRefusedError):
            self.invoke([ConnectionRefusedError()], '--check')
        self.command.assert_not_called()

    def test_wrong_account_or_mode_never_opens(self):
        with self.assertRaises(ValueError):
            self.invoke([ValueError('wrong account')])
        self.command.assert_not_called()

    def test_running_dashboard_does_not_restart(self):
        self.assertEqual(self.invoke([app.Starting(), 'BLOCKED'], '--charts-only'),
                         [['/usr/bin/open', 'http://127.0.0.1:18080/?ticker=FESH#mapSec']])

    def test_single_start_and_no_forced_restart(self):
        calls = self.invoke([ConnectionRefusedError(), ConnectionRefusedError(), app.Starting(), 'PRECHECK_REQUIRED'])
        self.assertEqual(calls, [
            ['/bin/launchctl', 'kickstart', f'gui/{os.getuid()}/org.tradertip.watchlist-sandbox'],
            ['/usr/bin/open', 'http://127.0.0.1:18080/'],
        ])
