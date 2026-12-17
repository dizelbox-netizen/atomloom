import plistlib
import unittest
from tools.lab_queue.service_profile import dashboard_profile, verify_profile


class TestProfile(unittest.TestCase):
    def setUp(self):
        self.job = dict(Label="org.tradertip.watchlist-sandbox", ProcessType="Standard",
                        ProgramArguments=["/a/sandboxguard-r1", "--", "/a/launcher-r803.py", "--release", "r803"],
                        EnvironmentVariables={"KEEP": "value"}, KeepAlive=True)

    def test_preserves_every_other_field(self):
        raw = plistlib.dumps(self.job)
        result = dashboard_profile(raw, 12, "r803")
        self.assertEqual(verify_profile(raw, result)["goMaxProcs"], 6)
        self.assertEqual(plistlib.loads(raw), self.job)
        for field, value in [("KeepAlive", False), ("Label", "other"), ("ProgramArguments", []),
                             ("EnvironmentVariables", {"GOMAXPROCS": "5"})]:
            with self.subTest(field=field), self.assertRaises(ValueError):
                verify_profile(raw, plistlib.dumps(dict(plistlib.loads(result), **{field:value})))

    def test_rejects_wrong_target(self):
        for field, value in [("KeepAlive", None), ("ProcessType", "Background"), ("Label", "other"),
                             ("ProgramArguments", ["other", "--release", "r803"]),
                             ("EnvironmentVariables", {"GOMAXPROCS": "8"})]:
            with self.subTest(field=field), self.assertRaises(ValueError):
                dashboard_profile(plistlib.dumps(dict(self.job, **({field:value} if value else {}))),
                                  8 if value is None else 12, "r803")
        with self.assertRaises(ValueError):
            dashboard_profile(plistlib.dumps(self.job), 12, "r804")
