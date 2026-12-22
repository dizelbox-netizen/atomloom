import unittest
from pathlib import Path
from unittest.mock import patch

from tools.lab_queue import process_cpu as cpu


class ProcessTest(unittest.TestCase):
    def setUp(self):
        self.lab = Path('/work/research/lab-work')
        self.paths = {1: Path('/work/data/test/dashboard-release/tradertip-r14'),
                      2: Path('/work/data/test/dashboard-release/tradertip-r805'),
                      3: self.lab / 'backtest-protocols/workers' / ('0'*64+'-'+'1'*64+'.host'),
                      4: Path('/elsewhere/other.host')}
        self.ps = """1 0 Tue Dec  8 14:50:00 2026 200:15.15 tradertip-r14
2 0 Thu Dec 17 18:45:01 2026 15:11.23 tradertip-r805
3 2 Thu Dec 17 18:45:02 2026 466:12.28 0000000000000000
4 2 Thu Dec 17 18:45:02 2026 10:01.34 bbbbbbbbbbbbbbbb
5 1 Thu Dec 17 18:45:03 2026 00:19.00 sqlite3
6 2 Thu Dec 17 18:45:04 2026 00:01.10 sqlite3
7 2 Thu Dec 17 18:45:04 2026 10:01.99 unrelated
"""

    def groups(self, raw):
        return cpu.classify(cpu.parse_clocks(raw), self.paths, self.lab)

    def test_clock_is_cumulative(self):
        self.assertEqual(cpu.cpu_seconds("466:12.28"), 466 * 60 + 12.28)
        self.assertEqual(cpu.cpu_seconds("2:15:35"), 8135)
        with self.assertRaises(ValueError):
            cpu.cpu_seconds("7")

    def test_only_the_checkout_and_parent_with_a_real_host(self):
        prev = self.groups(self.ps)
        self.assertEqual({k[0] for k in prev}, {2,3,6})
        post = self.groups(self.ps.replace("466:12.28","467:12.28").replace("15:11.23","15:16.23"))
        r = cpu.usage((100,prev), (110,post), 12)
        self.assertEqual(r['averageCores'], dict(dashboard=0.5,labHost=6,sqlite=0))
        self.assertEqual(r['measuredCapacityPct'],54.17)
        self.assertEqual(r['matchedHosts'],1)
        self.assertNotIn('tradertip', str(r))
        self.assertNotIn('/work', str(r))

    def test_pid_reuse_clock_reset_and_missing_samples(self):
        prev = self.groups(self.ps)
        for current in (self.ps.replace("18:45:02","19:20:00"), self.ps.replace("466:12","0:01")):
            self.assertFalse(cpu.usage((1,prev),(2,self.groups(current)),12)['available'])
        for first,last,cores in ((None,None,12),((1,prev),(1,prev),12),((1,prev),(2,prev),None)):
            self.assertFalse(cpu.usage(first,last,cores)['available'])

    def test_change_is_reported_and_not_counted(self):
        prev = self.groups(self.ps)
        post = self.groups(self.ps.replace("18:45:04","20:00:00"))
        r=cpu.usage((0,prev),(1,post),12)
        self.assertEqual(r['changedProcesses'],2)
        self.assertNotIn('sqlite',r['averageCores'])

    @patch('tools.lab_queue.process_cpu.sys.platform', 'darwin')
    @patch('tools.lab_queue.process_cpu.subprocess.check_output')
    def test_no_command_line_arguments_or_foreign_files(self, call):
        call.side_effect = [self.ps, ''.join(f'{k} {v}\n' for k,v in self.paths.items())]
        snap = cpu.sample(self.lab)
        self.assertEqual({k[0] for k in snap[1]}, {2,3,6})
        for args, _ in call.call_args_list:
            self.assertNotIn('args=', ' '.join(args[0]))
        call.side_effect=OSError()
        self.assertIsNone(cpu.sample(self.lab))


if __name__ == '__main__':
    unittest.main()
