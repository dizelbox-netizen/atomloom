import json
import unittest

from atomloom.intent_aliases import IntentAliases
from atomloom.reviewed_catalog import ReviewedFormula


def entry(name):
    return ReviewedFormula(name, "offline", {}, {}, b"{}", "0" * 64, "1" * 64)


def catalog(*rows):
    return json.dumps({"schema": 1, "aliases": [
        {"text": text, "workflow_ids": ids} for text, ids in rows]}).encode()


class IntentAliasesTests(unittest.TestCase):
    def test_declarative_ambiguity_and_abstention(self):
        known = [entry("graph"), entry("rows")]
        cfg = IntentAliases(catalog(("Сверь строки", ["rows"]), ("проверь расхождения", ["rows", "graph"])), known)
        self.assertEqual(cfg.resolve("  СВЕРЬ СТРОКИ. ").workflow_id, "rows")
        self.assertEqual(cfg.resolve("проверь расхождения").choices, ("graph", "rows"))
        self.assertEqual(cfg.resolve("проверь расхождения", "graph").workflow_id, "graph")
        self.assertEqual(cfg.resolve("проверь расхождения", "unreviewed").status, "clarify")
        self.assertEqual(cfg.resolve("Сверь строки", "graph").status, "clarify")
        for req in ("", "незнакомый запрос", "сверь строки и отправь", "x" * 257, "\ud800"):
            result = cfg.resolve(req, "rows")
            self.assertEqual((result.status, result.choices, result.workflow_id), ("no_match", (), None))
        self.assertEqual(IntentAliases(catalog(("ещё один запрос", ["graph"])), known)
                         .resolve("ещё один запрос").workflow_id, "graph")

    def test_invalid_configs(self):
        known = [entry("graph"), entry("rows")]
        for raw in (
            b'{"schema":true,"aliases":[]}', b'{"schema":1,"aliases":[],"path":"x"}',
            b'{"schema":1,"schema":1,"aliases":[]}', b'{"schema":1,"aliases":[{"text":"x","text":"y","workflow_ids":["rows"]}]}',
            catalog(("Check.", ["rows"]), (" check ", ["graph"])), catalog(("x", ["rows", "rows"])),
            catalog(("x", ["unknown"])), catalog(("x", ["https://example.invalid"])), catalog(("x", [])),
            catalog(("", ["graph"])), catalog(("x" * 257, ["graph"])),
            catalog(*((str(i), ["graph"]) for i in range(129))), b"x" * 65537,
        ):
            with self.subTest(raw=raw[:60]), self.assertRaisesRegex(ValueError, "^invalid_intent_catalog$"):
                IntentAliases(raw, known)
        with self.assertRaises(ValueError):
            IntentAliases(catalog(("x", ["rows"])), [entry("rows"), entry("rows")])

    def test_declarative_aliases_to_both_reviewed_example_identities(self):
        # Routing depends on IDs, not hardcoded sample phrases or an engine.
        snapshot = ReviewedFormula(
            "snapshot-reconciliation", "reconcile",
            {"before": "records", "after": "records"},
            {"changes": "records", "result": "records"},
            b"{}", "0" * 64, "991d2efffb48e9836567a0b629e2ce59fb69e0f7bf38807a32014b0144bf8f46",
        )
        graph = ReviewedFormula(
            "dependency-cycle-audit", "audit",
            {"nodes": "records", "edges": "records"},
            {"components": "records", "impact": "object"},
            b"{}", "0" * 64, "898819928a8b60e1ad95e64bd7b5814235fd6d55f45cac73c5f5adedc04c4449",
        )
        reviewed = [snapshot, graph]
        initial = IntentAliases(catalog(), reviewed)
        custom = IntentAliases(catalog(
            ("найди изменения между выгрузками", [snapshot.id]),
            ("проверь циклы в графе задач", [graph.id]),
        ), reviewed)
        for phrase, previous in [
            ("найди изменения между выгрузками", snapshot),
            ("проверь циклы в графе задач", graph),
        ]:
            self.assertEqual(initial.resolve(phrase).status, "no_match")
            resolved = custom.resolve(phrase)
            self.assertEqual(resolved.status, "review_candidate")
            self.assertIs(next(f for f in reviewed if f.id == resolved.workflow_id), previous)
