import re
import unittest

from wcwidth import width as display_width

from giortui.markdown import markdown_lines


def plain(rows):
    return [re.sub(r"\x1b\[[0-9;]*m", "", row) for row in rows]


class MarkdownTableTests(unittest.TestCase):
    def test_column_alignment_and_inline_formatting(self):
        source = "| Name | Qty | Tag |\n| :--- | ---: | :---: |\n| **界** | 2 | x |\n| a | 123 | abc |"
        rows = markdown_lines(source, 40)
        self.assertEqual(plain(rows), [
            "Name │ Qty │ Tag",
            "─────┼─────┼────",
            "界   │   2 │  x ",
            "a    │ 123 │ abc",
        ])
        self.assertIn("\x1b[1m界\x1b[0m", rows[2])

    def test_cells_wrap_without_moving_other_columns(self):
        source = "A | B\n--- | ---\nalpha beta gamma | ok"
        self.assertEqual(plain(markdown_lines(source, 10)), [
            "A     │ B ",
            "──────┼───",
            "alpha │ ok",
            "beta  │   ",
            "gamma │   ",
        ])

    def test_wide_table_stacks_when_even_compact_columns_do_not_fit(self):
        source = "A | B | C\n--- | --- | ---\n界 | x | y"
        rows = markdown_lines(source, 4)
        self.assertEqual(plain(rows), ["A", "B", "C", "────", "界", "x", "y"])
        self.assertTrue(all(display_width(row) <= 4 for row in rows))

    def test_streamed_table_with_header_only_and_partial_row(self):
        header = "| Key | Value |\n| --- | --- |"
        self.assertEqual(len(markdown_lines(header, 40)), 2)
        self.assertEqual(plain(markdown_lines(header + "\n| a |", 40))[-1], "a   │      ")
