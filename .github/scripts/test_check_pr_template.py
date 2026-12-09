"""Tests for check_pr_template.

The bodies under test are derived from the committed template, so they
cannot drift away from it.
"""

import os
import re
import unittest

from check_pr_template import CHECKBOX_RE, SLOT_RE, check

TEMPLATE_PATH = os.path.join(
    os.path.dirname(__file__), "..", "pull_request_template.md"
)

with open(TEMPLATE_PATH, encoding="utf-8") as handle:
    TEMPLATE = handle.read()


def fill_slots(text):
    """Put content in every fill-in region, as a submitter would."""

    def replace(match):
        can_be_empty, name = match.group(1), match.group(2)
        marker = "<!-- FILL IN%s: %s -->" % (
            " (CAN BE EMPTY)" if can_be_empty else "",
            name,
        )
        content = "\n\n" if can_be_empty else "\n\nSome content.\n\n"
        return marker + content + "<!-- END FILL IN -->"

    return SLOT_RE.sub(replace, text)


def map_checkboxes(text, func):
    """Apply func to every unticked checkbox line of text."""
    lines = []
    for line in text.splitlines():
        match = CHECKBOX_RE.match(line)
        lines.append(func(line) if match and match.group(1) == " " else line)
    return "\n".join(lines)


# A body that is complete apart from the affirmations themselves.
UNTICKED = fill_slots(TEMPLATE)
# The same body with every box ticked, which is what a submitter owes.
TICKED = "\n".join(
    re.sub(r"^(\s*[-*]\s*)\[ \]", r"\1[x]", line)
    for line in UNTICKED.splitlines()
)


class TestCheckboxes(unittest.TestCase):
    def assertNotChecked(self, body):
        problems = [p for p in check(body, TEMPLATE) if "not checked" in p]
        self.assertTrue(problems, "unticked affirmations were not reported")
        return problems

    def test_ticked_body_is_valid(self):
        self.assertEqual([], check(TICKED, TEMPLATE))

    def test_unticked_boxes_are_reported(self):
        self.assertNotChecked(UNTICKED)

    def test_unticked_box_with_trailing_text_is_reported(self):
        # The fixed-text check matches by substring, so text added after
        # an affirmation leaves the template intact.
        body = map_checkboxes(UNTICKED, lambda line: line + " (not yet, see below)")
        self.assertNotChecked(body)

    def test_unticked_box_that_is_not_a_list_item_is_reported(self):
        # A line that is no longer parsed as a checkbox, such as a
        # quoted one, still carries the template text.
        body = map_checkboxes(UNTICKED, lambda line: "> " + line)
        self.assertNotChecked(body)

    def test_ticked_box_with_trailing_text_is_accepted(self):
        body = "\n".join(
            line + " (done)" if CHECKBOX_RE.match(line) else line
            for line in TICKED.splitlines()
        )
        self.assertEqual([], check(body, TEMPLATE))


if __name__ == "__main__":
    unittest.main()
