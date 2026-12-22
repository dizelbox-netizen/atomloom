import asyncio
import os
import unittest

from atomloom import AsyncEngine, Engine, EngineError

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")


@unittest.skipUnless(BINARY, "build the Go binary and set ATOMLOOM_TEST_BINARY")
class AtomSearchSDKTest(unittest.TestCase):
    def test_paged_types_sync_and_async(self):
        engine = Engine(BINARY)
        args = {"text": "geo.", "output": "records", "limit": 1}
        names = ["geo.classify_areas_e6", "geo.cross_source_pairs_e6",
                 "geo.decode_points_geojson_e6", "geo.filter_polygon_e6"]
        requests, pages = [], []
        query = args
        for i, name in enumerate(names):
            requests.append(query)
            page = engine.search_atoms(**query)
            pages.append(page)
            self.assertEqual(page["total"], len(names))
            self.assertEqual([item["name"] for item in page["atoms"]], [name])
            expected_cursor = name + "@1.0.0" if i < len(names) - 1 else None
            self.assertEqual(page["next"], expected_cursor)
            query = {**args, "after": page["next"]}
        polygon_atoms = engine.search_atoms(text="geo.", inputs={"polygon": "array"})["atoms"]
        self.assertEqual([item["name"] for item in polygon_atoms],
                         ["geo.encode_polygon_geojson_e6", "geo.filter_polygon_e6"])
        for bad in ({"limit": True}, {"inputs": {"rows": bool}}, {"after": "geo.filter"}, {"output": "float64"}):
            with self.subTest(bad=bad), self.assertRaises(EngineError):
                engine.search_atoms(**bad)

        async def compare():
            remote = AsyncEngine(BINARY)
            for query, expected in zip(requests, pages):
                self.assertEqual(await remote.search_atoms(**query), expected)

        asyncio.run(compare())
