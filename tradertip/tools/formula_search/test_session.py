import io
import json
import unittest
from concurrent.futures import ThreadPoolExecutor
from unittest.mock import patch

import session
from recovery import proposals, PEAK_REGISTRY


class Child:
    def __init__(self, reply=b'{"ok":true}\n' * 4):
        self.stdin = io.BytesIO()
        self.stdout = io.BytesIO(reply)
        self.dead = False

    def kill(self):
        self.dead = True

    def poll(self):
        return 0 if self.dead else None

    def wait(self, timeout=None):
        self.dead = True


class SessionTest(unittest.TestCase):
    def setUp(self):
        cmd = patch.object(session, "command", return_value=["offline"])
        popen = patch.object(session.subprocess, "Popen")
        cmd.start()
        self.program = popen.start()
        self.addCleanup(cmd.stop)
        self.addCleanup(popen.stop)
        self.addCleanup(session.close)

    def test_reuse_inside_phase_then_release_and_reopen(self):
        a, b = Child(), Child()
        self.program.side_effect = [a, b]
        with session.replay_scope():
            for period in ("early", "late"):
                self.assertTrue(session.simulate("selection", period, "test")["ok"])
            self.assertEqual(self.program.call_count, 1)
            self.assertEqual(len(a.stdin.getvalue().splitlines()), 2)
        self.assertTrue(a.dead and a.stdin.closed and a.stdout.closed)
        self.assertFalse(session.CHILDREN)
        self.assertTrue(session.simulate("selection", "early", "test")["ok"])
        self.assertEqual(self.program.call_count, 2)
        self.assertFalse(b.dead)

    def test_exception_releases_joined_threads_but_skips_other_active_pool(self):
        a, b = Child(), Child()
        self.program.side_effect = [a, b]
        with ThreadPoolExecutor(1) as other:
            other.submit(session.simulate, "selection", "early", "test").result()
            with self.assertRaisesRegex(ValueError, "failed batch"):
                with session.replay_scope(), ThreadPoolExecutor(1) as pool:
                    pool.submit(session.simulate, "selection", "late", "test").result()
                    raise ValueError("failed batch")
            self.assertFalse(a.dead)
            self.assertTrue(b.dead and b.stdin.closed and b.stdout.closed)
            self.assertTrue(other.submit(session.simulate, "selection", "late", "test").result()["ok"])
        session.close()
        self.assertTrue(a.dead)
        self.assertFalse(session.CHILDREN)

    def test_bad_replies_release_both_pipes_and_allow_retry(self):
        for raw, error in ((b"", RuntimeError), (b"incomplete", json.JSONDecodeError)):
            failed = Child(raw)
            self.program.return_value = failed
            with self.assertRaises(error):
                session.simulate("selection", "early", "test")
            self.assertTrue(failed.dead and failed.stdout.closed and failed.stdin.closed)
            self.assertFalse(session.CHILDREN)
        self.program.return_value = Child()
        self.assertTrue(session.simulate("selection", "early", "test")["ok"])

    def test_unresponsive_process_killed_after_grace_period(self):
        stuck = Child()
        self.program.return_value = stuck
        with patch.object(stuck, "wait", side_effect=[session.subprocess.TimeoutExpired("worker", 5), 0]):
            with session.replay_scope():
                session.simulate("selection", "early", "test")
        self.assertTrue(stuck.dead and stuck.stdin.closed and stuck.stdout.closed)

    def test_research_variants_are_fixed_long_only_and_do_not_edit_seed(self):
        seed = dict(atomRegistrySHA256="old", formulaSources="{}")
        names = ["VKCO", "SBER", "VKCO"]
        rules = list(proposals(seed, names))
        self.assertEqual([r["number"] for r in rules], [940000001, 940000002, 940000003])
        self.assertEqual(rules, list(proposals(seed, sorted(names))))
        for rule in rules:
            self.assertEqual(rule["modes"], {"SBER": "long", "VKCO": "long"})
            self.assertEqual(rule["rules"]["atomRegistrySHA256"], PEAK_REGISTRY)
            self.assertIn("position.peak_net_return", rule["rules"]["exitFormula"])
        self.assertEqual(seed, dict(atomRegistrySHA256="old", formulaSources="{}"))
