import unittest

from game_tool import schema, validate


class GameToolTest(unittest.TestCase):
    def test_every_advertised_action_accepts_both_interval_limits(self):
        properties = schema["parameters"]["properties"]
        bounds = properties["minutes"]
        self.assertEqual((bounds["minimum"], bounds["maximum"]), (1, 60))
        for action in properties["action"]["enum"]:
            for minutes in (1, 60):
                with self.subTest(action=action, minutes=minutes):
                    self.assertEqual(
                        validate({"action": action, "minutes": minutes}), ""
                    )

    def test_rejects_non_game_commands(self):
        for action in (None, {}, "shell", "teleport", "write_save"):
            self.assertEqual(validate({"action": action, "minutes": 1}), "action")

    def test_explains_bad_minutes(self):
        for action in ("auto", "wait", "status"):
            for value in (0, -1, 61, None, "1", True, 0.1):
                self.assertEqual(
                    validate({"action": action, "minutes": value}), "minutes"
                )
            self.assertEqual(validate({"action": action}), "minutes")
