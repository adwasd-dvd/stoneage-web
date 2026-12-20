import hashlib
import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import pause_catalog as audit


class CatalogTest(unittest.TestCase):
    def test_bridge_requires_equipment_branch_and_exact_geometry(self):
        steps = [
            ["movement.wait_map", "200"],
            ["movement.walk_to", "479", "506"],
            ["inventory.branch_item", "104-105", "LIKE", "*太阳神*", "next"],
            ["flow.pause"],
            ["flow.mark", "next"],
            ["movement.walk_to", "479", "506"],
            ["movement.walk_to", "481", "513"],
        ]
        self.assertTrue(audit.bridge(steps, 3, "200"))
        self.assertFalse(audit.bridge(steps, 3, "100"))
        for index, value in [(1, "505"), (2, "other"), (4, "other"), (6, "511")]:
            with self.subTest(index=index):
                modified = [s.copy() for s in steps]
                modified[index][-1] = value
                self.assertFalse(audit.bridge(modified, 3, "200"))

    def test_synthetic_gate_is_not_a_source_pause(self):
        steps = [
            ["movement.wait_map", "40"],
            ["flow.pause", "预算300石币"],
            ["combat.escape_wild", "1"],
            ["movement.wait_map", "31401"],
        ]
        self.assertEqual(audit.classify(steps, 1, ["人物方向 东"], 1)[0], "收费")
        steps[3][1] = "999"
        with self.assertRaises(ValueError):
            audit.classify(steps, 1, ["人物方向 东"], 1)

    def test_empty_hint_requires_local_context(self):
        steps = [["flow.pause"]]
        for lines, kind in [
            (["对话 宠物lv10", "延迟 500", "暂停"], "练级"),
            (["msg 蛙王战后请拿玉", "pause"], "战后领取"),
            (["label .err.", "pause"], "失败恢复"),
            (["pause"], "待核"),
        ]:
            with self.subTest(kind=kind):
                self.assertEqual(audit.classify(steps, 0, lines, len(lines))[0], kind)
        with self.assertRaises(ValueError):
            audit.classify(steps, 0, ["pause"], 0)

    def test_census_uses_each_source_line_and_protects_context(self):
        raw = "msg 石币不足\npause\n\nlabel .err.\npause".encode("gb18030")
        key = "assa-0123456789ab"
        program = {"id": key, "title": "私人标题", "steps": [["flow.pause"]] * 2,
                   "source_lines": [2, 5]}
        data = json.dumps({"programs": [program] + [
            {"id": f"s2-{i:012x}", "steps": [[]]} for i in range(997)
        ]}).encode()
        digest = hashlib.sha256(key.encode() + hashlib.sha256(raw).digest()).hexdigest()
        with tempfile.TemporaryDirectory() as d, patch.multiple(
            audit, LIBRARY=hashlib.sha256(data).hexdigest(), SOURCES=digest
        ):
            file = Path(d) / "local.asc"
            file.write_bytes(raw)
            paths = {key: file}
            rows = audit.catalog(data, paths)
            self.assertEqual([(r["PC从零起"], r["原行"], r["分类"]) for r in rows],
                             [(0, 2, "资金"), (1, 5, "失败恢复")])
            for text in ["私人标题", "石币不足", ".err.", "local.asc"]:
                self.assertNotIn(text, str(rows))
            with self.assertRaises(ValueError):
                audit.catalog(data + b" ", paths)
            file.write_bytes(raw + b" ")
            with self.assertRaises(ValueError):
                audit.catalog(data, paths)


if __name__ == "__main__":
    unittest.main()
